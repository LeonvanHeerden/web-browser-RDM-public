package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
)

// ─── WHEN THE DATABASE DOES NOT ANSWER ───────────────
//
// A database behind a network can be away for a moment, so every query can fail. An error other
// than sql.ErrNoRows is not an answer: "no such account", "not locked" or "not limited" must not
// follow from it. What WRM then does:
//   - a request that needs the answer is refused with 503, and nobody is signed out;
//   - a state it keeps in memory stays as it was (lockdown, settings);
//   - a revocation that was not stored is reported as failed, without an audit entry that says
//     it is done; what the revoked access has open ends anyway.

// noRow is err unless it only says that there is no such row.
func noRow(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// databaseDown answers a request that WRM can neither decide nor carry out now.
func databaseDown(w http.ResponseWriter, what string, err error) {
	logLine("%s: %s", what, err)
	jsonError(w, databaseDownText(err), http.StatusServiceUnavailable)
}

// notStored answers a revocation that the database did not take. msg says what ended anyway.
func notStored(w http.ResponseWriter, what, msg string, err error) {
	logLine("%s: %v", what, err)
	why := "The database did not store the change. Try again."
	if noteDatabaseFull(err) {
		why = databaseFullMessage() + "."
	}
	jsonError(w, msg+" "+why, http.StatusServiceUnavailable)
}

// unchanged answers a change that was not stored; nothing of it took effect.
func unchanged(w http.ResponseWriter, what string, err error) {
	logLine("%s: %v", what, err)
	msg := "The database is busy; nothing was changed. Try again."
	if noteDatabaseFull(err) {
		msg = "Nothing was changed. " + databaseFullMessage() + "."
	}
	jsonError(w, msg, http.StatusServiceUnavailable)
}

// answerNotFound answers a request for something that does not exist (404 and msg), or of which the
// database did not say whether it exists.
func answerNotFound(w http.ResponseWriter, msg string, err error) {
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		databaseDown(w, "read", err)
		return
	}
	jsonError(w, msg, 404)
}

// notSignedIn answers a request without a usable sign-in session (lookupSession).
func notSignedIn(w http.ResponseWriter, err error) {
	if errors.Is(err, errSessionUnknown) {
		jsonError(w, databaseDownMessage, http.StatusServiceUnavailable)
		return
	}
	jsonError(w, "Unauthorized", 401)
}

// inTx stores all that change writes, or nothing. Its reads go through tx too: another connection
// would wait for the end of this transaction.
func inTx(change func(tx *allOrNothing)) error {
	begun, err := db.Begin()
	if err != nil {
		return err
	}
	defer begun.Rollback()
	tx := &allOrNothing{Tx: begun}
	if change(tx); tx.err != nil {
		return tx.err
	}
	if err := begun.Commit(); err != nil {
		return err
	}
	for _, f := range tx.after {
		f()
	}
	return nil
}

// then runs f after the commit: audit entries, and what a change ends.
func (t *allOrNothing) then(f func()) { t.after = append(t.after, f) }

// count is Exec that says how many rows changed.
func (t *allOrNothing) count(query string, args ...interface{}) int64 {
	if t.err != nil {
		return 0
	}
	res, err := t.Tx.Exec(query, args...)
	if err != nil {
		t.err = err
		return 0
	}
	n, err := res.RowsAffected()
	t.err = err
	return n
}

// claim is Exec for a statement that must change a row; otherwise the transaction ends with none.
func (t *allOrNothing) claim(none error, query string, args ...interface{}) {
	if t.count(query, args...) == 0 && t.err == nil {
		t.err = none
	}
}

// scan reads one row; false: there is none, or an error (err).
func (t *allOrNothing) scan(query string, args []interface{}, dest ...interface{}) bool {
	if t.err != nil {
		return false
	}
	err := t.Tx.QueryRow(query, args...).Scan(dest...)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.err = err
	}
	return err == nil
}

// insert runs an INSERT and returns the new id.
func (t *allOrNothing) insert(query string, args ...interface{}) int {
	id := 0
	t.scan(query+` RETURNING id`, args, &id)
	return id
}

// ids runs a query (or a DELETE … RETURNING) for a list of numbers.
func (t *allOrNothing) ids(query string, args ...interface{}) []int {
	if t.err != nil {
		return nil
	}
	list, err := readIDs(t, query, args...)
	t.err = err
	return list
}

func readIDs(d dbHandle, query string, args ...interface{}) ([]int, error) {
	rows, err := d.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		list = append(list, id)
	}
	return list, rows.Err()
}

// rowsChanged is how many rows a statement changed: rowsChanged(db.Exec(…)).
func rowsChanged(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
