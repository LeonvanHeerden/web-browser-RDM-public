package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// v1458Conditions stands in front of the fake Object Lock storage and does what a storage does
// with If-None-Match.
//
//	policy   refuses a taken name, and a write without the condition (the policy of the guide)
//	honours  refuses a taken name
//	refuses  does not know the header (501)
//	ignores  takes every write
type v1458Conditions struct {
	next http.Handler
	mu   sync.Mutex
	mode string
	have map[string]bool
	bare int // writes without the condition
	lose int // so many answers to a stored backup get lost
}

func (c *v1458Conditions) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		c.next.ServeHTTP(w, r)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	refuse := func(status int, code string) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(status)
		fmt.Fprintf(w, "<Error><Code>%s</Code><Message>%s</Message></Error>", code, code)
	}
	only := r.Header.Get("If-None-Match") == "*"
	if !only {
		c.bare++
	}
	switch {
	case only && c.mode == "refuses":
		refuse(501, "NotImplemented")
		return
	case !only && c.mode == "policy":
		refuse(403, "AccessDenied")
		return
	case only && c.mode != "ignores" && c.have[r.URL.Path]:
		refuse(412, "PreconditionFailed")
		return
	}
	c.have[r.URL.Path] = true
	if c.lose > 0 && strings.HasSuffix(r.URL.Path, backupSuffix) {
		c.lose--
		c.next.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler)
	}
	c.next.ServeHTTP(w, r)
}

func (c *v1458Conditions) set(f func()) { c.mu.Lock(); f(); c.mu.Unlock() }

// v1458BackupEnv is newBackupEnv with that storage.
func v1458BackupEnv(t *testing.T, name string) (*backupEnv, *v1458Conditions, Storage) {
	t.Helper()
	e := newBackupEnv(t, name)
	c := &v1458Conditions{next: e.stub, have: map[string]bool{}}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	if _, err := db.Exec(`UPDATE storages SET endpoint=? WHERE id=?`, srv.URL, e.storage); err != nil {
		t.Fatal(err)
	}
	e.on(t)
	s, err := confirmedBackupStorage()
	if err != nil {
		t.Fatal(err)
	}
	return e, c, s
}

func v1458Posture(id string) postureCheck {
	for _, c := range backupPosture(true, time.Now()) {
		if c.ID == id {
			return c
		}
	}
	return postureCheck{}
}

// What the check of the target says about a second version of an old backup, and what WRM sends.
func TestV1458BackupOverwriteProbe(t *testing.T) {
	e, c, s := v1458BackupEnv(t, "v1458overwrite")
	for _, tc := range []struct {
		mode, want, status string
		noCondition        bool
	}{
		{"policy", "refused", "ok", false},
		{"honours", "avoided", "info", false},
		{"refuses", "possible", "info", true},
		{"ignores", "possible", "info", false},
	} {
		c.set(func() { c.mode, c.bare = tc.mode, 0 })
		st, err := probeBackupTarget(context.Background(), s)
		if err != nil || st.Overwrite != tc.want || st.NoCondition != tc.noCondition || st.Deletable != "no" {
			t.Fatalf("%s: overwrite=%q (want %q) no_condition=%v deletable=%q: %v", tc.mode, st.Overwrite, tc.want, st.NoCondition, st.Deletable, err)
		}
		if got := v1458Posture("backup_overwrite"); got.Status != tc.status || got.Value != tc.want {
			t.Errorf("%s: the security check says %s / %v", tc.mode, got.Status, got.Value)
		}
		c.set(func() { c.bare = 0 })
		run, err := runBackup(context.Background(), "manual", 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if bare := c.bare; (bare > 0) != tc.noCondition {
			t.Errorf("%s: %d backups were written without the condition", tc.mode, bare)
		}
		if h := e.stub.puts[run.ObjectKey].hdr; h.Get("x-amz-object-lock-mode") != "COMPLIANCE" {
			t.Errorf("%s: the backup is not locked: %v", tc.mode, h)
		}
	}
}

// A storage that does not know the condition gets the backup without it, and the state says so,
// also when the target was never checked.
func TestV1458BackupWithoutCondition(t *testing.T) {
	_, c, _ := v1458BackupEnv(t, "v1458nocondition")
	c.set(func() { c.mode = "refuses" })
	if _, err := runBackup(context.Background(), "manual", 0); err != nil {
		t.Fatal(err)
	}
	st, err := readBackupState()
	if err != nil || !st.NoCondition || st.Overwrite != "possible" {
		t.Fatalf("no_condition=%v overwrite=%q: %v", st.NoCondition, st.Overwrite, err)
	}
	if got := v1458Posture("backup_overwrite"); got.Value != "possible" {
		t.Errorf("the security check says %v", got.Value)
	}
}

// A backup that was stored but whose answer got lost: the second attempt finds the name taken and
// uses another one. No path gets a second version.
func TestV1458BackupNameTaken(t *testing.T) {
	e, c, _ := v1458BackupEnv(t, "v1458nametaken")
	c.set(func() { c.mode, c.lose = "policy", 1 })
	run, file := e.fetch(t, "manual")
	keys := e.stub.backups()
	if len(keys) != 2 || keys[1] != run.ObjectKey || keys[1] != strings.TrimSuffix(keys[0], backupSuffix)+"-2"+backupSuffix {
		t.Fatalf("stored %v, the run says %s", keys, run.ObjectKey)
	}
	if rep, code := restoreTest(t, file, e.identity); code != 0 || rep.ManifestSHA256 != run.ManifestSHA256 {
		t.Fatalf("restore test: %d, %+v", code, rep)
	}
}

// The checks of a backup cannot say when it was made, and the command says that.
func TestV1458RestoreTestNamesItsLimit(t *testing.T) {
	e := newBackupEnv(t, "v1458origin")
	e.on(t)
	run, file := e.fetch(t, "manual")
	var out, errOut strings.Builder
	if code := runRestoreTestCLI(file, e.identity, t.TempDir(), &out, &errOut); code != 0 {
		t.Fatalf("exit code %d: %s", code, errOut.String())
	}
	for _, want := range []string{"do not prove when", "LastModified", "backup.run", run.ManifestSHA256} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("the note does not name %q:\n%s", want, errOut.String())
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(out.String()), "{") || !strings.HasSuffix(strings.TrimSpace(out.String()), "}") {
		t.Errorf("the report is not plain JSON any more")
	}
}
