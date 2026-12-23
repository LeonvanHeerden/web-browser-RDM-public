package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// ─── SAFE FILE OPERATIONS ON A SERVER (SFTP) ─────────
//
// Deleting, replacing and listing files on a managed server, shared by the file manager,
// the server-to-server copy, the search and the AI tools:
//
//   - a link is never followed when something is deleted (removeRemotePath);
//   - an existing file is replaced only by a complete new one (replaceRemoteFile);
//   - a server cannot fill WRM's memory with an endless directory (readRemoteDir).

// remotePathToDelete returns p without a trailing "/" or "/." ("link/" would resolve a
// link), or "" when p is nothing WRM deletes: the root, ".", ".." and paths ending in them.
func remotePathToDelete(p string) string {
	for {
		q := strings.TrimSuffix(strings.TrimRight(p, "/"), "/.")
		if q == p {
			break
		}
		p = q
	}
	if p == "" || p == "." || path.Base(p) == ".." {
		return ""
	}
	return p
}

// removeRemotePath deletes a folder with its contents. A link to a folder is not a folder:
// only the link is removed, never what it points to. link reports that case.
func removeRemotePath(sc *sftp.Client, p string) (link bool, err error) {
	p = remotePathToDelete(p)
	if p == "" {
		return false, errors.New("refusing to delete this path")
	}
	return removeRemoteTree(sc, p)
}

func removeRemoteTree(sc *sftp.Client, p string) (link bool, err error) {
	// Checked for every folder again: a user of the server can swap one for a link meanwhile.
	st, err := sc.Lstat(p)
	if err != nil {
		return false, err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return st.Mode()&os.ModeSymlink != 0, sc.Remove(p)
	}
	entries, err := readRemoteDir(sc, p)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		full := joinRemote(p, e.Name())
		if e.IsDir() {
			_, err = removeRemoteTree(sc, full)
		} else {
			err = sc.Remove(full)
		}
		if err != nil {
			return false, err
		}
	}
	return false, sc.RemoveDirectory(p)
}

// remotePartPrefix starts the names of files that are still being written.
const remotePartPrefix = ".wrm-part-"

// replaceRemoteFile writes dst with write. The new content goes to a temporary file in the
// same folder, which takes the place of dst only when write has succeeded: a failed,
// cancelled or oversized copy leaves the existing file as it was, and so does copying a
// file onto itself. Permissions, owner and a link in dst's place are kept.
//
// Where that is not possible (no write access to the folder, another owner that WRM's login
// cannot restore, a device), dst is written in place without emptying it first.
func replaceRemoteFile(sc *sftp.Client, dst string, write func(*sftp.File) error) error {
	target, err := remoteLinkTarget(sc, dst)
	if err != nil {
		return err
	}
	old, err := sc.Stat(target)
	exists := err == nil
	if exists && old.IsDir() {
		return fmt.Errorf("%s is a folder", dst)
	}
	if exists && !old.Mode().IsRegular() {
		return overwriteRemoteFile(sc, target, write)
	}
	part := joinRemote(path.Dir(target), remotePartPrefix+randomToken(6))
	f, err := sc.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		if isConnLostErr(err) {
			return err
		}
		return overwriteRemoteFile(sc, target, write)
	}
	if exists && !copyRemoteOwnerMode(sc, part, old) {
		f.Close()
		sc.Remove(part)
		return overwriteRemoteFile(sc, target, write)
	}
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = moveRemoteFile(sc, part, target, exists)
	}
	if err != nil {
		sc.Remove(part)
	}
	return err
}

// copyRemoteOwnerMode gives part the owner and permissions of the file it will replace,
// before any content is written to it. false: the server or the login does not allow it.
func copyRemoteOwnerMode(sc *sftp.Client, part string, old os.FileInfo) bool {
	now, err := sc.Stat(part)
	if err != nil {
		return false
	}
	a, ok1 := now.Sys().(*sftp.FileStat)
	b, ok2 := old.Sys().(*sftp.FileStat)
	if ok1 && ok2 && (a.UID != b.UID || a.GID != b.GID) && sc.Chown(part, int(b.UID), int(b.GID)) != nil {
		return false
	}
	const bits = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	return now.Mode()&bits == old.Mode()&bits || sc.Chmod(part, old.Mode()&bits) == nil
}

// moveRemoteFile renames part to dst. Servers without posix-rename@openssh.com refuse to
// rename over an existing file: there the old file is moved aside and comes back on an error.
func moveRemoteFile(sc *sftp.Client, part, dst string, exists bool) error {
	err := sc.PosixRename(part, dst)
	if err == nil || isConnLostErr(err) {
		return err
	}
	if err = sc.Rename(part, dst); err == nil || !exists || isConnLostErr(err) {
		return err
	}
	aside := joinRemote(path.Dir(dst), ".wrm-old-"+randomToken(6))
	if sc.Rename(dst, aside) != nil {
		return err
	}
	if err = sc.Rename(part, dst); err != nil {
		if rerr := sc.Rename(aside, dst); rerr != nil {
			return fmt.Errorf("%v (the existing file is now %s)", err, aside)
		}
		return err
	}
	sc.Remove(aside)
	return nil
}

