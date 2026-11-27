package config

import (
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseDotEnv(t *testing.T) {
	t.Parallel()

	input := "\ufeff# comment line\r\n" +
		"\r\n" +
		"DRIVE_LETTER=D # drive letter\r\n" +
		"export THRESHOLD_GB=12\r\n" +
		"TELEGRAM_TOKEN=12345:ABC#def\r\n" +
		"LOG_DIRS=\"C:\\new_app\\tomcat\\logs;D:\\server\\logs\" # windows paths\r\n" +
		"SINGLE_QUOTED='C:\\Program Files\\App\\logs'\r\n" +
		"EMPTY_VAL=\r\n"

	got, err := ParseDotEnv(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseDotEnv returned unexpected error: %v", err)
	}

	want := map[string]string{
		"DRIVE_LETTER":   "D",
		"THRESHOLD_GB":   "12",
		"TELEGRAM_TOKEN": "12345:ABC#def",
		"LOG_DIRS":       `C:\new_app\tomcat\logs;D:\server\logs`,
		"SINGLE_QUOTED":  `C:\Program Files\App\logs`,
		"EMPTY_VAL":      "",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseDotEnv() =\n%#v\nwant:\n%#v", got, want)
	}
}

func TestParseDotEnvInvalidLine(t *testing.T) {
	t.Parallel()

	if _, err := ParseDotEnv(strings.NewReader("INVALID_LINE_NO_EQUALS\n")); err == nil {
		t.Fatal("expected error for malformed .env line, got nil")
	}
}

func TestLoadFromLookup(t *testing.T) {
	t.Parallel()

	t.Run("defaults when empty", func(t *testing.T) {
		t.Parallel()

		cfg, err := LoadFromLookup("", func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatalf("LoadFromLookup error: %v", err)
		}

		if cfg.ServerName == "" {
			t.Error("expected non-empty fallback ServerName")
		}
		if cfg.Drive != "C" {
			t.Errorf("Drive = %q, want C", cfg.Drive)
		}
		if cfg.ThresholdGB != 10 || cfg.AlertThresholdGB != 15 {
			t.Errorf("thresholds = (%d, %d), want (10, 15)", cfg.ThresholdGB, cfg.AlertThresholdGB)
		}
		if cfg.CheckInterval != 5*time.Minute {
			t.Errorf("CheckInterval = %v, want 5m", cfg.CheckInterval)
		}
		if cfg.LogMaxAge != 30*24*time.Hour {
			t.Errorf("LogMaxAge = %v, want 30 days", cfg.LogMaxAge)
		}
		if !reflect.DeepEqual(cfg.LogFilePatterns, []string{"*.log_*"}) {
			t.Errorf("LogFilePatterns = %v, want [*.log_*]", cfg.LogFilePatterns)
		}
		if cfg.LogCleanupRecursive {
			t.Error("LogCleanupRecursive = true, want false")
		}
		if cfg.AppLogDir != "logs" || cfg.AppLogMaxSizeMB != 10 || cfg.AppLogLevel != slog.LevelInfo || cfg.AppLogFormat != "text" {
			t.Errorf("unexpected default app log config: dir=%q maxMB=%d level=%v fmt=%q", cfg.AppLogDir, cfg.AppLogMaxSizeMB, cfg.AppLogLevel, cfg.AppLogFormat)
		}
		if cfg.ProgramsConfigPath != "programs.json" {
			t.Errorf("ProgramsConfigPath = %q, want programs.json", cfg.ProgramsConfigPath)
		}
	})

	t.Run("custom values and baseDir resolution", func(t *testing.T) {
		t.Parallel()

		env := map[string]string{
			"SERVER_NAME":           "Prod-GlassFish-1",
			"DRIVE_LETTER":          `D:\`,
			"THRESHOLD_GB":          "20",
			"ALERT_THRESHOLD_GB":    "30",
			"CHECK_INTERVAL":        "1m30s",
			"COMMAND_TIMEOUT":       "45s",
			"TELEGRAM_TIMEOUT":      "10s",
			"TELEGRAM_TOKEN":        "tok",
			"TELEGRAM_CHAT_ID":      "999",
			"LOG_DIRS":              `C:\app\logs ; D:\srv\logs ; `,
			"LOG_MAX_AGE_DAYS":      "14",
			"LOG_FILE_PATTERN":      "*.log_*;*.log.*",
			"LOG_CLEANUP_RECURSIVE": "true",
			"APP_LOG_DIR":           "mylogs",
			"APP_LOG_MAX_SIZE_MB":   "25",
			"APP_LOG_LEVEL":         "debug",
			"APP_LOG_FORMAT":        "json",
			"PROGRAMS_CONFIG":       "startup.json",
		}

		cfg, err := LoadFromLookup("/opt/javakiller", func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if err != nil {
			t.Fatalf("LoadFromLookup error: %v", err)
		}

		if cfg.ServerName != "Prod-GlassFish-1" {
			t.Errorf("ServerName = %q, want Prod-GlassFish-1", cfg.ServerName)
		}
		if cfg.Drive != "D" {
			t.Errorf("Drive = %q, want D", cfg.Drive)
		}
		wantDirs := []string{`C:\app\logs`, `D:\srv\logs`}
		if !reflect.DeepEqual(cfg.LogDirs, wantDirs) {
			t.Errorf("LogDirs = %#v, want %#v", cfg.LogDirs, wantDirs)
		}
		wantPatterns := []string{"*.log_*", "*.log.*"}
		if !reflect.DeepEqual(cfg.LogFilePatterns, wantPatterns) {
			t.Errorf("LogFilePatterns = %#v, want %#v", cfg.LogFilePatterns, wantPatterns)
		}
		if cfg.LogMaxAge != 14*24*time.Hour {
			t.Errorf("LogMaxAge = %v, want 14 days", cfg.LogMaxAge)
		}
		if !cfg.LogCleanupRecursive {
			t.Error("LogCleanupRecursive = false, want true")
		}
		if cfg.AppLogDir != filepath.Join("/opt/javakiller", "mylogs") {
			t.Errorf("AppLogDir = %q, want %q", cfg.AppLogDir, filepath.Join("/opt/javakiller", "mylogs"))
		}
		if cfg.AppLogMaxSizeMB != 25 || cfg.AppLogLevel != slog.LevelDebug || cfg.AppLogFormat != "json" {
			t.Errorf("unexpected app log settings: maxMB=%d level=%v fmt=%q", cfg.AppLogMaxSizeMB, cfg.AppLogLevel, cfg.AppLogFormat)
		}
		if cfg.ProgramsConfigPath != filepath.Join("/opt/javakiller", "startup.json") {
			t.Errorf("ProgramsConfigPath = %q, want %q", cfg.ProgramsConfigPath, filepath.Join("/opt/javakiller", "startup.json"))
		}
	})

	t.Run("rejects invalid values", func(t *testing.T) {
		t.Parallel()

		badCases := []struct {
			key string
			val string
		}{
			{"THRESHOLD_GB", "not-a-number"},
			{"CHECK_INTERVAL", "0s"},
			{"LOG_MAX_AGE_DAYS", "0"},
			{"LOG_FILE_PATTERN", "[broken"},
			{"LOG_CLEANUP_RECURSIVE", "maybe"},
			{"APP_LOG_MAX_SIZE_MB", "0"},
			{"APP_LOG_LEVEL", "VERBOSE"},
			{"APP_LOG_FORMAT", "xml"},
		}

		for _, tc := range badCases {
			_, err := LoadFromLookup("", func(k string) (string, bool) {
				if k == tc.key {
					return tc.val, true
				}
				return "", false
			})
			if err == nil {
				t.Errorf("expected error for %s=%q, got nil", tc.key, tc.val)
			}
		}
	})
}
