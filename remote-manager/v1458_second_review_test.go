package main

import (
	"crypto/tls"
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Somebody whom SCIM made an account for never gets a second one at another provider: that one
// would go on after the directory has ended the first.
func TestV1458ScimNoSecondAccount(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "r58-scim-admin", true)
	idp := newFakeIdP(t)
	useFakeIdP(t, idp)
	ssoTeam(t, admin)
	db.Exec(`UPDATE oidc_providers SET enabled=0`)
	oldID := newOIDCProvider(t, admin, idp, map[string]interface{}{"name": "R58 old"})
	var out map[string]interface{}
	if code := admin.jsonDo("POST", "/api/admin/scim", map[string]interface{}{"name": "R58 provisioning"}, &out); code != 200 {
		t.Fatalf("scim client: %d %v", code, out)
	}
	sc := &scimTestClient{t: t, srv: srv, token: out["token"].(string)}
	client := itoa(int(out["id"].(float64)))
	newID := newOIDCProvider(t, admin, idp, map[string]interface{}{"name": "R58 new"})
	signIn := func(provider int, name string) string {
		t.Helper()
		br := newBrowser(t, srv, idp)
		idp.next(map[string]interface{}{"sub": "id-" + name, "preferred_username": name, "groups": []string{"g-ops"}})
		br.get(srv.URL + "/api/auth/oidc/start?provider=" + strconv.Itoa(provider))
		var me map[string]interface{}
		br.jsonDo("GET", "/api/auth/me", nil, &me)
		u, _ := me["username"].(string)
		return u
	}
	for name, change := range map[string]func(){
		"r58-off":  func() { db.Exec(`UPDATE oidc_providers SET enabled=0 WHERE id=?`, oldID) },
		"r58-gone": func() { admin.jsonDo("DELETE", "/api/admin/oidc/"+itoa(oldID), nil, nil) },
	} {
		if c := sc.do("POST", "/Users", map[string]interface{}{"userName": name, "externalId": "id-" + name, "active": true}, nil); c != 201 {
			t.Fatalf("provision: %d", c)
		}
		change()
		if u := signIn(newID, name); u != "" {
			t.Errorf("%s: signed in as %q", name, u)
		}
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM users WHERE username LIKE ?`, name+"%").Scan(&n)
		if n != 1 {
			t.Errorf("%s has %d accounts", name, n)
		}
	}
	// Somebody whom SCIM does not know gets an account as before.
	if u := signIn(newID, "r58-other"); u != "r58-other" {
		t.Errorf("an account of the sign-in itself: %q", u)
	}
	if code := admin.jsonDo("PUT", "/api/admin/scim/"+client, map[string]interface{}{"provider_id": newID}, nil); code != 200 {
		t.Fatalf("choose the new provider: %d", code)
	}
	if u := signIn(newID, "r58-gone"); u != "r58-gone" {
		t.Errorf("after the administrator chose the provider: %q", u)
	}
}

// An administrator with break-glass and a grant for only one of the two servers of a tunnel.
func TestV1458BreakGlassTunnelWithOneGrant(t *testing.T) {
	j := newJ54(t, "r58bg")
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, j.admin.userID)
	other := newTestUser(t, j.admin.srv, "r58bg-second-admin", true)
	target := startTestSSHServer(t)
	_, port, _ := net.SplitHostPort(target)
	j.rule("connection", itoa(jitTestConn(t, j.user, "r58bg prod", target, "", nil)), nil)
	own := jitTestConn(t, j.admin, "r58bg own", target, "", nil)
	jump := jitTestConn(t, j.admin, "r58bg jump", startTestSSHServer(t), "", nil)
	j.rule("connection", itoa(jump), nil)
	for name, conn := range map[string]int{"the server it runs over": jump, "the server it leads to": own} {
		req := jitRequestAccess(t, j.admin, map[string]interface{}{"conn_id": conn, "reason": "maintenance"})
		if code := other.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/approve", req.ID), map[string]interface{}{}, nil); code != 200 {
			t.Fatalf("approve: %d", code)
		}
		d := ltTunnels(t, j.admin, jump, "manual", 1)[0]
		db.Exec(`UPDATE connection_tunnels SET target_port=? WHERE id=?`, atoiOr(port, 0), d.ID)
		if code, msg := a58StartTunnel(j.admin, d, ""); code == 200 || !strings.Contains(msg, "reason") {
			t.Errorf("a grant for %s, no reason: %d %s", name, code, msg)
		}
		if code, msg := a58StartTunnel(j.admin, d, "outage"); code != 200 {
			t.Errorf("a grant for %s and break-glass: %d %s", name, code, msg)
		}
		j.admin.jsonDo("POST", fmt.Sprintf("/api/access/requests/%d/revoke", req.ID), map[string]interface{}{}, nil)
	}
}

// The files that need an approval need it in a search through their folder as well.
func TestV1458AIGrepInSecretFolders(t *testing.T) {
	newTestServer(t)
	for _, c := range []string{
		"grep -rn --include=debian.cnf '' /etc/mysql",
		"grep -rn --include='*.cnf' --exclude=.my.cnf password /etc",
		"grep -rn --include=users '' /etc/dovecot",
		"grep -rn --include='passwd*' '' /etc",
		"grep -rn --include='*.txt' '' /var/lib/cloud",
		"grep -rn --include='*.txt' '' /var/lib/cloud/instances/i-1",
		"grep -rn --include='*.txt' '' /var/lib/clou*",
		"grep -rn --include=instance-data-sensitive.json '' /run/cloud-init",
		"find /var/lib/cloud -name '*.txt' -print0 | xargs -0 cat",
		"grep -rn --include='*.conf' '' /etc/wireguard",
		"grep -rn --include='*.conf' '' /etc/kubernetes",
		"cd /etc && grep -rn --include='*.conf' '' wireguard",
	} {
		if classifyReadOnly(c).ReadOnly {
			t.Errorf("read-only: %s", c)
		}
	}
	for _, c := range []string{
		"grep -rn --include='*.conf' listen /etc",
		"grep -rn --include='*.conf' listen /etc/nginx",
		"grep -rn --include='*.cnf' --exclude=.my.cnf --exclude=debian.cnf max_connections /etc/mysql",
		"grep -rn --include='*.log' error /var/lib/cloud",
		"grep -rn --include='*.txt' x /srv/app",
		"find /etc -name '*.conf' -print0 | xargs -0 grep listen",
	} {
		if v := classifyReadOnly(c); !v.ReadOnly {
			t.Errorf("should run without a question: %s (%s)", c, v.Reason)
		}
	}
	if v := classifyReadOnly("grep -rn --include='*.cnf' x /etc/mysql"); !strings.Contains(v.Reason, "--exclude='debian.cnf'") {
		t.Errorf("the advice leads to a refusal: %s", v.Reason)
	}
}

// Taking access away stays possible for an auditor, and the Git server is not asked with a token.
func TestV1458AuditorTakesBack(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "r58-auditor", false)
	setRole(t, u.userID, userRoleAuditor)
	for _, q := range [][2]string{{"POST", "/api/access/requests/999999/cancel"}, {"DELETE", "/api/mcp/grants/999999"}} {
		if code, refused, raw := auditorAnswer(u, q[0], q[1], ""); refused || code != 404 {
			t.Errorf("%s %s: %d %s", q[0], q[1], code, raw)
		}
	}
	for _, q := range [][2]string{{"PUT", "/api/mcp/grants/999999"}, {"POST", "/api/access/requests/999999/approve"},
		{"GET", "/api/git/activity?app=demo-api&refresh=1"}, {"GET", "/api/git/activity/export.csv?app=demo-api"}} {
		if _, refused, raw := auditorAnswer(u, q[0], q[1], "{}"); !refused {
			t.Errorf("%s %s: %s", q[0], q[1], raw)
		}
	}
}

// The pages of an app cannot bring the reason of break-glass, so opening one with it would lead
// nowhere, and a header of the app must not use it.
func TestV1458AddonAppHasNoBreakGlass(t *testing.T) {
	newTestServer(t)
	keepJIT(t)
	admin := newTestUser(t, newTestServer(t), "r58-bg-app", true)
	db.Exec(`UPDATE users SET break_glass=1 WHERE id=?`, admin.userID)
	conn := admin.addConnection("r58-bg-app", "192.0.2.7:22")
	setSetting("jit_enabled", "1")
	jitCreateRule(t, admin, map[string]interface{}{"scope_kind": "connection", "scope_value": itoa(conn), "approvers": "admins"})
	r := httptest.NewRequest("GET", "http://app.example.com/", nil)
	r.Header.Set("X-WRM-BreakGlass-Reason", "made up by the app")
	start := lastAuditID()
	if _, err := addonAppWindowMayReach(r, admin.userID, addonAppConf{ConnID: conn}); err == nil || !strings.Contains(err.Error(), "does not open addon apps") {
		t.Errorf("the window of an app: %v", err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='access.break_glass' AND id>?`, start).Scan(&n)
	if n != 0 {
		t.Error("an audit entry for break-glass that was not used")
	}
}

