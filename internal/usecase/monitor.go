// Package usecase implements core application business logic depending only
// on domain models and port interfaces.
package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"JavaKiller/internal/domain"
)

// MonitorConfig configures disk monitoring thresholds and server identification.
type MonitorConfig struct {
	ServerName       string
	ServerIP         string
	Drive            string
	ThresholdGB      uint64
	AlertThresholdGB uint64
	CheckInterval    time.Duration
}

// MonitorService orchestrates periodic log cleanup, disk space checks,
// Java process termination, and alert notifications.
type MonitorService struct {
	cfg        MonitorConfig
	cleaner    domain.LogCleaner
	disk       domain.DiskSpaceChecker
	killer     domain.ProcessKiller
	notifier   domain.AlertNotifier
	ipDetector domain.IPDetector
	logger     *slog.Logger

	ipMu     sync.Mutex
	serverIP string
}

// NewMonitorService constructs a MonitorService with explicit interface dependencies.
func NewMonitorService(
	cfg MonitorConfig,
	cleaner domain.LogCleaner,
	disk domain.DiskSpaceChecker,
	killer domain.ProcessKiller,
	notifier domain.AlertNotifier,
	ipDetector domain.IPDetector,
	logger *slog.Logger,
) *MonitorService {
	if logger == nil {
		logger = slog.Default()
	}
	return &MonitorService{
		cfg:        cfg,
		cleaner:    cleaner,
		disk:       disk,
		killer:     killer,
		notifier:   notifier,
		ipDetector: ipDetector,
		logger:     logger,
		serverIP:   cfg.ServerIP,
	}
}

// Run executes an immediate check and repeats on CheckInterval until ctx is cancelled.
func (s *MonitorService) Run(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.CheckInterval)
	defer ticker.Stop()

	s.CheckOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("shutting down monitor")
			return
		case <-ticker.C:
			s.CheckOnce(ctx)
		}
	}
}

// CheckOnce performs a single cycle of log cleanup, disk inspection, and alerting.
func (s *MonitorService) CheckOnce(ctx context.Context) {
	if s.cleaner != nil {
		s.cleaner.Clean(ctx)
	}

	freeSpace, err := s.disk.FreeSpaceGB(s.cfg.Drive)
	if err != nil {
		s.logger.Error("failed to get free disk space", "drive", s.cfg.Drive, "error", err)
		return
	}

	s.logger.Info("disk space checked", "drive", s.cfg.Drive, "free_gb", freeSpace)

	if freeSpace < s.cfg.ThresholdGB {
		s.logger.Warn("free disk space below critical threshold, terminating Java processes",
			"drive", s.cfg.Drive,
			"free_gb", freeSpace,
			"threshold_gb", s.cfg.ThresholdGB,
		)
		if err := s.killer.KillJava(ctx); err != nil {
			s.logger.Error("failed to terminate Java processes", "error", err)
			return
		}

		s.logger.Info("all Java processes terminated")
		message := fmt.Sprintf(
			"%s Warning! Drive %s: less than %d GB of free disk space remains: %d GB. All Java processes have terminated.",
			s.ServerTag(), s.cfg.Drive, s.cfg.ThresholdGB, freeSpace,
		)
		s.notify(message)
	} else if freeSpace < s.cfg.AlertThresholdGB {
		s.logger.Warn("free disk space below alert threshold",
			"drive", s.cfg.Drive,
			"free_gb", freeSpace,
			"alert_threshold_gb", s.cfg.AlertThresholdGB,
		)
		message := fmt.Sprintf(
			"%s Warning! Drive %s: less than %d GB of free disk space left: %d GB",
			s.ServerTag(), s.cfg.Drive, s.cfg.AlertThresholdGB, freeSpace,
		)
		s.notify(message)
	}
}

// ServerTag returns the formatted server identifier, lazily detecting local IP if not yet known.
func (s *MonitorService) ServerTag() string {
	s.ipMu.Lock()
	ip := s.serverIP
	if ip == "" && s.ipDetector != nil {
		if detected := s.ipDetector.DetectLocalIP(); detected != "" {
			s.serverIP = detected
			ip = detected
		}
	}
	s.ipMu.Unlock()

	return domain.ServerIdentity{
		Name: s.cfg.ServerName,
		IP:   ip,
	}.Tag()
}

func (s *MonitorService) notify(message string) {
	if s.notifier == nil {
		return
	}
	if err := s.notifier.Send(message); err != nil {
		s.logger.Error("failed to send Telegram notification", "error", err)
		return
	}
	s.logger.Info("notification sent to Telegram")
}
