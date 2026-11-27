// Package domain defines core business entities and port interfaces
// without depending on any external libraries or infrastructure details.
package domain

import (
	"fmt"
	"strings"
	"time"
)

// TimeFormat is the standard human-readable timestamp layout used across logs.
const TimeFormat = "2006-01-02 15:04:05"

// CleanupResult summarizes a single log cleanup pass.
type CleanupResult struct {
	DeletedFiles int
	FreedBytes   int64
	ErrorsCount  int
}

// Program describes an external program to launch at startup.
type Program struct {
	Name       string
	Enabled    bool
	Command    string
	Args       []string
	WorkDir    string
	Wait       bool
	Timeout    time.Duration
	DelayAfter time.Duration
}

// ProgramRunResult captures the outcome of running an external program.
type ProgramRunResult struct {
	Output   string
	Detached bool
	PID      int
}

// ServerIdentity identifies the host machine in outgoing alerts.
type ServerIdentity struct {
	Name string
	IP   string
}

// Tag formats the server identity for alert prefixes, e.g. "[SRV-01 | 192.168.1.10]".
func (s ServerIdentity) Tag() string {
	return FormatServerTag(s.Name, s.IP)
}

// FormatServerTag formats a server name and optional IP address into a bracketed tag.
func FormatServerTag(name, ip string) string {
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
