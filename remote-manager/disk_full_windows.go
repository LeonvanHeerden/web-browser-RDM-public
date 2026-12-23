//go:build windows

package main

import (
	"errors"

	"golang.org/x/sys/windows"
)

// diskFullError: the disk, or the quota of this account on it, has no room left.
func diskFullError(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) || errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}
