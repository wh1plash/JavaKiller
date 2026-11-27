package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
}

func TestParseDotEnv(t *testing.T) {
	t.Parallel()

	input := "\ufeff# comment line\r\n" +
		"\r\n" +
		"DRIVE_LETTER=D # drive letter\r\n" +
		"export THRESHOLD_GB=12\r\n" +
		"TELEGRAM_TOKEN=12345:ABC#def\r\n" +
		"LOG_DIRS=\"C:\\new_app\\tomcat\\logs;D:\\server\\logs\" # windows paths\r\n" +
		"SINGLE_QUOTED='C:\\Program Files\\App\\logs'\r\n" +
		"EMPTY_VAL=\r\n"

	got, err := parseDotEnv(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parseDotEnv returned unexpected error: %v", err)
	}

	want := map[string]string{
		"DRIVE_LETTER":   "D",
		"THRESHOLD_GB":   "12",
		"TELEGRAM_TOKEN": "12345:ABC#def",
		"LOG_DIRS":       `C:\new_app\tomcat\logs;D:\server\logs`,
		"SINGLE_QUOTED":  `C:\Program Files\App\logs`,
		"EMPTY_VAL":      "",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseDotEnv() =\n%#v\nwant:\n%#v", got, want)
	}
}

func TestParseDotEnvInvalidLine(t *testing.T) {
	t.Parallel()

	if _, err := parseDotEnv(strings.NewReader("INVALID_LINE_NO_EQUALS\n")); err == nil {
		t.Fatal("expected error for malformed .env line, got nil")
	}
}

