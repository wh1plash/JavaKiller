//go:build !windows

package main

import "errors"

type diskChecker struct{}

func newDiskChecker() *diskChecker {
	return &diskChecker{}
}

func (d *diskChecker) freeSpaceGB(drive string) (uint64, error) {
	return 0, errors.New("getFreeDiskSpace is only supported on Windows")
}
