package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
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

// Files WRM puts next to the one it writes: remotePartPrefix starts the names of files that
// are still being written, remoteOldPrefix those that hold the content from before.
const (
	remotePartPrefix = ".wrm-part-"
	remoteOldPrefix  = ".wrm-old-"
)

// keepFileMax is up to which size an existing file stays the same file when it gets new
// content. Both contents are held in memory meanwhile.
const keepFileMax = 16 << 20

// replaceRemoteFile gives dst the content of src. The new content is received completely
// before the existing file is touched: a failed, cancelled or oversized copy leaves it as it
// was, and so does copying a file onto itself. A link in dst's place is followed.
//
// An existing file of up to keepFileMax stays the same file and only its content changes
// (rewriteRemoteFile): a mount into a container, a hard link, an ACL or a security label
// belongs to the file, not to its name. Larger files are written next to the old one and
// then take its place (replaceByPart); with keep, as in the editor, they are never replaced.
func replaceRemoteFile(sc *sftp.Client, dst string, src io.Reader, keep bool) error {
	target, err := remoteLinkTarget(sc, dst)
	if err != nil {
		return err
	}
	old, err := sc.Stat(target)
	if err != nil {
		if isConnLostErr(err) {
			return err
		}
		return replaceByPart(sc, target, nil, src)
	}
	if old.IsDir() {
		return fmt.Errorf("%s is a folder", dst)
	}
	if !old.Mode().IsRegular() {
		return overwriteRemoteFile(sc, target, src)
	}
	if keep || old.Size() <= keepFileMax {
		data, err := io.ReadAll(io.LimitReader(src, keepFileMax+1))
		if err != nil {
			return err
		}
		if old.Size() <= keepFileMax && len(data) <= keepFileMax {
			if done, err := rewriteRemoteFile(sc, target, old, data); done {
				return err
			}
		}
		src = io.MultiReader(bytes.NewReader(data), src)
	}
	if keep {
		return overwriteRemoteFile(sc, target, src)
	}
	return replaceByPart(sc, target, old, src)
}

// rewriteRemoteFile replaces the content of the existing file target with data. When that
// fails, the content from before comes back; if the connection breaks meanwhile, it is in a
// file next to target, which the error names. done is false when target was not touched and
// can be replaced another way (it is read-only, or a program that runs).
func rewriteRemoteFile(sc *sftp.Client, target string, old os.FileInfo, data []byte) (done bool, err error) {
	f, err := sc.OpenFile(target, os.O_WRONLY)
	if err != nil {
		return isConnLostErr(err), err
	}
	before, err := readRemoteContent(sc, target, old.Size())
	if err != nil {
		f.Close()
		return isConnLostErr(err), err
	}
	aside, err := keepOldContent(sc, target, before)
	if err != nil {
		f.Close()
		return true, err
	}
	err = setRemoteContent(f, bytes.NewReader(data))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if rerr := overwriteRemoteFile(sc, target, bytes.NewReader(before)); rerr != nil {
			if aside == "" {
				return true, fmt.Errorf("%w (%s may be incomplete now)", err, target)
			}
			return true, fmt.Errorf("%w (%s may be incomplete now; its content from before is in %s)", err, target, aside)
		}
	}
	const special = os.ModeSetuid | os.ModeSetgid // a write takes them away
	if old.Mode()&special != 0 {
		sc.Chmod(target, old.Mode()&remoteModeBits)
	}
	if aside != "" && sc.Remove(aside) != nil && err == nil {
		err = fmt.Errorf("%s was replaced, but its content from before is still in %s", target, aside)
	}
	return true, err
}

// readRemoteContent reads a file of about size bytes, at most keepFileMax.
func readRemoteContent(sc *sftp.Client, p string, size int64) ([]byte, error) {
	f, err := sc.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// One read asks for up to 1 MB at once; without the buffer each small one waits for the server.
	in := bufio.NewReaderSize(io.LimitReader(f, keepFileMax+1), int(min(max(size+1, 32<<10), 1<<20)))
	b, err := io.ReadAll(in)
	if err == nil && len(b) > keepFileMax {
		err = errors.New("the file grew while it was being replaced")
	}
	return b, err
}

// keepOldContent writes content to a new file next to target that only WRM's login can read,
// and returns its name, or "" when the login or the disk does not allow it.
func keepOldContent(sc *sftp.Client, target string, content []byte) (string, error) {
	p := joinRemote(path.Dir(target), remoteOldPrefix+randomToken(6))
	f, err := sc.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		if isConnLostErr(err) {
			return "", err
		}
		return "", nil
	}
	if err = sc.Chmod(p, 0o600); err == nil {
		_, err = f.ReadFrom(bytes.NewReader(content))
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		sc.Remove(p)
		if isConnLostErr(err) {
			return "", err
		}
		return "", nil
	}
	return p, nil
}

// replaceByPart writes src to a temporary file in the folder of target (old, nil for a new
// file) that takes its place when it is complete. Permissions and owner are kept.
//
// Where that is not possible (no write access to the folder, another owner that WRM's login
// cannot restore), target is written in place without emptying it first.
func replaceByPart(sc *sftp.Client, target string, old os.FileInfo, src io.Reader) error {
	dir := path.Dir(target)
	part := joinRemote(dir, remotePartPrefix+randomToken(6))
	f, err := sc.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		if isConnLostErr(err) {
			return err
		}
		return overwriteRemoteFile(sc, target, src)
	}
	now, err := f.Stat()
	if old != nil && (err != nil || !copyRemoteOwnerMode(sc, part, now, old)) {
		f.Close()
		sc.Remove(part)
		return overwriteRemoteFile(sc, target, src)
	}
	if err == nil {
		sweepRemoteParts(sc, dir, now.ModTime())
	}
	_, err = f.ReadFrom(src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = moveRemoteFile(sc, part, target, old != nil)
	}
	if err != nil && sc.Remove(part) != nil && isConnLostErr(err) {
		err = fmt.Errorf("%w (an incomplete copy may be left on the server: %s)", err, part)
	}
	return err
}

