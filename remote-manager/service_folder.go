package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ─── WORKING IN THE FOLDER OF THE SERVICE ────────────
//
// The installer runs as root in a folder that belongs to the account of the service, and a
// process of that account may put a link there at any moment. So the installer names files
// through os.Root, which never leaves the folder, and changes owner and rights of a file it has
// open, not of a name.

type serviceFolder struct {
	*os.Root
	user string
}

// folderOf opens the folder path lies in, the data directory for everything below it, and
// returns the name path has there.
func (s serviceSpec) folderOf(path string) (*serviceFolder, string, error) {
	dir, name := filepath.Dir(path), filepath.Base(path)
	if s.DataDir != "" && pathWithinDir(path, s.DataDir) {
		rel, err := filepath.Rel(s.DataDir, path)
		if err != nil {
			return nil, "", err
		}
		dir, name = s.DataDir, rel
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	return &serviceFolder{root, s.User}, name, nil
}

// secureFile restricts a data file to the account of the service.
func (s serviceSpec) secureFile(path string) error {
	f, name, err := s.folderOf(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return s.explain(path, f.secure(name))
}

// secureDir does the same for a folder, which it creates when it is missing.
func (s serviceSpec) secureDir(path string) error {
	if !pathWithinDir(path, s.DataDir) {
		return secureServiceDir(path, s.User)
	}
	f, name, err := s.folderOf(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.MkdirAll(name, 0o700); err != nil {
		return s.explain(path, err)
	}
	return s.explain(path, f.secureDir(name))
}

// explain names the link that kept the installer from a file in the folder of the service.
func (s serviceSpec) explain(path string, err error) error {
	for p := path; err != nil && pathWithinDir(p, s.DataDir); p = filepath.Dir(p) {
		if fi, lerr := os.Lstat(p); lerr == nil && fi.Mode()&os.ModeSymlink != 0 { // #nosec G703 -- only looked at
			return fmt.Errorf("%s is a link, and the installer follows none in the folder of the service; put the file or folder itself there (%w)", p, err)
		}
	}
	return err
}

// writeFile replaces a file as a whole: when the disk is full, the one from before stays.
func (s serviceSpec) writeFile(path string, data []byte) error {
	return s.writeFileMode(path, data, 0o600)
}

func (s serviceSpec) writeFileMode(path string, data []byte, mode os.FileMode) error {
	f, name, err := s.folderOf(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// The access list of Windows is set by name; only administrators can change the folder of the service.
	return f.replace(name, bytes.NewReader(data), mode, runtime.GOOS == "windows" && s.DataDir != "" && pathWithinDir(path, s.DataDir))
}

// replace writes a file next to its place and then moves it there.
func (f *serviceFolder) replace(name string, from io.Reader, mode os.FileMode, secure bool) error {
	tmp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+".tmp-"+randomToken(6))
	defer f.Remove(tmp) // #nosec G104 -- renamed when all went well
	if err := f.create(tmp, from, mode); err != nil {
		return err
	}
	if secure {
		if err := f.secure(tmp); err != nil {
			return err
		}
	}
	return f.Rename(tmp, name)
}

// copyFile copies one data file into the folder. What is there already is never overwritten.
func (s serviceSpec) copyFile(src, dst string) error {
	var in *os.File
	var err error
	if s.old != nil && (s.old.has(src) || slices.Contains(s.old.named, src)) {
		in, err = s.old.open(src)
	} else {
		in, err = openRegular(src) // a file that the administrator names, such as ENCRYPTION_KEY_FILE
	}
	if err != nil {
		return err
	}
	defer in.Close()
	f, name, err := s.folderOf(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.create(name, in, 0o600); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("destination %s already exists", dst)
		}
		return s.explain(dst, err)
	}
	if runtime.GOOS == "windows" {
		return f.secure(name)
	}
	return nil
}

// create writes a new file that belongs to the account of the service.
func (f *serviceFolder) create(name string, from io.Reader, mode os.FileMode) error {
	out, err := f.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, from)
	if err == nil {
		err = giveTo(out, f.user, mode)
	}
	return errors.Join(err, out.Sync(), out.Close())
}

// give sets the rights of a folder in it.
func (f *serviceFolder) give(name string, mode os.FileMode) error {
	d, err := f.OpenFile(name, os.O_RDONLY|openDir|openNoWait, 0)
	if err != nil {
		return err
	}
	defer d.Close()
	return giveTo(d, f.user, mode)
}

// systemFolders are places that the data directory must not be: the installer gives it to the
// account of the service and closes it for everybody else.
var systemFolders = []string{"/", "/bin", "/boot", "/dev", "/etc", "/etc/default", "/etc/ssl", "/etc/systemd", "/etc/systemd/system", "/home", "/lib", "/lib64",
	"/mnt", "/media", "/opt", "/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/usr/bin", "/usr/lib", "/usr/local", "/usr/local/bin", "/usr/local/etc",
	"/usr/local/lib", "/usr/sbin", "/usr/share", "/var", "/var/cache", "/var/lib", "/var/log", "/var/run", "/var/tmp", "/Applications", "/Library",
	"/Library/Application Support", "/System", "/Users", "/private", "/private/etc", "/private/tmp", "/private/var"}

func isSystemFolder(dir string) bool {
	if runtime.GOOS == "windows" {
		dir = filepath.Clean(dir)
		return strings.TrimRight(dir, `\/`) == filepath.VolumeName(dir) || sameCleanPath(dir, os.Getenv("SystemRoot")) || sameCleanPath(dir, os.Getenv("ProgramData")) || sameCleanPath(dir, os.Getenv("ProgramFiles"))
	}
	return oneOf(filepath.Clean(dir), systemFolders...)
}