// A syslog server that has read everything and then closes with a reset has taken the entries.
func TestV1458SyslogClosesWithReset(t *testing.T) {
	saved := siemSyslogWait
	siemSyslogWait = 300 * time.Millisecond
	defer func() { siemSyslogWait = saved }()
	ca, pair := v1458Cert(t)
	admin := newTestUser(t, newTestServer(t), "r58-siem", true)
	confirmStepUp(admin)
	addr := v1458Syslog(t, &tls.Config{Certificates: []tls.Certificate{pair}}, func(c *tls.Conn) {
		io.Copy(io.Discard, c)
		c.NetConn().(*net.TCPConn).SetLinger(0)
		c.NetConn().Close()
	})
	sid := newSIEM(t, admin, map[string]interface{}{"name": "r58 reset", "kind": "syslog", "url": addr, "config": map[string]interface{}{"ca_pem": ca}})
	defer db.Exec(`DELETE FROM siem_destinations WHERE id=?`, sid)
	before, _ := loadSIEM(sid)
	auditLogAs(nil, admin.userID, "r58-siem", "auth.login_failed", "x", nil)
	siemFlush()
	if d, _ := loadSIEM(sid); d.Cursor <= before.Cursor || d.LastError != "" {
		t.Errorf("cursor %d -> %d, error %q", before.Cursor, d.Cursor, d.LastError)
	}
}

