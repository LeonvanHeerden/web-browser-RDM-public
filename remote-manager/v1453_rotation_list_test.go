package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The rotation list, and the audit entries of wrm commands (v14.53.0).

// v1453Insert writes one row; columns that need a value and have none get an empty one.
func v1453Insert(t *testing.T, d *sql.DB, table string, vals map[string]interface{}) {
	t.Helper()
	rows, err := d.Query(`SELECT name, type FROM pragma_table_info(?) WHERE "notnull"=1 AND dflt_value IS NULL AND pk=0`, table)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]interface{}{}
	for rows.Next() {
		var n, typ string
		rows.Scan(&n, &typ)
		all[n] = ""
		if strings.HasPrefix(strings.ToUpper(typ), "INT") {
			all[n] = 0
		}
	}
	rows.Close()
	for k, v := range vals {
		all[k] = v
	}
	var cols, marks []string
	var args []interface{}
	for k, v := range all {
		cols, marks, args = append(cols, quoteIdent(k)), append(marks, "?"), append(args, v)
	}
	v1452Exec(t, d, `INSERT INTO `+quoteIdent(table)+` (`+strings.Join(cols, ",")+`) VALUES (`+strings.Join(marks, ",")+`)`, args...)
}

// v1453Seed stores one secret of every kind and returns every value that must stay out of the list.
func v1453Seed(t *testing.T, e *v1452Env, key []byte) (canaries []string) {
	t.Helper()
	d := e.open()
	defer d.Close()
	secret := func(what string) string {
		canaries = append(canaries, "canary-"+what)
		return v1452Encrypt(t, key, "canary-"+what)
	}
	plain := func(what string) string { canaries = append(canaries, "canary-"+what); return "canary-" + what }
	type row = map[string]interface{}
	ins := func(table string, r row) { t.Helper(); v1453Insert(t, d, table, r) }

	ins("users", row{"id": 7, "username": "ana", "password_hash": plain("hash-ana"), "is_admin": 1, "totp_secret": secret("totp"), "totp_enabled": 1, "recovery_codes": plain("recovery")})
	ins("users", row{"id": 8, "username": "ivo", "password_hash": plain("hash-ivo"), "disabled": 1})
	ins("users", row{"id": 9, "username": "sso-only", "password_hash": plain("hash-sso"), "sso_only": 1})
	ins("users", row{"id": 10, "username": "from-ldap", "password_hash": plain("hash-ldap")})
	ins("ldap_identities", row{"user_id": 10, "directory_id": 1})
	ins("ssh_ca_keys", row{"id": 1, "state": "active", "private_key": secret("ca")})
	ins("ssh_ca_keys", row{"id": 2, "state": "retired", "private_key": secret("ca-old")})
	ins("ssh_keys", row{"id": 3, "user_id": 7, "name": "deploy key", "private_key": secret("key"), "fingerprint": "SHA256:demo"})
	ins("credentials", row{"id": 4, "owner_id": 7, "name": "root on web", "username": "root", "password": secret("cred"), "pending_password": secret("cred-pending")})
	ins("credentials", row{"id": 5, "owner_id": 7, "name": "by key", "username": "root", "key_id": 3, "password": ""})
	ins("connections", row{"id": 20, "user_id": 7, "name": "demo-web", "protocol": "SSH", "host": "192.0.2.20", "username": "root", "auth_method": "PASSWORD", "password": secret("conn"), "private_key": secret("conn-key"), "key_path": "/home/demo/.ssh/id"})
	ins("connections", row{"id": 21, "user_id": 7, "name": "demo-api", "host": "192.0.2.21", "auth_method": "CREDENTIAL", "credential_id": 4})
	ins("connections", row{"id": 22, "user_id": 7, "name": "demo-db", "host": "192.0.2.22", "auth_method": "CREDENTIAL", "credential_id": 5})
	ins("connections", row{"id": 23, "user_id": 7, "name": "demo-ca", "host": "192.0.2.23", "auth_method": "WRM_CA"})
	ins("connections", row{"id": 24, "user_id": 7, "name": "demo-bmc", "host": "192.0.2.24", "options": `{"bmc":{"type":"redfish","password":"` + secret("bmc") + `"}}`})
	ins("connection_secrets", row{"conn_id": 20, "name": "db_password", "value": secret("conn-secret")})
	ins("proxies", row{"id": 1, "owner_id": 7, "name": "office proxy", "host": "192.0.2.30", "port": 3128, "username": "p", "password": secret("proxy")})
	ins("oidc_providers", row{"id": 1, "name": "Demo ID", "issuer": "https://id.example.com", "client_id": "wrm", "client_secret": secret("oidc")})
	ins("ldap_directories", row{"id": 1, "name": "Demo directory", "url": "ldaps://ldap.example.com", "bind_dn": "cn=wrm", "bind_password": secret("ldap")})
	ins("storages", row{"id": 1, "user_id": 7, "name": "vault", "endpoint": "https://s3.example.com", "bucket": "b", "access_key": "AKIADEMO", "secret": secret("s3")})
	ins("git_sources", row{"id": 1, "user_id": 7, "name": "demo git", "url": "https://git.example.com", "token": secret("git"), "write_token": secret("git-write"), "hook_secret": secret("git-hook")})
	ins("git_feeds", row{"id": 1, "user_id": 7, "name": "demo feed", "url": "https://git.example.com/feed", "header_name": "X-Key", "header_value": secret("feed")})
	ins("git_pipelines", row{"user_id": 7, "app": "demo-app", "url": "https://ci.example.com", "token": secret("pipeline")})
	ins("inventory_sources", row{"id": 1, "user_id": 7, "kind": "netbox", "url": "https://netbox.example.com", "token": secret("netbox")})
	ins("monitor_profiles", row{"conn_id": 20, "user_id": 7, "config": v1452Encrypt(t, key, `{"mode":"api","api_url":"https://mon.example.com","api_token":"`+plain("monitor")+`"}`)})
	ins("monitor_profiles", row{"conn_id": 21, "user_id": 7, "config": v1452Encrypt(t, key, `{"mode":"ssh"}`)})
	ins("ai_providers", row{"id": 1, "scope": "global", "name": "Demo AI", "kind": "openai", "secret": secret("ai")})
	ins("siem_destinations", row{"id": 1, "name": "Demo SIEM", "kind": "http", "url": "https://siem.example.com", "secret": secret("siem")})
	ins("notify_channels", row{"id": 1, "name": "Ops chat", "kind": "webhook", "config": `{"url":"` + secret("hook-url") + `","headers":{"token":"` + secret("hook-token") + `"},"plain":"x"}`})
	ins("mail_settings", row{"id": 1, "host": "mail.example.com", "port": 587, "username": "wrm@example.com", "password_enc": secret("mail")})
	ins("addon_instances", row{"id": 1, "name": "=cmd|' /C calc'!A0", "addon_id": "demo-addon"})
	ins("addon_secrets", row{"instance_id": 1, "user_id": 7, "name": "api", "value": secret("addon")})
	ins("user_identities", row{"id": 1, "user_id": 9, "provider_id": 1, "subject": "s", "email": "user@example.com", "refresh_token": secret("refresh")})
	ins("mcp_tokens", row{"id": 1, "user_id": 7, "name": "laptop", "kind": "oauth", "token_hash": plain("mcp-hash")})
	ins("mcp_tokens", row{"id": 2, "user_id": 7, "name": "revoked one", "kind": "oauth", "token_hash": plain("mcp-old"), "revoked_at": nowRFC()})
	ins("mcp_tokens", row{"id": 3, "user_id": 7, "name": "expired one", "kind": "oauth", "token_hash": plain("mcp-expired"), "expires_at": "2020-01-01T00:00:00Z"})
	ins("scim_clients", row{"id": 1, "name": "Entra", "created_by": "ana", "token_hash": plain("scim-hash")})
	ins("share_links", row{"id": 1, "name": "for a guest", "owner_id": 7, "active": 1, "password_hash": plain("share-hash")})
	ins("file_edits", row{"username": "ana", "source": "editor", "path": "/etc/demo", "diff": secret("diff")})
	ins("app_settings", row{"key": "_backup_state", "value": `{"report_hash":"` + plain("report-hash") + `","report_by":"ana"}`})
	// what a later version may add without telling this list
	v1452Exec(t, d, `CREATE TABLE v1453_new (id INTEGER PRIMARY KEY, thing TEXT)`)
	v1452Exec(t, d, `INSERT INTO v1453_new (thing) VALUES (?), (?), ('no secret')`, secret("new-1"), secret("new-2"))
	return canaries
}

