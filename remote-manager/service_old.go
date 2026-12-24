package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ─── THE FOLDER THAT THE DATA COMES FROM ─────────────
//
// The installer copies a database, its keys and what lies next to them with the rights of an
// administrator. That folder often belongs to an account without such rights, which can put
// links there, replace the folder at any moment and name files in the settings. So the folder is
// opened once, before its settings are read, and everything comes through that handle. What the
// account itself could not hand over is not copied (allowed).

type oldFolder struct {
	*os.Root // nil when there is no such folder
	dir      string
	owner    int // the only account that can change the folder, or -1
}

type oldPlace struct {
	settings oldFolder // where the settings lie
	data     oldFolder // where the database lies, mostly the same folder
	env      []byte    // the settings, nil without a file
	author   int       // the only account that can change the settings, or -1
	chosen   bool      // the settings name the database, and with it the folder data
	named    []string  // files that only the settings name
	user     string    // the account of the service, which gets the copies
}

// errOtherAccount: a link or a setting leads to a file that the account behind it may not have.
var (
	errOtherAccount = errors.New("leads to a file of another account; put a copy of it in its place")
	errSecondName   = errors.New("has a second name somewhere else (a hard link); put a copy in its place")
)

func notAllowed(err error) bool {
	return errors.Is(err, errOtherAccount) || errors.Is(err, errSecondName)
}

// openOldSettings opens the folder of an environment file and reads the file. A folder that does
// not exist has nothing to take over.
func openOldSettings(path, user string) (*oldPlace, error) {
	o := &oldPlace{user: user}
	var err error
	if o.settings, err = openOldFolder(filepath.Dir(path)); err != nil {
		return nil, err
	}
	o.author = o.settings.owner
	if o.settings.Root == nil {
		return o, nil
	}
	name := filepath.Base(path)
	fi, err := o.settings.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return o, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is a link or a folder; put the file itself there", path)
	}
	f, err := o.settings.OpenFile(name, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := o.allowed(f, &o.settings, name, false); err != nil {
		return nil, fmt.Errorf("%s %w", path, err)
	}
	now, err := f.Stat()
	if err != nil {
		return nil, err
	}
	o.author = authorOf(o.settings.owner, now)
	if o.env, err = io.ReadAll(io.LimitReader(f, 1<<20)); o.env == nil {
		o.env = []byte{}
	}
	return o, err
}

// openData opens the folder of the database.
func (o *oldPlace) openData(db string) (err error) {
	if dir := filepath.Dir(db); sameCleanPath(dir, o.settings.dir) {
		o.data = o.settings
	} else {
		o.data, err = openOldFolder(dir)
	}
	return err
}

func (o *oldPlace) close() {
	for _, f := range []oldFolder{o.settings, o.data} {
		if f.Root != nil {
			f.Close()
		}
	}
}

func openOldFolder(dir string) (oldFolder, error) {
	root, err := openOldRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(dir); err == nil { // #nosec G703 -- only looked at
			return oldFolder{}, errDeadLink(dir)
		}
		return oldFolder{dir: dir, owner: -1}, nil
	}
	if err != nil {
		return oldFolder{}, err
	}
	is, err := root.Stat(".")
	if err != nil {
		root.Close()
		return oldFolder{}, err
	}
	return oldFolder{root, dir, onlyOwner(is)}, nil
}

func errDeadLink(dir string) error {
	return fmt.Errorf("%s leads to a folder that is not there; is its disk mounted?", dir)
}

// has: path lies in the old place.
func (o *oldPlace) has(path string) bool {
	return pathWithinDir(path, o.data.dir) || pathWithinDir(path, o.settings.dir)
}

// open opens a file of the old place, or one that the settings there name.
func (o *oldPlace) open(path string) (*os.File, error) {
	var in *oldFolder
	name := ""
	for _, x := range []*oldFolder{&o.data, &o.settings} {
		if pathWithinDir(path, x.dir) {
			if rel, err := filepath.Rel(x.dir, path); err == nil {
				in, name = x, rel
				break
			}
		}
	}
	var f *os.File
	err := error(nil)
	if in != nil {
		if in.Root == nil {
			return nil, fs.ErrNotExist
		}
		if f, err = in.OpenFile(name, os.O_RDONLY|openNoWait, 0); errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if in == nil || err != nil { // elsewhere, or a link that leads out of the folder
		if f, err = os.OpenFile(path, os.O_RDONLY|openNoWait, 0); err != nil { // #nosec G304 G703 -- allowed decides about what was opened
			return nil, err
		}
	}
	if err := o.allowed(f, in, name, slices.Contains(o.named, path)); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s %w", path, err)
	}
	return f, nil
}

