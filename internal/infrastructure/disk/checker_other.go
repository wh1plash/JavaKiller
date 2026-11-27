//go:build !windows

// Package disk provides platform-specific disk space inspection adapters.
package disk

import (
	"errors"

	"JavaKiller/internal/domain"
)

var _ domain.DiskSpaceChecker = (*Checker)(nil)

// Checker is a non-Windows stub implementing domain.DiskSpaceChecker.
type Checker struct{}

// NewChecker creates a non-Windows stub disk space checker.
func NewChecker() *Checker {
	return &Checker{}
}

// FreeSpaceGB returns an error on non-Windows platforms.
func (c *Checker) FreeSpaceGB(_ string) (uint64, error) {
	return 0, errors.New("free disk space check is only supported on Windows")
}
