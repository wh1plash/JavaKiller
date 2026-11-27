package domain

import "context"

// DiskSpaceChecker retrieves available disk space for a drive in gigabytes.
type DiskSpaceChecker interface {
	FreeSpaceGB(drive string) (uint64, error)
}

// ProcessKiller terminates target Java processes.
type ProcessKiller interface {
	KillJava(ctx context.Context) error
}

// AlertNotifier sends notification messages to an external alerting channel.
type AlertNotifier interface {
	Send(message string) error
}

// LogCleaner deletes expired log files according to retention rules.
type LogCleaner interface {
	Clean(ctx context.Context) CleanupResult
}

// ProgramRunner launches an external program.
type ProgramRunner interface {
	Run(ctx context.Context, program Program) (ProgramRunResult, error)
}

// IPDetector determines the host's primary local IPv4 address.
type IPDetector interface {
	DetectLocalIP() string
}
