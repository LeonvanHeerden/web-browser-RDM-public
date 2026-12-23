//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// copyFileAccess gives dst the mode and owner of src, so a key file written by root stays
// readable for the account the service runs as.
func copyFileAccess(src, dst string) error {
	fi, err := os.Stat(src) // #nosec G703 -- key, wrapped key or database file of this installation
	if err != nil {
		return err
	}
	if err := os.Chmod(dst, fi.Mode().Perm()); err != nil { // #nosec G302 G703 -- the same mode as the file it replaces
		return err
	}
	return copyFileOwner(src, dst)
}

// copyFileOwner gives dst only the owner of src. A new key file takes it from the database,
// whose mode may be wider than a key may have.
func copyFileOwner(src, dst string) error {
	fi, err := os.Stat(src) // #nosec G703 -- key or database file of this installation
	if err != nil {
		return err
	}
	want, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	di, err := os.Stat(dst) // #nosec G703 -- key file written by this process
	if err != nil {
		return err
	}
	if have, ok := di.Sys().(*syscall.Stat_t); ok && have.Uid == want.Uid && have.Gid == want.Gid {
		return nil
	}
	if err := os.Chown(dst, int(want.Uid), int(want.Gid)); err != nil { // #nosec G703 -- key file written by this process
		return fmt.Errorf("give %s the owner of %s: %v (run the command as root or as the account of the service)", dst, src, err)
	}
	return nil
}

// syncDir makes a rename or a new file in dir durable.
func syncDir(dir string) error {
	d, err := os.Open(dir) // #nosec G304 G703 -- directory of the key file
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