// overwriteRemoteFile writes into the existing file (or creates it). It is not emptied
// first and cut to its new length at the end, so that a copy onto itself changes nothing.
func overwriteRemoteFile(sc *sftp.Client, dst string, write func(*sftp.File) error) error {
	f, err := sc.OpenFile(dst, os.O_WRONLY|os.O_CREATE)
	if err != nil {
		return err
	}
	if err = write(f); err == nil {
		if n, e := f.Seek(0, io.SeekCurrent); e == nil {
			if st, e := f.Stat(); e == nil && st.Mode().IsRegular() && st.Size() > n {
				err = f.Truncate(n)
			}
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// remoteLinkTarget follows links in the last element of p, so that the file behind a link
// is replaced and not the link.
func remoteLinkTarget(sc *sftp.Client, p string) (string, error) {
	for range 10 {
		st, err := sc.Lstat(p)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			return p, nil // no such file yet, or not a link
		}
		to, err := sc.ReadLink(p)
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(to, "/") {
			to = joinRemote(path.Dir(p), to)
		}
		p = to
	}
	return "", fmt.Errorf("%s: too many links", p)
}

// ─── directory listings ──────────────────────────────

// remoteListMax is how much a server may send for one directory (names and attributes,
// enough for about a million files), remoteListTimeout how long it may take.
const (
	remoteListMax     int64 = 128 << 20
	remoteListTimeout       = 5 * time.Minute
)

// listMeters: *sftp.Client → *listMeter, for clients opened with newSFTPClient.
var listMeters sync.Map

// newSFTPClient opens SFTP on an SSH connection. Use it instead of sftp.NewClient: it
// measures what the server sends as directory entries, which readRemoteDir limits.
func newSFTPClient(client *ssh.Client) (*sftp.Client, error) {
	s, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	in, err := s.StdinPipe()
	if err == nil {
		var out, stderr io.Reader
		if out, err = s.StdoutPipe(); err == nil {
			if stderr, err = s.StderrPipe(); err == nil {
				if err = s.RequestSubsystem("sftp"); err == nil {
					go io.Copy(io.Discard, stderr)
					m := &listMeter{r: out}
					var sc *sftp.Client
					if sc, err = sftp.NewClientPipe(m, in); err == nil {
						listMeters.Store(sc, m)
						go func() {
							sc.Wait()
							listMeters.Delete(sc)
						}()
						return sc, nil
					}
				}
			}
		}
	}
	s.Close()
	return nil, err
}

// readRemoteDir is sc.ReadDir with limits. The SFTP library collects a directory until the
// server says that it is complete, so a hostile server could fill WRM's memory.
func readRemoteDir(sc *sftp.Client, p string) ([]os.FileInfo, error) {
	return readRemoteDirMax(sc, p, remoteListMax)
}

func readRemoteDirMax(sc *sftp.Client, p string, max int64) ([]os.FileInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), remoteListTimeout)
	defer cancel()
	tooBig := func() bool { return false }
	if v, ok := listMeters.Load(sc); ok {
		var end func()
		tooBig, end = v.(*listMeter).watch(cancel, max)
		defer end()
	}
	entries, err := sc.ReadDirContext(ctx, p)
	switch {
	case tooBig():
		return nil, fmt.Errorf("the folder is too large to list")
	case errors.Is(err, context.DeadlineExceeded):
		return nil, fmt.Errorf("the server did not finish listing the folder in time")
	}
	return entries, err
}

// listMeter passes the server's SFTP packets on and counts the bytes of SSH_FXP_NAME
// packets (directory entries); downloads over the same connection do not count.
type listMeter struct {
	r      io.Reader
	header [5]byte // length and type of the packet being read
	have   int     // bytes of header received
	left   int64   // bytes of the packet after the header still to come
	names  atomic.Int64

	mu      sync.Mutex
	watches map[*listWatch]struct{}
}

type listWatch struct {
	limit  int64
	hit    atomic.Bool
	cancel context.CancelFunc
}

const sftpNamePacket = 104

func (m *listMeter) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	for b := p[:n]; len(b) > 0; {
		if m.have < len(m.header) {
			k := copy(m.header[m.have:], b)
			m.have += k
			b = b[k:]
			if m.have == len(m.header) {
				m.left = int64(binary.BigEndian.Uint32(m.header[:4])) - 1
			}
		} else {
			k := min(m.left, int64(len(b)))
			m.left -= k
			b = b[k:]
			if m.header[4] == sftpNamePacket {
				m.count(k)
			}
		}
		if m.have == len(m.header) && m.left <= 0 {
			m.have = 0
		}
	}
	return n, err
}

func (m *listMeter) count(n int64) {
	total := m.names.Add(n)
	m.mu.Lock()
	defer m.mu.Unlock()
	for w := range m.watches {
		if total > w.limit && w.hit.CompareAndSwap(false, true) {
			w.cancel()
		}
	}
}

// watch calls cancel when the server has sent max bytes of entries from now on.
func (m *listMeter) watch(cancel context.CancelFunc, max int64) (hit func() bool, end func()) {
	w := &listWatch{limit: m.names.Load() + max, cancel: cancel}
	m.mu.Lock()
	if m.watches == nil {
		m.watches = map[*listWatch]struct{}{}
	}
	m.watches[w] = struct{}{}
	m.mu.Unlock()
	return w.hit.Load, func() {
		m.mu.Lock()
		delete(m.watches, w)
		m.mu.Unlock()
	}
}