// remotePartAge is after which time a temporary file of a broken connection is removed.
const remotePartAge = 24 * time.Hour

var remotePartName = regexp.MustCompile(`^\.wrm-(part|transfer)-[A-Za-z0-9_-]{8}$`)

// sweepRemoteParts removes what broken connections left in dir more than a day ago, when WRM
// writes into that folder again (once a day per connection). now is the server's own time.
// Files with remoteOldPrefix can be the only copy of someone's file and always stay.
func sweepRemoteParts(sc *sftp.Client, dir string, now time.Time) {
	v, ok := listMeters.Load(sc)
	if !ok || !v.(*listMeter).sweepDue(dir, now) {
		return
	}
	entries, _ := readRemoteDirMax(sc, dir, 8<<20) // not worth more in a huge folder
	for _, e := range entries {
		if e.Mode().IsRegular() && remotePartName.MatchString(e.Name()) && now.Sub(e.ModTime()) > remotePartAge {
			sc.Remove(joinRemote(dir, e.Name()))
		}
	}
}

func (m *listMeter) sweepDue(dir string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if last, ok := m.swept[dir]; ok && now.Sub(last) < remotePartAge {
		return false
	}
	if m.swept == nil || len(m.swept) >= 10000 {
		m.swept = map[string]time.Time{}
	}
	m.swept[dir] = now
	return true
}

const remoteModeBits = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky

// copyRemoteOwnerMode gives part the owner and permissions of the file it will replace,
// before any content is written to it. false: the server or the login does not allow it.
func copyRemoteOwnerMode(sc *sftp.Client, part string, now, old os.FileInfo) bool {
	a, ok1 := now.Sys().(*sftp.FileStat)
	b, ok2 := old.Sys().(*sftp.FileStat)
	if ok1 && ok2 && (a.UID != b.UID || a.GID != b.GID) && sc.Chown(part, int(b.UID), int(b.GID)) != nil {
		return false
	}
	return now.Mode()&remoteModeBits == old.Mode()&remoteModeBits || sc.Chmod(part, old.Mode()&remoteModeBits) == nil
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
	aside := joinRemote(path.Dir(dst), remoteOldPrefix+randomToken(6))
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
func overwriteRemoteFile(sc *sftp.Client, dst string, src io.Reader) error {
	f, err := sc.OpenFile(dst, os.O_WRONLY|os.O_CREATE)
	if err != nil {
		return err
	}
	err = setRemoteContent(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// setRemoteContent writes src from the start of f and cuts off what is left behind it.
func setRemoteContent(f *sftp.File, src io.Reader) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	n, err := f.ReadFrom(src)
	if err != nil {
		return err
	}
	if st, err := f.Stat(); err == nil && st.Mode().IsRegular() && st.Size() > n {
		return f.Truncate(n)
	}
	return nil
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

// A server can also answer with one folder inside another without an end. No path of a real
// server is longer than remotePathMax (PATH_MAX of Linux).
const (
	remotePathMax  = 4096
	remoteDepthMax = 500
)

// maxCopyPaths limits the paths of one server-to-server copy or ZIP download, which stay in
// memory until it ends (more than a million files).
const maxCopyPaths = 256 << 20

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
//
// The names go into paths on other servers and in ZIP files. Entries that are no plain file
// name are left out: the library passes the name "x/.." on as "..".
func readRemoteDir(sc *sftp.Client, p string) ([]os.FileInfo, error) {
	return readRemoteDirMax(sc, p, remoteListMax)
}

func readRemoteDirMax(sc *sftp.Client, p string, max int64) ([]os.FileInfo, error) {
	if len(p) > remotePathMax || strings.Count(p, "/") > remoteDepthMax {
		return nil, errors.New("the folders are nested too deeply")
	}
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
	return slices.DeleteFunc(entries, func(e os.FileInfo) bool { return !isRemoteFileName(e.Name()) }), err
}

// isRemoteFileName: name can be one entry of a folder and leads nowhere else.
func isRemoteFileName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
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
	swept   map[string]time.Time // folders sweepRemoteParts has looked at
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

// copyReader is one file of a server-to-server copy: it stops when stop says so, reports
// every block to seen, and a source that ends before size bytes is an error (a file that
// grows meanwhile, a log, is fine).
type copyReader struct {
	r    io.Reader
	size int64
	n    int64
	stop func() error
	seen func(block []byte)
}

func (c *copyReader) Read(p []byte) (int, error) {
	if err := c.stop(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	c.seen(p[:n])
	switch {
	case err == io.EOF && c.n < c.size:
		return n, fmt.Errorf("Read error: the source ended after %d of %d bytes", c.n, c.size)
	case err != nil && err != io.EOF:
		return n, fmt.Errorf("Read error: %w", err)
	}
	return n, err
}

// backslashSeparates tells whether the server of sc takes a backslash for a folder separator,
// as Windows does: there a file with the name "..\\..\\x" from another server would leave dir.
func backslashSeparates(sc *sftp.Client, dir string) bool {
	if home, err := sc.RealPath("."); err == nil && len(home) > 2 && home[0] == '/' && home[2] == ':' {
		return true
	}
	_, err := sc.Stat(strings.TrimRight(dir, "/") + "\\.")
	return err == nil
}