func TestV1453RotationListNamesEverySecret(t *testing.T) {
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	key := v1452FileKey(t, e.db+".key")
	canaries := append(v1453Seed(t, e, key), fmt.Sprintf("%x", key), "env-canary")
	for _, f := range []string{"wrm.db.bitwarden/7/data.json.enc", "wrm.db.medium/users/7/preferences.enc"} {
		p := filepath.Join(e.dir, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(v1452Encrypt(t, key, "canary-file")), 0o600)
	}
	before, _ := os.ReadFile(e.db)
	env := []string{"WRM_DEMO_TOKEN=env-canary", "WRM_DEMO_TOKEN_FILE=/run/demo", "PATH_TOKEN=env-canary"}

	code, out := e.main("-rotation-list -format json", env...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var l rotationList
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &l); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if after, _ := os.ReadFile(e.db); !bytes.Equal(before, after) {
		t.Error("the list changed the database")
	}
	find := func(kind, name string) *rotationItem {
		for i := range l.Items {
			if it := &l.Items[i]; it.Kind == kind && strings.Contains(it.Name, name) {
				return it
			}
		}
		return nil
	}
	seen := map[string]bool{}
	for _, it := range l.Items {
		seen[it.Kind] = true
		if it.Action == "" || it.Name == "" || len(it.Secrets) == 0 {
			t.Errorf("incomplete: %+v", it)
		}
	}
	for _, k := range rotationKinds {
		if !seen[k.kind] && k.kind != "keystore_login" && k.kind != "tls_key" { // not on this installation
			t.Errorf("no item of the kind %q", k.kind)
		}
	}
	for _, w := range []struct {
		kind, name, owner, secrets, target string
		used                               string
	}{
		{"ssh_ca", "active", "", "private_key", "", "demo-ca (192.0.2.23)"},
		{"ssh_key", "deploy key", "ana", "private_key", "SHA256:demo", "demo-db (192.0.2.22)"},
		{"credential", "root on web", "ana", "password pending_password", "root", "demo-api (192.0.2.21)"},
		{"connection", "demo-web", "ana", "password private_key private_key_file", "SSH root@192.0.2.20", ""},
		{"bmc", "demo-bmc", "ana", "bmc.password", "192.0.2.24", ""},
		{"connection_secret", "demo-web: db_password", "ana", "value", "192.0.2.20", ""},
		{"git_source", "demo git", "ana", "token write_token webhook_secret", "https://git.example.com", ""},
		{"monitoring", "demo-web", "ana", "api_token", "https://mon.example.com", ""},
		{"notify_channel", "Ops chat", "", "headers.token url", "webhook", ""},
		{"user_password", "ana", "ana", "password_hash", "WRM administrator", ""},
		{"user_password", "ivo", "ivo", "password_hash", "WRM (disabled)", ""},
		{"user_2fa", "ana", "ana", "totp_secret recovery_codes", "WRM", ""},
		{"directory_session", "user@example.com", "sso-only", "refresh_token", "https://id.example.com", ""},
		{"access_token", "laptop", "ana", "token_hash", "oauth", ""},
		{"share_link", "for a guest", "ana", "link password_hash", "WRM", ""},
		{"report_token", "restore test", "ana", "token_hash", "", ""},
		{"bitwarden_profile", "ana", "ana", "data.json.enc", "", ""},
		{"medium_profile", "ana", "ana", "preferences.enc", "", ""},
		{"environment", "WRM_DEMO_TOKEN", "", "value", "", ""},
	} {
		it := find(w.kind, w.name)
		if it == nil {
			t.Errorf("%s %q is missing", w.kind, w.name)
			continue
		}
		if it.Owner != w.owner || strings.Join(it.Secrets, " ") != w.secrets || w.target != "" && it.Target != w.target || strings.Join(it.UsedBy, " ") != w.used {
			t.Errorf("%s: %+v, want %+v", w.kind, *it, w)
		}
	}
	for kind, name := range map[string]string{"user_password": "sso-only", "access_token": "one", "monitoring": "demo-api", "environment": "_FILE", "credential": "by key"} {
		if it := find(kind, name); it != nil {
			t.Errorf("%s: %+v needs no replacement", kind, *it)
		}
	}
	if find("user_password", "from-ldap") != nil || find("environment", "PATH_TOKEN") != nil {
		t.Error("a password of the directory or a variable of another program is listed")
	}
	if it := find("other", "v1453_new.thing"); it == nil || it.Count != 2 || l.Summary["other"] != 2 {
		t.Errorf("the unknown column: %+v, summary %v", it, l.Summary)
	}
	if l.Items[0].Kind != "encryption_key" || l.Items[len(l.Items)-1].Kind != "other" {
		t.Errorf("order: %s … %s", l.Items[0].Kind, l.Items[len(l.Items)-1].Kind)
	}

	code, table := e.main("-rotation-list -format csv", env...)
	if code != 0 {
		t.Fatalf("csv: exit %d\n%s", code, table)
	}
	_, body, _ := strings.Cut("\n"+table, "\nkind,") // after the lines on stderr
	recs, err := csv.NewReader(strings.NewReader("kind," + body)).ReadAll()
	if err != nil || len(recs) != len(l.Items)+1 {
		t.Fatalf("csv: %d rows for %d items: %v", len(recs), len(l.Items), err)
	}
	for _, r := range recs {
		for _, v := range r {
			if v != "" && strings.ContainsRune("=+-@", rune(v[0])) {
				t.Errorf("a spreadsheet runs this cell: %q", v)
			}
		}
	}
	for _, c := range append(canaries, encPrefix) {
		if strings.Contains(out, c) {
			t.Errorf("json contains %q", c)
		}
		if strings.Contains(table, c) {
			t.Errorf("csv contains %q", c)
		}
	}

	// Without the key the list stays complete.
	os.Rename(e.db+".key", e.db+".key.away")
	code, out = e.main("-rotation-list -format json")
	if code != 0 || !strings.Contains(out, "api_token (if one was entered)") {
		t.Errorf("without the key: exit %d\n%s", code, truncateStr(out, 600))
	}
	if _, err := os.Stat(e.db + ".key"); err == nil {
		t.Error("the list made a new key")
	}
}

