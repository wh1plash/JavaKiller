// Command javakiller monitors disk space, cleans expired log files,
// launches configured startup programs, terminates Java on low disk space,
// and delivers alerts to Telegram.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"JavaKiller/internal/config"
	"JavaKiller/internal/infrastructure/cleaner"
	"JavaKiller/internal/infrastructure/disk"
	"JavaKiller/internal/infrastructure/logger"
	"JavaKiller/internal/infrastructure/netinfo"
	"JavaKiller/internal/infrastructure/process"
	"JavaKiller/internal/infrastructure/telegram"
	"JavaKiller/internal/usecase"
)

func main() {
	envPath, err := config.LoadDotEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading .env: %v\n", err)
		os.Exit(1)
	}

	var baseDir string
	if envPath != "" {
		baseDir = filepath.Dir(envPath)
	}

	cfg, err := config.Load(baseDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid configuration: %v\n", err)
		os.Exit(1)
	}

	log, logCloser, err := logger.New(logger.Config{
		Dir:       cfg.AppLogDir,
		MaxSizeMB: cfg.AppLogMaxSizeMB,
		Level:     cfg.AppLogLevel,
		Format:    cfg.AppLogFormat,
	}, os.Stdout, time.Now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing logger: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := logCloser.Close(); closeErr != nil {
			fmt.Fprintf(os.Stderr, "Error closing log file: %v\n", closeErr)
		}
	}()

	if envPath != "" {
		log.Info("loaded environment config", "path", envPath)
	} else {
		log.Warn(".env file not found, using environment variables and defaults")
	}

	ipDetector := netinfo.NewLocalIPDetector()
	serverIP := ipDetector.DetectLocalIP()

	log.Info("JavaKiller started",
		"server_name", cfg.ServerName,
		"server_ip", serverIP,
		"drive", cfg.Drive,
		"threshold_gb", cfg.ThresholdGB,
		"alert_threshold_gb", cfg.AlertThresholdGB,
		"check_interval", cfg.CheckInterval.String(),
		"app_log_dir", cfg.AppLogDir,
		"app_log_max_size_mb", cfg.AppLogMaxSizeMB,
		"log_dirs_count", len(cfg.LogDirs),
		"programs_config", cfg.ProgramsConfigPath,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	diskChecker := disk.NewChecker()
	processKiller := process.NewTaskkillKiller(cfg.CommandTimeout)
	programRunner := process.NewExecRunner(process.DefaultWaitDelay)
	alertNotifier := telegram.NewNotifier(cfg.TelegramToken, cfg.TelegramChatID, &http.Client{
		Timeout: cfg.TelegramTimeout,
	})
	logCleaner := cleaner.New(cleaner.Config{
		Dirs:      cfg.LogDirs,
		MaxAge:    cfg.LogMaxAge,
		Patterns:  cfg.LogFilePatterns,
		Recursive: cfg.LogCleanupRecursive,
	}, time.Now, log)

	// Clean old logs before launching startup programs so disk space is freed first.
	logCleaner.Clean(ctx)

	programs, err := config.LoadPrograms(cfg.ProgramsConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			log.Info("programs config file not found, skipping startup programs", "path", cfg.ProgramsConfigPath)
		} else {
			log.Error("failed to load programs config", "path", cfg.ProgramsConfigPath, "error", err)
		}
	} else {
		launcher := usecase.NewStartupLauncher(programs, programRunner, log)
		launcher.StartAll(ctx)
	}

	monitor := usecase.NewMonitorService(
		usecase.MonitorConfig{
			ServerName:       cfg.ServerName,
			ServerIP:         serverIP,
			Drive:            cfg.Drive,
			ThresholdGB:      cfg.ThresholdGB,
			AlertThresholdGB: cfg.AlertThresholdGB,
			CheckInterval:    cfg.CheckInterval,
		},
		logCleaner,
		diskChecker,
		processKiller,
		alertNotifier,
		ipDetector,
		log,
	)

	monitor.Run(ctx)
}
