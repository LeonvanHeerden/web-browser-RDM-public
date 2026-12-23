package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"
)

// Review of v14.54.0, files: what a hostile or a breaking server can do.

type v1454Entry struct {
	v1454Info
	name string
	mode os.FileMode
}

func (e v1454Entry) Name() string      { return e.name }
func (e v1454Entry) Mode() os.FileMode { return e.mode }
func (e v1454Entry) IsDir() bool       { return e.mode.IsDir() }
func (e v1454Entry) Size() int64       { return int64(len("evil")) }

type v1454Entries []os.FileInfo

func (l v1454Entries) ListAt(out []os.FileInfo, off int64) (int, error) {
	if off >= int64(len(l)) {
		return 0, io.EOF
	}
	return copy(out, l[off:]), nil
}

// v1454Tree answers listings with list; every file has the content "evil".
type v1454Tree struct {
	list func(dir string) v1454Entries
	stat func(p string) (os.FileMode, bool)
}

func (f v1454Tree) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "List" {
		return f.list(r.Filepath), nil
	}
	mode, ok := f.stat(r.Filepath)
	if !ok {
		return nil, os.ErrNotExist
	}
	return v1454Entries{v1454Entry{name: path.Base(r.Filepath), mode: mode}}, nil
}
func (f v1454Tree) Fileread(*sftp.Request) (io.ReaderAt, error) {
	return strings.NewReader("evil"), nil
}