// A database of an older version (a restored backup) has fewer tables; the list says so.
func TestV1453RotationListOlderDatabase(t *testing.T) {
	clearKeystoreEnv(t)
	d, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	key := v1452Random(32)
	v1452Exec(t, d, `CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT)`)
	v1452Exec(t, d, `CREATE TABLE ssh_keys (id INTEGER PRIMARY KEY, user_id INTEGER, name TEXT, private_key TEXT, fingerprint TEXT, created_at TEXT)`)
	v1452Exec(t, d, `CREATE TABLE proxies (id INTEGER PRIMARY KEY, password TEXT)`)
	v1452Exec(t, d, `INSERT INTO ssh_keys (name, private_key) VALUES ('old key', ?)`, v1452Encrypt(t, key, "x"))
	v1452Exec(t, d, `INSERT INTO proxies (password) VALUES (?)`, v1452Encrypt(t, key, "x"))
	l, err := buildRotationList(context.Background(), d, key)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(l.Skipped, "credential") || !slices.Contains(l.Skipped, "proxy") || slices.Contains(l.Skipped, "ssh_key") || l.Summary["ssh_key"] != 1 {
		t.Errorf("skipped %v, summary %v", l.Skipped, l.Summary)
	}
	if !slices.ContainsFunc(l.Items, func(it rotationItem) bool { return it.Kind == "other" && it.Name == "proxies.password" }) {
		t.Errorf("a secret of a table the query could not read is lost: %+v", l.Items)
	}
}

