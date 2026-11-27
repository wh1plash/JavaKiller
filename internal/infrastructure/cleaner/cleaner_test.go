package cleaner

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileLogCleaner(t *testing.T) {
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
		c := New(Config{
			Dirs:      []string{missingDir, dir1, dir2},
			MaxAge:    30 * 24 * time.Hour,
			Patterns:  []string{"*.log_*"},
			Recursive: false,
		}, func() time.Time { return now }, slog.New(slog.NewTextHandler(&out, nil)))

		res := c.Clean(context.Background())

		if res.DeletedFiles != 3 {
			t.Errorf("DeletedFiles = %d, want 3 (output:\n%s)", res.DeletedFiles, out.String())
		}
		if res.ErrorsCount != 1 {
			t.Errorf("ErrorsCount = %d, want 1 for missing dir", res.ErrorsCount)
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
		c := New(Config{
			Dirs:      []string{root},
			MaxAge:    30 * 24 * time.Hour,
			Patterns:  []string{"*.log_*"},
			Recursive: true,
		}, func() time.Time { return now }, slog.New(slog.NewTextHandler(&out, nil)))

		res := c.Clean(context.Background())
		if res.DeletedFiles != 1 {
			t.Fatalf("DeletedFiles = %d, want 1", res.DeletedFiles)
		}
		if _, err := os.Stat(nestedOld); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected nested old log to be deleted, stat err = %v", err)
		}
		if _, err := os.Stat(nestedNew); err != nil {
			t.Errorf("expected nested new log to be kept, stat err = %v", err)
		}
	})
}
