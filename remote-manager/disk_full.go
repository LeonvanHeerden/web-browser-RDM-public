package main

import (
	"errors"
	"strings"
	"sync/atomic"

	"modernc.org/sqlite"
)

// ─── THE DISK OF THE DATABASE IS FULL ────────────────
//
// Reading goes on then, so the database "answers": without this the page speaks of a database
// that cannot be read, and /healthz stays green while nobody can sign in. Whoever meets the
// error notes it; the heartbeat, which writes every 20 seconds, takes the note back.

const databaseFullMark = "database or disk is full" // SQLite, and pg_driver.go for PostgreSQL

// databaseFullText: an error with this text says that the database has no room left. SQLite
// reports a -shm file that cannot grow as an I/O error (SQLITE_IOERR_SHMSIZE).
func databaseFullText(msg string) bool {
	msg = strings.ToLower(msg)
	return strings.Contains(msg, databaseFullMark) || strings.Contains(msg, "disk i/o error (4874)")
}

func databaseFullMessage() string {
	where := "The disk of the WRM server"
	if dbPostgres {
		where = "The disk of the database server"
	}
	return where + " is full, so WRM cannot store anything. An administrator has to free some space there"
}

var databaseFull atomic.Bool

// databaseIsFull reports whether writes fail for lack of space.
func databaseIsFull() bool { return databaseFull.Load() }

func setDatabaseFull(on bool) {
	changed := databaseFull.Swap(on) != on
	switch {
	case changed && on:
		logLine("WARNING: %s. /healthz answers 503 until then", databaseFullMessage())
	case changed:
		logLine("The database has room again")
	}
}

// noteDatabaseFull looks at the error of a statement.
func noteDatabaseFull(err error) bool {
	full := err != nil && databaseFullText(err.Error())
	if full {
		setDatabaseFull(true)
	}
	return full
}

// databaseHeartbeat gets the result of the regular write. While audit entries wait because the
// disk is full, one small write that found a place does not mean that there is room.
func databaseHeartbeat(err error) {
	if err == nil && len(pendingWritesLeft()) == 0 {
		setDatabaseFull(false)
	}
	noteDatabaseFull(err)
}

// databaseDownText is what people read when a statement failed with err.
func databaseDownText(err error) string {
	if errors.Is(err, errDirectoryDown) {
		return "The directory that checks your password cannot be reached. Try again later."
	}
	if noteDatabaseFull(err) {
		return databaseFullMessage()
	}
	return databaseDownMessage
}

// sqliteOpenHelp says what to do about a database file that WRM cannot open or prepare.
func sqliteOpenHelp(err error) string {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return ""
	}
	switch code := se.Code(); {
	case code&0xff == 13 || code == 4874: // SQLITE_FULL, SQLITE_IOERR_SHMSIZE
		return " The disk is full: free some space and start WRM again."
	case code&0xff == 26: // SQLITE_NOTADB
		return " This file is not a WRM database. Set DB_PATH to the right file, or restore a backup (wrm -restore)."
	case code&0xff == 11: // SQLITE_CORRUPT
		return " The file is damaged. Keep a copy of it and restore a backup (wrm -restore)."
	case code&0xff == 8: // SQLITE_READONLY
		return " WRM may not write there: the folder, the database and the files next to it (-wal, -shm) must belong to the account that WRM runs as, on a disk that is not mounted read-only."
	case code&0xff == 14: // SQLITE_CANTOPEN
		return " The folder is missing, or the account that WRM runs as may not use it. Check DB_PATH."
	}
	return ""
}
