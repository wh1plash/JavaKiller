package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	defaultProgramTimeout   = 2 * time.Minute
	defaultProgramWaitDelay = 5 * time.Second
)

type programsFile struct {
	Programs []rawProgramConfig `json:"programs"`
}

type rawProgramConfig struct {
	Name       string   `json:"name"`
	Enabled    *bool    `json:"enabled"`
	Command    string   `json:"command"`
	Args       []string `json:"args"`
	WorkDir    string   `json:"work_dir"`
	Wait       *bool    `json:"wait"`
	Timeout    string   `json:"timeout"`
	DelayAfter string   `json:"delay_after"`
}

type programConfig struct {
	name       string
	enabled    bool
	command    string
	args       []string
	workDir    string
	wait       bool
	timeout    time.Duration
	delayAfter time.Duration
}

func loadProgramsConfig(filePath string) ([]programConfig, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	// Strip UTF-8 BOM if edited in Windows Notepad.
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})

	var pf programsFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("parse programs config %q: %w", filePath, err)
	}

	programs := make([]programConfig, 0, len(pf.Programs))
	for i, raw := range pf.Programs {
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			return nil, fmt.Errorf("programs[%d]: name must not be empty", i)
		}

		command := strings.TrimSpace(raw.Command)
		if command == "" {
			return nil, fmt.Errorf("programs[%d] (%s): command must not be empty", i, name)
		}

		enabled := true
		if raw.Enabled != nil {
			enabled = *raw.Enabled
		}

		wait := true
		if raw.Wait != nil {
			wait = *raw.Wait
		}

		timeout := defaultProgramTimeout
		if strings.TrimSpace(raw.Timeout) != "" {
			parsed, err := time.ParseDuration(strings.TrimSpace(raw.Timeout))
			if err != nil {
				return nil, fmt.Errorf("programs[%d] (%s): invalid timeout %q: %w", i, name, raw.Timeout, err)
			}
			if parsed <= 0 {
				return nil, fmt.Errorf("programs[%d] (%s): timeout must be greater than 0", i, name)
			}
			timeout = parsed
		}

		var delayAfter time.Duration
		if strings.TrimSpace(raw.DelayAfter) != "" {
			parsed, err := time.ParseDuration(strings.TrimSpace(raw.DelayAfter))
			if err != nil {
				return nil, fmt.Errorf("programs[%d] (%s): invalid delay_after %q: %w", i, name, raw.DelayAfter, err)
			}
			if parsed < 0 {
				return nil, fmt.Errorf("programs[%d] (%s): delay_after must not be negative", i, name)
			}
			delayAfter = parsed
		}

		programs = append(programs, programConfig{
			name:       name,
			enabled:    enabled,
			command:    command,
			args:       raw.Args,
			workDir:    strings.TrimSpace(raw.WorkDir),
			wait:       wait,
			timeout:    timeout,
			delayAfter: delayAfter,
		})
	}

	return programs, nil
}

type programRunResult struct {
	output   string
	detached bool
	pid      int
}

type programLauncher struct {
	programs []programConfig
	run      func(ctx context.Context, p programConfig) (programRunResult, error)
	logger   *slog.Logger
}

func newProgramLauncher(programs []programConfig, logger *slog.Logger) *programLauncher {
	return &programLauncher{
		programs: programs,
		run:      runProgram,
		logger:   logger,
	}
}

func (l *programLauncher) startAll(ctx context.Context) {
	if len(l.programs) == 0 {
		return
	}

	for _, prog := range l.programs {
		if ctx.Err() != nil {
			l.logger.Warn("startup program launch cancelled", "error", ctx.Err())
			return
		}

		if !prog.enabled {
			l.logger.Info("skipping disabled startup program", "program", prog.name)
			continue
		}

		l.logger.Info("starting program",
			"program", prog.name,
			"command", prog.command,
			"args", strings.Join(prog.args, " "),
			"wait", prog.wait,
		)

		startedAt := time.Now()
		res, err := l.run(ctx, prog)
		elapsed := time.Since(startedAt).Round(time.Millisecond)

		if err != nil {
			attrs := []any{
				"program", prog.name,
				"duration", elapsed.String(),
				"error", err,
			}
			if res.output != "" {
				attrs = append(attrs, "output", res.output)
			}
			l.logger.Error("failed to start program", attrs...)
		} else {
			attrs := []any{
				"program", prog.name,
				"duration", elapsed.String(),
			}
			if res.pid > 0 {
				attrs = append(attrs, "pid", res.pid)
			}
			if res.detached {
				attrs = append(attrs, "note", "command exited cleanly while spawned child kept output pipes open")
			}
			if res.output != "" {
				attrs = append(attrs, "output", res.output)
			}
			l.logger.Info("program started successfully", attrs...)
		}

		if prog.delayAfter > 0 {
			l.logger.Info("waiting before next startup program",
				"program", prog.name,
				"delay", prog.delayAfter.String(),
			)
			timer := time.NewTimer(prog.delayAfter)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func runProgram(ctx context.Context, p programConfig) (programRunResult, error) {
	if !p.wait {
		cmd := exec.Command(p.command, p.args...)
		cmd.Dir = p.workDir
		if err := cmd.Start(); err != nil {
			return programRunResult{}, fmt.Errorf("start %s: %w", p.name, err)
		}

		pid := cmd.Process.Pid
		if err := cmd.Process.Release(); err != nil {
			return programRunResult{pid: pid}, fmt.Errorf("release process handle for %s (pid %d): %w", p.name, pid, err)
		}

		return programRunResult{pid: pid}, nil
	}

	cmdCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, p.command, p.args...)
	cmd.Dir = p.workDir
	cmd.WaitDelay = defaultProgramWaitDelay

	outBytes, err := cmd.CombinedOutput()
	out := strings.TrimSpace(string(outBytes))

	if errors.Is(err, exec.ErrWaitDelay) {
		return programRunResult{
			output:   out,
			detached: true,
		}, nil
	}

	if err != nil {
		return programRunResult{output: out}, fmt.Errorf("execute %s: %w", p.name, err)
	}

	return programRunResult{output: out}, nil
}
