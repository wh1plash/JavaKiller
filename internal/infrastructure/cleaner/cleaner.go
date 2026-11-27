// Package cleaner implements filesystem-based cleanup of expired log files.
package cleaner

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"JavaKiller/internal/domain"
)

var _ domain.LogCleaner = (*FileLogCleaner)(nil)

// Config defines retention and matching parameters for FileLogCleaner.
type Config struct {
	Dirs      []string
	MaxAge    time.Duration
	Patterns  []string
	Recursive bool
}

// FileLogCleaner deletes regular files matching configured glob patterns
// whose modification time is older than MaxAge.
type FileLogCleaner struct {
	dirs      []string
	maxAge    time.Duration
	patterns  []string
	recursive bool
	now       func() time.Time
	logger    *slog.Logger
}

// New creates a FileLogCleaner with the provided configuration, clock, and logger.
func New(cfg Config, now func() time.Time, logger *slog.Logger) *FileLogCleaner {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}

	lowerPatterns := make([]string, len(cfg.Patterns))
	for i, p := range cfg.Patterns {
		lowerPatterns[i] = strings.ToLower(p)
	}

	return &FileLogCleaner{
		dirs:      cfg.Dirs,
		maxAge:    cfg.MaxAge,
		patterns:  lowerPatterns,
		recursive: cfg.Recursive,
		now:       now,
		logger:    logger,
	}
}

// Clean scans configured directories and deletes expired matching log files.
func (c *FileLogCleaner) Clean(ctx context.Context) domain.CleanupResult {
	var res domain.CleanupResult
	if len(c.dirs) == 0 {
		return res
	}

	cutoff := c.now().Add(-c.maxAge)
	for _, dir := range c.dirs {
		if ctx.Err() != nil {
			break
		}
		c.cleanDir(ctx, dir, cutoff, &res)
	}

	if res.DeletedFiles > 0 {
		c.logger.Info("log cleanup complete",
			"deleted_files", res.DeletedFiles,
			"freed", formatBytes(res.FreedBytes),
			"errors", res.ErrorsCount,
		)
	}

	return res
}

func (c *FileLogCleaner) cleanDir(ctx context.Context, dir string, cutoff time.Time, res *domain.CleanupResult) {
	if c.recursive {
		c.cleanDirRecursive(ctx, dir, cutoff, res)
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		res.ErrorsCount++
		c.logger.Error("failed to read log directory", "dir", dir, "error", err)
		return
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		c.processEntry(filepath.Join(dir, entry.Name()), entry, cutoff, res)
	}
}

func (c *FileLogCleaner) cleanDirRecursive(ctx context.Context, root string, cutoff time.Time, res *domain.CleanupResult) {
	err := filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			res.ErrorsCount++
			c.logger.Error("failed to access log path", "path", fullPath, "error", walkErr)
			return nil
		}
		c.processEntry(fullPath, d, cutoff, res)
		return nil
	})
	if err != nil && ctx.Err() == nil {
		res.ErrorsCount++
		c.logger.Error("failed to walk log directory", "dir", root, "error", err)
	}
}

func (c *FileLogCleaner) processEntry(fullPath string, entry fs.DirEntry, cutoff time.Time, res *domain.CleanupResult) {
	if entry.IsDir() || !entry.Type().IsRegular() {
		return
	}

	if !c.matchesPattern(entry.Name()) {
		return
	}

	info, err := entry.Info()
	if err != nil {
		res.ErrorsCount++
		c.logger.Error("failed to stat log file", "path", fullPath, "error", err)
		return
	}

	if !info.ModTime().Before(cutoff) {
		return
	}

	if err := os.Remove(fullPath); err != nil {
		res.ErrorsCount++
		c.logger.Error("failed to delete old log file", "path", fullPath, "error", err)
		return
	}

	res.DeletedFiles++
	res.FreedBytes += info.Size()
	c.logger.Info("deleted old log file",
		"path", fullPath,
		"size", formatBytes(info.Size()),
		"mod_time", info.ModTime().Format(domain.TimeFormat),
	)
}

func (c *FileLogCleaner) matchesPattern(name string) bool {
	lowerName := strings.ToLower(name)
	for _, pattern := range c.patterns {
		matched, err := path.Match(pattern, lowerName)
		if err == nil && matched {
			return true
		}
	}
	return false
}

func formatBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)

	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