// While one entry waits for its last try, an index that refuses everything drops nothing.
func TestV1458ElasticOutageKeepsEntries(t *testing.T) {
	p := &siemParts{taken: map[int64]bool{}, tries: map[int64]int{}, why: map[int64]string{}}
	rows := []siemRow{{ID: 1}, {ID: 2}}
	round := func(refused ...int64) []siemRow {
		left := p.open(rows)
		docs := map[int]siemDocAnswer{}
		for i, r := range left {
			for _, id := range refused {
				if r.ID == id {
					docs[i] = siemDocAnswer{400, "refused"}
				}
			}
		}
		skipped, _ := p.settle(left, &siemRefused{docs: docs})
		return skipped
	}
	round(1)
	rows = append(rows, siemRow{ID: 3}, siemRow{ID: 4})
	for range siemDocTries + 2 {
		if s := round(1, 3, 4); len(s) > 0 {
			t.Fatalf("%d entries dropped although the index takes nothing", len(s))
		}
	}
	for range siemDocTries {
		if s := round(1); len(s) > 0 {
			if len(s) != 1 || s[0].ID != 1 || !p.taken[3] || !p.taken[4] {
				t.Errorf("dropped %v", s)
			}
			return
		}
	}
	t.Error("entry 1 blocks the export for ever")
}

