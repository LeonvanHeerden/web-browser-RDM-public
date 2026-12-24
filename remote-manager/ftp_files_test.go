package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http/httptest"
	"path"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jlaffaye/ftp"
)

// memFTP is an FTP server that keeps its files in memory and can fail in the ways that matter.
type memFTP struct {
	addr string

	mu       sync.Mutex
	files    map[string]string
	noSize   bool // SIZE is unknown
	noList   bool // LIST is refused
	foldCase bool // names ignore case, as on Windows
	breakAt  int  // so many uploads end with a broken connection after a part
	only426  bool // of these, only the data connection breaks
	denySize bool // SIZE is not allowed, as vsftpd says it
	full     int  // no room for uploads above this size
	stored   int
	lists    int
	idle     time.Duration // a control connection that says nothing for so long is closed
	dropBox  bool          // files can be delivered, but not seen, read or replaced
	maxConns int           // more connections at a time are refused
	conns    int
}

func (m *memFTP) find(p string) (string, bool) {
	for name := range m.files {
		if name == p || m.foldCase && strings.EqualFold(name, p) {
			return name, true
		}
	}
	return "", false
}

func (m *memFTP) get(p string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.files[p]
}

func startMemFTP(t *testing.T, files map[string]string) *memFTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	m := &memFTP{addr: ln.Addr().String(), files: files}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go m.serve(c)
		}
	}()
	return m
}

func (m *memFTP) serve(c net.Conn) {
	defer c.Close()
	rd := bufio.NewReader(c)
	say := func(f string, a ...any) { fmt.Fprintf(c, f+"\r\n", a...) }
	m.mu.Lock()
	m.conns++
	tooMany := m.maxConns > 0 && m.conns > m.maxConns
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.conns--
		m.mu.Unlock()
	}()
	if tooMany {
		say("421 too many connections")
		return
	}
	say("220 memory")
	var data net.Listener
	var from string
	transfer := func(fn func(net.Conn)) {
		say("150 go")
		if dc, err := data.Accept(); err == nil {
			fn(dc)
			dc.Close()
		}
		data.Close()
	}
	for {
		m.mu.Lock()
		idle := m.idle
		m.mu.Unlock()
		if idle > 0 {
			c.SetReadDeadline(time.Now().Add(idle))
		}
		line, err := rd.ReadString('\n')
		if err != nil {
			say("421 timeout")
			return
		}
		cmd, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
		m.mu.Lock()
		name, there := m.find(arg)
		noSize, noList, dropBox := m.noSize, m.noList, m.dropBox
		m.mu.Unlock()
		switch strings.ToUpper(cmd) {
		case "USER":
			say("331 password")
		case "PASS":
			say("230 in")
		case "FEAT":
			say("211 End")
		case "EPSV":
			data, _ = net.Listen("tcp", "127.0.0.1:0")
			say("229 (|||%d|)", data.Addr().(*net.TCPAddr).Port)
		case "SIZE":
			switch {
			case noSize:
				say("502 not implemented")
			case m.denySize:
				say("550 Permission denied.")
			case !there || dropBox:
				say("550 no such file")
			default:
				say("213 %d", len(m.get(name)))
			}
		case "LIST":
			if noList {
				say("502 not implemented")
				continue
			}
			if dropBox {
				say("550 permission denied")
				continue
			}
			m.mu.Lock()
			m.lists++
			m.mu.Unlock()
			transfer(func(dc net.Conn) {
				m.mu.Lock()
				defer m.mu.Unlock()
				for p, content := range m.files {
					if path.Dir(p) == path.Clean("/"+arg) {
						kind := "-rw-r--r--"
						if content == "<dir>" {
							kind = "drwxr-xr-x"
						}
						fmt.Fprintf(dc, "%s    1 0        0        %8d Jan 01 00:00 %s\r\n", kind, len(content), path.Base(p))
					}
				}
			})
			say("226 done")
		case "RETR":
			if !there {
				say("550 no such file")
				continue
			}
			transfer(func(dc net.Conn) { io.WriteString(dc, m.get(name)) })
			say("226 done")
		case "STOR":
			if dropBox && there {
				say("550 overwrite permission denied")
				continue
			}
			if strings.HasPrefix(arg, "/readonly/") {
				say("553 permission denied")
				continue
			}
			m.mu.Lock()
			m.files[arg] = "" // like a real one
			m.stored++
			broken := m.breakAt > 0
			if broken {
				m.breakAt--
			}
			room := m.full
			m.mu.Unlock()
			var got []byte
			transfer(func(dc net.Conn) {
				if broken {
					got, _ = io.ReadAll(io.LimitReader(dc, 3))
					return
				}
				got, _ = io.ReadAll(dc)
			})
			tooBig := room > 0 && len(got) > room
			if tooBig {
				got = got[:room]
			}
			m.mu.Lock()
			m.files[arg] = string(got)
			m.mu.Unlock()
			if broken && m.only426 {
				say("426 Failure reading network stream.")
				continue
			}
			if broken {
				return
			}
			if tooBig {
				say("552 no room")
				continue
			}
			say("226 stored")
		case "DELE":
			m.mu.Lock()
			delete(m.files, name)
			m.mu.Unlock()
			say("250 gone")
		case "RNFR":
			if from = name; !there {
				say("550 no such file")
				continue
			}
			say("350 and then?")
		case "RNTO": // like vsftpd and ProFTPD: another file with that name is replaced
			m.mu.Lock()
			content := m.files[from]
			delete(m.files, from)
			m.files[arg] = content
			m.mu.Unlock()
			say("250 renamed")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("200 ok")
		}
	}
}

