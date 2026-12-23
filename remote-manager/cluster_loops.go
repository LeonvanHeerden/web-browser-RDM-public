package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ─── BACKGROUND WORK OF SEVERAL NODES (see cluster.go) ───
//
// A loop belongs to one of three places, and asks again in every round:
//
//   - isLeader: work of the whole installation (mail, notifications, backups, directory sync).
//   - runsHere: work for a user, next to what else runs for the user (checks, chains, monitors).
//   - every node: its own memory and its own disk (sessions, recordings, caches, local tools).
//
// A new leader can start while the old one is still in the middle of a round, for example when the
// old one lost its connection to the database for a moment. What would be seen twice (a message, a
// backup) is therefore claimed in the database first.

// claimed runs an UPDATE or INSERT that only one of several nodes can win, and tells whether this
// one did.
func claimed(q string, args ...interface{}) bool {
	res, err := db.Exec(q, args...)
	if err != nil {
		logLine("claim work: %v", err)
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// workHolder names this process in a claim; "" on a server that is no node.
func workHolder() string {
	if c := cluster; c != nil {
		return c.name + "/" + c.boot
	}
	return ""
}

// clusterStopping: how long a node may take to stop after it told the others.
const clusterStopping = 15 * time.Second

// heldElsewhere tells whether another node that runs has the claim. The claim of a process that is
// gone counts for nothing.
func heldElsewhere(holder string) bool {
	c := cluster
	if c == nil || holder == "" || holder == workHolder() {
		return false
	}
	name, boot, _ := strings.Cut(holder, "/")
	runs := func() bool { // also in the seconds in which it stops
		n, ok := c.node(name)
		return ok && n.Boot == boot && (n.alive() || n.Stopped && n.Age < int64(clusterStopping/time.Second))
	}
	if runs() {
		return true
	}
	c.lookAgain() // it may have started a moment ago
	return runs()
}

// holdWork claims long work of the whole installation (a backup) until release is called. false:
// another node that runs is doing it.
func holdWork(name string) (release func(), ok bool) {
	if !clusterOn() {
		return func() {}, true
	}
	key, me := "_holder_"+name, workHolder()
	var old string
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key=?`, key).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		logLine("claim work: %v", err)
		return nil, false
	}
	if heldElsewhere(old) || !claimed(`INSERT INTO app_settings (key, value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE app_settings.value=?`, key, me, old) {
		return nil, false
	}
	return func() {
		keepWrite("the end of the work "+name, func() error { // else nobody could do it again while this process runs
			_, err := db.Exec(`UPDATE app_settings SET value='' WHERE key=? AND value=?`, key, me)
			return err
		})
	}, true
}

// changeInternal changes a value WRM keeps for itself in one step, also when several nodes change
// it at the same time. change gets the stored value and returns the new one; it must not use db.
func changeInternal(key string, change func(old string) (string, error)) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The write comes first: from here on nobody else can change the value.
	if _, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES (?, '') ON CONFLICT(key) DO UPDATE SET value=app_settings.value`, "_"+key); err != nil {
		return err
	}
	var old string
	if err := tx.QueryRow(`SELECT value FROM app_settings WHERE key=?`, "_"+key).Scan(&old); err != nil {
		return err
	}
	value, err := change(old)
	if err != nil || value == old {
		if err == nil {
			err = tx.Commit()
		}
		return err
	}
	if _, err := tx.Exec(`UPDATE app_settings SET value=? WHERE key=?`, value, "_"+key); err != nil {
		return err
	}
	return tx.Commit()
}

// internalOnce returns the stored value, or stores and returns value when there is none yet. When
// two nodes do that at the same time, both get the value of the first.
func internalOnce(key, value string) (string, error) {
	old, err := "", error(nil)
	if err = db.QueryRow(`SELECT value FROM app_settings WHERE key=?`, "_"+key).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) || old != "" {
		return old, err
	}
	err = changeInternal(key, func(now string) (string, error) {
		if now == "" {
			now = value
		}
		value = now
		return now, nil
	})
	return value, err
}

// msgWake tells the leader that there is new work, so it does not wait for its next round. Data
// is the name of the work.
const msgWake = "wake"

var wakeWork = map[string]func(){}

func init() {
	nodeMessages[msgWake] = func(m nodeMessage) {
		var work string
		if json.Unmarshal(m.Data, &work) != nil {
			return
		}
		if f := wakeWork[work]; f != nil && isLeader() {
			f()
		}
	}
}

// wakeLeader calls the wake function of a kind of work where the work is done.
func wakeLeader(work string) {
	if isLeader() {
		wakeWork[work]()
		return
	}
	tellNodes(msgWake, 0, jsonMarshal(work))
}

// primeHomes reads the homes of users in one query, before runsHere is asked for each of them.
func primeHomes(users []int) {
	c := cluster
	if c == nil || len(users) == 0 {
		return
	}
	want := map[int]bool{}
	c.homes.Lock()
	for _, id := range users {
		if h, ok := c.homes.known[id]; !ok || time.Since(h.read) >= clusterHomeFresh {
			want[id] = true
		}
	}
	c.homes.Unlock()
	if len(want) < 2 {
		return
	}
	homes := map[int]string{}
	if err := eachRow(`SELECT user_id, node FROM cluster_homes`, func(row rowScanner) error {
		var id int
		var node string
		err := row.Scan(&id, &node)
		if want[id] {
			homes[id] = node
		}
		return err
	}); err != nil {
		return // runsHere asks for each user
	}
	for id, node := range homes {
		if c.usable(node) {
			c.homes.set(id, node)
		}
	}
}

// errMovedHome ends a check whose user has another home by now: that node does it again.
var errMovedHome = errors.New("this is done by another WRM node now")

// keepHere removes from list what belongs to users whose background work runs at another node.
func keepHere[T any](list []T, user func(T) int) []T {
	if !clusterOn() {
		return list
	}
	here := map[int]bool{}
	var users []int
	for _, x := range list {
		if id := user(x); !here[id] {
			here[id] = true
			users = append(users, id)
		}
	}
	primeHomes(users)
	for _, id := range users {
		here[id] = runsHere(id)
	}
	out := list[:0:0]
	for _, x := range list {
		if here[user(x)] {
			out = append(out, x)
		}
	}
	return out
}

// What a node saw last (a server is down, a storage does not answer) is kept in the database, so
// that the next home of the user neither repeats an alarm nor misses the end of one. A server
// without other nodes starts anew after a restart, as before.
const (
	keptConn    = "conn_state:"    // <state>|<since>
	keptStorage = "storage_state:" // up or down
)

func keepState(kind string, id int, value string) {
	if clusterOn() {
		setNotifyState(kind+strconv.Itoa(id), value)
	}
}

func keptState(kind string, id int) string {
	if !clusterOn() {
		return ""
	}
	return getNotifyState(kind + strconv.Itoa(id))
}

// keptStates reads all of one kind.
func keptStates(kind string) map[int]string {
	out := map[int]string{}
	if clusterOn() {
		eachRow(`SELECT key, value FROM notify_state WHERE key LIKE ?`, func(row rowScanner) error {
			var k, v string
			err := row.Scan(&k, &v)
			if id, e := strconv.Atoi(strings.TrimPrefix(k, kind)); e == nil {
				out[id] = v
			}
			return err
		}, kind+"%")
	}
	return out
}

func forgetKeptStates() {
	for kind, table := range map[string]string{keptConn: "connections", keptStorage: "storages"} {
		have, err := deletedIDs(db, `SELECT id FROM `+table) // #nosec G202 -- fixed names
		if err != nil {
			return
		}
		for id := range keptStates(kind) {
			if !have[id] {
				db.Exec(`DELETE FROM notify_state WHERE key=?`, kind+strconv.Itoa(id))
			}
		}
	}
}

// maintenanceLoop removes expired sign-in sessions every hour and what is older than its
// retention once a day.
func maintenanceLoop() {
	var trimmed, swept time.Time
	for {
		now := time.Now()
		if isLeader() {
			cleanupAuthSessions()
			authLinksCleanup()
			if now.Sub(trimmed) >= 24*time.Hour {
				cleanupAuditLog()
				forgetKeptStates()
				trimmed = now
			}
		}
		if now.Sub(swept) >= 24*time.Hour { // files of this server
			sweepDesktopDrives()
			cleanupRecordings()
			swept = now
		}
		time.Sleep(time.Hour)
	}
}
