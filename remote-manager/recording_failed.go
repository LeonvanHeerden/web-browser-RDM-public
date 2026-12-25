package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// A session that should be recorded, and whose recording cannot be written: the disk is full, the
// folder is on a read-only mount or belongs to another account. That is always a security alert.
// At the levels Business and Enterprise the session does not start; a break-glass administrator
// gets in, because the way to repair the server may lead through WRM. At the level Home it goes
// on without a recording. A failure in the middle of a session raises the alert and ends nothing.

const recordingFailedAction = "session.recording_failed"

// errNotRecorded refuses a session. Its text is for the person who wants to connect.
type errNotRecorded struct{ cause error }

func (e errNotRecorded) Error() string {
	why := "the folder of the recordings cannot be written"
	if diskFullError(e.cause) {
		why = "the disk of the WRM server is full"
	}
	return "This session cannot be recorded (" + why + "), and at this security level WRM starts no session without its recording. Tell an administrator"
}

func (e errNotRecorded) Unwrap() error { return e.cause }

// recFile is the file of a recording. It is made before WRM connects, so that a session that
// cannot be recorded does not log in anywhere.
type recFile struct {
	rel string
	f   *os.File
}

func createRecordingFile(uid, ext string, at time.Time) (*recFile, error) {
	rel := filepath.ToSlash(filepath.Join(at.UTC().Format("2006"), at.UTC().Format("01"), uid+ext))
	abs := filepath.Join(recordingsDir(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- a random name in the recordings folder
	if err != nil {
		return nil, err
	}
	// A full disk often still takes a new name: write a block and take it back.
	if _, err = f.Write(make([]byte, 4096)); err == nil {
		if err = f.Truncate(0); err == nil {
			_, err = f.Seek(0, io.SeekStart)
		}
	}
	rf := &recFile{rel, f}
	if err != nil {
		rf.discard()
		return nil, err
	}
	return rf, nil
}

// discard removes the file of a session that never started. It may be called for none.
func (rf *recFile) discard() {
	if rf != nil {
		rf.f.Close()
		os.Remove(rf.f.Name()) // #nosec G703 -- recording file that WRM itself made
	}
}

// recordingWho is the session for the audit log and the alert.
type recordingWho struct {
	r      *http.Request
	userID int
	user   string
	target string // the connection
	kind   string // terminal, desktop, ai
	ref    auditRef
}

func (w recordingWho) report(outcome string, cause error) {
	log.Printf("recording: %s: %v", outcome, cause)
	auditLogRef(w.r, w.userID, w.user, recordingFailedAction, w.target, map[string]interface{}{"kind": w.kind, "outcome": outcome, "reason": truncateStr(cause.Error(), 300)}, w.ref)
}

// recWatch is told what happens to a recording while its session runs.
type recWatch struct {
	failed  func(error)            // the file does not take the recording any more
	atLimit func(limit int64) bool // it has reached recording_max_mb, once more: whether it goes on
}

// watch reports it to the administrators, and to stopped when nothing is recorded any more. At the
// level Home a recording ends at its size limit. From the level Business on it goes on: a gap in
// the recording is worse there than a large file.
func (w recordingWho) watch(stopped func()) recWatch {
	told := make(chan struct{}) // closed when the previous limit is in the audit log
	close(told)
	return recWatch{
		failed: func(err error) {
			w.report("stopped", err)
			go stopped()
		},
		atLimit: func(limit int64) bool {
			goesOn := levelIndex(securityLevel()) > 0
			outcome := "limit_passed"
			if !goesOn {
				outcome = "limit_stopped"
				go stopped()
			}
			before, now := told, make(chan struct{})
			told = now
			go func() { // the session does not wait for the database
				defer recoverGo("the size limit of a recording")
				defer close(now)
				<-before
				w.report(outcome, fmt.Errorf("the recording has reached %d MB", limit>>20))
			}()
			return goesOn
		},
	}
}

// cannotRecord decides about a session whose file could not be made: an error refuses it.
func (w recordingWho) cannotRecord(cause error) error {
	switch {
	case levelIndex(securityLevel()) == 0:
		w.report("not_recorded", cause)
	case w.userID > 0 && userIsBreakGlass(w.userID):
		w.report("break_glass", cause)
	default:
		w.report("refused", cause)
		return errNotRecorded{cause}
	}
	return nil
}

func isNotRecorded(err error) bool { return errors.As(err, &errNotRecorded{}) }

// alertRecordingFailed tells the administrators: one alert an hour for each user and outcome, every
// session is in the audit log.
func alertRecordingFailed(in alertInput) {
	outcome := detStr(in.Details, "outcome")
	if !alertHourly("recording_failed:" + outcome + ":" + in.Username) {
		return
	}
	what := map[string][2]string{
		"refused":       {"A session was refused because it cannot be recorded", "Sesija je odbijena jer se ne može snimati"},
		"break_glass":   {"A break-glass administrator works in a session that is not recorded", "Break-glass administrator radi u sesiji koja se ne snima"},
		"stopped":       {"The recording of a running session stopped", "Snimanje sesije koja traje je prekinuto"},
		"limit_stopped": {"The recording of a running session stopped at its size limit", "Snimanje sesije koja traje stalo je na granici veličine"},
		"limit_passed":  {"The recording of a running session is larger than the size limit and goes on", "Snimka sesije koja traje veća je od granice i nastavlja se"},
	}[outcome]
	if what[0] == "" {
		what = [2]string{"A session goes on without the recording it should have", "Sesija teče bez snimke koju bi trebala imati"}
	}
	rest := ": " + in.Username + ", " + in.Target + " (" + detStr(in.Details, "kind") + "). "
	raiseAlert("recording_failed", in, what[0]+rest+"Reason: "+detStr(in.Details, "reason"), what[1]+rest+"Razlog: "+detStr(in.Details, "reason"), true)
}
