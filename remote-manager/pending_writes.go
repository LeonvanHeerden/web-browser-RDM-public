package main

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ─── WRITES THAT MUST NOT GET LOST (v14.56.0) ────────
//
// An audit entry or the end of a recorded session is written after the fact. When the database
// does not take it, there is nobody left who could be refused. Such writes wait in memory and are
// done, in their order, when the database works again:
//
//   - Everything goes through keepWrite. While something waits, later writes join the queue, so
//     the audit log keeps the order in which things happened. The hash chain is not affected: an
//     entry gets its hash when it is stored. Its time is the time of the event.
//   - The AUDIT line is in the program log at once, whatever happens to the database.
//   - The queue is bounded, and it ends with the process. What does not fit, or is left when WRM
//     stops, is named in the program log, and security.audit_lost (with an alert) says how many
//     records are missing.
//   - An interrupted COMMIT may have reached the database. The entry is then there twice, which
//     is better than not at all.

const pendingWritesMax = 10000

type pendingWrite struct {
	what  string
	write func() error
	tries int // that failed although the database took another write
}

var pendingWrites = struct {
	sync.Mutex
	list    []*pendingWrite
	since   time.Time // when the first one could not be stored
	stored  int       // and how many were, since then
	lost    int
	running bool
	pace    writePace
	wake    chan struct{}
}{wake: make(chan struct{}, 1)}

// pendingWritesWait is the time between two attempts; it doubles up to pendingWritesWaitMax.
const (
	pendingWritesWait    = time.Second
	pendingWritesWaitMax = 30 * time.Second
	pendingWritesTries   = 5
)

// writePace leaves room for others. SQLite has no queue for its write lock: whoever waits looks
// again and again, at most every 100 ms, whether it is free. Entries that are written one after the
// other take it back at once, and a setting or the state of a backup could wait until "database is
// locked". So after paceBusy of writing there is a break of paceBreak, long enough for everybody to
// look. Time in which nothing was written counts towards it.
type writePace struct {
	busy time.Duration // spent in writes since the last break
	last time.Time     // when the last one ended
}

const (
	paceBusy  = 300 * time.Millisecond
	paceBreak = 150 * time.Millisecond
)

var paceOff atomic.Bool // WRM is about to end and stores what it can

// wait is how long the next write has to be held back.
func (w *writePace) wait(now time.Time) time.Duration {
	idle := now.Sub(w.last)
	if idle >= paceBreak {
		w.busy = 0
	}
	if w.busy < paceBusy {
		return 0
	}
	w.busy = 0
	return paceBreak - idle
}

func (w *writePace) do(write func() error) error {
	if !dbPostgres && !paceOff.Load() { // in PostgreSQL the writers queue (pg_driver.go)
		time.Sleep(w.wait(time.Now()))
	}
	start := time.Now()
	err := write()
	w.last = time.Now()
	w.busy += w.last.Sub(start)
	return err
}

// keepWrite does a write now, or as soon as the database takes it. what names it in the log.
func keepWrite(what string, write func() error) {
	p := &pendingWrites
	p.Lock()
	defer p.Unlock()
	if len(p.list) == 0 {
		err := p.pace.do(write)
		if err == nil {
			return
		}
		logLine("%s cannot be stored now. WRM keeps it in memory and tries again: %s", what, err)
		p.since, p.stored, p.lost = time.Now(), 0, 0
		noteDatabaseFull(err)
	}
	if len(p.list) >= pendingWritesMax {
		p.lost++
		logLine("%s is lost for the database: %d writes wait already", what, len(p.list))
		return
	}
	p.list = append(p.list, &pendingWrite{what: what, write: write})
	if !p.running {
		p.running = true
		goSafeLoop("pending writes", flushPendingWrites)
	}
}

// flushPendingWrites runs while something waits. New writes only join the end of the queue
// meanwhile, so nobody but this function writes and removes the first one.
func flushPendingWrites() {
	p := &pendingWrites
	wait := pendingWritesWait
	for {
		p.Lock()
		if len(p.list) == 0 {
			p.list, p.running = nil, false
			since, stored, lost := p.since, p.stored, p.lost
			p.Unlock()
			logLine("The database takes writes again: %d stored late, %d lost, since %s", stored, lost, since.UTC().Format(time.RFC3339))
			if lost > 0 {
				auditLost(lost, since)
			}
			return
		}
		first := p.list[0]
		p.Unlock()

		err := p.pace.do(first.write)
		if err != nil {
			// One write that the database refuses for good must not hold up the others. Only
			// attempts while it takes other writes count: an outage says nothing about this one.
			if databaseTakesWrites() {
				first.tries++
			}
			if first.tries < pendingWritesTries {
				select {
				case <-p.wake:
				case <-time.After(wait):
				}
				wait = min(2*wait, pendingWritesWaitMax)
				continue
			}
			logLine("%s is lost, the database refuses it: %s", first.what, err)
		}
		wait = pendingWritesWait
		p.Lock()
		p.list = p.list[1:]
		if err == nil {
			p.stored++
		} else if first.what != auditLostEntry { // or it would report its own loss for ever
			p.lost++
		}
		p.Unlock()
	}
}

func databaseTakesWrites() bool {
	_, err := db.Exec(`UPDATE app_settings SET value=value WHERE key=?`, "_"+auditMarkSetting)
	return err == nil
}

const auditLostEntry = "Audit entry security.audit_lost"

func auditLost(n int, since time.Time) {
	auditLogAs(nil, 0, "system", "security.audit_lost", "", map[string]interface{}{"records": n, "since": since.UTC().Format(time.RFC3339),
		"see": "the AUDIT lines of the program log"})
}

func pendingWritesLeft() (what []string) {
	pendingWrites.Lock()
	defer pendingWrites.Unlock()
	for _, w := range pendingWrites.list {
		what = append(what, w.what)
	}
	return what
}

// finishPendingWrites gives the writes that wait a last chance before the process ends.
func finishPendingWrites(limit time.Duration) {
	paceOff.Store(true)
	defer paceOff.Store(false)
	for deadline := time.Now().Add(limit); ; time.Sleep(20 * time.Millisecond) {
		left := pendingWritesLeft()
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			logLine("%d writes could not be stored before WRM stopped. The AUDIT lines of this log have what they said: %s",
				len(left), truncateStr(strings.Join(left, ", "), 2000))
			return
		}
		select {
		case pendingWrites.wake <- struct{}{}:
		default:
		}
	}
}
