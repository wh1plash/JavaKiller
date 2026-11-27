package process

import (
	"context"
	"runtime"
	"testing"
	"time"

	"JavaKiller/internal/domain"
)

func TestExecRunnerShellExecution(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("unix shell command test")
	}

	runner := NewExecRunner(DefaultWaitDelay)

	t.Run("wait true captures stdout", func(t *testing.T) {
		t.Parallel()

		res, err := runner.Run(context.Background(), domain.Program{
			Name:    "echo-test",
			Enabled: true,
			Command: "/bin/sh",
			Args:    []string{"-c", "echo domain1 started"},
			Wait:    true,
			Timeout: 5 * time.Second,
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if res.Output != "domain1 started" {
			t.Errorf("Output = %q, want %q", res.Output, "domain1 started")
		}
	})

	t.Run("wait true returns error and output on failure", func(t *testing.T) {
		t.Parallel()

		res, err := runner.Run(context.Background(), domain.Program{
			Name:    "fail-test",
			Enabled: true,
			Command: "/bin/sh",
			Args:    []string{"-c", "echo failed reason; exit 1"},
			Wait:    true,
			Timeout: 5 * time.Second,
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if res.Output != "failed reason" {
			t.Errorf("Output = %q, want %q", res.Output, "failed reason")
		}
	})

	t.Run("wait false starts process and returns pid", func(t *testing.T) {
		t.Parallel()

		res, err := runner.Run(context.Background(), domain.Program{
			Name:    "detached-test",
			Enabled: true,
			Command: "/bin/sh",
			Args:    []string{"-c", "true"},
			Wait:    false,
		})
		if err != nil {
			t.Fatalf("Run detached error: %v", err)
		}
		if res.PID <= 0 {
			t.Errorf("expected positive PID, got %d", res.PID)
		}
	})
}
