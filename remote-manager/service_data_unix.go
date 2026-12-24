//go:build !windows

package main

import (
	"errors"
	"fmt"
	"io"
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

// onlyOwner is the account that alone can change a folder and the file in it, -1 when there are
// more. What root wrote into the folder of another account is as good as from that account.
func onlyOwner(folder, file os.FileInfo) int {
	owner := func(fi os.FileInfo) int {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && fi.Mode().Perm()&0o022 == 0 {
			return int(st.Uid)
		}
		return -1
	}
	is := owner(folder)
	if file == nil || is < 0 {
		return is
	}
	switch of := owner(file); {
	case of == is || of == 0:
		return is
	case is == 0:
		return of
	}
	return -1
}

// linkOfAnother refuses a folder that an account chose with a link although it is not its own.
func linkOfAnother(dir string, is os.FileInfo) error {
	if os.Geteuid() != 0 {
		return nil // no more rights than the one who asks
	}
	target, ok := is.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		fi, err := os.Lstat(p) // #nosec G703 -- only looked at
		if err != nil {
			return err
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && fi.Mode()&os.ModeSymlink != 0 && st.Uid != 0 && st.Uid != target.Uid {
			return fmt.Errorf("%s is a link that another account made; name the folder itself", p)
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	if now, err := os.Stat(dir); err != nil || !os.SameFile(now, is) { // #nosec G703 -- only looked at
		return fmt.Errorf("%s was replaced just now", dir)
	}
	return nil
}

// allowed: the installer may copy the open file into the folder of the service. in is the old
// folder it was found in as name, nil when a link or a setting led elsewhere.
func (o *oldPlace) allowed(f *os.File, in *oldFolder, name string) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("is not a file")
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 || o.owner == 0 || int(st.Uid) == o.owner {
		return nil // no more rights than the one who asks, or than the one who filled the folder
	}
	if uid, _, ok := accountIDs(o.user); ok && uid != 0 && int(st.Uid) == uid {
		return nil // the service can read it anyway
	}
	if in == nil || in.Root != o.settings.Root {
		return errOtherAccount
	}
	// It lies in the folder and nowhere else. The one look at the name says both: a name that was
	// removed after the file was opened does not count.
	now, err := in.Lstat(name)
	if err != nil || !os.SameFile(now, fi) {
		return errOtherAccount
	}
	if st, ok := now.Sys().(*syscall.Stat_t); !ok || st.Nlink != 1 {
		return errSecondName
	}
	return nil
}

// sqliteFileInUse: a WRM, or another program, has the open SQLite database in use. SQLite locks
// these 512 bytes, in WAL mode for as long as the database is open.
func sqliteFileInUse(f *os.File) (bool, error) {
	cmd := syscall.F_GETLK
	if runtime.GOOS == "linux" {
		cmd = 36 // F_OFD_GETLK also sees the locks of this process
	}
	for {
		l := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart, Start: 0x40000000, Len: 512}
		err := syscall.FcntlFlock(f.Fd(), cmd, &l)
		switch {
		case errors.Is(err, syscall.EINTR):
		case errors.Is(err, syscall.EINVAL) && cmd != syscall.F_GETLK: // an old kernel
			cmd = syscall.F_GETLK
		default:
			return err == nil && l.Type != syscall.F_UNLCK, err
		}
	}
}

// privateFolder makes a folder that only this process can reach: SQLite opens its files by name.
// The data directory belongs to the account of the service, so for root it lies above, in the
// nearest folder that only root can change.
func (s serviceSpec) privateFolder() (string, error) {
	const name = ".wrm-install-*"
	if os.Geteuid() != 0 {
		return os.MkdirTemp(s.DataDir, name)
	}
	dir, at := "/", "/"
	for _, part := range strings.Split(strings.Trim(filepath.Clean(s.DataDir), "/"), "/") {
		at = filepath.Join(at, part)
		fi, err := os.Lstat(at) // #nosec G703 -- only looked at
		if err != nil || !fi.IsDir() || onlyOwner(fi, nil) != 0 {
			break
		}
		if !sameCleanPath(at, s.DataDir) {
			dir = at
		}
	}
	made, err := os.MkdirTemp(dir, name)
	if err != nil { // for example a read-only system
		made, err = os.MkdirTemp("", name)
	}
	return made, err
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