func TestLoadConfigFromLookup(t *testing.T) {
	t.Parallel()

	t.Run("defaults when empty", func(t *testing.T) {
		t.Parallel()

		cfg, err := loadConfigFromLookup("", func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatalf("loadConfigFromLookup error: %v", err)
		}

		if cfg.drive != "C" {
			t.Errorf("drive = %q, want C", cfg.drive)
		}
		if cfg.thresholdGB != 10 || cfg.alertThresholdGB != 15 {
			t.Errorf("thresholds = (%d, %d), want (10, 15)", cfg.thresholdGB, cfg.alertThresholdGB)
		}
		if cfg.checkInterval != 5*time.Minute {
			t.Errorf("checkInterval = %v, want 5m", cfg.checkInterval)
		}
		if cfg.logMaxAge != 30*24*time.Hour {
			t.Errorf("logMaxAge = %v, want 30 days", cfg.logMaxAge)
		}
		if !reflect.DeepEqual(cfg.logFilePatterns, []string{"*.log_*"}) {
			t.Errorf("logFilePatterns = %v, want [*.log_*]", cfg.logFilePatterns)
		}
		if cfg.logCleanupRecursive {
			t.Error("logCleanupRecursive = true, want false")
		}
		if cfg.appLogDir != "logs" || cfg.appLogMaxSizeMB != 10 || cfg.appLogLevel != slog.LevelInfo || cfg.appLogFormat != "text" {
			t.Errorf("unexpected default app log config: dir=%q maxMB=%d level=%v fmt=%q", cfg.appLogDir, cfg.appLogMaxSizeMB, cfg.appLogLevel, cfg.appLogFormat)
		}
		if cfg.programsConfigPath != "programs.json" {
			t.Errorf("programsConfigPath = %q, want programs.json", cfg.programsConfigPath)
		}
		if cfg.serverName == "" {
			t.Error("expected serverName to fall back to hostname, got empty string")
		}
	})

	t.Run("custom values and baseDir resolution", func(t *testing.T) {
		t.Parallel()

		env := map[string]string{
			"SERVER_NAME":           "Prod-GlassFish-1",
			"DRIVE_LETTER":          `D:\`,
			"THRESHOLD_GB":          "20",
			"ALERT_THRESHOLD_GB":    "30",
			"CHECK_INTERVAL":        "1m30s",
			"COMMAND_TIMEOUT":       "45s",
			"TELEGRAM_TIMEOUT":      "10s",
			"TELEGRAM_TOKEN":        "tok",
			"TELEGRAM_CHAT_ID":      "999",
			"LOG_DIRS":              `C:\app\logs ; D:\srv\logs ; `,
			"LOG_MAX_AGE_DAYS":      "14",
			"LOG_FILE_PATTERN":      "*.log_*;*.log.*",
			"LOG_CLEANUP_RECURSIVE": "true",
			"APP_LOG_DIR":           "mylogs",
			"APP_LOG_MAX_SIZE_MB":   "25",
			"APP_LOG_LEVEL":         "debug",
			"APP_LOG_FORMAT":        "json",
			"PROGRAMS_CONFIG":       "startup.json",
		}

		cfg, err := loadConfigFromLookup("/opt/javakiller", func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if err != nil {
			t.Fatalf("loadConfigFromLookup error: %v", err)
		}

		if cfg.serverName != "Prod-GlassFish-1" {
			t.Errorf("serverName = %q, want Prod-GlassFish-1", cfg.serverName)
		}
		if cfg.drive != "D" {
			t.Errorf("drive = %q, want D", cfg.drive)
		}
		wantDirs := []string{`C:\app\logs`, `D:\srv\logs`}
		if !reflect.DeepEqual(cfg.logDirs, wantDirs) {
			t.Errorf("logDirs = %#v, want %#v", cfg.logDirs, wantDirs)
		}
		wantPatterns := []string{"*.log_*", "*.log.*"}
		if !reflect.DeepEqual(cfg.logFilePatterns, wantPatterns) {
			t.Errorf("logFilePatterns = %#v, want %#v", cfg.logFilePatterns, wantPatterns)
		}
		if cfg.logMaxAge != 14*24*time.Hour {
			t.Errorf("logMaxAge = %v, want 14 days", cfg.logMaxAge)
		}
		if !cfg.logCleanupRecursive {
			t.Error("logCleanupRecursive = false, want true")
		}
		if cfg.appLogDir != filepath.Join("/opt/javakiller", "mylogs") {
			t.Errorf("appLogDir = %q, want %q", cfg.appLogDir, filepath.Join("/opt/javakiller", "mylogs"))
		}
		if cfg.appLogMaxSizeMB != 25 || cfg.appLogLevel != slog.LevelDebug || cfg.appLogFormat != "json" {
			t.Errorf("unexpected app log settings: maxMB=%d level=%v fmt=%q", cfg.appLogMaxSizeMB, cfg.appLogLevel, cfg.appLogFormat)
		}
		if cfg.programsConfigPath != filepath.Join("/opt/javakiller", "startup.json") {
			t.Errorf("programsConfigPath = %q, want %q", cfg.programsConfigPath, filepath.Join("/opt/javakiller", "startup.json"))
		}
	})

	t.Run("rejects invalid values", func(t *testing.T) {
		t.Parallel()

		badCases := []struct {
			key string
			val string
		}{
			{"THRESHOLD_GB", "not-a-number"},
			{"CHECK_INTERVAL", "0s"},
			{"LOG_MAX_AGE_DAYS", "0"},
			{"LOG_FILE_PATTERN", "[broken"},
			{"LOG_CLEANUP_RECURSIVE", "maybe"},
			{"APP_LOG_MAX_SIZE_MB", "0"},
			{"APP_LOG_LEVEL", "VERBOSE"},
			{"APP_LOG_FORMAT", "xml"},
		}

		for _, tc := range badCases {
			_, err := loadConfigFromLookup("", func(k string) (string, bool) {
				if k == tc.key {
					return tc.val, true
				}
				return "", false
			})
			if err == nil {
				t.Errorf("expected error for %s=%q, got nil", tc.key, tc.val)
			}
		}
	})
}

func TestLogCleaner(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	olderThanMonth := now.Add(-31 * 24 * time.Hour)
	exactMonth := now.Add(-30 * 24 * time.Hour)
	newerThanMonth := now.Add(-10 * 24 * time.Hour)

	createFile := func(t *testing.T, dir, name, content string, modTime time.Time) string {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
		if err := os.Chtimes(full, modTime, modTime); err != nil {
			t.Fatalf("chtimes %s: %v", full, err)
		}
		return full
	}

	t.Run("deletes only matching log files older than max age", func(t *testing.T) {
		t.Parallel()

		dir1 := t.TempDir()
		dir2 := t.TempDir()
		subDir := filepath.Join(dir1, "nested")
		if err := os.Mkdir(subDir, 0o755); err != nil {
			t.Fatalf("mkdir nested: %v", err)
		}

		oldLog1 := createFile(t, dir1, "server.log_2026-07-02T14-39-24", "old log 1", olderThanMonth)
		oldLogUpper := createFile(t, dir1, "APP.LOG_2026-08-01T09-00-00", "old upper log", olderThanMonth)
		oldLog2 := createFile(t, dir2, "worker.log_2026-09-15T12-00-00", "old log 2", olderThanMonth)
		exactLog := createFile(t, dir1, "server.log_2026-10-28T10-00-00", "boundary log", exactMonth)
		recentLog := createFile(t, dir1, "server.log_2026-11-20T14-39-24", "recent log", newerThanMonth)
		activeLog := createFile(t, dir1, "server.log", "active log", olderThanMonth)
		nonLogFile := createFile(t, dir1, "config.xml", "config", olderThanMonth)
		nestedOldLog := createFile(t, subDir, "server.log_2026-06-01T00-00-00", "nested log", olderThanMonth)

		missingDir := filepath.Join(t.TempDir(), "does-not-exist")

		var out bytes.Buffer
		cleaner := newLogCleaner(config{
			logDirs:             []string{missingDir, dir1, dir2},
			logMaxAge:           30 * 24 * time.Hour,
			logFilePatterns:     []string{"*.log_*"},
			logCleanupRecursive: false,
		}, func() time.Time { return now }, newTestLogger(&out))

		res := cleaner.clean(context.Background())

		if res.deletedFiles != 3 {
			t.Errorf("deletedFiles = %d, want 3 (output:\n%s)", res.deletedFiles, out.String())
		}
		if res.errorsCount != 1 {
			t.Errorf("errorsCount = %d, want 1 for missing dir", res.errorsCount)
		}

		for _, deleted := range []string{oldLog1, oldLogUpper, oldLog2} {
			if _, err := os.Stat(deleted); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("expected %s to be deleted, stat err = %v", deleted, err)
			}
		}

		for _, kept := range []string{exactLog, recentLog, activeLog, nonLogFile, nestedOldLog} {
			if _, err := os.Stat(kept); err != nil {
				t.Errorf("expected %s to be kept, stat err = %v", kept, err)
			}
		}
	})

	t.Run("recursive mode cleans nested directories", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		subDir := filepath.Join(root, "sub")
		if err := os.Mkdir(subDir, 0o755); err != nil {
			t.Fatalf("mkdir sub: %v", err)
		}

		nestedOld := createFile(t, subDir, "server.log_2026-07-02T14-39-24", "nested old", olderThanMonth)
		nestedNew := createFile(t, subDir, "server.log_2026-11-25T14-39-24", "nested new", newerThanMonth)

		var out bytes.Buffer
		cleaner := newLogCleaner(config{
			logDirs:             []string{root},
			logMaxAge:           30 * 24 * time.Hour,
			logFilePatterns:     []string{"*.log_*"},
			logCleanupRecursive: true,
		}, func() time.Time { return now }, newTestLogger(&out))

		res := cleaner.clean(context.Background())
		if res.deletedFiles != 1 {
			t.Fatalf("deletedFiles = %d, want 1", res.deletedFiles)
		}
		if _, err := os.Stat(nestedOld); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected nested old log to be deleted, stat err = %v", err)
		}
		if _, err := os.Stat(nestedNew); err != nil {
			t.Errorf("expected nested new log to be kept, stat err = %v", err)
		}
	})
}

func TestMonitorCheckOnce(t *testing.T) {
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

			m := &monitor{
				cfg: config{
					serverName:       "SRV-GF-01",
					drive:            "C",
					thresholdGB:      10,
					alertThresholdGB: 15,
				},
				serverIP: "192.168.1.10",
				cleanLogs: func(context.Context) cleanupResult {
					cleaned = true
					order = append(order, "clean")
					return cleanupResult{}
				},
				getFreeSpace: func(string) (uint64, error) {
					order = append(order, "disk")
					return tc.freeSpace, tc.freeSpaceErr
				},
				killJava: func(context.Context) error {
					killed = true
					return tc.killErr
				},
				sendAlert: func(msg string) error {
					alerted = true
					alertMsg = msg
					return tc.telegramErr
				},
				logger: newTestLogger(&out),
			}

			m.checkOnce(context.Background())

			if !cleaned {
				t.Error("expected cleanLogs to run during checkOnce")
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

func TestFormatServerTagAndLazyIP(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		ip   string
		want string
	}{
		{"SRV-01", "10.0.0.5", "[SRV-01 | 10.0.0.5]"},
		{"SRV-01", "", "[SRV-01]"},
		{"", "10.0.0.5", "[10.0.0.5]"},
		{"", "", "[unknown]"},
	}

	for _, tc := range cases {
		if got := formatServerTag(tc.name, tc.ip); got != tc.want {
			t.Errorf("formatServerTag(%q, %q) = %q, want %q", tc.name, tc.ip, got, tc.want)
		}
	}

	var calls int
	m := &monitor{
		cfg: config{serverName: "SRV-BOOT"},
		detectIP: func() string {
			calls++
			if calls == 1 {
				return ""
			}
			return "192.168.10.20"
		},
	}

	if got := m.serverTag(); got != "[SRV-BOOT]" {
		t.Errorf("first serverTag() = %q, want [SRV-BOOT]", got)
	}
	if got := m.serverTag(); got != "[SRV-BOOT | 192.168.10.20]" {
		t.Errorf("second serverTag() = %q, want [SRV-BOOT | 192.168.10.20]", got)
	}
	if got := m.serverTag(); got != "[SRV-BOOT | 192.168.10.20]" {
		t.Errorf("third serverTag() = %q, want cached IP", got)
	}
	if calls != 2 {
		t.Errorf("detectIP calls = %d, want 2 (cached once detected)", calls)
	}
}

func TestMonitorContinuesAfterErrors(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var checks atomic.Int32
	var out bytes.Buffer

	m := &monitor{
		cfg: config{
			drive:            "C",
			thresholdGB:      10,
			alertThresholdGB: 15,
			checkInterval:    5 * time.Millisecond,
		},
		getFreeSpace: func(string) (uint64, error) {
			n := checks.Add(1)
			if n == 1 {
				return 0, errors.New("temporary disk error")
			}
			if n >= 3 {
				cancel()
			}
			return 12, nil
		},
		killJava: func(context.Context) error {
			return nil
		},
		sendAlert: func(string) error {
			return errors.New("telegram down")
		},
		logger: newTestLogger(&out),
	}

	m.run(ctx)

	if got := checks.Load(); got < 3 {
		t.Fatalf("expected monitor to keep running after disk and telegram errors, got %d checks", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestTelegramNotifierReturnsErrorWithoutPanic(t *testing.T) {
	t.Parallel()

	t.Run("network error on init", func(t *testing.T) {
		t.Parallel()

		client := &http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("connection refused")
			}),
		}

		notifier := newTelegramNotifier("test-token", "123456", client)
		if err := notifier.send("hello"); err == nil {
			t.Fatal("expected error when Telegram API is unreachable, got nil")
		}
	})

	t.Run("invalid chat ID", func(t *testing.T) {
		t.Parallel()

		notifier := newTelegramNotifier("test-token", "not-a-number", &http.Client{})
		if err := notifier.send("hello"); err == nil {
			t.Fatal("expected error for invalid chat ID, got nil")
		}
	})

	t.Run("send error after init succeeds", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		client := &http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				if calls.Add(1) == 1 {
					body := `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Test","username":"test_bot"}}`
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(body)),
						Header:     make(http.Header),
					}, nil
				}
				return nil, errors.New("send failed")
			}),
		}

		notifier := newTelegramNotifier("test-token", "123456", client)
		if err := notifier.send("hello"); err == nil {
			t.Fatal("expected error when Send fails, got nil")
		}
	})
}
