package main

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
)

type cleanupResult struct {
	deletedFiles int
	freedBytes   int64
	errorsCount  int
}

type logCleaner struct {
	dirs      []string
	maxAge    time.Duration
	patterns  []string
	recursive bool
	now       func() time.Time
	logger    *slog.Logger
}

func newLogCleaner(cfg config, now func() time.Time, logger *slog.Logger) *logCleaner {
	lowerPatterns := make([]string, len(cfg.logFilePatterns))
	for i, p := range cfg.logFilePatterns {
		lowerPatterns[i] = strings.ToLower(p)
	}

	return &logCleaner{
		dirs:      cfg.logDirs,
		maxAge:    cfg.logMaxAge,
		patterns:  lowerPatterns,
		recursive: cfg.logCleanupRecursive,
		now:       now,
		logger:    logger,
	}
}

func (c *logCleaner) clean(ctx context.Context) cleanupResult {
	var res cleanupResult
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

	if res.deletedFiles > 0 {
		c.logger.Info("log cleanup complete",
			"deleted_files", res.deletedFiles,
			"freed", formatBytes(res.freedBytes),
			"errors", res.errorsCount,
		)
	}

	return res
}

func (c *logCleaner) cleanDir(ctx context.Context, dir string, cutoff time.Time, res *cleanupResult) {
	if c.recursive {
		c.cleanDirRecursive(ctx, dir, cutoff, res)
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		res.errorsCount++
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

func (c *logCleaner) cleanDirRecursive(ctx context.Context, root string, cutoff time.Time, res *cleanupResult) {
	err := filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			res.errorsCount++
			c.logger.Error("failed to access log path", "path", fullPath, "error", walkErr)
			return nil
		}
		c.processEntry(fullPath, d, cutoff, res)
		return nil
	})
	if err != nil && ctx.Err() == nil {
		res.errorsCount++
		c.logger.Error("failed to walk log directory", "dir", root, "error", err)
	}
}

func (c *logCleaner) processEntry(fullPath string, entry fs.DirEntry, cutoff time.Time, res *cleanupResult) {
	if entry.IsDir() || !entry.Type().IsRegular() {
		return
	}

	if !c.matchesPattern(entry.Name()) {
		return
	}

	info, err := entry.Info()
	if err != nil {
		res.errorsCount++
		c.logger.Error("failed to stat log file", "path", fullPath, "error", err)
		return
	}

	if !info.ModTime().Before(cutoff) {
		return
	}

	if err := os.Remove(fullPath); err != nil {
		res.errorsCount++
		c.logger.Error("failed to delete old log file", "path", fullPath, "error", err)
		return
	}

	res.deletedFiles++
	res.freedBytes += info.Size()
	c.logger.Info("deleted old log file",
		"path", fullPath,
		"size", formatBytes(info.Size()),
		"mod_time", info.ModTime().Format(timeFormat),
	)
}

func (c *logCleaner) matchesPattern(name string) bool {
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
