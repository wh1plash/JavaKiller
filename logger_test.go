package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRotatingFileWriterDailyAndSizeRotation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	currentTime := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentTime
	}

	w, err := newRotatingFileWriterWithBytes(dir, "javakiller", 50, now)
	if err != nil {
		t.Fatalf("newRotatingFileWriterWithBytes error: %v", err)
	}
	defer w.Close()

	// Write 30 bytes -> stays in javakiller_2026-11-27.log
	if _, err := w.Write([]byte(strings.Repeat("a", 30))); err != nil {
		t.Fatalf("first write: %v", err)
	}
	// Write 30 bytes -> exceeds 50 bytes, rotates to javakiller_2026-11-27_001.log
	if _, err := w.Write([]byte(strings.Repeat("b", 30))); err != nil {
		t.Fatalf("second write: %v", err)
	}
	// Write 30 bytes -> exceeds 50 bytes, rotates to javakiller_2026-11-27_002.log
	if _, err := w.Write([]byte(strings.Repeat("c", 30))); err != nil {
		t.Fatalf("third write: %v", err)
	}

	// Advance to next day -> rotates to javakiller_2026-11-28.log
	clockMu.Lock()
	currentTime = time.Date(2026, 11, 28, 0, 1, 0, 0, time.UTC)
	clockMu.Unlock()

	if _, err := w.Write([]byte(strings.Repeat("d", 25))); err != nil {
		t.Fatalf("next day write: %v", err)
	}

	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	expectedFiles := map[string]string{
		"javakiller_2026-11-27.log":     strings.Repeat("a", 30),
		"javakiller_2026-11-27_001.log": strings.Repeat("b", 30),
		"javakiller_2026-11-27_002.log": strings.Repeat("c", 30),
		"javakiller_2026-11-28.log":     strings.Repeat("d", 25),
	}

	for name, wantContent := range expectedFiles {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("expected file %s to exist: %v", name, err)
		}
		if string(data) != wantContent {
			t.Errorf("%s content = %q, want %q", name, string(data), wantContent)
		}
	}
}

func TestRotatingFileWriterResumesOnRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fixedTime := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return fixedTime }

	// Simulate existing full base file and partially filled _001 file.
	if err := os.WriteFile(filepath.Join(dir, "javakiller_2026-11-27.log"), []byte(strings.Repeat("x", 50)), 0o644); err != nil {
		t.Fatalf("seed base file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "javakiller_2026-11-27_001.log"), []byte(strings.Repeat("y", 20)), 0o644); err != nil {
		t.Fatalf("seed _001 file: %v", err)
	}

	w, err := newRotatingFileWriterWithBytes(dir, "javakiller", 50, now)
	if err != nil {
		t.Fatalf("reopen writer: %v", err)
	}
	defer w.Close()

	// Should append to _001 (20 + 20 <= 50).
	if _, err := w.Write([]byte(strings.Repeat("z", 20))); err != nil {
		t.Fatalf("write append: %v", err)
	}
	// Next write (40 + 20 > 50) should rotate to _002.
	if _, err := w.Write([]byte(strings.Repeat("w", 20))); err != nil {
		t.Fatalf("write rotate: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	got001, err := os.ReadFile(filepath.Join(dir, "javakiller_2026-11-27_001.log"))
	if err != nil {
		t.Fatalf("read _001: %v", err)
	}
	want001 := strings.Repeat("y", 20) + strings.Repeat("z", 20)
	if string(got001) != want001 {
		t.Errorf("_001 content = %q, want %q", string(got001), want001)
	}

	got002, err := os.ReadFile(filepath.Join(dir, "javakiller_2026-11-27_002.log"))
	if err != nil {
		t.Fatalf("read _002: %v", err)
	}
	if string(got002) != strings.Repeat("w", 20) {
		t.Errorf("_002 content = %q, want %q", string(got002), strings.Repeat("w", 20))
	}
}

func TestRotatingFileWriterConcurrentWrites(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := func() time.Time { return time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC) }

	w, err := newRotatingFileWriterWithBytes(dir, "javakiller", 256, now)
	if err != nil {
		t.Fatalf("create writer: %v", err)
	}
	defer w.Close()

	const workers = 8
	const writesPerWorker = 25

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < writesPerWorker; j++ {
				line := fmt.Sprintf("worker=%d seq=%d\n", id, j)
				if _, err := w.Write([]byte(line)); err != nil {
					t.Errorf("concurrent write failed: %v", err)
				}
			}
		}(i)
	}
	wg.Wait()

	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected multiple rotated files, got %d", len(entries))
	}

	var totalLines int
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		totalLines += strings.Count(string(data), "\n")
	}

	wantLines := workers * writesPerWorker
	if totalLines != wantLines {
		t.Errorf("total logged lines = %d, want %d", totalLines, wantLines)
	}
}

func TestNewAppLoggerFormats(t *testing.T) {
	t.Parallel()

	fixedTime := time.Date(2026, 11, 27, 11, 28, 5, 0, time.UTC)

	t.Run("text format writes to console and dated file", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		var console bytes.Buffer
		logger, closer, err := newAppLogger(config{
			appLogDir:       dir,
			appLogMaxSizeMB: 10,
			appLogLevel:     slog.LevelInfo,
			appLogFormat:    "text",
		}, &console, func() time.Time { return fixedTime })
		if err != nil {
			t.Fatalf("newAppLogger error: %v", err)
		}

		logger.Info("hello logger", "drive", "C")
		if err := closer.Close(); err != nil {
			t.Fatalf("close logger: %v", err)
		}

		fileData, err := os.ReadFile(filepath.Join(dir, "javakiller_2026-11-27.log"))
		if err != nil {
			t.Fatalf("read dated log file: %v", err)
		}

		for _, out := range []string{console.String(), string(fileData)} {
			if !strings.Contains(out, "hello logger") || !strings.Contains(out, "drive=C") {
				t.Errorf("unexpected log output: %q", out)
			}
		}
	})

	t.Run("json format outputs valid JSON", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		var console bytes.Buffer
		logger, closer, err := newAppLogger(config{
			appLogDir:       dir,
			appLogMaxSizeMB: 10,
			appLogLevel:     slog.LevelInfo,
			appLogFormat:    "json",
		}, &console, func() time.Time { return fixedTime })
		if err != nil {
			t.Fatalf("newAppLogger error: %v", err)
		}

		logger.Warn("low disk", "free_gb", 9)
		if err := closer.Close(); err != nil {
			t.Fatalf("close logger: %v", err)
		}

		var payload map[string]any
		if err := json.Unmarshal(console.Bytes(), &payload); err != nil {
			t.Fatalf("expected valid JSON log line, got %q: %v", console.String(), err)
		}
		if payload["msg"] != "low disk" {
			t.Errorf("msg = %v, want 'low disk'", payload["msg"])
		}
	})
}