// sameAs compares a file of the old place with one in the folder of the service.
func (o *oldPlace) sameAs(path, installed string) bool {
	f, err := o.open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	g, err := openRegular(installed)
	if err != nil {
		return false
	}
	defer g.Close()
	return sameContent(f, g)
}

// openRegular opens a file, and does not wait for the other end of a pipe.
func openRegular(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0) // #nosec G304 G703 -- data files of the service, or one that the administrator names
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, errors.Join(err, fmt.Errorf("%s is not a file", path))
	}
	return f, nil
}

func sameContent(a, b *os.File) bool {
	x, errX := a.Stat()
	y, errY := b.Stat()
	if errX != nil || errY != nil || x.Size() != y.Size() {
		return false
	}
	p, q := make([]byte, 32<<10), make([]byte, 32<<10)
	for {
		n, errA := io.ReadFull(a, p)
		m, errB := io.ReadFull(b, q)
		if !bytes.Equal(p[:n], q[:m]) {
			return false
		}
		if errA != nil || errB != nil {
			return errA == errB && (errA == io.EOF || errA == io.ErrUnexpectedEOF)
		}
	}
}

func sameFileContent(a, b string) bool {
	x, err := openRegular(a)
	if err != nil {
		return false
	}
	defer x.Close()
	y, err := openRegular(b)
	if err != nil {
		return false
	}
	defer y.Close()
	return sameContent(x, y)
}

// keptKeys are the keys that a rotation left next to the key file name of the old folder.
func (o *oldPlace) keptKeys(name string) (names []string) {
	if o.data.Root == nil {
		return nil
	}
	d, err := o.data.Open(filepath.Dir(name))
	if err != nil {
		return nil
	}
	defer d.Close()
	entries, _ := d.ReadDir(-1)
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), filepath.Base(name)+keyFileOldInfix) {
			names = append(names, filepath.Join(filepath.Dir(name), e.Name()))
		}
	}
	slices.Sort(names)
	return names
}

// copyTree copies the file or folder name of the old place, and links in it that lead to another
// place in it. skipped are other links, and files that may not be copied (allowed).
func (f *serviceFolder) copyTree(o *oldPlace, name string) (skipped []string, err error) {
	return f.copyBranch(o, name, name)
}

func (f *serviceFolder) copyBranch(o *oldPlace, tree, name string) (skipped []string, err error) {
	in, err := o.data.OpenFile(name, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	is, err := in.Stat()
	if err != nil {
		return nil, err
	}
	if named, err := o.data.Lstat(name); err != nil || !os.SameFile(is, named) {
		return []string{name}, nil // a link took its place just now
	}
	if err := o.allowed(in, &o.data, name, false); notAllowed(err) {
		return []string{name}, nil
	} else if err != nil {
		return nil, err
	}
	if !is.IsDir() {
		// the owner's own execute bit, for programs such as OpenCode
		if err := f.create(name, in, 0o600|is.Mode().Perm()&0o100); err != nil {
			return nil, err
		}
		_ = f.Chtimes(name, is.ModTime(), is.ModTime())
		return nil, nil
	}
	if err := f.Mkdir(name, 0o700); err != nil {
		return nil, err
	}
	if err := f.give(name, 0o700); err != nil {
		return nil, err
	}
	entries, err := in.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		p := filepath.Join(name, e.Name())
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			if !f.copyLink(o, tree, p) {
				skipped = append(skipped, p)
			}
		case e.IsDir(), e.Type().IsRegular():
			more, err := f.copyBranch(o, tree, p)
			if err != nil {
				return nil, err
			}
			skipped = append(skipped, more...)
		default: // for example a junction of Windows
			skipped = append(skipped, p)
		}
	}
	return skipped, nil
}

// copyLink makes the same link when it stays in the tree that is copied.
func (f *serviceFolder) copyLink(o *oldPlace, tree, name string) bool {
	to, err := o.data.Readlink(name)
	if err != nil || filepath.IsAbs(to) {
		return false
	}
	if at := filepath.Join(filepath.Dir(name), to); at != tree && !pathWithinDir(at, tree) {
		return false
	}
	return f.Symlink(to, name) == nil && f.giveLink(name) == nil
}
