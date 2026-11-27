package process

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"JavaKiller/internal/domain"
)

// DefaultWaitDelay bounds how long Wait waits for orphaned child pipes to close.
const DefaultWaitDelay = 5 * time.Second

var _ domain.ProgramRunner = (*ExecRunner)(nil)

// ExecRunner launches external programs using os/exec.
type ExecRunner struct {
	waitDelay time.Duration
}

// NewExecRunner constructs an ExecRunner with the given pipe WaitDelay.
func NewExecRunner(waitDelay time.Duration) *ExecRunner {
	if waitDelay <= 0 {
		waitDelay = DefaultWaitDelay
	}
	return &ExecRunner{waitDelay: waitDelay}
}

// Run executes the given domain.Program either synchronously (Wait=true) or detached (Wait=false).
func (r *ExecRunner) Run(ctx context.Context, p domain.Program) (domain.ProgramRunResult, error) {
	if !p.Wait {
		cmd := exec.Command(p.Command, p.Args...)
		cmd.Dir = p.WorkDir
		if err := cmd.Start(); err != nil {
			return domain.ProgramRunResult{}, fmt.Errorf("start %s: %w", p.Name, err)
		}

		pid := cmd.Process.Pid
		if err := cmd.Process.Release(); err != nil {
			return domain.ProgramRunResult{PID: pid}, fmt.Errorf("release process handle for %s (pid %d): %w", p.Name, pid, err)
		}

		return domain.ProgramRunResult{PID: pid}, nil
	}

	cmdCtx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, p.Command, p.Args...)
	cmd.Dir = p.WorkDir
	cmd.WaitDelay = r.waitDelay

	outBytes, err := cmd.CombinedOutput()
	out := strings.TrimSpace(string(outBytes))

	if errors.Is(err, exec.ErrWaitDelay) {
		return domain.ProgramRunResult{
			Output:   out,
			Detached: true,
		}, nil
	}

	if err != nil {
		return domain.ProgramRunResult{Output: out}, fmt.Errorf("execute %s: %w", p.Name, err)
	}

	return domain.ProgramRunResult{Output: out}, nil
}