func TestV1453RotationListAPI(t *testing.T) {
	srv := newTestServer(t)
	admin, member := newTestUser(t, srv, "v1453-admin", true), newTestUser(t, srv, "v1453-member", false)
	const path = "/api/admin/rotation-list"
	get := func(c *testClient, method, p string) (int, string, string) {
		res := c.do(method, p, nil, "")
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header.Get("Content-Disposition") + " " + res.Header.Get("Cache-Control")
	}
	entries := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.rotation_list' AND username='v1453-admin'`).Scan(&n)
		return n
	}
	if code, _, _ := get(member, "GET", path); code != 403 {
		t.Errorf("member: %d", code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, admin.userID) // the sign-in counts as one for a while
	if code, body, _ := get(admin, "GET", path); code != 403 || !strings.Contains(body, `"step_up":true`) || entries() != 0 {
		t.Errorf("without a step-up: %d %s", code, body)
	}
	confirmStepUp(admin)
	if code, _, _ := get(admin, "POST", path); code != 405 {
		t.Errorf("POST: %d", code)
	}
	if code, _, _ := get(admin, "GET", path+"?format=xml"); code != 400 {
		t.Errorf("unknown format: %d", code)
	}
	code, body, head := get(admin, "GET", path)
	var l rotationList
	if code != 200 || json.Unmarshal([]byte(body), &l) != nil || len(l.Items) == 0 || !strings.Contains(head, ".json") || !strings.Contains(head, "no-store") {
		t.Errorf("json: %d %q %s", code, head, truncateStr(body, 200))
	}
	code, body, head = get(admin, "GET", path+"?format=csv")
	if code != 200 || !strings.HasPrefix(body, "kind,id,name,") || !strings.Contains(head, ".csv") {
		t.Errorf("csv: %d %q %s", code, head, truncateStr(body, 200))
	}
	if entries() != 2 {
		t.Errorf("audit entries: %d", entries())
	}
}

