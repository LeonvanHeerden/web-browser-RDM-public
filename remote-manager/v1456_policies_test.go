package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// v14.56.0: while the database does not answer, WRM neither guesses a weaker rule nor loses
// what it has to record. The driver below (newV1454DB) lets chosen statements fail.

// must is for tests that read something from a database that works.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func polExec(t *testing.T, q string, a ...interface{}) int {
	t.Helper()
	res, err := db.Exec(q, a...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return int(id)
}

func polUser(t *testing.T, name string, admin bool) int {
	t.Helper()
	return polExec(t, `INSERT INTO users (username, password_hash, is_admin, role, created_at) VALUES (?,'x',?,?,?)`,
		"v1456pol-"+name, boolToInt(admin), map[bool]string{true: "admin", false: "user"}[admin], nowRFC())
}

func polConn(t *testing.T, user int, name, protocol, options string) int {
	t.Helper()
	return polExec(t, `INSERT INTO connections (name, protocol, host, username, user_id, options) VALUES (?,?,?,'root',?,?)`, name, protocol, name+".example.com", user, options)
}

func polSettings(t *testing.T, m map[string]string) {
	t.Helper()
	settingsStore.Lock()
	old := settingsStore.values
	settingsStore.values = m
	settingsStore.Unlock()
	t.Cleanup(func() { settingsStore.Lock(); settingsStore.values = old; settingsStore.Unlock() })
}

// polWhile runs f while every statement that contains one of the parts fails.
func polWhile(t *testing.T, d *v1454DB, f func(), parts ...string) {
	t.Helper()
	var hit atomic.Bool
	d.failOn(func(q string) bool {
		match := slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(q, p) })
		if match {
			hit.Store(true)
		}
		return match
	})
	f()
	d.fail.Store(nil)
	if !hit.Load() {
		t.Errorf("no statement with %q was run", parts)
	}
}

// polCut runs f while the connection breaks after the first row of such a query.
func polCut(t *testing.T, d *v1454DB, part string, f func()) {
	t.Helper()
	var hit atomic.Bool
	d.cutOn(func(q string) bool {
		match := strings.Contains(q, part)
		if match {
			hit.Store(true)
		}
		return match
	})
	f()
	d.cut.Store(nil)
	if !hit.Load() {
		t.Errorf("no query with %q was run", part)
	}
}

func isDatabaseDown(err error) bool { return errors.As(err, &errDatabaseDown{}) }

// polDo sends a request as the user through the handler.
func polDo(t *testing.T, h http.HandlerFunc, user int, method, path, body string) (int, string) {
	t.Helper()
	token := "v1456pol-" + strconv.Itoa(user)
	polExec(t, `INSERT OR IGNORE INTO auth_sessions (user_id, token, expires_at, last_active_at, step_up_at) VALUES (?,?,?,?,?)`,
		user, tokenHash(token), time.Now().Add(time.Hour).UTC().Format(time.RFC3339), nowRFC(), nowRFC())
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	w := httptest.NewRecorder()
	h(w, r)
	return w.Code, w.Body.String()
}

// ─── backups and file storage ────────────────────────

func TestV1456PoliciesBackupTarget(t *testing.T) {
	d := newV1454DB(t)
	admin := polUser(t, "boss", true)
	id := polExec(t, `INSERT INTO storages (user_id, name, endpoint, bucket, prefix, created_at) VALUES (?,'s','https://good.example.com','bucket','',?)`, admin, nowRFC())
	polSettings(t, map[string]string{"backup_storage_id": strconv.Itoa(id), "backup_enabled": "1"})
	must(confirmedBackupStorage())
	install := must(backupInstallID())
	must(updateBackupState(func(st *backupState) { st.ReportHash = "h" }))
	polExec(t, `UPDATE storages SET endpoint='https://elsewhere.example.com' WHERE id=?`, id)

	polWhile(t, d, func() {
		if _, err := confirmedBackupStorage(); err == nil {
			t.Error("a target nobody confirmed was accepted")
		}
		if got, err := backupInstallID(); err == nil {
			t.Errorf("another installation ID: %s", got)
		}
		if key, err := backupObjectKey(time.Now(), "daily"); err == nil {
			t.Errorf("a backup would go to %s", key)
		}
		if _, err := updateBackupState(func(st *backupState) { st.DeleteErr = "x" }); err == nil {
			t.Error("the state was replaced without having been read")
		}
		if p := backupPosture(true, time.Now()); len(p) != 1 || p[0].Status != "bad" || p[0].Value != "unknown" {
			t.Errorf("posture: %+v", p)
		}
		if code, _ := polDo(t, apiBackupRestoreReportHandler, admin, "POST", "/api/admin/backups/restore-report", "{}"); code != 503 {
			t.Errorf("restore report: %d, want 503", code)
		}
	}, "FROM app_settings WHERE key")
	if _, err := confirmedBackupStorage(); err == nil {
		t.Error("the changed address is confirmed from now on")
	}
	if got := must(backupInstallID()); got != install {
		t.Errorf("the installation ID changed from %s to %s", install, got)
	}
	if st := must(readBackupState()); st.ReportHash != "h" {
		t.Errorf("the state was lost: %+v", st)
	}

	// Without the earlier runs WRM does not know whether one is due.
	if _, due := backupDue(time.Now()); !due {
		t.Error("the first backup is not due")
	}
	polWhile(t, d, func() {
		if _, due := backupDue(time.Now()); due {
			t.Error("due without having read the earlier runs")
		}
	}, "FROM backup_runs")
}

