package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api"
)

const timeFormat = "2006-01-02 15:04:05"

type telegramNotifier struct {
	token  string
	chatID string
	client *http.Client
	bot    *tgbotapi.BotAPI
}

func newTelegramNotifier(token, chatID string, client *http.Client) *telegramNotifier {
	return &telegramNotifier{
		token:  token,
		chatID: chatID,
		client: client,
	}
}

func (t *telegramNotifier) send(message string) error {
	if t.token == "" {
		return errors.New("telegram token is empty")
	}

	chatID, err := strconv.ParseInt(t.chatID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse telegram chat ID %q: %w", t.chatID, err)
	}

	if t.bot == nil {
		bot, err := tgbotapi.NewBotAPIWithClient(t.token, t.client)
		if err != nil {
			return fmt.Errorf("init telegram bot API: %w", err)
		}
		t.bot = bot
	}

	msg := tgbotapi.NewMessage(chatID, message)
	if _, err := t.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram message: %w", err)
	}

	return nil
}

func killJavaProcesses(ctx context.Context, timeout time.Duration) error {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "taskkill", "/F", "/IM", "java.exe")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run taskkill: %w", err)
	}

	return nil
}

type monitor struct {
	cfg          config
	serverIP     string
	detectIP     func() string
	cleanLogs    func(ctx context.Context) cleanupResult
	getFreeSpace func(drive string) (uint64, error)
	killJava     func(ctx context.Context) error
	sendAlert    func(message string) error
	logger       *slog.Logger
}

func (m *monitor) serverTag() string {
	ip := m.serverIP
	if ip == "" && m.detectIP != nil {
		ip = m.detectIP()
		if ip != "" {
			m.serverIP = ip
		}
	}
	return formatServerTag(m.cfg.serverName, ip)
}

func formatServerTag(name, ip string) string {
	name = strings.TrimSpace(name)
	ip = strings.TrimSpace(ip)
	switch {
	case name != "" && ip != "":
		return fmt.Sprintf("[%s | %s]", name, ip)
	case name != "":
		return fmt.Sprintf("[%s]", name)
	case ip != "":
		return fmt.Sprintf("[%s]", ip)
	default:
		return "[unknown]"
	}
}

func detectLocalIP() string {
	if conn, err := net.DialTimeout("udp4", "8.8.8.8:80", 200*time.Millisecond); err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsLoopback() {
			return addr.IP.String()
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
				return ip4.String()
			}
		}
	}
	return ""
}

func (m *monitor) run(ctx context.Context) {
	ticker := time.NewTicker(m.cfg.checkInterval)
	defer ticker.Stop()

	m.checkOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			m.logger.Info("shutting down monitor")
			return
		case <-ticker.C:
			m.checkOnce(ctx)
		}
	}
}

func (m *monitor) checkOnce(ctx context.Context) {
	if m.cleanLogs != nil {
		m.cleanLogs(ctx)
	}

	freeSpace, err := m.getFreeSpace(m.cfg.drive)
	if err != nil {
		m.logger.Error("failed to get free disk space", "drive", m.cfg.drive, "error", err)
		return
	}

	m.logger.Info("disk space checked", "drive", m.cfg.drive, "free_gb", freeSpace)

	if freeSpace < m.cfg.thresholdGB {
		m.logger.Warn("free disk space below critical threshold, terminating Java processes",
			"drive", m.cfg.drive,
			"free_gb", freeSpace,
			"threshold_gb", m.cfg.thresholdGB,
		)
		if err := m.killJava(ctx); err != nil {
			m.logger.Error("failed to terminate Java processes", "error", err)
			return
		}

		m.logger.Info("all Java processes terminated")
		message := fmt.Sprintf("%s Warning! Drive %s: less than %d GB of free disk space remains: %d GB. All Java processes have terminated.", m.serverTag(), m.cfg.drive, m.cfg.thresholdGB, freeSpace)
		m.notify(message)
	} else if freeSpace < m.cfg.alertThresholdGB {
		m.logger.Warn("free disk space below alert threshold",
			"drive", m.cfg.drive,
			"free_gb", freeSpace,
			"alert_threshold_gb", m.cfg.alertThresholdGB,
		)
		message := fmt.Sprintf("%s Warning! Drive %s: less than %d GB of free disk space left: %d GB", m.serverTag(), m.cfg.drive, m.cfg.alertThresholdGB, freeSpace)
		m.notify(message)
	}
}

func (m *monitor) notify(message string) {
	if err := m.sendAlert(message); err != nil {
		m.logger.Error("failed to send Telegram notification", "error", err)
		return
	}
	m.logger.Info("notification sent to Telegram")
}

func main() {
	envPath, err := loadDotEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading .env: %v\n", err)
		os.Exit(1)
	}

	var baseDir string
	if envPath != "" {
		baseDir = filepath.Dir(envPath)
	}

	cfg, err := loadConfig(baseDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid configuration: %v\n", err)
		os.Exit(1)
	}

	logger, logCloser, err := newAppLogger(cfg, os.Stdout, time.Now)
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
		logger.Info("loaded environment config", "path", envPath)
	} else {
		logger.Warn(".env file not found, using environment variables and defaults")
	}

	serverIP := detectLocalIP()

	logger.Info("JavaKiller started",
		"server_name", cfg.serverName,
		"server_ip", serverIP,
		"drive", cfg.drive,
		"threshold_gb", cfg.thresholdGB,
		"alert_threshold_gb", cfg.alertThresholdGB,
		"check_interval", cfg.checkInterval.String(),
		"app_log_dir", cfg.appLogDir,
		"app_log_max_size_mb", cfg.appLogMaxSizeMB,
		"log_dirs_count", len(cfg.logDirs),
		"programs_config", cfg.programsConfigPath,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	disk := newDiskChecker()
	cleaner := newLogCleaner(cfg, time.Now, logger)
	notifier := newTelegramNotifier(cfg.telegramToken, cfg.telegramChatID, &http.Client{
		Timeout: cfg.telegramTimeout,
	})

	// Clean old logs before launching startup programs so disk space is freed first.
	cleaner.clean(ctx)

	programs, err := loadProgramsConfig(cfg.programsConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			logger.Info("programs config file not found, skipping startup programs", "path", cfg.programsConfigPath)
		} else {
			logger.Error("failed to load programs config", "path", cfg.programsConfigPath, "error", err)
		}
	} else {
		launcher := newProgramLauncher(programs, logger)
		launcher.startAll(ctx)
	}

	mon := &monitor{
		cfg:          cfg,
		serverIP:     serverIP,
		detectIP:     detectLocalIP,
		cleanLogs:    cleaner.clean,
		getFreeSpace: disk.freeSpaceGB,
		killJava: func(ctx context.Context) error {
			return killJavaProcesses(ctx, cfg.commandTimeout)
		},
		sendAlert: notifier.send,
		logger:    logger,
	}

	mon.run(ctx)
}
