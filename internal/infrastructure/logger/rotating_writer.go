// Package logger provides structured logging with daily and size-based file rotation.
package logger

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	logDateLayout = "2006-01-02"
	defaultPrefix = "javakiller"
)

// RotatingFileWriter is a concurrency-safe io.WriteCloser that rotates log files
// daily (embedding YYYY-MM-DD in the filename) and whenever a file exceeds MaxBytes.
type RotatingFileWriter struct {
	mu           sync.Mutex
	dir          string
	prefix       string
	maxBytes     int64
	now          func() time.Time
	file         *os.File
	currentDate  string
	currentIndex int
	currentSize  int64
}

// NewRotatingFileWriter creates a RotatingFileWriter with a megabyte size threshold.
func NewRotatingFileWriter(dir, prefix string, maxSizeMB int64, now func() time.Time) (*RotatingFileWriter, error) {
	return NewRotatingFileWriterWithBytes(dir, prefix, maxSizeMB*1024*1024, now)
}

// NewRotatingFileWriterWithBytes creates a RotatingFileWriter with an exact byte threshold.
func NewRotatingFileWriterWithBytes(dir, prefix string, maxBytes int64, now func() time.Time) (*RotatingFileWriter, error) {
	if dir == "" {
		return nil, errors.New("log directory must not be empty")
	}
	if prefix == "" {
		prefix = defaultPrefix
	}
	if maxBytes <= 0 {
		return nil, errors.New("log max bytes must be greater than 0")
	}
	if now == nil {
		now = time.Now
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log directory %q: %w", dir, err)
	}

	w := &RotatingFileWriter{
		dir:      dir,
		prefix:   prefix,
		maxBytes: maxBytes,
		now:      now,
	}

	if err := w.openForDate(w.now().Format(logDateLayout)); err != nil {
		return nil, err
	}

	return w, nil
}

// Write writes bytes to the active log file, rotating on date rollover or size limit.
func (w *RotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	today := w.now().Format(logDateLayout)
	switch {
	case w.file == nil || today != w.currentDate:
		if err := w.closeCurrentLocked(); err != nil {
			return 0, err
		}
		if err := w.openForDate(today); err != nil {
			return 0, err
		}
	case w.currentSize > 0 && w.currentSize+int64(len(p)) > w.maxBytes:
		if err := w.rotateSizeLocked(); err != nil {
			return 0, err
		}
	}

	n, err := w.file.Write(p)
	w.currentSize += int64(n)
	return n, err
}

// Close closes the currently open log file.
func (w *RotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeCurrentLocked()
}

func (w *RotatingFileWriter) closeCurrentLocked() error {
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *RotatingFileWriter) openForDate(date string) error {
	idx, found, err := w.findLatestIndex(date)
	if err != nil {
		return err
	}

	if !found {
		return w.openFileLocked(date, 0)
	}

	candidate := w.filePath(date, idx)
	info, err := os.Stat(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return w.openFileLocked(date, idx)
		}
		return fmt.Errorf("stat log file %q: %w", candidate, err)
	}

	if info.Size() >= w.maxBytes {
		return w.openFileLocked(date, idx+1)
	}

	return w.openFileLocked(date, idx)
}

func (w *RotatingFileWriter) rotateSizeLocked() error {
	if err := w.closeCurrentLocked(); err != nil {
		return err
	}
	return w.openFileLocked(w.currentDate, w.currentIndex+1)
}

func (w *RotatingFileWriter) openFileLocked(date string, index int) error {
	target := w.filePath(date, index)
	f, err := os.OpenFile(target, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open log file %q: %w", target, err)
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat opened log file %q: %w", target, err)
	}

	w.file = f
	w.currentDate = date
	w.currentIndex = index
	w.currentSize = info.Size()
	return nil
}

func (w *RotatingFileWriter) filePath(date string, index int) string {
	var name string
	if index == 0 {
		name = fmt.Sprintf("%s_%s.log", w.prefix, date)
	} else {
		name = fmt.Sprintf("%s_%s_%03d.log", w.prefix, date, index)
	}
	return filepath.Join(w.dir, name)
}

func (w *RotatingFileWriter) findLatestIndex(date string) (int, bool, error) {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return 0, false, fmt.Errorf("read log directory %q: %w", w.dir, err)
	}

	baseName := fmt.Sprintf("%s_%s.log", w.prefix, date)
	numberedPrefix := fmt.Sprintf("%s_%s_", w.prefix, date)

	var maxIdx int
	var found bool

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == baseName {
			if !found {
				maxIdx = 0
				found = true
			}
			continue
		}

		if strings.HasPrefix(name, numberedPrefix) && strings.HasSuffix(name, ".log") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(name, numberedPrefix), ".log")
			idx, err := strconv.Atoi(numStr)
			if err != nil || idx <= 0 {
				continue
			}
			if !found || idx > maxIdx {
				maxIdx = idx
				found = true
			}
		}
	}

	return maxIdx, found, nil
}
