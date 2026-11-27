//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

type diskChecker struct {
	proc *syscall.LazyProc
}

func newDiskChecker() *diskChecker {
	return &diskChecker{
		proc: syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW"),
	}
}

func (d *diskChecker) freeSpaceGB(drive string) (uint64, error) {
	if err := d.proc.Find(); err != nil {
		return 0, fmt.Errorf("find GetDiskFreeSpaceExW: %w", err)
	}

	drivePath, err := syscall.UTF16PtrFromString(drive + ":\\")
	if err != nil {
		return 0, fmt.Errorf("convert drive path %q to UTF-16: %w", drive, err)
	}

	var freeBytes, totalBytes, totalFreeBytes uint64
	ret, _, callErr := d.proc.Call(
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
