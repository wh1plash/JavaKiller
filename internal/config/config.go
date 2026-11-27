// Package config handles loading and validating application configuration
// from .env files, process environment variables, and programs.json.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultDriveLetter         = "C"
	defaultThresholdGB         = 10
	defaultAlertThresholdGB    = 15
	defaultCheckInterval       = 5 * time.Minute
	defaultCommandTimeout      = 30 * time.Second
	defaultTelegramTimeout     = 15 * time.Second
	defaultLogMaxAgeDays       = 30
	defaultLogFilePattern      = "*.log_*"
	defaultLogCleanupRecursive = false
	defaultAppLogDir           = "logs"
	defaultAppLogMaxSizeMB     = 10
	defaultAppLogLevel         = slog.LevelInfo
	defaultAppLogFormat        = "text"
	defaultProgramsConfig      = "programs.json"
)

// Config holds all validated runtime settings for JavaKiller.
type Config struct {
	ServerName          string
	Drive               string
	ThresholdGB         uint64
	AlertThresholdGB    uint64
	CheckInterval       time.Duration
	CommandTimeout      time.Duration
	TelegramTimeout     time.Duration
	TelegramToken       string
	TelegramChatID      string
	LogDirs             []string
	LogMaxAge           time.Duration
	LogFilePatterns     []string
	LogCleanupRecursive bool
	AppLogDir           string
	AppLogMaxSizeMB     int64
	AppLogLevel         slog.Level
	AppLogFormat        string
	ProgramsConfigPath  string
}

// LoadDotEnv loads environment variables from the first existing .env file
// found in the current working directory or next to the executable.
// It returns the path of the loaded .env file (or empty string if none was found).
// Existing process environment variables are never overwritten.
func LoadDotEnv() (string, error) {
	for _, envPath := range candidateEnvPaths() {
		err := loadDotEnvFile(envPath)
		if err == nil {
			return envPath, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		return "", fmt.Errorf("load %s: %w", envPath, err)
	}

	return "", nil
}

func candidateEnvPaths() []string {
	paths := []string{".env"}

	exePath, err := os.Executable()
	if err != nil {
		return paths
	}

	exeEnv := filepath.Join(filepath.Dir(exePath), ".env")
	absCwdEnv, err1 := filepath.Abs(".env")
	absExeEnv, err2 := filepath.Abs(exeEnv)
	if err1 == nil && err2 == nil && absCwdEnv == absExeEnv {
		return paths
	}

	return append(paths, exeEnv)
}

func loadDotEnvFile(filePath string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	values, err := ParseDotEnv(f)
	if err != nil {
		return err
	}

	for key, val := range values {
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return fmt.Errorf("set env %s: %w", key, err)
			}
		}
	}

	return nil
}

// ParseDotEnv parses KEY=VALUE lines without interpreting backslash escapes
// inside quotes, preserving Windows paths such as "C:\new\tomcat\logs".
func ParseDotEnv(r io.Reader) (map[string]string, error) {
	values := make(map[string]string)
	scanner := bufio.NewScanner(r)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if lineNum == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}

		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "export\t") {
			line = strings.TrimSpace(line[len("export"):])
		}

		key, rawVal, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE format", lineNum)
		}

		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("line %d: empty key", lineNum)
		}

		values[key] = parseEnvValue(rawVal)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read env: %w", err)
	}

	return values, nil
}

func parseEnvValue(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) == 0 {
		return ""
	}

	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		if end := strings.IndexByte(s[1:], quote); end >= 0 {
			rest := strings.TrimSpace(s[end+2:])
			if rest == "" || strings.HasPrefix(rest, "#") {
				return s[1 : end+1]
			}
		}
	}

	for i := 1; i < len(s); i++ {
		if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}

	return s
}

// Load reads and validates application configuration from process environment variables.
// Relative paths for log directory and programs config are resolved relative to baseDir.
func Load(baseDir string) (Config, error) {
	return LoadFromLookup(baseDir, os.LookupEnv)
}

