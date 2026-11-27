//go:build windows

// Package disk provides platform-specific disk space inspection adapters.
package disk

import (
	"fmt"
	"syscall"
	"unsafe"

	"JavaKiller/internal/domain"
)

var _ domain.DiskSpaceChecker = (*Checker)(nil)

// Checker retrieves free disk space on Windows using kernel32 GetDiskFreeSpaceExW.
type Checker struct {
	proc *syscall.LazyProc
}

// NewChecker creates a Windows disk space checker.
func NewChecker() *Checker {
	return &Checker{
		proc: syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW"),
	}
}

// FreeSpaceGB returns the available free disk space for the specified drive letter in GiB.
func (c *Checker) FreeSpaceGB(drive string) (uint64, error) {
	if err := c.proc.Find(); err != nil {
		return 0, fmt.Errorf("find GetDiskFreeSpaceExW: %w", err)
	}

	drivePath, err := syscall.UTF16PtrFromString(drive + ":\\")
	if err != nil {
		return 0, fmt.Errorf("convert drive path %q to UTF-16: %w", drive, err)
	}

	var freeBytes, totalBytes, totalFreeBytes uint64
	ret, _, callErr := c.proc.Call(
		uintptr(unsafe.Pointer(drivePath)),
		uintptr(unsafe.Pointer(&freeBytes)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFreeBytes)),
	)
	if ret == 0 {
		return 0, fmt.Errorf("GetDiskFreeSpaceExW for drive %s: %w", drive, callErr)
	}

	return freeBytes / (1024 * 1024 * 1024), nil
}