// v1454SSHServer is an SSH server whose SFTP answers come from h.
func v1454SSHServer(t *testing.T, h sftp.Handlers) string {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host := normalizeHostKeyHost(ln.Addr().String())
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, host)
	t.Cleanup(func() { ln.Close(); db.Exec(`DELETE FROM known_hosts WHERE host=?`, host) })
	channel := func(nch ssh.NewChannel) {
		ch, reqs, err := nch.Accept()
		if err != nil {
			return
		}
		for req := range reqs {
			req.Reply(req.Type == "subsystem", nil)
			if req.Type == "subsystem" {
				go func() { sftp.NewRequestServer(ch, h).Serve(); ch.Close() }()
			}
		}
	}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					go channel(nch)
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func (c *testClient) v1454ZIP(conn int, dir string) []string {
	c.t.Helper()
	resp := c.do("GET", "/api/remote/download-dir?id="+strconv.Itoa(conn)+"&path="+url.QueryEscape(dir), nil, "")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		c.t.Fatalf("zip: %d %v", resp.StatusCode, err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	return names
}

// A server that lists a folder "..": nothing may land outside the chosen folder.
func TestV1454ReviewHostileNames(t *testing.T) {
	folder := os.ModeDir | 0o755
	h := sftp.InMemHandler()
	var up atomic.Bool
	tree := v1454Tree{stat: func(p string) (os.FileMode, bool) {
		if path.Base(p) == "authorized_keys" || path.Base(p) == "ok.txt" {
			return 0o644, true
		}
		return folder, true
	}, list: func(dir string) v1454Entries {
		switch {
		case dir == "/data", dir == "/" && up.CompareAndSwap(false, true):
			return v1454Entries{v1454Entry{name: "x/..", mode: folder}, v1454Entry{name: "a/.", mode: folder}, v1454Entry{name: "ok.txt", mode: 0o644}}
		case dir == "/":
			return v1454Entries{v1454Entry{name: ".ssh", mode: folder}}
		case dir == "/.ssh":
			return v1454Entries{v1454Entry{name: "authorized_keys", mode: 0o644}}
		}
		return nil
	}}
	h.FileList, h.FileGet = tree, tree
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54r-names", false)
	src := u.addConnection("f54r-hostile", v1454SSHServer(t, h))
	dst := u.addConnection("f54r-good", startTestSSHServer(t))
	home := t.TempDir()
	keys := filepath.Join(home, ".ssh", "authorized_keys")
	v1454Write(t, keys, "my key")
	backup := filepath.Join(home, "backup")
	os.Mkdir(backup, 0o755)

	if d := u.v1454Copy(src, dst, backup, "overwrite", "/data"); d.OK != 1 || d.Failed != 0 {
		t.Errorf("copy: %+v", d)
	}
	v1454Content(t, keys, "my key")
	v1454Content(t, filepath.Join(backup, "data", "ok.txt"), "evil")
	if d := u.v1454Copy(src, dst, backup, "overwrite", "/data/.."); d.OK != 0 || d.Failed != 1 {
		t.Errorf("copy of ..: %+v", d)
	}
	up.Store(false)
	if n := u.v1454ZIP(src, "/data"); len(n) != 1 || n[0] != "data/ok.txt" {
		t.Errorf("names in the ZIP: %q", n)
	}
	for name, want := range map[string]bool{"a": true, "..a": true, `a\b`: true, "": false, ".": false, "..": false, "a/b": false, "/": false, "a\x00b": false} {
		if isRemoteFileName(name) != want {
			t.Errorf("isRemoteFileName(%q) = %v", name, !want)
		}
	}
}

// A name with backslashes is a path on a Windows server and an ordinary name elsewhere.
func TestV1454ReviewCopyBackslashName(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54r-bs", false)
	src := u.addConnection("f54r-bs-src", startTestSSHServer(t))
	h := sftp.InMemHandler()
	mem := h.FileList
	written := &v1454Written{FileWriter: h.FilePut}
	h.FilePut = written
	h.FileList = v1454Lister(func(r *sftp.Request) (sftp.ListerAt, error) {
		if strings.HasSuffix(r.Filepath, `\.`) { // Windows reads "folder\." as the folder
			return v1454Entries{v1454Entry{name: ".", mode: os.ModeDir | 0o755}}, nil
		}
		return mem.Filelist(r)
	})
	windows := u.addConnection("f54r-bs-win", v1454SSHServer(t, h))
	name := `..\..\evil.txt`
	dir := filepath.Join(t.TempDir(), "data")
	v1454Write(t, filepath.Join(dir, name), "x")
	v1454Write(t, filepath.Join(dir, "ok.txt"), "x")
	for _, f := range []string{dir, filepath.Join(dir, name)} {
		if d := u.v1454Copy(src, windows, "/in", "overwrite", f); d.Failed != 1 || !strings.Contains(strings.Join(d.ErrorList, " "), "name cannot be used") {
			t.Errorf("copy of %s: %+v", f, d)
		}
	}
	for _, p := range written.names() {
		if strings.Contains(p, `\`) {
			t.Errorf("written: %s", p)
		}
	}
	to := t.TempDir()
	if d := u.v1454Copy(src, src, to, "overwrite", dir); d.OK != 2 {
		t.Errorf("copy to a Unix server: %+v", d)
	}
	v1454Content(t, filepath.Join(to, "data", name), "x")
}

type v1454Lister func(*sftp.Request) (sftp.ListerAt, error)

func (f v1454Lister) Filelist(r *sftp.Request) (sftp.ListerAt, error) { return f(r) }

// v1454Written remembers the files opened for writing and can stop a write in the middle.
type v1454Written struct {
	sftp.FileWriter
	opened atomic.Pointer[[]string]
	fail   func(p string) error // called before every written block
}

func (w *v1454Written) names() []string {
	if p := w.opened.Load(); p != nil {
		return *p
	}
	return nil
}

func (w *v1454Written) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	for {
		old := w.opened.Load()
		var list []string
		if old != nil {
			list = *old
		}
		list = append(append([]string{}, list...), r.Filepath)
		if w.opened.CompareAndSwap(old, &list) {
			break
		}
	}
	f, err := w.FileWriter.Filewrite(r)
	if err != nil || w.fail == nil {
		return f, err
	}
	p := r.Filepath
	return v1454WriterAt(func(b []byte, off int64) (int, error) {
		if err := w.fail(p); err != nil {
			return 0, err
		}
		return f.WriteAt(b, off)
	}), nil
}

type v1454WriterAt func([]byte, int64) (int, error)

func (f v1454WriterAt) WriteAt(b []byte, off int64) (int, error) { return f(b, off) }

// An upload and a copy change the content of an existing file, not the file: a bind mount of
// one file into a container stays with the file (here: a hard link).
func TestV1454ReviewReplaceKeepsTheFile(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54r-inode", false)
	conn := u.addConnection("f54r-inode", startTestSSHServer(t))
	dir := t.TempDir()
	conf, mounted := filepath.Join(dir, "nginx.conf"), filepath.Join(dir, "mounted")
	v1454Write(t, conf, "the old content")
	os.Chmod(conf, 0o640)
	os.Link(conf, mounted)
	if st := u.v1454Upload(conn, dir, "&overwrite=1", "nginx.conf", "uploaded"); st != "ok" {
		t.Errorf("upload: %s", st)
	}
	v1454Content(t, mounted, "uploaded")
	src := filepath.Join(t.TempDir(), "nginx.conf")
	v1454Write(t, src, "copied from another server")
	if d := u.v1454Copy(conn, conn, dir, "overwrite", src); d.OK != 1 {
		t.Errorf("copy: %+v", d)
	}
	v1454Content(t, mounted, "copied from another server")
	v1454Write(t, src, "")
	if d := u.v1454Copy(conn, conn, dir, "overwrite", src); d.OK != 1 {
		t.Errorf("copy of an empty file: %+v", d)
	}
	v1454Content(t, mounted, "")
	if st, _ := os.Stat(conf); st.Mode().Perm() != 0o640 {
		t.Errorf("permissions: %v", st.Mode())
	}
	v1454NoParts(t, dir)

	// A large file is written next to the old one.
	big := strings.Repeat("0123456789abcdef", 1<<20) + "end"
	if st := u.v1454Upload(conn, dir, "&overwrite=1", "nginx.conf", big); st != "ok" {
		t.Errorf("large upload: %s", st)
	}
	v1454Content(t, conf, big)
	v1454Content(t, mounted, "")
	if st := u.v1454Upload(conn, dir, "&overwrite=1", "nginx.conf", "small again"); st != "ok" {
		t.Errorf("upload over a large file: %s", st)
	}
	v1454Content(t, conf, "small again")
	v1454NoParts(t, dir)
}

// Writing into the existing file fails in the middle: the content from before comes back, or
// is in a file that the error names.
func TestV1454ReviewReplaceBringsOldContentBack(t *testing.T) {
	old, content := strings.Repeat("old ", 50000), strings.Repeat("new!", 40000)
	setup := func(fail func(p string, blocks int, cut func()) error) (*sftp.Client, sftp.Handlers) {
		h := sftp.InMemHandler()
		var conn atomic.Pointer[io.Closer]
		blocks := 0
		w := &v1454Written{FileWriter: h.FilePut}
		h.FilePut = w
		serve := func(c io.ReadWriteCloser) {
			var cl io.Closer = c
			conn.Store(&cl)
			sftp.NewRequestServer(c, h, sftp.WithRSAllocator()).Serve()
		}
		sc := v1454SFTP(t, serve)
		f, err := sc.Create("/a.conf")
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(f, old)
		f.Close()
		w.fail = func(p string) error {
			if p == "/a.conf" {
				blocks++
			}
			return fail(p, blocks, func() { (*conn.Load()).Close() })
		}
		return sc, h
	}
	content2 := func(h sftp.Handlers) map[string]string {
		sc := v1454SFTP(t, func(c io.ReadWriteCloser) { sftp.NewRequestServer(c, h).Serve() })
		out := map[string]string{}
		entries, _ := sc.ReadDir("/")
		for _, e := range entries {
			f, err := sc.Open("/" + e.Name())
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(f)
			f.Close()
			out[e.Name()] = string(b)
		}
		return out
	}

	sc, h := setup(func(p string, blocks int, _ func()) error {
		if p == "/a.conf" && blocks == 3 {
			return errors.New("no space left on device")
		}
		return nil
	})
	if err := replaceRemoteFile(sc, "/a.conf", strings.NewReader(content), false); err == nil || !strings.Contains(err.Error(), "no space") {
		t.Errorf("error: %v", err)
	}
	if got := content2(h); len(got) != 1 || got["a.conf"] != old {
		t.Errorf("after a failed write: %d files, a.conf is the old one: %v", len(got), got["a.conf"] == old)
	}

	sc, h = setup(func(p string, blocks int, cut func()) error {
		if p == "/a.conf" && blocks == 3 {
			cut()
			return errors.New("gone")
		}
		return nil
	})
	err := replaceRemoteFile(sc, "/a.conf", strings.NewReader(content), false)
	if err == nil || !isConnLostErr(err) {
		t.Fatalf("a cut connection: %v", err)
	}
	found := false
	for name, c := range content2(h) {
		if strings.HasPrefix(name, remoteOldPrefix) {
			found = c == old && strings.Contains(err.Error(), "/"+name)
		}
	}
	if !found {
		t.Errorf("the old content is not in the file the error names: %v", err)
	}
	// A new file: the error names the incomplete one.
	sc, _ = setup(func(p string, _ int, cut func()) error {
		if strings.HasPrefix(p, "/"+remotePartPrefix) {
			cut()
		}
		return nil
	})
	if err := replaceRemoteFile(sc, "/new.bin", strings.NewReader(content), false); err == nil || !strings.Contains(err.Error(), "/"+remotePartPrefix) {
		t.Errorf("a cut connection, new file: %v", err)
	}
}

// Leftovers of a broken connection go away when WRM writes into the folder a day later.
func TestV1454ReviewOldPartsAreRemoved(t *testing.T) {
	sc := v1454LocalSFTP(t)
	dir := t.TempDir()
	long := time.Now().Add(-25 * time.Hour)
	stay := map[string]bool{".wrm-part-AbCd_-12": false, ".wrm-transfer-AbCd_-12": false, ".wrm-part-AbCd_-13": true,
		".wrm-old-AbCd_-12": true, ".wrm-part-notes.txt": true, "report.txt": true}
	for name := range stay {
		v1454Write(t, filepath.Join(dir, name), "x")
		if name != ".wrm-part-AbCd_-13" { // still being written
			os.Chtimes(filepath.Join(dir, name), long, long)
		}
	}
	os.Symlink("report.txt", filepath.Join(dir, ".wrm-part-AbCd_-14"))
	stay[".wrm-part-AbCd_-14"] = true
	for range 2 {
		if err := replaceRemoteFile(sc, filepath.Join(dir, "new.txt"), strings.NewReader("new"), false); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range stay {
		if _, err := os.Lstat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: there %v, want %v", name, err == nil, want)
		}
	}
}

// One folder inside another without an end.
func TestV1454ReviewEndlessNesting(t *testing.T) {
	h := sftp.InMemHandler()
	var listed atomic.Int64
	tree := v1454Tree{stat: func(string) (os.FileMode, bool) { return os.ModeDir | 0o755, true }, list: func(string) v1454Entries {
		if listed.Add(1) > 5000 {
			t.Error("no end")
			return nil
		}
		return v1454Entries{v1454Entry{name: "d", mode: os.ModeDir | 0o755}}
	}}
	h.FileList = tree
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54r-nest", false)
	conn := u.addConnection("f54r-nest", v1454SSHServer(t, h))
	good := u.addConnection("f54r-nest-good", startTestSSHServer(t))
	if d := u.v1454Copy(conn, good, t.TempDir(), "overwrite", "/data"); d.Failed != 1 || !strings.Contains(strings.Join(d.ErrorList, " "), "too deeply") {
		t.Errorf("copy: %+v", d)
	}
	if n := u.v1454ZIP(conn, "/data"); len(n) > 1 {
		t.Errorf("zip: %d names", len(n))
	}
	endless := v1454SFTP(t, func(c io.ReadWriteCloser) { sftp.NewRequestServer(c, h).Serve() })
	if _, err := removeRemotePath(endless, "/data"); err == nil || !strings.Contains(err.Error(), "too deeply") {
		t.Errorf("delete: %v", err)
	}
	sc := v1454LocalSFTP(t)
	if _, err := readRemoteDir(sc, "/"+strings.Repeat("x/", 300)+strings.Repeat("y", remotePathMax)); err == nil || !strings.Contains(err.Error(), "too deeply") {
		t.Errorf("a path that is too long: %v", err)
	}
}

func TestV1454ReviewStorageTypeList(t *testing.T) {
	for ct, want := range map[string]bool{"video/mp4": true, "audio/mpeg": true, "video/x-matroska;codecs=avc1": true, "video/vnd.dlna.mpeg-tts": true, "image/png": true,
		"video/a,text/html": false, "audio/x, text/html;charset=utf-8": false, "video/": false, "video/a b": false, "image/png,text/html": false} {
		h := http.Header{}
		storageObjectHeaders(h, ct, "k", true)
		if shown := strings.HasPrefix(h.Get("Content-Disposition"), "inline"); shown != want {
			t.Errorf("%q: %s %s", ct, h.Get("Content-Type"), h.Get("Content-Disposition"))
		}
	}
}

// Docker Desktop starts after WRM: the update waits for it instead of giving up.
func TestV1454ReviewGuacdUpdateWaitsForDocker(t *testing.T) {
	stubGuacd(t)
	retry := guacdDockerRetry
	guacdDockerRetry = time.Millisecond
	t.Cleanup(func() { guacdDockerRetry = retry })
	d := &v1454Docker{list: map[string]*v1454Container{guacdManagedContainer: {"guacamole/guacd:1.5.5", guacdManagedLabel, true}}}
	guacdReady = d.ready
	calls := 0
	guacdDockerCommand = func(ctx context.Context, args ...string) ([]byte, error) {
		if calls++; calls <= 5 {
			return []byte("Cannot connect to the Docker daemon"), errors.New("exit status 1")
		}
		return d.command(ctx, args...)
	}
	guacdUpdateLoop()
	if got, want := d.state(), "wrm-guacd "+guacdManagedImage+" true"; got != want {
		t.Errorf("containers: %s, want %s", got, want)
	}
	// Docker answers that there is no container: nothing to wait for.
	d.list = map[string]*v1454Container{}
	calls = 5
	guacdUpdateLoop()
	if calls != 6 {
		t.Errorf("%d Docker calls without a container, want 1", calls-5)
	}
}

// The command line is another process than WRM: it asks the container itself who is working.
func TestV1454ReviewSetupGuacdKeepsOpenDesktops(t *testing.T) {
	stubGuacd(t)
	const old = "guacamole/guacd:1.5.5"
	d := &v1454Docker{list: map[string]*v1454Container{guacdManagedContainer: {old, guacdManagedLabel, true}}}
	guacdReady = d.ready
	top, topErr := "", error(nil)
	guacdDockerCommand = func(ctx context.Context, args ...string) ([]byte, error) {
		if args[0] == "top" {
			return []byte(top), topErr
		}
		return d.command(ctx, args...)
	}
	const idle = "PID   COMMAND\n100   /bin/sh -c /opt/guacamole/sbin/guacd -b 0.0.0.0 -f\n101   /opt/guacamole/sbin/guacd -b 0.0.0.0 -f\n102   nc -z 127.0.0.1 4822\n"
	run := func(force bool, code int, image, say string) {
		t.Helper()
		var out bytes.Buffer
		if got := runSetupGuacd(&out, force); got != code || !strings.Contains(out.String(), say) {
			t.Errorf("exit %d, want %d: %s", got, code, out.String())
		}
		if got, want := d.state(), "wrm-guacd "+image+" true"; got != want {
			t.Errorf("containers: %s, want %s", got, want)
		}
	}
	top = idle + "103   /opt/guacamole/sbin/guacd -b 0.0.0.0 -f\n"
	run(false, 1, old, "-force")
	run(true, 0, guacdManagedImage, "was updated")
	d.list = map[string]*v1454Container{guacdManagedContainer: {old, guacdManagedLabel, true}}
	top, topErr = "Error response from daemon", errors.New("exit status 1")
	run(false, 1, old, "cannot find out")
	top, topErr = idle, nil
	run(false, 0, guacdManagedImage, "was updated")
}

// docker-compose.yml: guacd listens for WRM only, and its health check leaves the files of a
// session alone that is still in use. The test prints the folders it would remove.
func TestV1454ReviewComposeGuacd(t *testing.T) {
	b, err := os.ReadFile("../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Services map[string]struct {
			Command     []string `yaml:"command"`
			NetworkMode string   `yaml:"network_mode"`
			Healthcheck struct {
				Test []string `yaml:"test"`
			} `yaml:"healthcheck"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	g := file.Services["guacd"]
	if g.NetworkMode != "service:wrm" || strings.Join(g.Command, " ") != "-b 127.0.0.1" || len(g.Healthcheck.Test) != 2 {
		t.Fatalf("guacd: %+v", g)
	}
	sh, err := exec.LookPath("sh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no sh")
	}
	tmp := t.TempDir()
	at := func(days int, p ...string) {
		t.Helper()
		when := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(filepath.Join(append([]string{tmp}, p...)...), when, when); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"wrm-drive-left", "wrm-drive-long session", "wrm-drive-idle", "other"} {
		v1454Write(t, filepath.Join(tmp, d, "sub", "a.txt"), "x")
		at(9, d, "sub", "a.txt")
		at(9, d, "sub")
		at(9, d)
	}
	at(1, "wrm-drive-long session", "sub", "a.txt") // open for 9 days, used yesterday
	at(6, "wrm-drive-idle", "sub")
	script := strings.NewReplacer("$$", "$", "/tmp/", tmp+"/", "nc -z 127.0.0.1 4822", "true", "rm -rf", "echo").Replace(g.Healthcheck.Test[1])
	if strings.Contains(script, "rm ") || strings.Count(script, "echo") != 1 {
		t.Fatalf("not run, it could delete something:\n%s", script)
	}
	out, err := exec.Command(sh, "-c", script).CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != filepath.Join(tmp, "wrm-drive-left") {
		t.Errorf("folders to remove: %s (%v)", got, err)
	}
}

// The page of an addon panel is sandboxed: the browser asks for its style sheets, scripts and
// pictures without the cookie and as another site. They come from an address with a token.
func TestV1454ReviewAddonPanelFiles(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f54r-panel", true)
	files := map[string]string{"panel.html": `<link rel="stylesheet" href="css/a.css"><script src="a.mjs" type="module"></script>`,
		"css/a.css": "p{}", "a.mjs": "1", "a.svg": "<svg/>", "theme.css": ":root{}"}
	for _, id := range []string{"f54r.one", "f54r.two"} {
		files["addon.json"] = addonDemoManifest(id)
		if r := addonPost(admin, "/api/addons/install", addonZip(t, files)); r.Code != 200 {
			t.Fatal(r.Raw)
		}
		defer addonRemoveCore(admin.userID, id)
		addonReq(admin, "POST", "/api/addons/"+id+"/enable", "")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u, origin string, cookies []*http.Cookie) *http.Response {
		t.Helper()
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	cookies := []*http.Cookie{admin.cookie}
	r := get(srv.URL+"/api/addons/f54r.one/asset/panel.html?instance=7", "", cookies)
	page, err := r.Location()
	if r.StatusCode != http.StatusFound || err != nil || !strings.HasPrefix(page.Path, addonPanelPath) || page.RawQuery != "instance=7" {
		t.Fatalf("panel: %d %v", r.StatusCode, page)
	}
	page.RawQuery = ""
	at := func(rel string) string { u, _ := page.Parse(rel); return u.String() }
	head := func(r *http.Response, k string) string { return r.Header.Get(k) }
	if r = get(page.String(), "", nil); r.StatusCode != 200 || !strings.HasPrefix(head(r, "Content-Security-Policy"), "sandbox") || head(r, "X-Frame-Options") != "SAMEORIGIN" {
		t.Errorf("page: %d %v", r.StatusCode, r.Header)
	}
	for _, rel := range []string{"css/a.css", "a.mjs", "a.svg"} {
		r = get(at(rel), "null", nil)
		if r.StatusCode != 200 || head(r, "Cross-Origin-Resource-Policy") != "cross-origin" || head(r, "Access-Control-Allow-Origin") != "null" || !strings.HasPrefix(head(r, "Content-Security-Policy"), "sandbox") {
			t.Errorf("%s: %d %v", rel, r.StatusCode, r.Header)
		}
	}
	// Other sites get no permission to read, even with the address.
	if r = get(at("a.mjs"), "https://example.com", nil); head(r, "Access-Control-Allow-Origin") != "" || head(r, "Access-Control-Allow-Credentials") != "" {
		t.Errorf("another site may read: %v", r.Header)
	}
	// Without the token nothing changes: the cookie is needed, and only WRM's pages may load it.
	if r = get(srv.URL+"/api/addons/f54r.one/asset/a.mjs", "null", nil); r.StatusCode != 401 {
		t.Errorf("without a cookie: %d", r.StatusCode)
	}
	if r = get(srv.URL+"/api/addons/f54r.one/asset/a.mjs", "", cookies); r.StatusCode != 200 || head(r, "Cross-Origin-Resource-Policy") != "same-origin" {
		t.Errorf("for WRM's own pages: %d %v", r.StatusCode, r.Header)
	}
	// The token is for one addon, user and session.
	p := page.String()
	token := strings.Split(strings.TrimPrefix(page.Path, addonPanelPath), "/")[0]
	part := strings.SplitN(token, ".", 3)
	// Only the token changes: an id such as 127 is part of the address of the test server too.
	other := func(user, session, sign string) string {
		return strings.Replace(p, "/"+token+"/", "/"+user+"."+session+"."+sign+"/", 1)
	}
	for name, u := range map[string]string{
		"another addon":    strings.Replace(p, "/f54r.one/", "/f54r.two/", 1),
		"a personal addon": strings.Replace(p, "/f54r.one/", "/~f54r.one/", 1),
		"another user":     other("1"+part[0], part[1], part[2]),
		"another session":  other(part[0], "1"+part[1], part[2]),
		"no signature":     other(part[0], part[1], ""),
		"no token":         srv.URL + addonPanelPath,
		"no file":          strings.Split(p, "/panel.html")[0],
	} {
		if r = get(u, "", nil); r.StatusCode == 200 {
			t.Errorf("%s: %d", name, r.StatusCode)
		}
	}
	lock := getSetting("screen_lock_mode")
	setSetting("screen_lock_mode", "server")
	t.Cleanup(func() { setSetting("screen_lock_mode", lock) })
	db.Exec(`UPDATE auth_sessions SET locked_at=? WHERE id=?`, nowRFC(), part[1])
	if r = get(at("a.mjs"), "", nil); screenLockMode() == "server" && r.StatusCode != 401 {
		t.Errorf("locked screen: %d", r.StatusCode)
	}
	db.Exec(`UPDATE auth_sessions SET locked_at='' WHERE id=?`, part[1])
	addonReq(admin, "POST", "/api/addons/f54r.one/disable", "")
	if r = get(at("a.mjs"), "", nil); r.StatusCode != 404 {
		t.Errorf("disabled addon: %d", r.StatusCode)
	}
	addonReq(admin, "POST", "/api/addons/f54r.one/enable", "")
	if r = get(at("a.mjs"), "", nil); r.StatusCode != 200 {
		t.Errorf("enabled again: %d", r.StatusCode)
	}
	addonReq(admin, "POST", "/api/auth/logout", "")
	if r = get(at("a.mjs"), "", nil); r.StatusCode != 401 {
		t.Errorf("after signing out: %d", r.StatusCode)
	}
}

// "<id>.old" is the id of another addon, not a place for temporary files.
func TestV1454ReviewAddonNamedOld(t *testing.T) {
	admin := newTestUser(t, newTestServer(t), "f54r-old", true)
	install := func(id string) {
		t.Helper()
		if r := addonPost(admin, "/api/addons/install", addonV2Zip(t, id, "1.0.0", "")); r.Code != 200 {
			t.Fatal(r.Raw)
		}
	}
	draft := func(id string) {
		t.Helper()
		if _, err := addonDraftSave(context.Background(), id, map[string]string{"addon.json": addonV2Manifest(id, "1.0.0", ""), "panel.html": addonV2Panel, "ocean.css": ":root{}"}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"f54r.x.old", "f54r.x", "f54r.x"} { // the last one is an update
		install(id)
		draft(id)
	}
	for _, id := range []string{"f54r.x.old", "f54r.x"} {
		defer addonRemoveCore(admin.userID, id)
		defer addonDraftRemove(id)
		for _, dir := range []string{addonDir(id), addonDraftDir(id)} {
			if _, err := os.Stat(filepath.Join(dir, "addon.json")); err != nil {
				t.Errorf("the files of %s are gone: %v", id, err)
			}
			if _, err := os.Stat(addonScratchDir(dir)); err == nil || addonIDPattern.MatchString(filepath.Base(addonScratchDir(dir))) {
				t.Errorf("scratch folder %s", addonScratchDir(dir))
			}
		}
	}
}

func TestV1454ReviewPostureRDPCertificates(t *testing.T) {
	u := newTestUser(t, newTestServer(t), "f54r-posture", true)
	level := getSetting("security_level")
	t.Cleanup(func() { setSetting("security_level", level) })
	check := func(l string) postureCheck {
		t.Helper()
		setSetting("security_level", l)
		req := httptest.NewRequest("GET", "/api/admin/security", nil)
		for _, c := range securityPosture(req)["checks"].([]postureCheck) {
			if c.ID == "rdp_any_cert" {
				return c
			}
		}
		t.Fatalf("no item at %s", l)
		return postureCheck{}
	}
	before := check("business").Count
	id := v1454RDPConn(t, u, "rdp.example.com", map[string]string{"ignore_cert": "false"})
	if n := check("business").Count; n != before {
		t.Errorf("a checked connection counts: %d, before %d", n, before)
	}
	for i, opts := range []string{"", `{"ignore_cert":"true"}`, `{"ignore_cert":"false","security":"rdp"}`} {
		db.Exec(`UPDATE connections SET options=? WHERE id=?`, opts, id)
		for l, want := range map[string]string{"home": "info", "business": "warn", "enterprise": "warn"} {
			if c := check(l); c.Count != before+1 || c.Status != want {
				t.Errorf("options %d at %s: %+v, want %d and %s", i, l, c, before+1, want)
			}
		}
	}
	db.Exec(`UPDATE connections SET options='{"ignore_cert":"false"}' WHERE id=?`, id)
	if c := check("business"); before == 0 && c.Status != "ok" {
		t.Errorf("nothing to report: %+v", c)
	}
}
