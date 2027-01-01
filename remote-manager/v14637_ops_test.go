package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A reset request can be used for 24 hours after it was filed, and for 24 hours after its approval.
func TestV14637ResetRequestExpires(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14637-admin", true)
	setSetting("cli_password_reset", "confirm")
	t.Cleanup(func() { setSetting("cli_password_reset", "alert") })
	ago := func(d time.Duration) string { return time.Now().UTC().Add(-d).Format(time.RFC3339) }
	for i, c := range []struct {
		status, created, decided string
		works                    bool
	}{
		{"pending", ago(23 * time.Hour), "", true},
		{"pending", ago(25 * time.Hour), "", false},
		{"approved", ago(40 * time.Hour), ago(23 * time.Hour), true},
		{"approved", ago(40 * time.Hour), ago(25 * time.Hour), false},
		{"approved", ago(90 * 24 * time.Hour), "", false},
	} {
		name := "v14637-reset-" + strconv.Itoa(i)
		newTestUser(t, srv, name, false)
		res, err := db.Exec(`INSERT INTO cli_reset_requests (username, reset_2fa, host, created_at, decided_at, status) VALUES (?,1,'h',?,?,?)`, name, c.created, c.decided, c.status)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		before := cliHash(name)
		out, err := quietCLI(t, func() error { return resetPasswordCLIWith(name, true, "") })
		if err != nil || (cliHash(name) != before) != c.works {
			t.Errorf("%+v: reset=%v, %v %q", c, cliHash(name) != before, err, out)
		}
		var status string
		db.QueryRow(`SELECT status FROM cli_reset_requests WHERE id=?`, id).Scan(&status)
		if want := map[bool]string{true: "done", false: "expired"}[c.works]; status != want {
			t.Errorf("%+v: the request is %s", c, status)
		}
		if !c.works && !strings.Contains(out, "was filed") {
			t.Errorf("%+v: no new request: %q", c, out)
		}
		// used once: the next run files or waits for another request
		before = cliHash(name)
		if out, _ := quietCLI(t, func() error { return resetPasswordCLIWith(name, true, "") }); cliHash(name) != before {
			t.Errorf("%+v: used twice: %q", c, out)
		}
	}
	res, err := db.Exec(`INSERT INTO cli_reset_requests (username, host, created_at) VALUES ('v14637-reset-0','h',?)`, ago(25*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if code := admin.jsonDo("POST", "/api/admin/cli-resets/"+itoa64(id)+"/approve", nil, nil); code != 409 {
		t.Errorf("an expired request was approved: %d", code)
	}
}

// Several runs of the command at the same time use one approval once.
func TestV14637ApprovalIsUsedOnce(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v14637-once", false)
	now := time.Now().UTC().Format(time.RFC3339)
	polExec(t, `INSERT INTO cli_reset_requests (username, host, created_at, decided_at, status) VALUES ('v14637-once','h',?,?,'approved')`, now, now)
	row, err := loadUser("id=?", u.userID)
	if err != nil {
		t.Fatal(err)
	}
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _, _ := cliResetConfirmed(row, false, "", "h"); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 1 {
		t.Errorf("one approval allowed %d resets", allowed.Load())
	}
}

func TestV14637ClientIPIsAnAddress(t *testing.T) {
	withTrustedProxies(t, "", true)
	for _, c := range []struct{ real, forwarded, want string }{
		{"203.0.113.7", "", "203.0.113.7"},
		{"203.0.113.7:5000", "", "203.0.113.7"},
		{"2001:DB8::1", "", "2001:db8::1"},
		{"", "198.51.100.1, 203.0.113.8", "203.0.113.8"},
		{"", "203.0.113.9", "203.0.113.9"},
		{`=cmd|'/c calc'!A0`, "", "192.0.2.1"},
		{"", `203.0.113.8, =1+1`, "192.0.2.1"},
		{"", "", "192.0.2.1"},
	} {
		r := httptest.NewRequest("POST", "/api/login", nil) // from 192.0.2.1
		r.Header.Set("X-Real-IP", c.real)
		r.Header.Set("X-Forwarded-For", c.forwarded)
		if got := clientIP(r); got != c.want {
			t.Errorf("X-Real-IP %q, X-Forwarded-For %q: %q, want %q", c.real, c.forwarded, got, c.want)
		}
	}
}

// Rows from before the address was checked stay harmless in the exports.
func TestV14637CSVAddressCells(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v14637-csv", true)
	const bad = `=1+1+"v14637"`
	r := httptest.NewRequest("POST", "/api/login", nil)
	r.RemoteAddr = bad
	auditLogAs(r, 0, "x", "auth.login_failed", "v14637-csv-row", nil)
	waitUntil(t, "the audit entry", func() bool {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE target='v14637-csv-row' AND ip=?`, bad).Scan(&n)
		return n == 1
	})
	polExec(t, `INSERT INTO file_transfers (ts, username, client_ip, direction, src_path) VALUES (?,'x',?,'upload','v14637-csv-row')`, nowRFC(), bad)
	for _, path := range []string{"/api/admin/audit?format=csv", "/api/admin/transfers?format=csv"} {
		resp := admin.do("GET", path, nil, "")
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		line := ""
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, "v14637-csv-row") {
				line = l
			}
		}
		if !strings.Contains(line, `"'=1+1`) {
			t.Errorf("%s (%d): %q", path, resp.StatusCode, line)
		}
	}
}

// ─── recordings ───

func v14637Gzip(s string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	io.WriteString(z, s)
	z.Close()
	return b.Bytes()
}

func TestV14637ChangedLocalRecordingIsRefused(t *testing.T) {
	e := newFileEnv(t, "v14637-local")
	r := e.record("what happened")
	e.wantPlays("the recording as it was made", r)
	if err := os.WriteFile(r.local(), v14637Gzip("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?download=1"} {
		resp := e.admin.do("GET", "/api/recordings/"+itoa64(r.session)+"/cast"+q, nil, "")
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 500 || !strings.Contains(string(b), "damaged") || strings.Contains(string(b), "something else") {
			t.Errorf("changed recording%s: %d %s", q, resp.StatusCode, b)
		}
	}
	waitUntil(t, "the audit entries", func() bool {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='recording.integrity_failed' AND session_id=?`, r.session).Scan(&n)
		return n == 2
	})
	if err := os.WriteFile(r.local(), r.file, 0o600); err != nil {
		t.Fatal(err)
	}
	e.wantPlays("the original again", r)
}

// A recording that a crash cut off plays, without a checksum and with the one of the part.
func TestV14637CutOffRecordingPlays(t *testing.T) {
	e := newFileEnv(t, "v14637-cut")
	r := e.record("")
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	io.WriteString(z, "until the crash")
	z.Flush() // and never closed
	if err := os.WriteFile(r.local(), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sum := range []string{"", sha256Hex(b.String())} {
		f, err := openRecording(context.Background(), r.rel, sum)
		if err != nil {
			t.Fatalf("checksum %q: %v", sum, err)
		}
		got, _ := io.ReadAll(f)
		f.Close()
		if !bytes.Equal(got, b.Bytes()) {
			t.Errorf("checksum %q: %d bytes", sum, len(got))
		}
	}
}

// A large recording is read once to check it; a file that changed since is checked again.
func TestV14637LargeRecordingIsCheckedOnce(t *testing.T) {
	e := newFileEnv(t, "v14637-large")
	r := e.record("")
	data := make([]byte, fileCheckFirst+1000)
	rand.New(rand.NewSource(1)).Read(data)
	write := func() {
		t.Helper()
		if err := os.WriteFile(r.local(), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	sum := sha256Hex(string(data))
	remembered := func() bool {
		checkedRecordings.Lock()
		defer checkedRecordings.Unlock()
		return checkedRecordings.m[r.local()+"\n"+sum] != nil
	}
	for i := 0; i < 2; i++ {
		f, err := openRecording(context.Background(), r.rel, sum)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(f)
		f.Close()
		if !bytes.Equal(got, data) || !remembered() {
			t.Fatalf("round %d: %d bytes, remembered %v", i, len(got), remembered())
		}
	}
	data[len(data)/2] ^= 1
	write()
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(r.local(), later, later); err != nil {
		t.Fatal(err)
	}
	_, err := openRecording(context.Background(), r.rel, sum)
	if d := (*fileDamagedError)(nil); !errors.As(err, &d) {
		t.Errorf("a changed large recording: %v", err)
	}
}

func TestV14637RecordingAtNodeIsChecked(t *testing.T) {
	e := newFileEnv(t, "v14637-node")
	n := newLiveNodes(t, true)
	n.home(e.admin.userID, "here")
	r := e.record("recorded elsewhere")
	polExec(t, `UPDATE terminal_sessions SET node='there' WHERE id=?`, r.session)
	sum := sha256Hex(string(r.file))
	get := func(sha string) (string, error) {
		resp, err := n.here.nodeOpen(context.Background(), "there", streamRecording, recordingAsk{r.rel, sha}, false)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}
	for _, sha := range []string{sum, ""} { // an older node sends no checksum
		if got, err := get(sha); err != nil || got != string(r.file) {
			t.Errorf("checksum %q: %d bytes, %v", sha, len(got), err)
		}
	}
	if err := os.WriteFile(r.local(), v14637Gzip("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := get(sum)
	if no := (*nodeAnswer)(nil); !errors.As(err, &no) || no.status != http.StatusUnprocessableEntity {
		t.Errorf("a node sends a changed recording: %v", err)
	}
	// and the node that asked passes that on
	_, err = openRecordingAtNode(context.Background(), r.rel, sum)
	if d := (*fileDamagedError)(nil); !errors.As(err, &d) {
		t.Errorf("the asking node: %v", err)
	}
}

// The checksum is the one of the bytes that are in the file, also when the disk was full.
func TestV14637ChecksumOfAShortWrite(t *testing.T) {
	var file bytes.Buffer
	hw := newHashingWriter(v14637Short{&file})
	if n, err := hw.Write([]byte("0123456789")); n != 4 || err == nil {
		t.Fatal(n, err)
	}
	if hw.Sum() != sha256Hex(file.String()) {
		t.Error("the checksum is not the one of the file")
	}
}

type v14637Short struct{ w io.Writer }

func (s v14637Short) Write(p []byte) (int, error) {
	n, _ := s.w.Write(p[:4])
	return n, errors.New("no space left on device")
}

// The owner of a session sees their own entries of it, not who watched it and from where.
func TestV14637SessionEventsOfOthers(t *testing.T) {
	e := newFileEnv(t, "v14637-events")
	owner := newTestUser(t, e.admin.srv, "v14637-sess", false)
	auditor := newTestUser(t, e.admin.srv, "v14637-auditor", false)
	polExec(t, `UPDATE users SET role='auditor' WHERE id=?`, auditor.userID)
	r := e.record("x")
	polExec(t, `UPDATE terminal_sessions SET user_id=? WHERE id=?`, owner.userID, r.session)
	path := "/api/recordings/" + itoa64(r.session)
	e.wantPlays("for the administrator", r)
	owner.do("GET", path+"/cast", nil, "").Body.Close()
	var n int
	waitUntil(t, "the audit entries", func() bool {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE session_id=?`, r.session).Scan(&n)
		return n == 2
	})
	for _, c := range []struct {
		who  *testClient
		want int
	}{{owner, 1}, {e.admin, 2}, {auditor, 2}} {
		var v struct {
			Events []auditEntry `json:"events"`
		}
		if code := c.who.jsonDo("GET", path, nil, &v); code != 200 || len(v.Events) != c.want {
			t.Errorf("user %d: %d, %d entries, want %d", c.who.userID, code, len(v.Events), c.want)
		}
		for _, ev := range v.Events {
			if c.who == owner && intOr0(ev.UserID) != owner.userID {
				t.Errorf("the owner sees %+v", ev)
			}
		}
	}
}
