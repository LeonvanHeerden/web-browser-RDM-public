package main

import (
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// replaceDB must be called before a test puts another database into the global db. It waits
// until sessions, jobs and handlers of earlier tests are done with it, and puts the old one back
// at the end of the test in the same way. Without the wait they would read db while it changes,
// or write into the wrong database. The remembered end of the audit log belongs to the database:
// with that of another one the log would look cut off, in the new database and later in the old one.
func replaceDB(t *testing.T) {
	t.Helper()
	saved := db
	waitDBUnused(t)
	auditChain.Lock()
	mark, loaded := auditChain.last, auditChain.loaded
	auditChain.last, auditChain.loaded = auditMark{}, false
	auditChain.Unlock()
	t.Cleanup(func() {
		waitDBUnused(t)
		if db != nil && db != saved {
			db.Close()
		}
		db = saved
		auditChain.Lock()
		auditChain.last, auditChain.loaded = mark, loaded
		auditChain.Unlock()
	})
}

func waitDBUnused(t *testing.T) {
	t.Helper()
	var busy []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if busy = otherWRMGoroutines(); len(busy) == 0 && len(alertQueue) == 0 {
			break
		}
	}
	if len(busy) > 0 {
		t.Logf("%d goroutines of WRM still run while the database is replaced:\n%s", len(busy), strings.Join(busy, "\n\n"))
	}
	if db != nil {
		db.Stats() // takes the lock of the database: what others did with it happened before this
	}
}

// wrmFrame is a call of WRM's own code in a stack; fake servers of tests do not count.
var wrmFrame = regexp.MustCompile(`(?m)^webremotemanager\..*\n\t\S+/([a-z0-9_]+)\.go:`)

// wrmIdle are goroutines that live on and only wait: the worker for alerts, and the pool of
// SFTP connections and the hops of open connections, which know no database.
var wrmIdle = regexp.MustCompile(`(?m)^goroutine .*\nwebremotemanager\.alertWorker|^webremotemanager\.(closeHopsAfter|acquireSFTP\.func|newSFTPClient\.func|\(\*listMeter\)\.Read|\(\*bufferedConn\)\.Read|init\.\d+\.func)`)

// otherWRMGoroutines returns the stacks of the goroutines that run code of WRM, apart from the
// tests themselves.
func otherWRMGoroutines() []string {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	var out []string
	for i, g := range strings.Split(string(buf), "\n\n") {
		if i == 0 || strings.Contains(g, "testing.(*T).Run(") || strings.Contains(g, "testing.(*M).Run(") {
			continue // this goroutine, and the ones that wait for a test
		}
		calls, _, _ := strings.Cut(g, "\ncreated by ")
		if wrmIdle.MatchString(calls) {
			continue
		}
		for _, m := range wrmFrame.FindAllStringSubmatch(calls, -1) {
			if !strings.HasSuffix(m[1], "_test") {
				out = append(out, g)
				break
			}
		}
	}
	return out
}
