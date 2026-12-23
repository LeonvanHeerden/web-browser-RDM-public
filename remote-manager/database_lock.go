package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ─── one server for one database, one for one port ───
//
// A second server on the same database takes the running one for crashed: it marks its sessions as
// interrupted, deletes the work directory of its backup and registers recordings that still grow.
// PostgreSQL has a lock for that (pg_tools.go). Next to a SQLite database lies <database>.lock,
// which the server keeps locked. The lock ends with the process, however that ends; the file
// stays. Commands such as wrm -lockdown work next to a running server and do not take it.

// databaseLockWait is for a predecessor that is still ending, for example after an update.
const databaseLockWait = 10 * time.Second

// errFileLocked: another process holds the lock (lockFile).
var errFileLocked = errors.New("locked by another process")

func databaseLockPath(dbFile string) string {
	dbFile = strings.TrimPrefix(dbFile, "file:")
	if p, err := filepath.EvalSymlinks(dbFile); err == nil {
		dbFile = p
	}
	return dbFile + ".lock"
}

// holdDatabaseFile takes the lock for a SQLite database, or says who has it. Where the lock
// file cannot be made or the file system cannot lock, WRM starts with a warning.
func holdDatabaseFile(dbFile string, wait time.Duration) (release func(), err error) {
	release = func() {}
	if strings.Contains(dbFile, ":memory:") {
		return release, nil
	}
	path := databaseLockPath(dbFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) // #nosec G304 -- next to the database of the operator
	if err != nil {
		log.Printf("WARNING: WRM cannot make sure that it runs only once with this database: %v", err)
		return release, nil
	}
	for deadline, told := time.Now().Add(wait), false; ; time.Sleep(200 * time.Millisecond) {
		err := tryLockFile(f)
		if err == nil {
			break
		}
		if !errors.Is(err, errFileLocked) {
			f.Close()
			log.Printf("WARNING: WRM cannot make sure that it runs only once with this database: lock %s: %v", path, err)
			return release, nil
		}
		if time.Now().After(deadline) {
			who := ""
			b := make([]byte, 20)
			if n, _ := f.ReadAt(b, 0); n > 0 {
				who = " (process " + strings.TrimSpace(string(b[:n])) + ")"
			}
			f.Close()
			return nil, fmt.Errorf("another WRM%s is running with the database %s. Use that one or stop it first; a second WRM needs a database of its own (DB_PATH)", who, dbFile)
		}
		if !told {
			told = true
			log.Printf("Another WRM is running with this database; waiting up to %s for it to end", wait)
		}
	}
	matchOwner(path, filepath.Dir(path))
	if f.Truncate(0) == nil {
		f.WriteAt([]byte(fmt.Sprintln(os.Getpid())), 0)
	}
	return func() { f.Close() }, nil
}

// listenMain opens the main listener. The server does this before it changes anything in the
// database: a WRM that finds its port taken ends without having touched the work of another.
func listenMain(addr string) (net.Listener, error) {
	name := "LISTEN_ADDR"
	if strings.TrimSpace(os.Getenv(name)) == "" {
		name = "PORT"
	}
	if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
		return nil, fmt.Errorf("the address to listen on, %q from %s, has no port or is not valid; use host:port, for example LISTEN_ADDR=127.0.0.1:8080", addr, name)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("WRM cannot listen on %s (%s): %w. If another program or an older WRM uses this port, stop it or choose another port", addr, name, err)
	}
	return ln, nil
}
