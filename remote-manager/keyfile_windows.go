//go:build windows

package main

import (
	"runtime"

	"golang.org/x/sys/windows"
)

// copyFileAccess gives dst the access list of src, so a replaced key file keeps its
// restrictions. A list that src only inherits from its folder is inherited by dst as well.
func copyFileAccess(src, dst string) error {
	sd, err := windows.GetNamedSecurityInfo(src, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		return nil
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	err = windows.SetNamedSecurityInfo(dst, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	runtime.KeepAlive(sd)
	return err
}

// copyFileOwner: on Windows a new key file gets the access list of the database next to it.
func copyFileOwner(src, dst string) error { return copyFileAccess(src, dst) }

// syncDir: Windows has no directory sync; NTFS journals the rename.
func syncDir(string) error { return nil }
