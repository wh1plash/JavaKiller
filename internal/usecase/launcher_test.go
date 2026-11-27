package usecase

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"JavaKiller/internal/domain"
)

type mockProgramRunner struct {
	onRun func(ctx context.Context, program domain.Program) (domain.ProgramRunResult, error)
}

func (m *mockProgramRunner) Run(ctx context.Context, program domain.Program) (domain.ProgramRunResult, error) {
	return m.onRun(ctx, program)
}

func TestStartupLauncherStartAll(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	var started []string
	programs := []domain.Program{
		{Name: "glassfish-domain1", Enabled: true, Command: "asadmin.bat", Args: []string{"start-domain", "domain1"}, Wait: true},
		{Name: "disabled-service", Enabled: false, Command: "skip.exe", Wait: true},
		{Name: "failing-service", Enabled: true, Command: "bad.exe", Wait: true},
		{Name: "after-failure", Enabled: true, Command: "good.exe", Wait: false},
	}

	runner := &mockProgramRunner{
		onRun: func(_ context.Context, p domain.Program) (domain.ProgramRunResult, error) {
			started = append(started, p.Name)
			if p.Name == "failing-service" {
				return domain.ProgramRunResult{Output: "port 4848 already in use"}, errors.New("exit status 1")
			}
			if !p.Wait {
				return domain.ProgramRunResult{PID: 4242}, nil
			}
			return domain.ProgramRunResult{Output: "Command start-domain executed successfully."}, nil
		},
	}

	launcher := NewStartupLauncher(programs, runner, logger)
	launcher.StartAll(context.Background())

	wantStarted := []string{"glassfish-domain1", "failing-service", "after-failure"}
	if !reflect.DeepEqual(started, wantStarted) {
		t.Fatalf("started = %v, want %v", started, wantStarted)
	}

	logs := logBuf.String()
	for _, wantSub := range []string{
		"skipping disabled startup program",
		"program started successfully",
		"Command start-domain executed successfully.",
		"failed to start program",
		"port 4848 already in use",
		"pid=4242",
	} {
		if !strings.Contains(logs, wantSub) {
			t.Errorf("logs %q missing %q", logs, wantSub)
		}
	}
}
