package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"JavaKiller/internal/domain"
)

// DefaultProgramTimeout is the default maximum execution time for wait=true startup commands.
const DefaultProgramTimeout = 2 * time.Minute

type programsFile struct {
	Programs []rawProgram `json:"programs"`
}

type rawProgram struct {
	Name       string   `json:"name"`
	Enabled    *bool    `json:"enabled"`
	Command    string   `json:"command"`
	Args       []string `json:"args"`
	WorkDir    string   `json:"work_dir"`
	Wait       *bool    `json:"wait"`
	Timeout    string   `json:"timeout"`
	DelayAfter string   `json:"delay_after"`
}

// LoadPrograms parses and validates startup program definitions from a JSON file.
func LoadPrograms(filePath string) ([]domain.Program, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	// Strip UTF-8 BOM if edited in Windows Notepad.
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})

	var pf programsFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("parse programs config %q: %w", filePath, err)
	}

	programs := make([]domain.Program, 0, len(pf.Programs))
	for i, raw := range pf.Programs {
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			return nil, fmt.Errorf("programs[%d]: name must not be empty", i)
		}

		command := strings.TrimSpace(raw.Command)
		if command == "" {
			return nil, fmt.Errorf("programs[%d] (%s): command must not be empty", i, name)
		}

		enabled := true
		if raw.Enabled != nil {
			enabled = *raw.Enabled
		}

		wait := true
		if raw.Wait != nil {
			wait = *raw.Wait
		}

		timeout := DefaultProgramTimeout
		if strings.TrimSpace(raw.Timeout) != "" {
			parsed, err := time.ParseDuration(strings.TrimSpace(raw.Timeout))
			if err != nil {
				return nil, fmt.Errorf("programs[%d] (%s): invalid timeout %q: %w", i, name, raw.Timeout, err)
			}
			if parsed <= 0 {
				return nil, fmt.Errorf("programs[%d] (%s): timeout must be greater than 0", i, name)
			}
			timeout = parsed
		}

		var delayAfter time.Duration
		if strings.TrimSpace(raw.DelayAfter) != "" {
			parsed, err := time.ParseDuration(strings.TrimSpace(raw.DelayAfter))
			if err != nil {
				return nil, fmt.Errorf("programs[%d] (%s): invalid delay_after %q: %w", i, name, raw.DelayAfter, err)
			}
			if parsed < 0 {
				return nil, fmt.Errorf("programs[%d] (%s): delay_after must not be negative", i, name)
			}
			delayAfter = parsed
		}

		programs = append(programs, domain.Program{
			Name:       name,
			Enabled:    enabled,
			Command:    command,
			Args:       raw.Args,
			WorkDir:    strings.TrimSpace(raw.WorkDir),
			Wait:       wait,
			Timeout:    timeout,
			DelayAfter: delayAfter,
		})
	}

	return programs, nil
}
