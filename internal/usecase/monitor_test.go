package usecase

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"JavaKiller/internal/domain"
)

type mockCleaner struct {
	onClean func(ctx context.Context) domain.CleanupResult
}

func (m *mockCleaner) Clean(ctx context.Context) domain.CleanupResult {
	if m.onClean != nil {
		return m.onClean(ctx)
	}
	return domain.CleanupResult{}
}

type mockDiskChecker struct {
	onFreeSpace func(drive string) (uint64, error)
}

func (m *mockDiskChecker) FreeSpaceGB(drive string) (uint64, error) {
	return m.onFreeSpace(drive)
}

type mockProcessKiller struct {
	onKill func(ctx context.Context) error
}

func (m *mockProcessKiller) KillJava(ctx context.Context) error {
	return m.onKill(ctx)
}

type mockAlertNotifier struct {
	onSend func(message string) error
}

func (m *mockAlertNotifier) Send(message string) error {
	return m.onSend(message)
}

type mockIPDetector struct {
	onDetect func() string
}

func (m *mockIPDetector) DetectLocalIP() string {
	return m.onDetect()
}

func newTestLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
}

func TestMonitorServiceCheckOnce(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		freeSpace      uint64
		freeSpaceErr   error
		killErr        error
		telegramErr    error
		wantKilled     bool
		wantAlerted    bool
		wantOutputSubs []string
	}{
		{
			name:      "enough free space does nothing",
			freeSpace: 25,
			wantOutputSubs: []string{
				`msg="disk space checked"`,
				"free_gb=25",
			},
		},
		{
			name:        "below alert threshold sends warning only",
			freeSpace:   12,
			wantAlerted: true,
			wantOutputSubs: []string{
				"free_gb=12",
				`msg="notification sent to Telegram"`,
			},
		},
		{
			name:        "below critical threshold kills java and notifies",
			freeSpace:   8,
			wantKilled:  true,
			wantAlerted: true,
			wantOutputSubs: []string{
				"free_gb=8",
				`msg="all Java processes terminated"`,
				`msg="notification sent to Telegram"`,
			},
		},
		{
			name:        "telegram failure does not panic and logs error",
			freeSpace:   12,
			telegramErr: errors.New("network unreachable"),
			wantAlerted: true,
			wantOutputSubs: []string{
				`msg="failed to send Telegram notification"`,
				"network unreachable",
			},
		},
		{
			name:        "telegram failure after killing java logs error and continues",
			freeSpace:   5,
			telegramErr: errors.New("telegram timeout"),
			wantKilled:  true,
			wantAlerted: true,
			wantOutputSubs: []string{
				`msg="all Java processes terminated"`,
				`msg="failed to send Telegram notification"`,
				"telegram timeout",
			},
		},
		{
			name:       "kill java failure logs error without alerting",
			freeSpace:  5,
			killErr:    errors.New("java.exe not found"),
			wantKilled: true,
			wantOutputSubs: []string{
				`msg="failed to terminate Java processes"`,
				"java.exe not found",
			},
		},
		{
			name:         "disk space error logs error without exiting",
			freeSpaceErr: errors.New("access denied"),
			wantOutputSubs: []string{
				`msg="failed to get free disk space"`,
				"access denied",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer
			var cleaned, killed, alerted bool
			var alertMsg string
			var order []string

			svc := NewMonitorService(
				MonitorConfig{
					ServerName:       "SRV-GF-01",
					ServerIP:         "192.168.1.10",
					Drive:            "C",
					ThresholdGB:      10,
					AlertThresholdGB: 15,
					CheckInterval:    time.Minute,
				},
				&mockCleaner{onClean: func(context.Context) domain.CleanupResult {
					cleaned = true
					order = append(order, "clean")
					return domain.CleanupResult{}
				}},
				&mockDiskChecker{onFreeSpace: func(string) (uint64, error) {
					order = append(order, "disk")
					return tc.freeSpace, tc.freeSpaceErr
				}},
				&mockProcessKiller{onKill: func(context.Context) error {
					killed = true
					return tc.killErr
				}},
				&mockAlertNotifier{onSend: func(msg string) error {
					alerted = true
					alertMsg = msg
					return tc.telegramErr
				}},
				nil,
				newTestLogger(&out),
			)

			svc.CheckOnce(context.Background())

			if !cleaned {
				t.Error("expected Clean to run during CheckOnce")
			}
			if !reflect.DeepEqual(order, []string{"clean", "disk"}) {
				t.Errorf("execution order = %v, want [clean disk]", order)
			}
			if killed != tc.wantKilled {
				t.Errorf("killed = %v, want %v", killed, tc.wantKilled)
			}
			if alerted != tc.wantAlerted {
				t.Errorf("alerted = %v, want %v", alerted, tc.wantAlerted)
			}
			if tc.wantAlerted {
				wantPrefix := "[SRV-GF-01 | 192.168.1.10] Warning! Drive C:"
				if !strings.HasPrefix(alertMsg, wantPrefix) {
					t.Errorf("alertMsg = %q, want prefix %q", alertMsg, wantPrefix)
				}
			}

			got := out.String()
			for _, sub := range tc.wantOutputSubs {
				if !strings.Contains(got, sub) {
					t.Errorf("output %q does not contain %q", got, sub)
				}
			}
		})
	}
}

func TestMonitorServiceServerTagLazyIP(t *testing.T) {
	t.Parallel()

	var calls int
	svc := NewMonitorService(
		MonitorConfig{ServerName: "SRV-BOOT"},
		nil,
		nil,
		nil,
		nil,
		&mockIPDetector{onDetect: func() string {
			calls++
			if calls == 1 {
				return ""
			}
			return "192.168.10.20"
		}},
		nil,
	)

	if got := svc.ServerTag(); got != "[SRV-BOOT]" {
		t.Errorf("first ServerTag() = %q, want [SRV-BOOT]", got)
	}
	if got := svc.ServerTag(); got != "[SRV-BOOT | 192.168.10.20]" {
		t.Errorf("second ServerTag() = %q, want [SRV-BOOT | 192.168.10.20]", got)
	}
	if got := svc.ServerTag(); got != "[SRV-BOOT | 192.168.10.20]" {
		t.Errorf("third ServerTag() = %q, want cached IP", got)
	}
	if calls != 2 {
		t.Errorf("DetectLocalIP calls = %d, want 2 (cached once detected)", calls)
	}
}

func TestMonitorServiceContinuesAfterErrors(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var checks atomic.Int32
	var out bytes.Buffer

	svc := NewMonitorService(
		MonitorConfig{
			ServerName:       "SRV-01",
			Drive:            "C",
			ThresholdGB:      10,
			AlertThresholdGB: 15,
			CheckInterval:    5 * time.Millisecond,
		},
		nil,
		&mockDiskChecker{onFreeSpace: func(string) (uint64, error) {
			n := checks.Add(1)
			if n == 1 {
				return 0, errors.New("temporary disk error")
			}
			if n >= 3 {
				cancel()
			}
			return 12, nil
		}},
		&mockProcessKiller{onKill: func(context.Context) error { return nil }},
		&mockAlertNotifier{onSend: func(string) error { return errors.New("telegram down") }},
		nil,
		newTestLogger(&out),
	)

	svc.Run(ctx)

	if got := checks.Load(); got < 3 {
		t.Fatalf("expected monitor to keep running after disk and telegram errors, got %d checks", got)
	}
}