func TestV1456PoliciesFileStorage(t *testing.T) {
	d := newV1454DB(t)
	admin := polUser(t, "boss", true)
	id := polExec(t, `INSERT INTO storages (user_id, name, endpoint, bucket, prefix, created_at) VALUES (?,'s','https://good.example.com','bucket','',?)`, admin, nowRFC())
	polSettings(t, map[string]string{})
	s := must(loadFileStorage(id))
	must(updateFileState(func(st *fileStorageState) { st.pin(id, backupTargetPrint(s)) }))
	must(pinnedFileStorage(id))
	folder := must(fileStorageFolder())
	if fileStorageInUse() {
		t.Fatal("nothing is in the storage yet")
	}
	polExec(t, `INSERT INTO file_objects (id, kind, ref, state, storage_id) VALUES ('v1456o',?,'0/v1456-addon','stored',?)`, fileKindAddon, id)
	polExec(t, `INSERT INTO addons (id, version, enabled, installed_at) VALUES ('v1456-addon','1.0.0',1,?)`, nowRFC())

	polWhile(t, d, func() {
		if _, err := pinnedFileStorage(id); err == nil {
			t.Error("a storage counts as confirmed although the confirmation cannot be read")
		}
		if got, err := fileStorageFolder(); err == nil {
			t.Errorf("files would go to %s, not to %s", got, folder)
		}
		if _, err := updateFileState(func(st *fileStorageState) { st.NextTry = "x" }); err == nil {
			t.Error("the state was replaced without having been read")
		}
	}, "FROM app_settings WHERE key")
	if _, err := pinnedFileStorage(id); err != nil {
		t.Errorf("the confirmation is gone: %v", err)
	}

	polWhile(t, d, func() {
		if !fileStorageInUse() {
			t.Error("not known counts as: nothing is in the storage")
		}
		if _, err := fileStorageHolds(id); err == nil {
			t.Error("the storage counts as empty")
		}
		if code, body := polDo(t, apiStorageByID, admin, "DELETE", "/api/storages/"+strconv.Itoa(id), ""); code != 503 {
			t.Errorf("delete a storage WRM may need: %d %s", code, body)
		}
	}, "FROM file_objects")
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM storages WHERE id=?`, id).Scan(&n); n != 1 {
		t.Error("the storage is gone")
	}

	// Giving up the object destroys its key: only when the addon was read and is complete.
	polWhile(t, d, func() {
		if err := bringAddonBack(context.Background(), fileObject{ID: "v1456o", Kind: fileKindAddon, Ref: "0/v1456-addon"}); err == nil {
			t.Error("the object was given up without knowing the addon")
		}
		if _, err := addonsToStore(0); err == nil {
			t.Error("the list of addons looks complete")
		}
	}, "FROM addons")
	if db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE id='v1456o'`).Scan(&n); n != 1 {
		t.Error("the object and its key are gone")
	}
}

// ─── the secret of the server ────────────────────────

func TestV1456PoliciesServerSecret(t *testing.T) {
	d := newV1454DB(t)
	old, wait := serverSecret, startReadWait
	t.Cleanup(func() { serverSecret, startReadWait = old, wait })
	startReadWait = 0
	initServerSecret()
	first := getInternal("server_secret")
	fails := 3
	d.failOn(func(q string) bool {
		if fails > 0 && strings.Contains(q, "FROM app_settings WHERE key") {
			fails--
			return true
		}
		return false
	})
	initServerSecret()
	d.fail.Store(nil)
	if got := getInternal("server_secret"); got != first || first == "" || fmt.Sprintf("%x", serverSecret) != first {
		t.Errorf("the secret changed: %q to %q", first, got)
	}
}

// ─── the security level ──────────────────────────────

func TestV1456PoliciesLevel(t *testing.T) {
	d := newV1454DB(t)
	admin := polUser(t, "boss", true)
	polSettings(t, map[string]string{"security_level": "enterprise", "password_min_length": "8", "link_share_max_days": "0"})
	for _, k := range []string{"link_share_max_days", "password_min_length"} {
		recordDeviation(nil, admin, k, "agreed")
	}
	level := func() (code int) {
		code, _ = polDo(t, apiAdminSecurityHandler, admin, "POST", "/api/admin/security/level", `{"level":"business"}`)
		return code
	}
	for name, broken := range map[string]func(f func()){
		"unreadable": func(f func()) { polWhile(t, d, f, "FROM security_deviations") },
		"short":      func(f func()) { polCut(t, d, "FROM security_deviations", f) },
	} {
		broken(func() {
			if changed := enforceSecurityLevel(nil, 0, "start"); len(changed) > 0 {
				t.Errorf("%s: changed %v", name, changed)
			}
			if code := level(); code != 503 || securityLevel() != "enterprise" {
				t.Errorf("%s: %d, level %s", name, code, securityLevel())
			}
		})
	}
	changed := enforceSecurityLevel(nil, 0, "start")
	if len(changed) == 0 || changed["password_min_length"] != "" || changed["link_share_max_days"] != "" {
		t.Errorf("healthy: changed %v", changed)
	}
}

// ─── the Git workspace ───────────────────────────────