// The answer to a write is lost, WRM repeats it and meets its own object.
func TestV1458StorageLostAnswer(t *testing.T) {
	setSetting("storages_enabled", "1")
	bucket := &v1458Bucket{s3Stub: newS3Stub(t, "wrm-test-bucket", "AKIASTORAGE", "secret-storage-key")}
	var lose atomic.Int32
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && lose.Add(-1) >= 0 {
			bucket.ServeHTTP(httptest.NewRecorder(), r)
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		bucket.ServeHTTP(w, r)
	}))
	t.Cleanup(s3.Close)
	u := newTestUser(t, newTestServer(t), "r58-storage", false)
	var c Storage
	u.jsonDo("POST", "/api/storages", map[string]interface{}{"name": "r58", "endpoint": s3.URL, "region": "us-east-1",
		"bucket": "wrm-test-bucket", "prefix": "team-a", "path_style": true, "access_key": "AKIASTORAGE", "secret": "secret-storage-key",
		"allow_write": true, "allow_delete": true, "allow_upload": true}, &c)
	base := "/api/storages/" + strconv.Itoa(c.ID)
	lose.Store(1)
	if code := u.jsonDo("PUT", base+"/object?key=a.txt", "hello", nil); code != 200 {
		t.Errorf("upload: %d", code)
	}
	content := bucket.content("a.txt")
	lose.Store(1)
	if code := u.jsonDo("POST", base+"/move", map[string]interface{}{"from": "a.txt", "to": "b.txt"}, nil); code != 200 {
		t.Errorf("move: %d", code)
	}
	if a, b := bucket.content("a.txt"), bucket.content("b.txt"); a != "(missing)" || b != content {
		t.Errorf("after the move: %q and %q", a, b)
	}
	// Something else under that name still stops both.
	if code := u.jsonDo("PUT", base+"/object?key=c.txt", "other", nil); code != 200 {
		t.Fatalf("upload: %d", code)
	}
	if code := u.jsonDo("POST", base+"/move", map[string]interface{}{"from": "b.txt", "to": "c.txt"}, nil); code != 409 {
		t.Errorf("move over another object: %d", code)
	}
}

// A configuration that did not fit into the temporary folder never replaces the real one, and the
// sshd of older systems is asked again with a connection.
func TestV1458SSHCAInstallHelperTrouble(t *testing.T) {
	const cfg = "Port 22\nPasswordAuthentication no\nAllowUsers alice\nMatch User backup\n  ForceCommand internal-sftp\n"
	for name, c := range map[string]struct {
		tool, script, want, cfg string
	}{
		"a full temporary folder": {"grep", "#!/bin/sh\nhead -c 20\necho 'grep: write error' >&2\nexit 2\n", "WRM_CA_TEMP_FAILED", cfg},
		"sshd before 7.9": {"sshd", "#!/bin/sh\n[ \"$1\" = -T ] && [ \"$2\" != -C ] && { echo \"'Match User' in configuration but 'user' not in connection test specification.\" >&2; exit 255; }\nexec sh ROOT/fake-sshd.sh \"$@\"\n",
			"WRM_CA_INSTALLED block", "# BEGIN WRM SSH CA\nTrustedUserCAKeys ROOT/wrm_user_ca.pub\n# END WRM SSH CA\n" + cfg},
	} {
		t.Run(name, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			os.WriteFile(filepath.Join(root, "sshd_config"), []byte(cfg), 0o600)
			sshd := "sh " + fakeSSHD(t, root)
			os.WriteFile(filepath.Join(bin, c.tool), []byte(strings.ReplaceAll(c.script, "ROOT", root)), 0o700) // #nosec G306 -- a program of this test
			if c.tool == "sshd" {
				sshd = filepath.Join(bin, "sshd")
			}
			old := []string{sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHD, sshCAInstallSSHDReload}
			sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHD, sshCAInstallSSHDReload = root, "SU=", sshd, "echo x >> '"+root+"/reloaded'"
			script := sshCAInstallScript()
			sshCAInstallDir, sshCAInstallPrivilege, sshCAInstallSSHD, sshCAInstallSSHDReload = old[0], old[1], old[2], old[3]
			cmd := exec.Command("sh", "-c", script) // #nosec G204 -- the script under test
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
			cmd.Stdin = strings.NewReader("ssh-ed25519 AAAA wrm\n")
			out, err := cmd.CombinedOutput()
			if !strings.Contains(string(out), c.want) {
				t.Errorf("%v, want %q:\n%s", err, c.want, out)
			}
			if b, _ := os.ReadFile(filepath.Join(root, "sshd_config")); string(b) != strings.ReplaceAll(c.cfg, "ROOT", root) {
				t.Errorf("sshd_config:\n%s", b)
			}
			if _, rerr := os.Stat(filepath.Join(root, "reloaded")); (rerr == nil) != (err == nil) {
				t.Errorf("sshd reloaded: %v, script: %v", rerr == nil, err)
			}
		})
	}
}

