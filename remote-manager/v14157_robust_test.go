package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A background loop that panics is restarted instead of ending the server.
func TestGoSafeLoopRestartsAfterPanic(t *testing.T) {
	var runs atomic.Int32
	done := make(chan struct{})
	goSafeLoop("test loop", func() {
		if runs.Add(1) == 1 {
			panic("boom")
		}
		close(done)
	})
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("loop was not restarted after a panic (runs=%d)", runs.Load())
	}
}

// recoverGo lets the goroutine's own deferred cleanup run and keeps the process alive.
func TestRecoverGoRunsCleanup(t *testing.T) {
	cleaned := make(chan bool, 1)
	go func() {
		defer recoverGo("test goroutine")
		defer func() { cleaned <- true }()
		panic("boom in a session goroutine")
	}()
	select {
	case <-cleaned:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup did not run")
	}
}

// killTerminals ends sessions in parallel: one stalled kill does not hold up the others.
func TestKillTerminalsParallel(t *testing.T) {
	var fast atomic.Int32
	slow := &termSession{UserID: 990001}
	slow.kill = func(string) { time.Sleep(3 * time.Second) }
	quick := &termSession{UserID: 990001}
	quick.kill = func(string) { fast.Add(1) }
	terms.Lock()
	terms.m["robust-slow"] = slow
	terms.m["robust-quick"] = quick
	terms.Unlock()
	defer func() {
		terms.Lock()
		delete(terms.m, "robust-slow")
		delete(terms.m, "robust-quick")
		terms.Unlock()
	}()
	start := time.Now()
	n := killTerminals(func(s *termSession) bool { return s.UserID == 990001 }, "test")
	if n != 2 || fast.Load() != 1 {
		t.Fatalf("killed %d, quick kills %d", n, fast.Load())
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("kill took %v", d)
	}
}

// Raw SQLite errors stay in the log; the API answers with a neutral message and status.
func TestPublicDBError(t *testing.T) {
	cases := []struct {
		in   string
		code int
		want int
	}{
		{"constraint failed: UNIQUE constraint failed: credentials.name (2067)", 500, 409},
		{"database is locked (5) (SQLITE_BUSY)", 500, 503},
		{"SQL logic error: no such column: foo (1)", 500, 500},
		{"connection refused", 500, 500},
		{"UNIQUE constraint failed: x", 400, 400},
	}
	for _, c := range cases {
		msg, code := publicDBError(c.in, c.code)
		if code != c.want {
			t.Errorf("%q: status %d, want %d", c.in, code, c.want)
		}
		if c.code >= 500 && c.in != "connection refused" && strings.Contains(msg, "constraint") {
			t.Errorf("%q leaked: %q", c.in, msg)
		}
	}
	if msg, _ := publicDBError("connection refused", 500); msg != "connection refused" {
		t.Errorf("non-database error changed: %q", msg)
	}
}
