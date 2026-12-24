//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// runningAsSystemService reports whether this process is the installed system service
// (a unit/rc.d service; on macOS the LaunchDaemon runs as root, the LaunchAgent as a user).
func runningAsSystemService() bool {
	if serviceMode == "" {
		return false
	}
	if runtime.GOOS == "darwin" && os.Geteuid() != 0 {
		return false
	}
	return true
}

// secureServiceDir creates or restricts a service data directory: 0700, owned by the
// service account.
func secureServiceDir(dir, user string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G703 -- service data directory from the service spec or -data-dir
		return err
	}
	d, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0) // #nosec G304 G703 -- the folder made above
	if err != nil {
		return err
	}
	defer d.Close()
	is, err := d.Stat()
	if err != nil {
		return err
	}
	named, err := os.Lstat(dir) // #nosec G703 -- only looked at
	if err != nil {
		return err
	}
	if named.Mode()&os.ModeSymlink != 0 {
		// The administrator may keep the data elsewhere; another account must not choose where.
		if st, ok := named.Sys().(*syscall.Stat_t); ok && st.Uid != 0 && int(st.Uid) != os.Geteuid() {
			return fmt.Errorf("%s is a link that another account made; name the folder itself", dir)
		}
	} else if !os.SameFile(is, named) {
		return fmt.Errorf("%s was replaced just now", dir)
	}
	return giveTo(d, user, 0o700)
}

// openNoWait: opening a pipe does not wait for its other end.
const openNoWait = syscall.O_NONBLOCK

// mayCopy: the installer may copy the file into the folder of the service. inside: no link was
// followed out of the folder it comes from.
func mayCopy(folder *os.Root, f *os.File, inside bool) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("is not a file")
	}
	if os.Geteuid() != 0 {
		return nil // no more rights than the one who asks
	}
	in, err := folder.Stat(".")
	if err != nil {
		return err
	}
	file, ok := fi.Sys().(*syscall.Stat_t)
	owner, ok2 := in.Sys().(*syscall.Stat_t)
	if !ok || !ok2 || in.Mode().Perm()&0o022 == 0 && (owner.Uid == 0 || owner.Uid == file.Uid) || inside && file.Nlink == 1 {
		return nil
	}
	return errOtherAccount
}

// secureServiceFile restricts a service data file to 0600 and the service account.
func secureServiceFile(path, user string) error {
	return serviceSpec{User: user}.secureFile(path)
}

func (f *serviceFolder) secure(name string) error {
	h, err := f.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer h.Close()
	fi, err := h.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", name)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 && os.Geteuid() == 0 {
		if uid, _, ok := accountIDs(f.user); ok && int(st.Uid) != uid {
			return fmt.Errorf("%s has a second name somewhere else (a hard link); put a copy in its place", name)
		}
	}
	return giveTo(h, f.user, 0o600)
}

func (f *serviceFolder) secureDir(name string) error {
	d, err := f.OpenFile(name, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer d.Close()
	return giveTo(d, f.user, 0o700)
}

// giveTo sets the rights of an open file or folder and gives it to the account of the service.
func giveTo(h *os.File, user string, mode os.FileMode) error {
	if err := h.Chmod(mode); err != nil {
		return err
	}
	if uid, gid, ok := accountIDs(user); ok && os.Geteuid() == 0 {
		if err := h.Chown(uid, gid); err != nil { // a file system without owners
			fmt.Fprintf(os.Stderr, "WARNING: %s could not be given to %s: %v\n", h.Name(), user, err)
		}
	}
	return nil
}

func accountIDs(name string) (uid, gid int, ok bool) {
	if name == "" {
		return 0, 0, false
	}
	u, err := user.Lookup(name)
	if err != nil {
		return 0, 0, false
	}
	uid, uerr := strconv.Atoi(u.Uid)
	gid, gerr := strconv.Atoi(u.Gid)
	return uid, gid, uerr == nil && gerr == nil
}

// dataPermissionIssues checks Unix permissions of the service data paths: a group/other
// permission bit or an owner other than the service account or root is reported and stops the
// service at Business and Enterprise.
func dataPermissionIssues(paths []string) (issue string, stops bool) {
	var issues []string
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		fi, err := os.Stat(p) // #nosec G703 -- service data paths from the service spec or the environment
		if err != nil {
			continue
		}
		if perm := fi.Mode().Perm(); perm&0o077 != 0 {
			issues = append(issues, fmt.Sprintf("%s (mode %04o, accessible by group or others)", p, perm))
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			if int(st.Uid) != os.Geteuid() && int(st.Uid) != 0 {
				issues = append(issues, fmt.Sprintf("%s (owned by uid %d)", p, st.Uid))
			}
		}
	}
	return strings.Join(issues, "; "), len(issues) > 0
}

// dirOwner returns the account that owns a directory.
func dirOwner(dir string) (uid, gid uint32, ok bool) {
	fi, err := os.Stat(dir) // #nosec G703 -- data directory from the command line
	if err != nil {
		return 0, 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return st.Uid, st.Gid, true
}

// matchOwner gives a restored file to the owner of the data directory, so that a restore run
// as root leaves a database the service account can open.
func matchOwner(path, dir string) {
	if os.Geteuid() != 0 {
		return
	}
	fi, err := os.Stat(dir) // #nosec G703 -- data directory from the command line
	if err != nil {
		return
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if err := os.Chown(path, int(st.Uid), int(st.Gid)); err != nil { // #nosec G703 -- a file WRM just wrote into the operator's data directory
			fmt.Fprintf(os.Stderr, "WARNING: %s could not be given to the owner of %s: %v\n", path, dir, err)
		}
	}
}

// platformMovePlan: only Windows has an installation that people start from Downloads and that
// WRM can move by itself. Elsewhere -install-service does it.
func platformMovePlan() *movePlan { return nil }

func platformMove() (int, error) { return 0, errors.New("not supported on this system") }