func TestV1456PoliciesGitCatalog(t *testing.T) {
	d := newV1454DB(t)
	ana := polUser(t, "ana", false)
	polSettings(t, map[string]string{"git_enabled": "1"})
	if err := saveGitWorkspace(ana, &gitCatalog{Apps: []gitCatalogApp{{Name: "demo-api", Project: "demo/api"}, {Name: "demo-web", Project: "demo/web"}}, IgnoreDirs: []string{"private"}}, &gitSettings{RefMode: "default"}); err != nil {
		t.Fatal(err)
	}
	polExec(t, `INSERT INTO git_targets (user_id, app, data) VALUES (?,'demo-web','{}')`, ana)
	for _, part := range []string{"FROM git_workspace", "UPDATE git_workspace"} {
		polWhile(t, d, func() {
			for _, c := range [][3]string{
				{"PUT", "/api/git/catalog/apps/demo-api", `{"name":"demo-api","project":"demo/api"}`},
				{"POST", "/api/git/catalog/import?mode=merge", `{"apps":[{"name":"demo-job","project":"demo/job"}]}`},
			} {
				if code, body := polDo(t, apiGitHandler, ana, c[0], c[1], c[2]); code != 503 {
					t.Errorf("%s fails: %s %s: %d %s", part, c[0], c[1], code, body)
				}
			}
			if _, _, err := addPermanentExclude(ana, "demo-api", "", "x.log", "service"); !isDatabaseDown(err) {
				t.Errorf("%s fails: exclude: %v", part, err)
			}
		}, part)
	}
	polWhile(t, d, func() {
		if code, _ := polDo(t, apiGitHandler, ana, "DELETE", "/api/git/catalog/apps/demo-web", ""); code != 503 {
			t.Errorf("delete a service: %d", code)
		}
		if _, err := gitPlan(ana, "update", "", []int{1}); !isDatabaseDown(err) {
			t.Errorf("a plan without the ignored folders: %v", err)
		}
	}, "FROM git_workspace")
	cat, st := loadGitWorkspace(ana)
	if len(cat.Apps) != 2 || !slices.Contains(cat.IgnoreDirs, "private") || st.RefMode != "default" {
		t.Errorf("the catalog is now %+v, the settings %+v", cat, st)
	}
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM git_targets WHERE user_id=?`, ana).Scan(&n); n != 1 {
		t.Error("the target of the service is gone")
	}
}

// ─── AI ──────────────────────────────────────────────

func TestV1456PoliciesAI(t *testing.T) {
	d := newV1454DB(t)
	ana := polUser(t, "ana", false)
	conn := polConn(t, ana, "db", "SSH", "")
	polExec(t, `UPDATE connections SET tags='prod' WHERE id=?`, conn)
	polSettings(t, map[string]string{"ai_assistant": "all", "ai_mcp": "1", "ai_mode_rules": `[{"match":"tag","value":"prod","modes":["read_only"]}]`})
	if m := aiModesFor("panel", ana, conn); len(m) != 1 || m[0] != aiModeReadOnly {
		t.Fatalf("healthy: %v", m)
	}
	for _, part := range []string{"FROM connections c LEFT JOIN folders", "ai_profile"} {
		polWhile(t, d, func() {
			if m, err := readAIModes("panel", ana, conn); err == nil || len(m) > 0 {
				t.Errorf("%s: %v %v", part, m, err)
			}
		}, part)
	}

	// A session goes on when the policy cannot be read, but no step of it.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &aiSession{UserID: ana, ConnID: conn, Transport: "panel", Mode: aiModeAsk, ctx: ctx, cancel: cancel}
	polWhile(t, d, func() {
		if err := s.recheckMode(); err == nil || s.Mode != aiModeAsk || ctx.Err() != nil {
			t.Errorf("recheck: %v, mode %s, ended %v", err, s.Mode, ctx.Err())
		}
	}, "FROM connections c LEFT JOIN folders")

	polExec(t, `UPDATE users SET ai_blocked=1 WHERE id=?`, ana)
	if ok, _ := aiUserAllowed(ana); ok {
		t.Fatal("healthy: the account is blocked")
	}
	polWhile(t, d, func() {
		if ok, _ := aiUserAllowed(ana); ok {
			t.Error("a blocked account may use the AI")
		}
	}, "ai_blocked")
	polExec(t, `UPDATE users SET ai_blocked=0, ai_profile='full' WHERE id=?`, ana)

	// Not knowing the profile must not end connections either.
	polExec(t, `INSERT INTO mcp_tokens (user_id, name, token_hash, mode, created_at, expires_at, revoked_at) VALUES (?,'x','h','ask',?,?,'')`, ana, nowRFC(), time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	polWhile(t, d, func() {
		if n := mcpRevokeOutsideProfile(nil, ana, 0); n != 0 {
			t.Errorf("%d AI connections revoked", n)
		}
		mcpRevokeOutsideProfiles()
	}, "ai_profile")
	var live int
	if db.QueryRow(`SELECT COUNT(*) FROM mcp_tokens WHERE user_id=? AND revoked_at=''`, ana).Scan(&live); live != 1 {
		t.Error("the AI connection was revoked")
	}
}

// ─── route and options of a connection ───────────────

func TestV1456PoliciesRoute(t *testing.T) {
	d := newV1454DB(t)
	ana := polUser(t, "ana", false)
	jump := polConn(t, ana, "jump", "SSH", "")
	folder := polExec(t, `INSERT INTO folders (name, user_id, jump_conn_id) VALUES ('f',?,?)`, ana, jump)
	conn := polConn(t, ana, "desk", "RDP", `{"clipboard":"false","winrm":"https","winrm_verify":"true","bmc":"x"}`)
	polExec(t, `UPDATE connections SET folder_id=?, bmc='{"type":"redfish","host":"bmc.example.com","password":"x"}' WHERE id=?`, folder, conn)
	polSettings(t, map[string]string{"ai_windows": "1"})
	c := must(loadConnectionRaw(conn))
	if derefInt(c.JumpID) != jump || !must(winrmTargetForMode(c, "https")).Verify {
		t.Fatalf("healthy: %+v", c)
	}
	for _, part := range []string{"FROM folders", "COALESCE(options", "FROM connections WHERE id"} {
		polWhile(t, d, func() {
			if got, err := loadConnectionRaw(conn); !isDatabaseDown(err) {
				t.Errorf("%s: jump host %v, options %v, %v", part, got.JumpID, got.Options, err)
			}
		}, part)
	}
	polWhile(t, d, func() {
		if o, err := loadConnectionOptions(conn); err == nil {
			t.Errorf("options: %v", o)
		}
		if tg, err := winrmTargetForMode(c, "https"); err == nil {
			t.Errorf("PowerShell remoting without the certificate check: %+v", tg)
		}
	}, "COALESCE(options")
	polWhile(t, d, func() {
		if !bmcPasswordMoves(c, c) {
			t.Error("a BMC login that cannot be read needs no confirmation")
		}
		if err := saveBMC(c, &bmcConfig{Type: "redfish", Host: "bmc.example.com", Username: "u"}, ana); err == nil {
			t.Error("the stored password of the BMC was replaced by none")
		}
	}, "COALESCE(bmc")

	// A credential that cannot be read may be one that nothing protects.
	cred := polExec(t, `INSERT INTO credentials (owner_id, name, username, password, hosts, created_at, updated_at) VALUES (?,'c','root',?,'*.example.com',?,?)`, ana, encryptValue("x"), nowRFC(), nowRFC())
	login := Connection{UserID: ana, Host: "app.example.com", Protocol: "SSH", AuthMethod: "CREDENTIAL", CredentialID: &cred}
	if looseVaultPassword(Connection{}, login) {
		t.Fatal("healthy: the host list protects the password")
	}
	polWhile(t, d, func() {
		if !looseVaultPassword(Connection{}, login) {
			t.Error("the password may go anywhere without a confirmation")
		}
		if _, err := credentialFor(login); !isDatabaseDown(err) {
			t.Errorf("credentialFor: %v", err)
		}
	}, "FROM credentials WHERE id")
}

// ─── sessions that must be recorded ──────────────────

func TestV1456PoliciesSessionRefused(t *testing.T) {
	d := newV1454DB(t)
	ana := polUser(t, "ana", false)
	polExec(t, `UPDATE users SET recording_level='input' WHERE id=?`, ana)
	polSettings(t, map[string]string{"session_recording": "1", "audit_enabled": "1"})
	acc, c := &connAccess{UserID: ana}, Connection{ID: 1, UserID: ana, Name: "x", Host: "h.example.com", Protocol: "RDP"}
	req := httptest.NewRequest("GET", "/ws/ssh", nil)
	for _, part := range []string{"INSERT INTO terminal_sessions", "SELECT recording_level"} {
		polWhile(t, d, func() {
			ta, err := startTerminalSession(req, acc, c)
			if !isDatabaseDown(err) || !ta.ended.Load() {
				t.Errorf("%s: a terminal opens: %v", part, err)
			}
			if _, err := startDesktopSession(req, acc, c); !isDatabaseDown(err) {
				t.Errorf("%s: a desktop opens: %v", part, err)
			}
			s := &aiSession{ID: 1, UserID: ana, ConnID: 1}
			if err := s.startRecording(req); err == nil || s.rec != nil {
				t.Errorf("%s: an AI session starts: %v", part, err)
			}
		}, part)
	}
	ta, err := startTerminalSession(req, acc, c)
	if err != nil || ta.level != "input" || ta.ID == 0 {
		t.Errorf("healthy: %v %+v", err, ta)
	}
}

// ─── records that wait for the database ──────────────

// polLog collects the program log.
func polLog(t *testing.T) func() string {
	var mu sync.Mutex
	var buf bytes.Buffer
	log.SetOutput(writerFunc(func(p []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return buf.Write(p) }))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return func() string { mu.Lock(); defer mu.Unlock(); return buf.String() }
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func polActions(t *testing.T) (list []string) {
	t.Helper()
	if err := eachRow(`SELECT action FROM audit_log WHERE action LIKE 'v1456pol.%' OR action='security.audit_lost' ORDER BY id`, func(sc rowScanner) error {
		var a string
		err := sc.Scan(&a)
		list = append(list, a)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return list
}

func polFlushed(t *testing.T) {
	t.Helper()
	finishPendingWrites(10 * time.Second)
	waitDBUnused(t)
	if left := pendingWritesLeft(); len(left) > 0 {
		t.Fatalf("still waiting: %v", left)
	}
}

func TestV1456PoliciesAuditWaits(t *testing.T) {
	d := newV1454DB(t)
	ana := polUser(t, "ana", false)
	polSettings(t, map[string]string{"audit_enabled": "1", "alert_audit_off": "0"})
	logged := polLog(t)

	auditLog(nil, ana, "v1456pol.first", "t", nil)
	polWhile(t, d, func() {
		auditLog(nil, ana, "v1456pol.second", "t", map[string]string{"n": "2"})
		auditLog(nil, ana, "v1456pol.third", "t", nil)
	}, "INTO audit_log", "FROM users WHERE id")
	// The database is back, but the queue is not empty yet: this one may not go ahead of them.
	auditLog(nil, ana, "v1456pol.fourth", "t", nil)
	for _, a := range []string{"second", "third", "fourth"} {
		if !strings.Contains(logged(), "AUDIT action=v1456pol."+a) {
			t.Errorf("%s is not in the program log at once", a)
		}
	}
	polFlushed(t)
	if got, want := fmt.Sprint(polActions(t)), "[v1456pol.first v1456pol.second v1456pol.third v1456pol.fourth]"; got != want {
		t.Errorf("stored: %s, want %s", got, want)
	}
	if chain := verifyAuditChain(); !chain.OK || chain.Unsigned > 0 || chain.Checked < 4 {
		t.Errorf("the chain: %+v", chain)
	}
	var who, det string
	db.QueryRow(`SELECT username, details FROM audit_log WHERE action='v1456pol.second'`).Scan(&who, &det)
	if who != "#"+strconv.Itoa(ana) || det != `{"n":"2"}` {
		t.Errorf("the entry says %q %q", who, det)
	}
}

// One record that the database refuses for good neither blocks the others nor disappears silently.
func TestV1456PoliciesAuditRefused(t *testing.T) {
	d := newV1454DB(t)
	polSettings(t, map[string]string{"audit_enabled": "1", "alert_audit_off": "1"})
	logged := polLog(t)
	auditLogAs(nil, 0, "system", "v1456pol.first", "", nil)
	keepWrite("the bad record", func() error { return errors.New("value out of range") })
	auditLogAs(nil, 0, "system", "v1456pol.second", "", nil)
	polFlushed(t)
	if got, want := fmt.Sprint(polActions(t)), "[v1456pol.first v1456pol.second security.audit_lost]"; got != want {
		t.Errorf("stored: %s, want %s", got, want)
	}
	if !strings.Contains(logged(), "the bad record is lost") {
		t.Error("the program log does not name the lost record")
	}
	var det string
	db.QueryRow(`SELECT details FROM audit_log WHERE action='security.audit_lost'`).Scan(&det)
	if !strings.Contains(det, `"records":1`) {
		t.Errorf("details: %s", det)
	}
	alertCheck(alertInput{Action: "security.audit_lost", Username: "system", Details: map[string]interface{}{"records": 1.0, "since": "2026-10-01T00:00:00Z"}})
	db.QueryRow(`SELECT details FROM audit_log WHERE action='security.alert' AND target='audit_lost'`).Scan(&det)
	if !strings.Contains(det, "did not take 1 records") || !strings.Contains(det, "broj: 1") {
		t.Errorf("alert: %s", det)
	}
	_ = d
}

// The queue is bounded, and a stop does not wait for ever; both say what is missing.
func TestV1456PoliciesAuditLimits(t *testing.T) {
	d := newV1454DB(t)
	polSettings(t, map[string]string{"audit_enabled": "1"})
	logged := polLog(t)
	var stored int
	polWhile(t, d, func() {
		auditLogAs(nil, 0, "system", "v1456pol.first", "", nil)
		for i := 0; i < pendingWritesMax+1; i++ {
			keepWrite("record "+strconv.Itoa(i), func() error { stored++; return nil })
		}
		finishPendingWrites(50 * time.Millisecond)
	}, "INTO audit_log", "SET value=value")
	out := logged()
	if !strings.Contains(out, "record "+strconv.Itoa(pendingWritesMax-1)+" is lost") || !strings.Contains(out, "record "+strconv.Itoa(pendingWritesMax)+" is lost") {
		t.Error("what did not fit is not in the program log")
	}
	if !strings.Contains(out, strconv.Itoa(pendingWritesMax)+" writes could not be stored before WRM stopped") || !strings.Contains(out, "Audit entry v1456pol.first") {
		t.Error("the stop does not say what is missing")
	}
	polFlushed(t)
	if stored != pendingWritesMax-1 {
		t.Errorf("%d stored", stored)
	}
	if got, want := fmt.Sprint(polActions(t)), "[v1456pol.first security.audit_lost]"; got != want {
		t.Errorf("stored: %s, want %s", got, want)
	}
}

func TestV1456PoliciesRecordingWaits(t *testing.T) {
	d := newV1454DB(t)
	t.Setenv("WRM_RECORDINGS_DIR", t.TempDir())
	ana := polUser(t, "ana", false)
	polSettings(t, map[string]string{"session_recording": "1", "audit_enabled": "1"})
	ta := must(startTerminalSession(httptest.NewRequest("GET", "/ws/ssh", nil), &connAccess{UserID: ana}, Connection{ID: 1, UserID: ana, Name: "x", Host: "h.example.com"}))
	if !ta.connected(80, 24, "xterm") {
		t.Fatal("the session is not recorded")
	}
	polWhile(t, d, func() {
		ta.end("ended", nil)
		logFileTransferAs(ana, "v1456pol-ana", "", 0, transferRec{Direction: "download", SrcPath: "/etc/x", Status: "ok"})
		recordFileEdit(fileEditRec{UserID: ana, User: "v1456pol-ana", Source: "editor", Conn: Connection{ID: 1, Name: "x", Host: "h.example.com"}, Path: "/etc/x", Old: []byte("a\n"), New: []byte("b\n")})
	}, "INTO session_recordings", "UPDATE terminal_sessions", "INTO file_transfers", "INTO file_edits")
	polFlushed(t)
	for q, want := range map[string]int{
		`SELECT COUNT(*) FROM session_recordings WHERE session_id=` + strconv.FormatInt(ta.ID, 10):                  1,
		`SELECT COUNT(*) FROM terminal_sessions WHERE status='ended' AND id=` + strconv.FormatInt(ta.ID, 10):        1,
		`SELECT COUNT(*) FROM file_transfers WHERE src_path='/etc/x' AND username='v1456pol-ana'`:                   1,
		`SELECT COUNT(*) FROM file_edits WHERE path='/etc/x' AND username='v1456pol-ana' AND added=1 AND removed=1`: 1,
	} {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d %v", q, n, err)
		}
	}

	// A session that WRM did not end itself: the next start must still find its recording.
	started := time.Now().UTC()
	dir := filepath.Join(recordingsDir(), started.Format("2006"), started.Format("01"))
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "v1456pol-cut.cast.gz"), []byte("x"), 0o600)); err != nil {
		t.Fatal(err)
	}
	id := polExec(t, `INSERT INTO terminal_sessions (uid, user_id, username, conn_id, started_at, status) VALUES ('v1456pol-cut',?,'v1456pol-ana',1,?,'active')`, ana, started.Format(time.RFC3339))
	state := func() (status string, recordings int) {
		if err := db.QueryRow(`SELECT status, (SELECT COUNT(*) FROM session_recordings WHERE session_id=s.id) FROM terminal_sessions s WHERE id=?`, id).Scan(&status, &recordings); err != nil {
			t.Fatal(err)
		}
		return status, recordings
	}
	for _, part := range []string{"FROM session_recordings", "INTO session_recordings"} {
		polWhile(t, d, recoverTerminalSessions, part)
		if status, n := state(); status != "active" || n != 0 {
			t.Errorf("%s fails: %s with %d recordings", part, status, n)
		}
	}
	recoverTerminalSessions()
	if status, n := state(); status != "interrupted" || n != 1 {
		t.Errorf("recovered: %s with %d recordings", status, n)
	}
}

// ─── access rules ────────────────────────────────────

func TestV1456PoliciesJIT(t *testing.T) {
	d := newV1454DB(t)
	boss, ana := polUser(t, "boss", true), polUser(t, "ana", false)
	cred := polExec(t, `INSERT INTO credentials (owner_id, name, username, password, created_at, updated_at) VALUES (?,'c','root','x',?,?)`, ana, nowRFC(), nowRFC())
	prod, free := polConn(t, ana, "prod", "SSH", ""), polConn(t, ana, "free", "SSH", "")
	polExec(t, `UPDATE connections SET auth_method='CREDENTIAL', credential_id=?`, cred)
	polExec(t, `INSERT INTO access_rules (scope_kind, scope_value, owner_id, approvers, max_minutes, default_minutes, require_reason, applies_to_owner, created_by, created_at) VALUES ('connection',?,0,'operators',60,60,0,1,?,?)`, strconv.Itoa(prod), boss, nowRFC())
	tunnel := polExec(t, `INSERT INTO connection_tunnels (conn_id, user_id, name, kind, created_at) VALUES (?,?,'t','dynamic',?)`, prod, ana, nowRFC())
	proxy := polExec(t, `INSERT INTO proxies (owner_id, name, kind, tunnel_id, created_at, updated_at) VALUES (?,'p','wrm_tunnel',?,?,?)`, ana, tunnel, nowRFC(), nowRFC())
	polSettings(t, map[string]string{"jit_enabled": "1", "audit_enabled": "0"})

	login := must(loadConnectionRaw(free))
	ask := func() int {
		w := httptest.NewRecorder()
		if jitRequireForLogin(w, httptest.NewRequest("POST", "/", nil), ana, login) {
			return 200
		}
		return w.Code
	}
	if code := ask(); code != 403 {
		t.Fatalf("healthy: the login of a protected server needs access: %d", code)
	}
	polWhile(t, d, func() {
		if code := ask(); code != 503 {
			t.Errorf("the credential cannot be read: %d, want 503", code)
		}
	}, "FROM credentials WHERE id")
	login.CredentialID = new(int)
	*login.CredentialID = 999999
	if code := ask(); code != 200 {
		t.Errorf("a credential that does not exist opens nothing: %d", code)
	}

	// A connection that is not saved, through a tunnel on the protected server.
	through := Connection{UserID: ana, Name: "new", Protocol: "SSH", Host: "10.0.0.7", ProxyID: &proxy}
	if _, err := jitAllowsConn(ana, through); err == nil {
		t.Fatal("healthy: it reaches a protected server")
	}
	for _, part := range []string{"FROM proxies WHERE id", "FROM connection_tunnels WHERE id"} {
		polWhile(t, d, func() {
			if _, err := jitAllowsConn(ana, through); err == nil {
				t.Errorf("%s fails: the rule does not hold", part)
			}
			if err := jitGuardChange(nil, ana, func(ix *jitIndex) { through.ID = free; ix.setConn(through) }); err == nil {
				t.Errorf("%s fails: the change is allowed", part)
			}
			through.ID = 0
		}, part)
	}
}

// ─── lists that end early ────────────────────────────

func TestV1456PoliciesShortLists(t *testing.T) {
	d := newV1454DB(t)
	boss, ana, eve := polUser(t, "boss", true), polUser(t, "ana", false), polUser(t, "eve", false)
	polSettings(t, map[string]string{"allow_secret_export": "1"})
	in := func(q string) (n int) {
		t.Helper()
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Two accounts with the same address: WRM does not choose one.
	prov := polExec(t, `INSERT INTO oidc_providers (name, issuer, client_id, client_secret, enabled, created_at) VALUES ('v1456','https://idp.example.com','wrm','',1,?)`, nowRFC())
	for _, u := range []int{ana, eve} {
		polExec(t, `INSERT INTO user_identities (user_id, provider_id, subject, email, email_verified, created_at) VALUES (?,?,?,'same@example.com',1,?)`, u, prov, strconv.Itoa(u), nowRFC())
	}
	polCut(t, d, "FROM user_identities i", func() {
		if u := cfAccessLinkedUser("same@example.com"); u != 0 {
			t.Errorf("signed in as %d", u)
		}
	})

	// A rotation that does not know every server locks WRM out of the others.
	key := polExec(t, `INSERT INTO ssh_keys (user_id, name, private_key, created_at) VALUES (?,'k','x',?)`, ana, nowRFC())
	cred := polExec(t, `INSERT INTO credentials (owner_id, name, username, password, key_id, created_at, updated_at) VALUES (?,'c','root','x',?,?,?)`, ana, key, nowRFC(), nowRFC())
	folder := polExec(t, `INSERT INTO folders (name, user_id) VALUES ('f',?)`, ana)
	sub := polExec(t, `INSERT INTO folders (name, user_id, parent_id) VALUES ('sub',?,?)`, ana, folder)
	one, two := polConn(t, ana, "one", "SSH", ""), polConn(t, ana, "two", "SSH", "")
	polExec(t, `UPDATE connections SET auth_method='CREDENTIAL', credential_id=?, folder_id=?`, cred, sub)
	polCut(t, d, "FROM connections WHERE auth_method='CREDENTIAL'", func() {
		if hosts, _, err := rotationTargets(must(loadCredential(cred))); err == nil {
			t.Errorf("a rotation on %d of 2 servers", len(hosts))
		}
	})
	polWhile(t, d, func() {
		if used, err := keyUsage(key, ana); err == nil {
			t.Errorf("used by %v", used)
		}
	}, "FROM credentials WHERE owner_id")

	// A folder goes with everything in it, or stays.
	for _, part := range []string{"FROM folders f", "FROM connections WHERE user_id=? AND folder_id IN"} {
		polCut(t, d, part, func() {
			if _, _, err := deleteFolderTree(ana, folder); !isDatabaseDown(err) {
				t.Errorf("%s: %v", part, err)
			}
		})
	}
	if in(`SELECT COUNT(*) FROM folders`) != 2 || in(`SELECT COUNT(*) FROM connections`) != 2 {
		t.Error("a part of the folder is gone")
	}

	// The checks of a move need every connection that moves.
	polCut(t, d, "SELECT id, folder_id FROM connections", func() {
		if code, body := polDo(t, apiConnectionsBulkHandler, ana, "POST", "/api/connections/bulk", fmt.Sprintf(`{"action":"move","ids":[%d,%d],"folder_id":%d}`, one, two, folder)); code != 503 {
			t.Errorf("move: %d %s", code, body)
		}
	})
	if in(`SELECT COUNT(*) FROM connections WHERE folder_id=`+strconv.Itoa(sub)) != 2 {
		t.Error("connections were moved without the checks")
	}

	// An export is complete, or there is none.
	for i := range 2 {
		n := strconv.Itoa(i)
		polExec(t, `INSERT INTO snippets (user_id, name, command, created_at) VALUES (?,?,'x',?)`, ana, "s"+n, nowRFC())
		polExec(t, `INSERT INTO bookmarks (user_id, scope, scope_id, name, path, created_at) VALUES (?,'connection',?,?,'/x',?)`, ana, one, "b"+n, nowRFC())
		polExec(t, `INSERT INTO connection_tunnels (conn_id, user_id, name, kind, created_at) VALUES (?,?,?,'dynamic',?)`, one, ana, "t"+n, nowRFC())
		polExec(t, `INSERT INTO proxies (owner_id, name, kind, host, port, created_at, updated_at) VALUES (?,?,'socks5','p.example.com',1080,?,?)`, ana, "p"+n, nowRFC(), nowRFC())
		polExec(t, `INSERT INTO storages (user_id, name, endpoint, bucket, prefix, created_at) VALUES (?,?,'https://s3.example.com','b','',?)`, ana, "s"+n, nowRFC())
	}
	export := func() (int, string) { return polDo(t, apiExportHandler, ana, "GET", "/api/export", "") }
	if code, body := export(); code != 200 || !strings.Contains(body, `"p1"`) {
		t.Fatalf("export: %d %s", code, body)
	}
	for _, part := range []string{"FROM folders f", "FROM connections", "FROM snippets", "FROM bookmarks", "FROM connection_tunnels WHERE user_id", "FROM proxies WHERE owner_id", "FROM storages WHERE user_id"} {
		polCut(t, d, part, func() {
			if code, body := export(); code != 503 {
				t.Errorf("export while %q is cut: %d %s", part, code, body)
			}
		})
	}
	polWhile(t, d, func() {
		if code, _ := export(); code != 503 {
			t.Errorf("export without the name of a credential: %d", code)
		}
	}, "SELECT name FROM credentials")

	// Who loses access must lose it, or the answer says that nothing changed.
	share := polExec(t, `INSERT INTO share_links (owner_id, token, name, public, active, created_at, access_mode, guest_role, expires_at) VALUES (?,'v1456pol-share','x',0,1,?,'members','viewer','')`, ana, nowRFC())
	team := polExec(t, `INSERT INTO teams (name, description, created_at) VALUES ('v1456pol-team','',?)`, nowRFC())
	for _, u := range []int{boss, eve} {
		polExec(t, `INSERT INTO share_members (share_id, user_id, role, added_at) VALUES (?,?,'viewer',?)`, share, u, nowRFC())
		polExec(t, `INSERT INTO team_members (team_id, user_id, lead, added_at) VALUES (?,?,0,?)`, team, u, nowRFC())
		polExec(t, `INSERT INTO credential_grants (credential_id, user_id) VALUES (?,?)`, cred, u)
	}
	for _, i := range []int{one, two} {
		polExec(t, `INSERT INTO share_items (share_id, connection_id) VALUES (?,?)`, share, i)
	}
	for _, c := range []struct {
		part, table, path, body string
		h                       http.HandlerFunc
		user                    int
	}{
		{"FROM share_members WHERE", "share_members", "/api/shares/" + strconv.Itoa(share), fmt.Sprintf(`{"members":[{"user_id":%d,"role":"viewer"}]}`, boss), apiSharesByIDHandler, ana},
		{"FROM team_members WHERE", "team_members", "/api/admin/teams/" + strconv.Itoa(team), fmt.Sprintf(`{"members":[{"user_id":%d}]}`, boss), apiAdminTeamsHandler, boss},
		{"FROM credential_grants WHERE credential_id=? RETURNING", "credential_grants", "/api/credentials/" + strconv.Itoa(cred), fmt.Sprintf(`{"name":"c","username":"root","grants":[%d]}`, boss), apiCredentialsHandler, ana},
	} {
		before := in(`SELECT COUNT(*) FROM ` + c.table)
		polCut(t, d, c.part, func() {
			if code, body := polDo(t, c.h, c.user, "PUT", c.path, c.body); code != 503 {
				t.Errorf("%s: %d %s", c.table, code, body)
			}
		})
		if n := in(`SELECT COUNT(*) FROM ` + c.table); n != before {
			t.Errorf("%s: %d rows, before %d", c.table, n, before)
		}
	}
	// Changing the folders of a share must not take out its connections.
	polCut(t, d, "FROM share_items WHERE", func() {
		polDo(t, apiSharesByIDHandler, ana, "PUT", "/api/shares/"+strconv.Itoa(share), fmt.Sprintf(`{"folder_ids":[%d]}`, folder))
	})
	if n := in(`SELECT COUNT(*) FROM share_items WHERE connection_id IS NOT NULL`); n != 2 {
		t.Errorf("the share has %d of 2 connections", n)
	}
	if code, body := polDo(t, apiCredentialsHandler, ana, "PUT", "/api/credentials/"+strconv.Itoa(cred), fmt.Sprintf(`{"name":"c","username":"root","grants":[%d]}`, boss)); code != 200 || in(`SELECT COUNT(*) FROM credential_grants`) != 1 {
		t.Errorf("healthy: %d %s", code, body)
	}

	// Deleting what is in use.
	for _, c := range []struct {
		part, path string
		h          http.HandlerFunc
	}{
		{"FROM connections WHERE auth_method='CREDENTIAL'", "/api/credentials/" + strconv.Itoa(cred), apiCredentialsHandler},
		{"FROM credentials WHERE owner_id=? AND key_id", "/api/keys/" + strconv.Itoa(key), apiKeysHandler},
		{"FROM connections WHERE proxy_id", "/api/proxies/1", apiProxiesHandler},
	} {
		polWhile(t, d, func() {
			if code, body := polDo(t, c.h, ana, "DELETE", c.path, ""); code != 503 {
				t.Errorf("DELETE %s: %d %s", c.path, code, body)
			}
		}, c.part)
	}

	// The audit log for a file or a SIEM.
	auditLogAs(nil, 0, "system", "v1456pol.a", "", nil)
	auditLogAs(nil, 0, "system", "v1456pol.b", "", nil)
	polCut(t, d, "FROM audit_log WHERE", func() {
		if list, err := queryAudit(httptest.NewRequest("GET", "/api/admin/audit", nil), 100); err == nil {
			t.Errorf("an export with %d entries", len(list))
		}
		dest := &siemDest{Kind: "jsonl", URL: filepath.Join(t.TempDir(), "x.jsonl")}
		if n, err := siemDeliverBatch(dest); err == nil || dest.Cursor != 0 {
			t.Errorf("SIEM: %d entries, %v, cursor %d", n, err, dest.Cursor)
		}
	})
	ai := polExec(t, `INSERT INTO ai_sessions (user_id, conn_id, status, started_at) VALUES (?,?,'ended',?)`, ana, one, nowRFC())
	for range 2 {
		polExec(t, `INSERT INTO ai_messages (session_id, seq, ts, kind, actor, content, meta) VALUES (?,1,?,'user','','x','')`, ai, nowRFC())
	}
	polCut(t, d, "FROM ai_messages WHERE", func() {
		w := httptest.NewRecorder()
		if aiExportHandler(w, httptest.NewRequest("GET", "/", nil), ana, strconv.Itoa(ai)); w.Code != 503 {
			t.Errorf("AI export: %d %s", w.Code, w.Body)
		}
	})
}
