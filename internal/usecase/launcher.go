package usecase

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"JavaKiller/internal/domain"
)

// StartupLauncher runs configured external programs sequentially at application startup.
type StartupLauncher struct {
	programs []domain.Program
	runner   domain.ProgramRunner
	logger   *slog.Logger
}

// NewStartupLauncher creates a StartupLauncher for the given program definitions.
func NewStartupLauncher(programs []domain.Program, runner domain.ProgramRunner, logger *slog.Logger) *StartupLauncher {
	if logger == nil {
		logger = slog.Default()
	}
	return &StartupLauncher{
		programs: programs,
		runner:   runner,
		logger:   logger,
	}
}

// StartAll launches all enabled programs in order, logging failures without halting remaining launches.
func (l *StartupLauncher) StartAll(ctx context.Context) {
	if len(l.programs) == 0 {
		return
	}

	for _, prog := range l.programs {
		if ctx.Err() != nil {
			l.logger.Warn("startup program launch cancelled", "error", ctx.Err())
			return
		}

		if !prog.Enabled {
			l.logger.Info("skipping disabled startup program", "program", prog.Name)
			continue
		}

		l.logger.Info("starting program",
			"program", prog.Name,
			"command", prog.Command,
			"args", strings.Join(prog.Args, " "),
			"wait", prog.Wait,
		)

		startedAt := time.Now()
		res, err := l.runner.Run(ctx, prog)
		elapsed := time.Since(startedAt).Round(time.Millisecond)

		if err != nil {
			attrs := []any{
				"program", prog.Name,
				"duration", elapsed.String(),
				"error", err,
			}
			if res.Output != "" {
				attrs = append(attrs, "output", res.Output)
			}
			l.logger.Error("failed to start program", attrs...)
		} else {
			attrs := []any{
				"program", prog.Name,
				"duration", elapsed.String(),
			}
			if res.PID > 0 {
				attrs = append(attrs, "pid", res.PID)
			}
			if res.Detached {
				attrs = append(attrs, "note", "command exited cleanly while spawned child kept output pipes open")
			}
			if res.Output != "" {
				attrs = append(attrs, "output", res.Output)
			}
			l.logger.Info("program started successfully", attrs...)
		}

		if prog.DelayAfter > 0 {
			l.logger.Info("waiting before next startup program",
				"program", prog.Name,
				"delay", prog.DelayAfter.String(),
			)
			timer := time.NewTimer(prog.DelayAfter)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}
