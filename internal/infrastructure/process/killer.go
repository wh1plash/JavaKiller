// Package process provides OS process management adapters.
package process

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"JavaKiller/internal/domain"
)

var _ domain.ProcessKiller = (*TaskkillKiller)(nil)

// TaskkillKiller terminates java.exe processes via Windows taskkill.
type TaskkillKiller struct {
	timeout time.Duration
}

// NewTaskkillKiller creates a TaskkillKiller with the given command execution timeout.
func NewTaskkillKiller(timeout time.Duration) *TaskkillKiller {
	return &TaskkillKiller{timeout: timeout}
}

// KillJava forcefully terminates all running java.exe processes.
func (k *TaskkillKiller) KillJava(ctx context.Context) error {
	cmdCtx, cancel := context.WithTimeout(ctx, k.timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "taskkill", "/F", "/IM", "java.exe")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run taskkill: %w", err)
	}

	return nil
}
