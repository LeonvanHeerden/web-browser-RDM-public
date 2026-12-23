//go:build !windows

package main

import (
	"errors"
	"syscall"
)

// diskFullError: the disk, or the quota of this account on it, has no room left.
func diskFullError(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