// A damaged table does not keep a WRM from starting that ran with it before.
func TestV1458DamagedTableStarts(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	e.seed(v1452FileKey(t, e.db+".key"))
	v1458Exec(e, `DELETE FROM app_settings WHERE key=?`, "_"+keyCheckSetting)
	func() {
		d := e.open()
		defer d.Close()
		v1452Exec(t, d, `INSERT INTO file_transfers (ts, direction, src_path) SELECT 'x', 'up', hex(randomblob(300)) FROM (WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<200) SELECT i FROM n)`)
		var page, size int
		err := d.QueryRow(`SELECT MAX(pageno) FROM dbstat WHERE name='file_transfers' AND pagetype='leaf'`).Scan(&page)
		if err == sql.ErrNoRows || err != nil {
			t.Skipf("no dbstat in this SQLite: %v", err)
		}
		d.QueryRow(`PRAGMA page_size`).Scan(&size)
		v1452Exec(t, d, `PRAGMA wal_checkpoint(TRUNCATE)`)
		f, err := os.OpenFile(e.db, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		f.WriteAt(make([]byte, size), int64(page-1)*int64(size))
	}()
	e.start()
	if v1458Setting(e, keyCheckSetting) != "" {
		t.Error("the key counts as checked")
	}
}

func TestV1458HealthNeedsSpace(t *testing.T) {
	for _, c := range []struct {
		checks map[string]string
		want   bool
	}{
		{map[string]string{"database": "ok", "disk": "full"}, true},
		{map[string]string{"database": "ok", "disk": "full", "encryption_key": "missing"}, false},
		{map[string]string{"database": "ok", "disk": "ok"}, false},
		{nil, false},
	} {
		if got := healthNeedsSpace(c.checks); got != c.want {
			t.Errorf("%v: %v", c.checks, got)
		}
	}
}

// A sign-out that comes while an event stream is being opened ends it as well.
func TestV1458StreamOpenedDuringSignOut(t *testing.T) {
	u := newTestUser(t, newTestServer(t), "r58-stream", false)
	r := httptest.NewRequest("GET", "/ws/events", nil)
	r.AddCookie(u.cookie)
	open, done := signInStream(r, u.userID)
	if open.Context().Err() != nil {
		t.Error("the stream of a signed-in page ended")
	}
	done()
	db.Exec(`DELETE FROM auth_sessions WHERE user_id=?`, u.userID)
	late, done := signInStream(r, u.userID)
	defer done()
	if late.Context().Err() == nil {
		t.Error("the page gets WRM's events after the sign-out")
	}
}
