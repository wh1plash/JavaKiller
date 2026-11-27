package logger

import (
	"io"
	"log/slog"
	"time"

	"JavaKiller/internal/domain"
)

// Config holds configuration for constructing the application logger.
type Config struct {
	Dir       string
	Prefix    string
	MaxSizeMB int64
	Level     slog.Level
	Format    string
}

// New constructs a structured slog.Logger writing to both console (if non-nil) and a rotating log file.
func New(cfg Config, console io.Writer, now func() time.Time) (*slog.Logger, io.Closer, error) {
	fileWriter, err := NewRotatingFileWriter(cfg.Dir, cfg.Prefix, cfg.MaxSizeMB, now)
	if err != nil {
		return nil, nil, err
	}

	var output io.Writer = fileWriter
	if console != nil {
		output = io.MultiWriter(console, fileWriter)
	}

	opts := &slog.HandlerOptions{
		Level: cfg.Level,
	}

	var handler slog.Handler
	if cfg.Format == "json" {
		handler = slog.NewJSONHandler(output, opts)
	} else {
		opts.ReplaceAttr = func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
				return slog.String(slog.TimeKey, a.Value.Time().Format(domain.TimeFormat))
			}
			return a
		}
		handler = slog.NewTextHandler(output, opts)
	}

	return slog.New(handler), fileWriter, nil
}
