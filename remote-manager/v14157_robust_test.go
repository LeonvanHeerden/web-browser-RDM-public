package main

import (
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
		var m map[string]int
		m["x"] = 1 // nil map write panics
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