// Every query of the list must fit the current schema, or its kind silently ends in "skipped".
func TestV1453RotationSourcesFitTheSchema(t *testing.T) {
	l, err := buildRotationList(context.Background(), db, encryptionKey)
	if err != nil || len(l.Skipped) > 0 {
		t.Fatalf("%v, skipped %v", err, l)
	}
	names := map[string]bool{}
	for _, k := range rotationKinds {
		if names[k.kind] {
			t.Errorf("%s is listed twice", k.kind)
		}
		names[k.kind] = true
	}
	for _, s := range rotationSources() {
		if !names[s.kind] {
			t.Errorf("%s has no place in the order and no action", s.kind)
		}
		for _, c := range s.columns {
			table, col, _ := strings.Cut(c, ".")
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, table, col).Scan(&n)
			if n != 1 {
				t.Errorf("%s: there is no column %s", s.kind, c)
			}
		}
	}
}

func TestV1453RotationRenewsTheSigningSecret(t *testing.T) {
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	secret := func() (v string) {
		d := e.open()
		defer d.Close()
		d.QueryRow(`SELECT value FROM app_settings WHERE key='_server_secret'`).Scan(&v)
		return v
	}
	before := secret()
	if code, out := e.run("rotate"); code != 0 {
		t.Fatal(out)
	}
	if secret() != "" {
		t.Error("the rotation kept the secret that signs short-lived tokens")
	}
	e.start()
	if after := secret(); before == "" || after == "" || after == before {
		t.Errorf("signing secret before %q, after %q", before, after)
	}
}

// ─── audit entries of wrm commands ───────────────────

