package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// v14.54.0: deleting, copying and listing files never destroys what it should not touch.

func v1454Write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func v1454Content(t *testing.T, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != want {
		t.Errorf("%s = %.60q (%v), want %.60q", path, b, err, want)
	}
}

// v1454NoParts: no temporary file of a copy was left behind.
func v1454NoParts(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".wrm-") {
			t.Errorf("left behind in %s: %s", dir, e.Name())
		}
	}
}

// The test server serves the real file system of the machine that runs the tests: paths WRM
// must refuse are checked here only, without a server, and nothing is ever deleted outside
// a test's own temporary folder.
func TestV1454FilesPathToDelete(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "/": "", "//": "", "/.": "", "/./": "", ".": "", "./": "", "./.": "", "..": "", "../": "", "/a/..": "", "/a/../": "", "/a/../.": "",
		"/a": "/a", "/a/": "/a", "/a//": "/a", "/a/.": "/a", "/a/./": "/a", "a": "a", "/a/b.": "/a/b.", "/a/...": "/a/...", "/a/.b": "/a/.b",
	} {
		if got := remotePathToDelete(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func (c *testClient) v1454Delete(conn int, path string, dir bool) int {
	if !strings.HasPrefix(path, os.TempDir()+"/") {
		c.t.Fatalf("refusing to delete %s in a test", path)
	}
	return c.jsonDo("DELETE", fmt.Sprintf("/api/remote/delete?id=%d&path=%s&dir=%d", conn, url.QueryEscape(path), boolInt(dir)), nil, nil)
}

func TestV1454FilesDeleteLinkKeepsTarget(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-del", false)
	conn := u.addConnection("f54-del", startTestSSHServer(t))
	root := t.TempDir()
	keep := filepath.Join(root, "target", "sub", "keep.txt")
	v1454Write(t, keep, "precious")

	for _, suffix := range []string{"", "/", "//", "/.", "/./"} {
		link := filepath.Join(root, "link")
		if err := os.Symlink("target", link); err != nil {
			t.Fatal(err)
		}
		if code := u.v1454Delete(conn, link+suffix, true); code != 200 {
			t.Errorf("deleting link%s: %d", suffix, code)
		}
		if _, err := os.Lstat(link); err == nil {
			t.Errorf("link%s was not deleted", suffix)
			os.Remove(link)
		}
		v1454Content(t, keep, "precious")
	}
	// The audit entry tells a link from a folder.
	var detail string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='file.delete' AND user_id=? ORDER BY id DESC LIMIT 1`, u.userID).Scan(&detail)
	if !strings.Contains(detail, `"link":true`) {
		t.Errorf("audit details: %s", detail)
	}

	// A link inside a deleted folder, and a real folder.
	v1454Write(t, filepath.Join(root, "work", "a", "b.txt"), "x")
	os.Symlink(filepath.Join(root, "target"), filepath.Join(root, "work", "a", "in"))
	if code := u.v1454Delete(conn, filepath.Join(root, "work")+"/", true); code != 200 {
		t.Errorf("deleting a folder: %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "work")); err == nil {
		t.Error("the folder is still there")
	}
	v1454Content(t, keep, "precious")
}

type v1454Transfer struct {
	OK, Failed, Skipped int
	ErrorList           []string
}

func (c *testClient) v1454Copy(src, dst int, dest, onConflict string, files ...string) v1454Transfer {
	c.t.Helper()
	body, _ := json.Marshal(map[string]interface{}{"source_conn_id": src, "source_files": files, "dest_conn_id": dst, "dest_path": dest, "on_conflict": onConflict})
	resp := c.do("POST", "/api/remote/transfer", bytes.NewReader(body), "application/json")
	defer resp.Body.Close()
	var done v1454Transfer
	found := false
	for dec := json.NewDecoder(resp.Body); ; {
		var m struct {
			Type string `json:"type"`
			v1454Transfer
		}
		if dec.Decode(&m) != nil {
			break
		}
		if m.Type == "done" {
			done, found = m.v1454Transfer, true
		}
	}
	if !found {
		c.t.Fatal("the copy did not report its end")
	}
	return done
}

func TestV1454FilesCopyOntoItself(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-self", false)
	addr := startTestSSHServer(t)
	a, b := u.addConnection("f54-self-a", addr), u.addConnection("f54-self-b", addr)
	dir := t.TempDir()
	content := strings.Repeat("precious content\n", 200000) // more than one block
	file := filepath.Join(dir, "conf", "same.txt")
	v1454Write(t, file, content)
	v1454Write(t, filepath.Join(dir, "conf", "empty"), "")
	os.Chmod(file, 0o640)

	if d := u.v1454Copy(a, b, filepath.Dir(file), "overwrite", file); d.OK != 1 || d.Failed != 0 {
		t.Errorf("copy onto itself: %+v", d)
	}
	v1454Content(t, file, content)
	// The whole folder onto itself, and through a link to the same folder.
	os.Symlink("conf", filepath.Join(dir, "alias"))
	for _, src := range []string{filepath.Dir(file), filepath.Join(dir, "alias")} {
		if d := u.v1454Copy(a, a, dir, "overwrite", src); d.OK != 2 || d.Failed != 0 {
			t.Errorf("copy %s onto itself: %+v", src, d)
		}
		v1454Content(t, file, content)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o640 {
		t.Errorf("permissions changed to %v", st.Mode())
	}
	v1454NoParts(t, filepath.Dir(file))
}

func TestV1454FilesCopyKeepsFileWithFolderName(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-dirname", false)
	addr := startTestSSHServer(t)
	a, b := u.addConnection("f54-dn-a", addr), u.addConnection("f54-dn-b", addr)
	src, dst := t.TempDir(), t.TempDir()
	v1454Write(t, filepath.Join(src, "conf", "x.txt"), "new")
	v1454Write(t, filepath.Join(src, "deep", "conf", "x.txt"), "new")
	v1454Write(t, filepath.Join(dst, "conf"), "existing file")
	v1454Write(t, filepath.Join(dst, "deep", "conf"), "existing file")
	for _, mode := range []string{"overwrite", "skip", "newer", "abort"} {
		for _, name := range []string{"conf", "deep"} {
			d := u.v1454Copy(a, b, dst, mode, filepath.Join(src, name))
			if d.OK != 0 || d.Failed != 1 || len(d.ErrorList) != 1 || !strings.Contains(d.ErrorList[0], "exists") {
				t.Errorf("%s of %s: %+v", mode, name, d)
			}
		}
		v1454Content(t, filepath.Join(dst, "conf"), "existing file")
		v1454Content(t, filepath.Join(dst, "deep", "conf"), "existing file")
	}
	// The destination folder itself is a file.
	if d := u.v1454Copy(a, b, filepath.Join(dst, "conf"), "overwrite", filepath.Join(src, "conf", "x.txt")); d.Failed != 1 {
		t.Errorf("copy into a file: %+v", d)
	}
	v1454Content(t, filepath.Join(dst, "conf"), "existing file")
	// Without a file in the way the folder is copied; a missing source counts as failed.
	os.Remove(filepath.Join(dst, "conf"))
	if d := u.v1454Copy(a, b, dst, "skip", filepath.Join(src, "conf"), filepath.Join(src, "missing")); d.OK != 1 || d.Failed != 1 {
		t.Errorf("copy: %+v", d)
	}
	v1454Content(t, filepath.Join(dst, "conf", "x.txt"), "new")
}

func (c *testClient) v1454Upload(conn int, dir, query, name, content string) string {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	io.WriteString(fw, content)
	mw.Close()
	resp := c.do("POST", "/api/remote/upload?id="+strconv.Itoa(conn)+"&path="+url.QueryEscape(dir)+query, &body, mw.FormDataContentType())
	defer resp.Body.Close()
	var out struct{ Results []uploadResult }
	json.NewDecoder(resp.Body).Decode(&out)
	if len(out.Results) != 1 {
		c.t.Fatalf("upload: %d %+v", resp.StatusCode, out)
	}
	return out.Results[0].Status
}

func TestV1454FilesUploadKeepsExistingFile(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-up", false)
	conn := u.addConnection("f54-up", startTestSSHServer(t))
	old := getSetting("max_upload_mb")
	setSetting("max_upload_mb", "1")
	t.Cleanup(func() { setSetting("max_upload_mb", old) })
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	v1454Write(t, file, "old")
	os.Chmod(file, 0o600)
	os.Symlink("a.txt", filepath.Join(dir, "link"))
	big := strings.Repeat("x", 2<<20)
	for _, q := range []string{"&overwrite=1", "&overwrite=1&edit=1"} {
		if st := u.v1454Upload(conn, dir, q, "a.txt", big); st != "error" {
			t.Errorf("a too large upload (%s): %s", q, st)
		}
		v1454Content(t, file, "old")
	}
	// A new file that is too large leaves nothing.
	if st := u.v1454Upload(conn, dir, "", "b.txt", big); st != "error" {
		t.Errorf("a too large new file: %s", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err == nil {
		t.Error("a part of the too large file stayed")
	}

	before, _ := os.Stat(file)
	if st := u.v1454Upload(conn, dir, "&overwrite=1&edit=1", "a.txt", "edited"); st != "ok" {
		t.Errorf("save from the editor: %s", st)
	}
	v1454Content(t, file, "edited")
	if after, _ := os.Stat(file); !os.SameFile(before, after) {
		t.Error("the editor replaced the file: a file mounted into a container would be lost there")
	}
	if st := u.v1454Upload(conn, dir, "&overwrite=1", "link", "through the link"); st != "ok" {
		t.Errorf("upload over a link: %s", st)
	}
	v1454Content(t, file, "through the link")
	if st, err := os.Lstat(filepath.Join(dir, "link")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Errorf("permissions changed to %v", st.Mode())
	}
	v1454NoParts(t, dir)
}

// v1454SFTP is a client of an SFTP server in this process.
func v1454SFTP(t *testing.T, serve func(io.ReadWriteCloser)) *sftp.Client {
	t.Helper()
	a, b := net.Pipe()
	go serve(b)
	m := &listMeter{r: a}
	sc, err := sftp.NewClientPipe(m, a)
	if err != nil {
		t.Fatal(err)
	}
	listMeters.Store(sc, m)
	t.Cleanup(func() { a.Close(); b.Close(); listMeters.Delete(sc) })
	return sc
}

func v1454LocalSFTP(t *testing.T) *sftp.Client {
	return v1454SFTP(t, func(c io.ReadWriteCloser) {
		if s, err := sftp.NewServer(c); err == nil {
			s.Serve()
		}
	})
}

func TestV1454FilesInterruptedCopy(t *testing.T) {
	sc := v1454LocalSFTP(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	v1454Write(t, file, "old content")
	stop := errors.New("cancelled")
	// A small file and one that goes through a temporary file.
	for _, size := range []int{4, keepFileMax + 100} {
		err := replaceRemoteFile(sc, file, io.MultiReader(strings.NewReader(strings.Repeat("h", size)), iotest.ErrReader(stop)), false)
		if !errors.Is(err, stop) {
			t.Errorf("error: %v", err)
		}
		v1454Content(t, file, "old content")
		v1454NoParts(t, dir)
	}

	// In place (no access to the folder): longer, shorter and equal content.
	for _, s := range []string{"a much longer content than before", "short", "short"} {
		if err := overwriteRemoteFile(sc, file, strings.NewReader(s)); err != nil {
			t.Error(err)
		}
		v1454Content(t, file, s)
	}
	// A copy onto itself in place changes nothing.
	in, err := sc.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := overwriteRemoteFile(sc, file, in); err != nil {
		t.Error(err)
	}
	in.Close()
	v1454Content(t, file, "short")
	if err := replaceRemoteFile(sc, dir, strings.NewReader("x"), false); err == nil {
		t.Error("a folder was replaced by a file")
	}
}

// v1454NoPosixRename hides posix-rename@openssh.com and can refuse single renames.
type v1454NoPosixRename struct {
	sftp.FileCmder
	refuse func(from string) bool
}

func (c v1454NoPosixRename) Filecmd(r *sftp.Request) error {
	if r.Method == "Rename" && c.refuse(r.Filepath) {
		return sftp.ErrSSHFxPermissionDenied
	}
	return c.FileCmder.Filecmd(r)
}

func TestV1454FilesReplaceWithoutPosixRename(t *testing.T) {
	h := sftp.InMemHandler()
	refuse := false
	h.FileCmd = v1454NoPosixRename{h.FileCmd, func(from string) bool {
		return refuse && strings.HasPrefix(from, "/"+remotePartPrefix)
	}}
	sc := v1454SFTP(t, func(c io.ReadWriteCloser) { sftp.NewRequestServer(c, h).Serve() })
	put := func(s string) error { // the way of a large file
		old, _ := sc.Stat("/a.txt")
		return replaceByPart(sc, "/a.txt", old, strings.NewReader(s))
	}
	check := func(want string) {
		t.Helper()
		f, err := sc.Open("/a.txt")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(f)
		f.Close()
		entries, _ := sc.ReadDir("/")
		if string(b) != want || len(entries) != 1 {
			t.Errorf("content %q, want %q; %d files", b, want, len(entries))
		}
	}
	if err := put("one"); err != nil {
		t.Fatal(err)
	}
	check("one")
	if err := put("two"); err != nil {
		t.Fatal(err)
	}
	check("two")
	refuse = true // the existing file must come back
	if err := put("three"); err == nil {
		t.Error("no error")
	}
	check("two")
}

// v1454Endless is a folder that never ends.
type v1454Endless struct{ sftp.FileLister }

func (v1454Endless) Filelist(*sftp.Request) (sftp.ListerAt, error) { return v1454Endless{}, nil }
func (v1454Endless) ListAt(out []os.FileInfo, _ int64) (int, error) {
	for i := range out {
		out[i] = v1454Info{}
	}
	return len(out), nil
}

type v1454Info struct{ os.FileInfo }

func (v1454Info) Name() string       { return "file-with-a-name" }
func (v1454Info) Size() int64        { return 1 }
func (v1454Info) Mode() os.FileMode  { return 0o644 }
func (v1454Info) ModTime() time.Time { return time.Unix(1, 0) }
func (v1454Info) IsDir() bool        { return false }
func (v1454Info) Sys() any           { return nil }

func TestV1454FilesEndlessFolder(t *testing.T) {
	h := sftp.InMemHandler()
	h.FileList = v1454Endless{}
	sc := v1454SFTP(t, func(c io.ReadWriteCloser) { sftp.NewRequestServer(c, h).Serve() })
	if _, err := readRemoteDirMax(sc, "/", 1<<20); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("endless folder: %v", err)
	}
	// The limit is for one listing, not for the life of the connection, and counts no file
	// content; a client opened by WRM is measured.
	ok := v1454LocalSFTP(t)
	dir := t.TempDir()
	v1454Write(t, filepath.Join(dir, "a.txt"), strings.Repeat("x", 100000))
	for range 50 {
		if e, err := readRemoteDirMax(ok, dir, 1000); err != nil || len(e) != 1 {
			t.Fatalf("normal folder: %d %v", len(e), err)
		}
		f, err := ok.Open(filepath.Join(dir, "a.txt"))
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, f)
		f.Close()
	}
	u := newTestUser(t, newTestServer(t), "f54-list", false)
	c, err := loadConnection(u.addConnection("f54-list", startTestSSHServer(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := withSFTP(c, true, func(sc *sftp.Client) error {
		if _, ok := listMeters.Load(sc); !ok {
			t.Error("the file manager's SFTP client is not measured")
		}
		_, err := readRemoteDir(sc, dir)
		return err
	}); err != nil {
		t.Error(err)
	}
}

func TestV1454FilesZipBackslash(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f54-zip", false)
	conn := u.addConnection("f54-zip", startTestSSHServer(t))
	dir := filepath.Join(t.TempDir(), "data")
	v1454Write(t, filepath.Join(dir, `..\..\evil.txt`), "x")
	resp := u.do("GET", "/api/remote/download-dir?id="+strconv.Itoa(conn)+"&path="+url.QueryEscape(dir), nil, "")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(zr.File) != 1 {
		t.Fatalf("zip: %v", err)
	}
	if n := zr.File[0].Name; n != "data/.._.._evil.txt" {
		t.Errorf("name in the ZIP: %q", n)
	}
}

// v1454ExecClient is a client of an SSH server that answers every command with run.
func v1454ExecClient(t *testing.T, run func(cmd string, out io.Writer)) *ssh.Client {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	db.Exec(`DELETE FROM known_hosts WHERE host=?`, normalizeHostKeyHost(ln.Addr().String()))
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for nch := range chans {
			ch, creqs, err := nch.Accept()
			if err != nil {
				return
			}
			go func() {
				for r := range creqs {
					r.Reply(r.Type == "exec", nil)
					if r.Type == "exec" {
						go func() {
							run(string(r.Payload[4:]), ch)
							ch.SendRequest("exit-status", false, make([]byte, 4))
							ch.Close()
						}()
					}
				}
			}()
		}
	}()
	cl, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{User: "x", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	return cl
}

// A server that answers with more than the one expected line does not fill the memory.
func TestV1454FilesTermCwdAnswerIsLimited(t *testing.T) {
	noise := 0
	cl := v1454ExecClient(t, func(_ string, out io.Writer) {
		io.WriteString(out, strings.Repeat("x", noise)+"\nWRMCWD:/srv/app\n")
	})
	if p, err := terminalCwd(cl); p != "/srv/app" {
		t.Fatalf("normal answer: %q %v", p, err)
	}
	noise = 1 << 20
	if p, err := terminalCwd(cl); err == nil {
		t.Errorf("an answer after 1 MB was kept: %q", p)
	}
	// The same for every script WRM runs on a server.
	if out, err := runRemoteScriptLimit(cl, "true", "", time.Minute, 1000); err == nil || len(out) != 1000 {
		t.Errorf("script: %d bytes, %v", len(out), err)
	}
}

// The ssh and exec packages copy a command's output with io.Copy, which prefers ReadFrom.
func TestV1454FilesOutputLimitsHoldForCopies(t *testing.T) {
	src := func() io.Reader { return struct{ io.Reader }{strings.NewReader(strings.Repeat("x", 1000))} }
	b := &capBuffer{max: 10}
	if n, err := io.Copy(b, src()); n != 1000 || err != nil || b.Len() != 10 || !b.truncated {
		t.Errorf("capBuffer: %d %v, kept %d", n, err, b.Len())
	}
	c := &boundedCLIOutput{max: 10}
	if _, err := io.Copy(c, src()); err == nil || c.Len() > 10 {
		t.Errorf("boundedCLIOutput: %v, kept %d", err, c.Len())
	}
}
