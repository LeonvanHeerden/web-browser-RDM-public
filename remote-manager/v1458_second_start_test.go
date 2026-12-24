package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// v1458Work leaves what a running server has in its database and data directory, and returns a
// function that reads it again.
func v1458Work(t *testing.T, e *v1452Env) (state func() string) {
	t.Helper()
	d, err := sql.Open("sqlite", e.db+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, q := range []string{
		`INSERT INTO ai_sessions (uid, user_id, username, status, started_at) VALUES ('v1458', 1, 'ana', 'active', ?)`,
		`INSERT INTO terminal_sessions (uid, user_id, username, status, started_at) VALUES ('v1458', 1, 'ana', 'active', ?)`,
	} {
		v1452Exec(t, d, q, time.Now().UTC().Format(time.RFC3339))
	}
	work := filepath.Join(e.dir, backupTempPrefix("backup", e.db)+"v1458")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	return func() string {
		d, err := sql.Open("sqlite", e.db+"?_pragma=busy_timeout(10000)")
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		var ai, term string
		if err := d.QueryRow(`SELECT (SELECT status FROM ai_sessions WHERE uid='v1458'), (SELECT status FROM terminal_sessions WHERE uid='v1458')`).Scan(&ai, &term); err != nil {
			t.Fatal(err)
		}
		_, err = os.Stat(work)
		return fmt.Sprintf("%s %s %v", ai, term, err == nil)
	}
}

// v1458Serve starts the real server as its own process and waits until it answers.
func v1458Serve(t *testing.T, e *v1452Env, port string, extra ...string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	cmd := e.command("-no-service-prompt", append([]string{"PORT=" + port}, extra...)...)
	out := new(bytes.Buffer)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		<-ended
	})
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/healthz")
		if err == nil {
			resp.Body.Close()
			return cmd, out
		}
		select {
		case <-ended:
			t.Fatalf("the server ended:\n%s", out)
		default:
		}
		if time.Now().After(deadline) {
			cmd.Process.Kill()
			<-ended
			t.Fatalf("the server does not answer: %v\n%s", err, out)
		}
	}
}

func v1458FreePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port
}

// v1458Refused runs the server and expects that it ends by itself.
func v1458Refused(t *testing.T, e *v1452Env, port string) (code int, out string) {
	t.Helper()
	cmd := e.command("-no-service-prompt", "PORT="+port)
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	late := time.AfterFunc(databaseLockWait+20*time.Second, func() { cmd.Process.Kill() })
	cmd.Wait()
	if !late.Stop() {
		t.Error("the server runs on")
	}
	return cmd.ProcessState.ExitCode(), b.String()
}

const v1458Untouched, v1458Ended = "active active true", "ended interrupted false"

// TestV1458StartPortTaken: a WRM whose port is taken ends before it ends the work it finds in
// the database. This covers databases where no lock is possible, and servers of an earlier
// version, which have none.
func TestV1458StartPortTaken(t *testing.T) {
	e := newV1452Env(t)
	state := v1458Work(t, e)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	code, out := v1458Refused(t, e, port)
	if code != 1 || !strings.Contains(out, "cannot listen on 127.0.0.1:"+port+" (PORT)") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if s := state(); s != v1458Untouched {
		t.Errorf("the start that failed changed the work of the running server: %s", s)
	}
	// The same start on a free port does end it.
	v1458Serve(t, e, v1458FreePort(t))
	waitUntil(t, "the work of the last start to be closed", func() bool { return state() == v1458Ended })
}

// TestV1458StartSecondServer: one server for one SQLite database, whatever port the second has.
func TestV1458StartSecondServer(t *testing.T) {
	e := newV1452Env(t)
	first, _ := v1458Serve(t, e, v1458FreePort(t))
	state := v1458Work(t, e)
	code, out := v1458Refused(t, e, v1458FreePort(t))
	want := fmt.Sprintf("another WRM (process %d) is running with the database %s", first.Process.Pid, e.db)
	if code != 1 || !strings.Contains(out, want) {
		t.Errorf("exit %d, want %q\n%s", code, want, out)
	}
	if s := state(); s != v1458Untouched {
		t.Errorf("the second server changed the work of the first: %s", s)
	}
	// Commands work next to the running server.
	if code, out := e.main("-lockdown status"); code != 0 {
		t.Errorf("-lockdown status next to the server: exit %d\n%s", code, out)
	}
	if s := state(); s != v1458Untouched {
		t.Errorf("a command changed the work of the server: %s", s)
	}
}

func TestV1458DatabaseLock(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wrm.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	release, err := holdDatabaseFile(file, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, link} {
		if _, err := holdDatabaseFile(p, 0); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("(process %d)", os.Getpid())) {
			t.Errorf("second lock on %s: %v", p, err)
		}
	}
	// A predecessor that ends in time is waited for.
	done := make(chan error)
	go func() {
		next, err := holdDatabaseFile(file, time.Minute)
		if err == nil {
			next()
		}
		done <- err
	}()
	release()
	if err := <-done; err != nil {
		t.Errorf("after the first one ended: %v", err)
	}

	// Where no lock is possible WRM starts all the same.
	other := filepath.Join(dir, "other.db")
	if err := os.Mkdir(other+".lock", 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := holdDatabaseFile(other, 0); err != nil {
			t.Errorf("no lock possible: %v", err)
		}
	}
}

func TestV1458ListenAddress(t *testing.T) {
	for _, c := range []struct{ listen, port, addr, want string }{
		{"127.0.0.1", "", "127.0.0.1", `"127.0.0.1" from LISTEN_ADDR, has no port`},
		{"0.0.0.0:", "", "0.0.0.0:", "from LISTEN_ADDR"},
		{"", ":8080", "127.0.0.1::8080", "from PORT"},
		{"127.0.0.1:no-such-service", "", "127.0.0.1:no-such-service", "cannot listen on 127.0.0.1:no-such-service (LISTEN_ADDR)"},
	} {
		t.Setenv("LISTEN_ADDR", c.listen)
		t.Setenv("PORT", c.port)
		if got := configuredListenAddr(); got != c.addr {
			t.Errorf("address %q, want %q", got, c.addr)
		}
		ln, err := listenMain(c.addr)
		if err == nil {
			ln.Close()
		}
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "port") {
			t.Errorf("%s: %v, want %q", c.addr, err, c.want)
		}
	}
}
