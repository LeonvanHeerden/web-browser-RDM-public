//go:build !windows

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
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

// openDir: only a folder, and not a file that took its place.
const openDir = syscall.O_DIRECTORY

// onlyOwner is the account that alone can change a file or folder, -1 when there are more.
func onlyOwner(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && fi.Mode().Perm()&0o022 == 0 {
		return int(st.Uid)
	}
	return -1
}

// authorOf is the account that alone can change a file in a folder of the account owner. What root
// wrote into the folder of another account is as good as from that account.
func authorOf(owner int, file os.FileInfo) int {
	switch of := onlyOwner(file); {
	case owner < 0, of == owner, of == 0:
		return owner
	case owner == 0:
		return of
	}
	return -1
}

// openOldRoot opens a folder one part of its path after the other. An account may keep its own
// data elsewhere with a link on the way, but not choose a folder that is not its own: the
// installer would take what lies there for data of that folder's owner.
func openOldRoot(dir string) (*os.Root, error) {
	if os.Geteuid() != 0 {
		return os.OpenRoot(dir) // no more rights than the one who asks
	}
	top, err := os.OpenRoot("/")
	if err != nil {
		return nil, err
	}
	way := []*os.Root{top}
	back := func(n int) {
		for _, r := range way[n:] {
			r.Close()
		}
		way = way[:n]
	}
	defer func() { back(0) }()
	links := map[int]string{} // who made one, and where
	linked := 0               // so many of the next parts come from a link
	todo := strings.Split(filepath.Clean(dir), "/")
	for steps := 0; len(todo) > 0; steps++ {
		if steps > 1000 {
			return nil, fmt.Errorf("%s has too many links", dir)
		}
		part, cur := todo[0], way[len(way)-1]
		todo = todo[1:]
		fromLink := linked > 0
		linked = max(0, linked-1)
		switch part {
		case "", ".":
			continue
		case "..":
			back(max(1, len(way)-1))
			continue
		}
		var next *os.Root
		for try := 0; next == nil; try++ {
			fi, err := cur.Lstat(part)
			if fromLink && errors.Is(err, fs.ErrNotExist) {
				return nil, errDeadLink(dir)
			}
			if err != nil {
				return nil, err
			}
			st, ok := fi.Sys().(*syscall.Stat_t)
			if !ok {
				return nil, fmt.Errorf("%s: the owner is not known", part)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				to, err := cur.Readlink(part)
				if err != nil {
					return nil, err
				}
				now, err := cur.Lstat(part)
				if err != nil || !os.SameFile(fi, now) {
					return nil, fmt.Errorf("%s in %s was replaced just now", part, dir)
				}
				links[int(st.Uid)] = part
				if filepath.IsAbs(to) {
					back(1)
				}
				parts := strings.Split(to, "/")
				todo = append(parts, todo...)
				linked += len(parts)
				break
			}
			if !fi.IsDir() { // opening a pipe would wait
				return nil, fmt.Errorf("%s in %s is not a folder", part, dir)
			}
			if next, err = cur.OpenRoot(part); err != nil {
				return nil, err
			}
			if now, err := next.Stat("."); err != nil || !os.SameFile(fi, now) {
				next.Close()
				next = nil
				if try > 1 { // the first look may have mounted it
					return nil, fmt.Errorf("%s in %s was replaced just now", part, dir)
				}
			}
		}
		if next != nil {
			way = append(way, next)
		}
	}
	found := way[len(way)-1]
	is, err := found.Stat(".")
	if err != nil {
		return nil, err
	}
	for uid, name := range links {
		if st, ok := is.Sys().(*syscall.Stat_t); !ok || uid != 0 && uid != int(st.Uid) {
			return nil, fmt.Errorf("%s in %s is a link that another account made; name the folder itself", name, dir)
		}
	}
	way = way[:len(way)-1]
	return found, nil
}

// allowed: the installer may copy what it has open, a file or a folder, into the folder of the
// service. It was found in the folder in as name, perhaps with a link there that leads out of it,
// or only the settings name it (in nil, or named). Everybody who chose what to copy must have been
// able to hand it over: the owner of the folder and of the folders in it on the way to the file,
// and the author of the settings when they name the file or the folder of the database.
func (o *oldPlace) allowed(f *os.File, in *oldFolder, name string, named bool) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() && !fi.IsDir() {
		return errors.New("is not a file")
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return nil // no more rights than the one who asks
	}
	service, _, known := accountIDs(o.user)
	uid := int(st.Uid)
	may := func(who int) bool {
		return who == 0 || uid == who || known && service != 0 && uid == service // the service can read it anyway
	}
	good := in == nil || may(in.owner) && !slices.ContainsFunc(in.onTheWay(name), func(who int) bool { return !may(who) })
	plain, second := false, false
	if in != nil && (!good || named || o.chosen) {
		plain, second = in.only(name, fi)
		good = good || plain
	}
	if in == nil || named || o.chosen {
		own := in != nil && (in.owner == o.author && (o.author >= 0 || in.Root == o.settings.Root) || known && service != 0 && in.owner == service)
		good = good && (may(o.author) || plain && own)
	}
	switch {
	case good:
		return nil
	case second:
		return errSecondName
	}
	return errOtherAccount
}

// only: the open file fi lies in f as name and nowhere else (plain), or it has a second name.
// While a name is removed, the kernel still finds it for a moment, with the count of the names that
// are left (one look in 15 when another program makes and removes the name all the time). Reading
// the folder waits for the end of that moment, and the next look is independent of this one.
func (f *oldFolder) only(name string, fi os.FileInfo) (plain, second bool) {
	for range 30 {
		now, err := f.Lstat(name)
		if err != nil || !os.SameFile(now, fi) {
			return false, false
		}
		if st, ok := now.Sys().(*syscall.Stat_t); !ok || !fi.IsDir() && st.Nlink != 1 {
			return false, true
		}
		if fi.IsDir() {
			break
		}
		d, err := f.Open(filepath.Dir(name))
		if err != nil {
			return false, false
		}
		_, err = d.ReadDir(1)
		d.Close()
		if err != nil {
			return false, false
		}
	}
	return true, false
}

// onTheWay: the owners of the folders in f that lead to name, and of links in the place of one.
func (f *oldFolder) onTheWay(name string) (owners []int) {
	for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
		at := filepath.Join(f.dir, dir)
		link, err := os.Lstat(at) // #nosec G703 -- only looked at
		if err != nil {
			return []int{-1}
		}
		if st, ok := link.Sys().(*syscall.Stat_t); ok && link.Mode()&os.ModeSymlink != 0 {
			owners = append(owners, int(st.Uid))
		}
		is, err := os.Stat(at) // #nosec G703 -- only looked at
		if err != nil {
			return []int{-1}
		}
		owners = append(owners, onlyOwner(is))
	}
	return owners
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
		removeLeftovers(s.DataDir)
		return os.MkdirTemp(s.DataDir, name)
	}
	dir, at := "/", "/"
	for _, part := range strings.Split(strings.Trim(filepath.Clean(s.DataDir), "/"), "/") {
		at = filepath.Join(at, part)
		fi, err := os.Lstat(at) // #nosec G703 -- only looked at
		if err != nil || !fi.IsDir() || onlyOwner(fi) != 0 {
			break
		}
		if !sameCleanPath(at, s.DataDir) {
			dir = at
		}
	}
	removeLeftovers(dir)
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

// giveLink gives a link itself to the account of the service.
func (f *serviceFolder) giveLink(name string) error {
	if uid, gid, ok := accountIDs(f.user); ok && os.Geteuid() == 0 {
		return f.Lchown(name, uid, gid)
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