// ftpClient is a user with one FTP connection.
type ftpClient struct {
	*testClient
	id int
}

func newFTPClient(t *testing.T, name string, m *memFTP) *ftpClient {
	t.Helper()
	srv := httptest.NewServer(newRouter())
	t.Cleanup(srv.Close)
	u := newTestUser(t, srv, name, false)
	var cv connView
	if code := u.jsonDo("POST", "/api/connections", map[string]interface{}{"name": name, "protocol": "FTP", "host": m.addr,
		"username": "anon", "password": "x", "auth_method": "PASSWORD"}, &cv); code != 201 {
		t.Fatalf("create the connection: %d", code)
	}
	return &ftpClient{u, cv.ID}
}

// upload sends the files with the same content; slow, when set, is the pause between two pieces.
func (u *ftpClient) upload(dir string, names []string, content string, overwrite bool, slow time.Duration) (int, string) {
	u.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("path", dir)
	if overwrite {
		mw.WriteField("overwrite", "true")
	}
	for _, name := range names {
		fw, _ := mw.CreateFormFile("file", name)
		io.WriteString(fw, content)
	}
	mw.Close()
	var from io.Reader = &body
	if slow > 0 {
		from = readerFunc(func(p []byte) (int, error) {
			time.Sleep(slow)
			return body.Read(p[:min(len(p), 1024)])
		})
	}
	resp := u.do("POST", "/api/remote/upload?id="+strconv.Itoa(u.id)+"&path="+dir, from, mw.FormDataContentType())
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (m *memFTP) set(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
}

// Servers that hide what they have, hang up on a quiet connection or allow only one.
func TestFTPWritesOnOddServers(t *testing.T) {
	m := startMemFTP(t, map[string]string{"/w/a.txt": "ORIGINAL"})
	u := newFTPClient(t, "ftp-odd", m)
	big := strings.Repeat("y", 12<<10)

	m.set(func() { m.idle = 300 * time.Millisecond })
	if _, out := u.upload("/w", []string{"a.txt"}, big, true, 50*time.Millisecond); m.get("/w/a.txt") != big || !strings.Contains(out, `"ok"`) {
		t.Errorf("the server hung up while the upload arrived: %d bytes, %s", len(m.get("/w/a.txt")), out)
	}
	m.set(func() { m.idle, m.dropBox, m.files["/w/a.txt"] = 0, true, "FIRST DELIVERY" })
	if _, out := u.upload("/w", []string{"a.txt"}, "SECOND", false, 0); m.get("/w/a.txt") != "FIRST DELIVERY" || !strings.Contains(out, "overwrite permission denied") {
		t.Errorf("a refused second delivery: %q %s", m.get("/w/a.txt"), out)
	}
	if _, out := u.upload("/w", []string{"b.txt"}, "NEW", false, 0); m.get("/w/b.txt") != "NEW" {
		t.Errorf("a new delivery: %s", out)
	}
	m.set(func() { m.dropBox, m.maxConns, m.full = false, 1, 20 })
	if _, out := u.upload("/w", []string{"a.txt"}, big, true, 0); m.get("/w/a.txt") != "FIRST DELIVERY" || !strings.Contains(out, "no room") || !strings.Contains(out, "its content from before") {
		t.Errorf("no room and one connection at a time: %d bytes, %s", len(m.get("/w/a.txt")), out)
	}
	m.set(func() { m.full, m.breakAt = 0, 1 })
	if _, out := u.upload("/w", []string{"a.txt"}, big, true, 0); m.get("/w/a.txt") != big || !strings.Contains(out, `"ok"`) {
		t.Errorf("a broken upload and one connection at a time: %d bytes, %s", len(m.get("/w/a.txt")), out)
	}
	m.set(func() { m.maxConns, m.breakAt, m.only426 = 0, 1, true })
	if _, out := u.upload("/w", []string{"a.txt"}, "SMALL", true, 0); m.get("/w/a.txt") != "SMALL" || !strings.Contains(out, `"ok"`) {
		t.Errorf("only the data connection broke: %q %s", m.get("/w/a.txt"), out)
	}
	m.set(func() { m.denySize = true })
	if code, out := u.upload("/w", []string{"a.txt"}, "x", false, 0); code != 409 || m.get("/w/a.txt") != "SMALL" {
		t.Errorf("a server that refuses SIZE: %d %s", code, out)
	}
	m.set(func() { m.denySize, m.lists = false, 0 })
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("n%d.txt", i))
	}
	if _, out := u.upload("/w", names, "x", false, 0); m.get("/w/n19.txt") != "x" || m.lists != 0 {
		t.Errorf("20 new files read the folder %d times: %s", m.lists, out)
	}
}