// LoadFromLookup reads and validates application configuration using a custom lookup function.
func LoadFromLookup(baseDir string, lookup func(string) (string, bool)) (Config, error) {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}

	drive := defaultDriveLetter
	if v := get("DRIVE_LETTER"); v != "" {
		drive = strings.TrimRight(v, ":\\/")
		if drive == "" {
			return Config{}, fmt.Errorf("invalid DRIVE_LETTER %q", v)
		}
	}

	thresholdGB, err := parseUint64Env(get("THRESHOLD_GB"), defaultThresholdGB, "THRESHOLD_GB")
	if err != nil {
		return Config{}, err
	}

	alertThresholdGB, err := parseUint64Env(get("ALERT_THRESHOLD_GB"), defaultAlertThresholdGB, "ALERT_THRESHOLD_GB")
	if err != nil {
		return Config{}, err
	}

	checkInterval, err := parseDurationEnv(get("CHECK_INTERVAL"), defaultCheckInterval, "CHECK_INTERVAL")
	if err != nil {
		return Config{}, err
	}

	commandTimeout, err := parseDurationEnv(get("COMMAND_TIMEOUT"), defaultCommandTimeout, "COMMAND_TIMEOUT")
	if err != nil {
		return Config{}, err
	}

	telegramTimeout, err := parseDurationEnv(get("TELEGRAM_TIMEOUT"), defaultTelegramTimeout, "TELEGRAM_TIMEOUT")
	if err != nil {
		return Config{}, err
	}

	logMaxAgeDays, err := parseUint64Env(get("LOG_MAX_AGE_DAYS"), defaultLogMaxAgeDays, "LOG_MAX_AGE_DAYS")
	if err != nil {
		return Config{}, err
	}
	if logMaxAgeDays == 0 {
		return Config{}, errors.New("LOG_MAX_AGE_DAYS must be greater than 0")
	}

	logDirs := parseSemicolonList(get("LOG_DIRS"))

	rawPatterns := get("LOG_FILE_PATTERN")
	if rawPatterns == "" {
		rawPatterns = defaultLogFilePattern
	}
	logFilePatterns := parseSemicolonList(rawPatterns)
	if len(logFilePatterns) == 0 {
		return Config{}, errors.New("LOG_FILE_PATTERN must not be empty")
	}
	for _, p := range logFilePatterns {
		if _, err := path.Match(strings.ToLower(p), "test"); err != nil {
			return Config{}, fmt.Errorf("invalid LOG_FILE_PATTERN %q: %w", p, err)
		}
	}

	recursive := defaultLogCleanupRecursive
	if v := get("LOG_CLEANUP_RECURSIVE"); v != "" {
		parsed, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid LOG_CLEANUP_RECURSIVE %q: %w", v, err)
		}
		recursive = parsed
	}

	appLogDir := get("APP_LOG_DIR")
	if appLogDir == "" {
		appLogDir = defaultAppLogDir
	}
	appLogDir = resolveRelativePath(baseDir, appLogDir)

	appLogMaxSizeMB, err := parseUint64Env(get("APP_LOG_MAX_SIZE_MB"), defaultAppLogMaxSizeMB, "APP_LOG_MAX_SIZE_MB")
	if err != nil {
		return Config{}, err
	}
	if appLogMaxSizeMB == 0 {
		return Config{}, errors.New("APP_LOG_MAX_SIZE_MB must be greater than 0")
	}

	appLogLevel, err := parseLogLevel(get("APP_LOG_LEVEL"), defaultAppLogLevel)
	if err != nil {
		return Config{}, err
	}

	appLogFormat := strings.ToLower(get("APP_LOG_FORMAT"))
	if appLogFormat == "" {
		appLogFormat = defaultAppLogFormat
	}
	if appLogFormat != "text" && appLogFormat != "json" {
		return Config{}, fmt.Errorf("invalid APP_LOG_FORMAT %q (expected text or json)", appLogFormat)
	}

	programsConfigPath := get("PROGRAMS_CONFIG")
	if programsConfigPath == "" {
		programsConfigPath = defaultProgramsConfig
	}
	programsConfigPath = resolveRelativePath(baseDir, programsConfigPath)

	serverName := get("SERVER_NAME")
	if serverName == "" {
		if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
			serverName = strings.TrimSpace(host)
		} else {
			serverName = "unknown-host"
		}
	}

	return Config{
		ServerName:          serverName,
		Drive:               drive,
		ThresholdGB:         thresholdGB,
		AlertThresholdGB:    alertThresholdGB,
		CheckInterval:       checkInterval,
		CommandTimeout:      commandTimeout,
		TelegramTimeout:     telegramTimeout,
		TelegramToken:       get("TELEGRAM_TOKEN"),
		TelegramChatID:      get("TELEGRAM_CHAT_ID"),
		LogDirs:             logDirs,
		LogMaxAge:           time.Duration(logMaxAgeDays) * 24 * time.Hour,
		LogFilePatterns:     logFilePatterns,
		LogCleanupRecursive: recursive,
		AppLogDir:           appLogDir,
		AppLogMaxSizeMB:     int64(appLogMaxSizeMB),
		AppLogLevel:         appLogLevel,
		AppLogFormat:        appLogFormat,
		ProgramsConfigPath:  programsConfigPath,
	}, nil
}

func resolveRelativePath(baseDir, target string) string {
	if baseDir == "" || baseDir == "." || filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(baseDir, target)
}

func parseLogLevel(raw string, def slog.Level) (slog.Level, error) {
	if raw == "" {
		return def, nil
	}
	switch strings.ToUpper(raw) {
	case "DEBUG":
		return slog.LevelDebug, nil
	case "INFO":
		return slog.LevelInfo, nil
	case "WARN", "WARNING":
		return slog.LevelWarn, nil
	case "ERROR":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid APP_LOG_LEVEL %q (expected DEBUG, INFO, WARN, or ERROR)", raw)
	}
}

func parseUint64Env(raw string, def uint64, name string) (uint64, error) {
	if raw == "" {
		return def, nil
	}
	val, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return val, nil
}

func parseDurationEnv(raw string, def time.Duration, name string) (time.Duration, error) {
	if raw == "" {
		return def, nil
	}
	val, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	if val <= 0 {
		return 0, fmt.Errorf("%s must be greater than 0", name)
	}
	return val, nil
}

func parseSemicolonList(raw string) []string {
	if raw == "" {
		return nil
	}

	parts := strings.Split(raw, ";")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		item = strings.Trim(item, `"'`)
		item = strings.TrimSpace(item)
		if item != "" {
			result = append(result, item)
		}
	}

	return result
}