func TestV1453LockdownCommandKeepsTheAuditChain(t *testing.T) {
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	for _, args := range []string{"-lockdown on -lockdown-reason drill", "-lockdown off"} {
		if code, out := e.main(args); code != 0 || strings.Contains(out, "not signed") {
			t.Fatalf("%s: exit %d\n%s", args, code, out)
		}
	}
	r := e.start()
	if !r.Audit.OK || r.Audit.Weak != 0 || r.Audit.Unsigned != 0 || r.Audit.Checked < 4 {
		t.Errorf("after the commands: %+v", r.Audit)
	}

	// Without the key the lockdown still works. The entry says that it has no signature.
	os.Rename(e.db+".key", e.db+".key.away")
	if code, out := e.main("-lockdown on"); code != 0 || !strings.Contains(out, "not signed") || !strings.Contains(out, "Lockdown is on") {
		t.Fatalf("without the key: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(e.db + ".key"); err == nil {
		t.Fatal("the command made a new key")
	}
	os.Rename(e.db+".key.away", e.db+".key")
	if r := e.start(); !r.Audit.OK || r.Audit.Unsigned != 1 {
		t.Errorf("after the unsigned entry: %+v", r.Audit)
	}
}

// Another process (a wrm command) writes an entry while WRM runs: the next entry links to it.
func TestV1453AuditChainWithAnotherWriter(t *testing.T) {
	clearKeystoreEnv(t)
	e := newV1452Env(t)
	e.start()
	other := e.open()
	saved, savedKey := db, encryptionKey
	auditChain.Lock()
	savedLast, savedLoaded := auditChain.last, auditChain.loaded
	auditChain.loaded = false
	auditChain.Unlock()
	db, encryptionKey = other, v1452FileKey(t, e.db+".key")
	t.Cleanup(func() {
		db, encryptionKey = saved, savedKey
		auditChain.Lock()
		auditChain.last, auditChain.loaded = savedLast, savedLoaded
		auditChain.Unlock()
	})
	write := func(user string) {
		t.Helper()
		if err := auditAppend(nowRFC(), 0, user, "", "admin.v1453", "", "", auditRef{}); err != nil {
			t.Fatal(err)
		}
	}
	write("server")
	for i := 0; i < 3; i++ {
		if code, out := e.main("-lockdown off"); code != 0 {
			t.Fatal(out)
		}
		write("server")
	}
	if r := verifyAuditChain(); !r.OK || r.Weak != 0 || r.Checked < 8 {
		t.Errorf("%+v", r)
	}
}

// Entries that versions before v14.53.0 wrote with "wrm -lockdown" and "wrm -reset-password" are
// not reported as tampering; anything that only looks like them is.
func TestV1453AuditEntriesOfOlderCommands(t *testing.T) {
	key := v1452Random(32)
	type entry struct {
		user, action string
		key          []byte
		link         int // entries back to link to; 1 = the one before
	}
	server := entry{"ana", "admin.x", key, 1}
	past := entry{"ana", "admin.x", key, 2}
	lockdown := entry{"cli", "security.lockdown_on", nil, 1}
	reset := entry{"cli", "admin.user_password_reset", key, 1}
	for _, tc := range []struct {
		name    string
		entries []entry
		ok      bool
		weak    int
	}{
		{"signed without the key", []entry{server, lockdown, server}, true, 1},
		{"and a running WRM went past it", []entry{server, lockdown, past, server}, true, 1},
		{"a reset beside a running WRM", []entry{server, reset, past, server}, true, 1},
		{"two commands before the next entry", []entry{server, lockdown, reset, {"ana", "admin.x", key, 3}, server}, true, 2},
		{"a new command entry", []entry{server, reset, server}, true, 0},
		{"another action without the key", []entry{server, {"cli", "admin.user_password_reset", nil, 1}, server}, false, 0},
		{"another user without the key", []entry{server, {"ana", "security.lockdown_off", nil, 1}, server}, false, 0},
		{"past an entry of a user", []entry{server, server, past, server}, false, 0},
		{"past a command and an entry before it", []entry{server, server, reset, {"ana", "admin.x", key, 3}}, false, 0},
	} {
		d, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "a.db"))
		if err != nil {
			t.Fatal(err)
		}
		v1452Exec(t, d, `CREATE TABLE audit_log (id INTEGER PRIMARY KEY, ts TEXT, user_id INTEGER, username TEXT, ip TEXT, action TEXT, target TEXT, details TEXT, conn_id INTEGER, session_id INTEGER, prev_hash TEXT, hash TEXT)`)
		v1452Exec(t, d, `CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`)
		hashes := []string{""}
		for i, en := range tc.entries {
			prev := hashes[max(len(hashes)-en.link, 0)]
			h := auditHashWith(auditChainKeyOf(en.key), prev, "2026-01-01T00:00:00Z", 0, en.user, "", en.action, "", fmt.Sprint(i), 0, 0)
			v1452Exec(t, d, `INSERT INTO audit_log (ts, username, ip, action, target, details, prev_hash, hash) VALUES ('2026-01-01T00:00:00Z',?,'',?,'',?,?,?)`, en.user, en.action, fmt.Sprint(i), prev, h)
			hashes = append(hashes, h)
		}
		if r := verifyAuditChainIn(context.Background(), d, key); r.OK != tc.ok || tc.ok && (r.Weak != tc.weak || (r.Reason != "") != (tc.weak > 0)) {
			t.Errorf("%s: %+v", tc.name, r)
		}
		d.Close()
	}
}