func TestFTPWritesProtectTheFile(t *testing.T) {
	m := startMemFTP(t, map[string]string{"/w/a.txt": "ORIGINAL", "/w/b.txt": "OTHER", "/w/sub": "<dir>", "/readonly/r.txt": "READONLY"})
	u := newFTPClient(t, "ftp-writes", m)
	upload := func(dir, name, content string, overwrite bool) (int, string) {
		t.Helper()
		return u.upload(dir, []string{name}, content, overwrite, 0)
	}
	set := m.set

	old := getSetting("max_upload_mb")
	setSetting("max_upload_mb", "1")
	_, out := upload("/w", "a.txt", strings.Repeat("x", 1<<20+1), true)
	if got := m.get("/w/a.txt"); got != "ORIGINAL" {
		t.Errorf("an upload over the limit left %d bytes in the file: %s", len(got), out)
	}
	if _, out = upload("/w", "big.txt", strings.Repeat("x", 1<<20+1), false); m.get("/w/big.txt") != "" || !strings.Contains(out, `"error"`) {
		t.Errorf("a part of a new file stays: %s", out)
	}
	setSetting("max_upload_mb", old)

	if _, out = upload("/w", "a.txt", "NEW CONTENT", true); m.get("/w/a.txt") != "NEW CONTENT" || !strings.Contains(out, `"ok"`) {
		t.Errorf("replace: %q %s", m.get("/w/a.txt"), out)
	}
	set(func() { m.breakAt = 1 })
	if _, out = upload("/w", "a.txt", "AFTER A BREAK", true); m.get("/w/a.txt") != "AFTER A BREAK" || !strings.Contains(out, `"ok"`) {
		t.Errorf("a broken connection: %q %s", m.get("/w/a.txt"), out)
	}
	set(func() { m.full = 20 })
	if _, out = upload("/w", "a.txt", strings.Repeat("y", 30), true); m.get("/w/a.txt") != "AFTER A BREAK" || !strings.Contains(out, "its content from before") {
		t.Errorf("no room on the server: %q %s", m.get("/w/a.txt"), out)
	}
	set(func() { m.full, m.stored = 0, 0 })
	if _, out = upload("/readonly", "r.txt", "x", true); m.get("/readonly/r.txt") != "READONLY" || !strings.Contains(out, "permission denied") || strings.Contains(out, "incomplete") {
		t.Errorf("a refused upload: %s", out)
	}

	// The upload of the browser ends in the middle.
	c, err := loadConnection(u.id)
	if err != nil {
		t.Fatal(err)
	}
	err = withFTP(c, func(fc *ftp.ServerConn) error {
		return storeFTPFile(c, fc, "/w/a.txt", &countingReader{r: io.MultiReader(strings.NewReader("HAL"), readerFunc(func([]byte) (int, error) { return 0, errors.New("aborted") }))}, true)
	})
	if err == nil || m.get("/w/a.txt") != "AFTER A BREAK" {
		t.Errorf("an aborted upload: %q %v", m.get("/w/a.txt"), err)
	}

	rename := func(from, to string) int {
		t.Helper()
		resp := u.do("POST", "/api/remote/rename?id="+strconv.Itoa(u.id)+"&old="+from+"&new="+to, nil, "")
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, noSize := range []bool{false, true} {
		set(func() { m.noSize = noSize })
		if code := rename("/w/a.txt", "/w/b.txt"); code == 200 || m.get("/w/b.txt") != "OTHER" {
			t.Errorf("rename over another file (SIZE %v): %d %q", !noSize, code, m.get("/w/b.txt"))
		}
		if code := rename("/w/a.txt", "/w/sub"); code == 200 {
			t.Errorf("rename over a folder: %d", code)
		}
		if code, out := upload("/w", "b.txt", "x", false); code != 409 || m.get("/w/b.txt") != "OTHER" {
			t.Errorf("upload without overwrite (SIZE %v): %d %s", !noSize, code, out)
		}
	}
	if code := rename("/w/a.txt", "/w/c.txt"); code != 200 || m.get("/w/c.txt") != "AFTER A BREAK" {
		t.Errorf("rename: %d", code)
	}
	set(func() { m.noSize, m.foldCase = false, true })
	if code := rename("/w/c.txt", "/w/C.txt"); code != 200 || m.get("/w/C.txt") != "AFTER A BREAK" {
		t.Errorf("another case of the same name: %d", code)
	}
	set(func() { m.noSize, m.noList = true, true })
	if code, _ := upload("/w", "b.txt", "x", false); code != 409 || m.get("/w/b.txt") != "OTHER" {
		t.Errorf("a server that cannot say whether the file is there: %d", code)
	}
	if code := rename("/w/C.txt", "/w/b.txt"); code == 200 || m.get("/w/b.txt") != "OTHER" {
		t.Errorf("rename without knowing: %d", code)
	}
}
