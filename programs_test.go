package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLoadProgramsConfig(t *testing.T) {
	t.Parallel()

	t.Run("loads valid json with BOM and defaults", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		cfgPath := filepath.Join(dir, "programs.json")
		raw := "\ufeff" + `{
			"programs": [
				{
					"name": "glassfish-domain1",
					"command": "C:\\ST\\APP\\glassfish-4.1.2\\glassfish\\bin\\asadmin.bat",
					"args": ["start-domain", "domain1"],
					"work_dir": "C:\\ST\\APP\\glassfish-4.1.2\\glassfish\\bin"
				},
				{
					"name": "secondary-app",
					"enabled": false,
					"command": "C:\\App\\service.exe",
					"wait": false,
					"timeout": "45s",
					"delay_after": "3s"
				}
			]
		}`

		if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
			t.Fatalf("write programs.json: %v", err)
		}

		programs, err := loadProgramsConfig(cfgPath)
		if err != nil {
			t.Fatalf("loadProgramsConfig error: %v", err)
		}
		if len(programs) != 2 {
			t.Fatalf("len(programs) = %d, want 2", len(programs))
		}

		gf := programs[0]
		if gf.name != "glassfish-domain1" || !gf.enabled || !gf.wait {
			t.Errorf("unexpected glassfish config: %+v", gf)
		}
		if gf.command != `C:\ST\APP\glassfish-4.1.2\glassfish\bin\asadmin.bat` {
			t.Errorf("command = %q", gf.command)
		}
		if !reflect.DeepEqual(gf.args, []string{"start-domain", "domain1"}) {
			t.Errorf("args = %v", gf.args)
		}
		if gf.timeout != defaultProgramTimeout {
			t.Errorf("timeout = %v, want %v", gf.timeout, defaultProgramTimeout)
		}

		sec := programs[1]
		if sec.enabled || sec.wait || sec.timeout != 45*time.Second || sec.delayAfter != 3*time.Second {
			t.Errorf("unexpected secondary config: %+v", sec)
		}
	})

	t.Run("rejects invalid entries", func(t *testing.T) {
		t.Parallel()

		badJSONs := []string{
			`{not valid json`,
			`{"programs":[{"name":"","command":"a.exe"}]}`,
			`{"programs":[{"name":"app","command":""}]}`,
			`{"programs":[{"name":"app","command":"a.exe","timeout":"0s"}]}`,
			`{"programs":[{"name":"app","command":"a.exe","delay_after":"-1s"}]}`,
		}

		for i, raw := range badJSONs {
			cfgPath := filepath.Join(t.TempDir(), "programs.json")
			if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
				t.Fatalf("write bad case %d: %v", i, err)
			}
			if _, err := loadProgramsConfig(cfgPath); err == nil {
				t.Errorf("case %d: expected error for %s, got nil", i, raw)
			}
		}
	})
}

func TestProgramLauncherStartAll(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	var started []string
	launcher := &programLauncher{
		programs: []programConfig{
			{name: "glassfish-domain1", enabled: true, command: "asadmin.bat", args: []string{"start-domain", "domain1"}, wait: true},
			{name: "disabled-service", enabled: false, command: "skip.exe", wait: true},
			{name: "failing-service", enabled: true, command: "bad.exe", wait: true},
			{name: "after-failure", enabled: true, command: "good.exe", wait: false},
		},
		run: func(_ context.Context, p programConfig) (programRunResult, error) {
			started = append(started, p.name)
			if p.name == "failing-service" {
				return programRunResult{output: "port 4848 already in use"}, errors.New("exit status 1")
			}
			if !p.wait {
				return programRunResult{pid: 4242}, nil
			}
			return programRunResult{output: "Command start-domain executed successfully."}, nil
		},
		logger: logger,
	}

	launcher.startAll(context.Background())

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

func TestRunProgramShellExecution(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("unix shell command test")
	}

	t.Run("wait true captures stdout", func(t *testing.T) {
		t.Parallel()

		res, err := runProgram(context.Background(), programConfig{
			name:    "echo-test",
			enabled: true,
			command: "/bin/sh",
			args:    []string{"-c", "echo domain1 started"},
			wait:    true,
			timeout: 5 * time.Second,
		})
		if err != nil {
			t.Fatalf("runProgram error: %v", err)
		}
		if res.output != "domain1 started" {
			t.Errorf("output = %q, want %q", res.output, "domain1 started")
		}
	})

	t.Run("wait true returns error and output on failure", func(t *testing.T) {
		t.Parallel()

		res, err := runProgram(context.Background(), programConfig{
			name:    "fail-test",
			enabled: true,
			command: "/bin/sh",
			args:    []string{"-c", "echo failed reason; exit 1"},
			wait:    true,
			timeout: 5 * time.Second,
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if res.output != "failed reason" {
			t.Errorf("output = %q, want %q", res.output, "failed reason")
		}
	})

	t.Run("wait false starts process and returns pid", func(t *testing.T) {
		t.Parallel()

		res, err := runProgram(context.Background(), programConfig{
			name:    "detached-test",
			enabled: true,
			command: "/bin/sh",
			args:    []string{"-c", "true"},
			wait:    false,
		})
		if err != nil {
			t.Fatalf("runProgram detached error: %v", err)
		}
		if res.pid <= 0 {
			t.Errorf("expected positive pid, got %d", res.pid)
		}
	})
}
