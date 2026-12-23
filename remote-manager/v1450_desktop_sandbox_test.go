package main

import (
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// ─── who keeps the clipboard after an upgrade ────────

// upgradeDB is a database file of its own, started like WRM starts it.
type upgradeDB struct{ t *testing.T }

func newUpgradeDB(t *testing.T) *upgradeDB {
	t.Helper()
	savedValues := map[string]string{}
	settingsStore.Lock()
	for k, v := range settingsStore.values {
		savedValues[k] = v
	}
	settingsStore.Unlock()
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "upgrade.db"))
	replaceDB(t)
	db = nil
	t.Cleanup(func() {
		settingsStore.Lock()
		settingsStore.values = savedValues
		settingsStore.Unlock()
	})
	return &upgradeDB{t: t}
}

// start opens the database (creating or upgrading it) and loads the settings.
func (u *upgradeDB) start() {
	u.t.Helper()
	if db != nil {
		db.Close()
	}
	settingsStore.Lock()
	settingsStore.values = map[string]string{}
	settingsStore.Unlock()
	initDB()
	loadAppSettings()
}

func (u *upgradeDB) exec(q string, args ...interface{}) {
	u.t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		u.t.Fatalf("%v\n%s", err, q)
	}
}

func (u *upgradeDB) addConnection() {
	u.exec(`INSERT INTO connections (name, protocol, host) VALUES ('win-01', 'RDP', '10.0.0.5')`)
}

// asV1446 turns a database this version created into one the previous versions left behind.
func (u *upgradeDB) asV1446() {
	u.exec(`DELETE FROM app_settings WHERE key=?`, "_"+desktopClipboardMarker)
}

// preV1424 creates a database with the tables of an early version, before the setting existed.
func (u *upgradeDB) preV1424() {
	u.t.Helper()
	sqliteOnly(u.t)
	old, err := sql.Open("sqlite", resolveDBPath())
	if err != nil {
		u.t.Fatal(err)
	}
	defer old.Close()
	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL,
			is_admin INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL)`,
		`CREATE TABLE folders (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, user_id INTEGER DEFAULT NULL)`,
		`CREATE TABLE connections (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, protocol TEXT NOT NULL DEFAULT 'SSH',
			host TEXT NOT NULL, username TEXT NOT NULL DEFAULT '', auth_method TEXT NOT NULL DEFAULT 'PASSWORD', password TEXT DEFAULT '',
			private_key TEXT DEFAULT '', key_path TEXT DEFAULT '', folder_id INTEGER, user_id INTEGER DEFAULT NULL)`,
		`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('ana', 'x', 1, '2025-01-01T00:00:00Z')`,
		`INSERT INTO connections (name, protocol, host, user_id) VALUES ('win-01', 'RDP', '10.0.0.5', 1)`,
		`INSERT INTO app_settings (key, value) VALUES ('registration', 'closed')`,
	} {
		if _, err := old.Exec(q); err != nil {
			u.t.Fatalf("%v\n%s", err, q)
		}
	}
}

// expect checks the effective value, the stored row ("" = none) and the recorded outcome.
func (u *upgradeDB) expect(when, value, stored, outcome string) {
	u.t.Helper()
	var row sql.NullString
	db.QueryRow(`SELECT value FROM app_settings WHERE key='desktop_clipboard'`).Scan(&row)
	if v, m := getSetting("desktop_clipboard"), getInternal(desktopClipboardMarker); v != value || row.String != stored || m != outcome {
		u.t.Fatalf("%s: desktop_clipboard=%q stored=%q outcome=%q, want %q %q %q", when, v, row.String, m, value, stored, outcome)
	}
}

func TestV1450ClipboardNewDatabase(t *testing.T) {
	u := newUpgradeDB(t)
	u.start()
	u.expect("first start", "0", "", clipUpgradeNew)
	u.addConnection() // the first connection of a new installation is not an upgrade
	u.start()
	u.expect("second start", "0", "", clipUpgradeNew)
}

func TestV1450ClipboardBeforeV1424(t *testing.T) {
	u := newUpgradeDB(t)
	u.preV1424()
	u.start()
	u.expect("upgrade", "1", "1", clipUpgradeEnabled)
	u.start()
	u.expect("second start", "1", "1", clipUpgradeEnabled)
	if _, err := setSetting("desktop_clipboard", "0"); err != nil {
		t.Fatal(err)
	}
	u.start()
	u.expect("after an administrator turned it off", "0", "0", clipUpgradeEnabled)
}

func TestV1450ClipboardFromV1424(t *testing.T) {
	u := newUpgradeDB(t)
	u.start()
	u.addConnection()
	u.asV1446()
	u.start()
	u.expect("no stored value", "1", "1", clipUpgradeEnabled)

	for _, v := range []string{"0", "1"} {
		u := newUpgradeDB(t)
		u.start()
		u.addConnection()
		u.asV1446()
		if _, err := setSetting("desktop_clipboard", v); err != nil {
			t.Fatal(err)
		}
		u.start()
		u.expect("administrator stored "+v, v, v, clipUpgradeAdmin)
		u.start()
		u.expect("second start with "+v, v, v, clipUpgradeAdmin)
	}
}

func TestV1450ClipboardNoConnections(t *testing.T) {
	u := newUpgradeDB(t)
	u.start()
	u.exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('ana', 'x', 1, '2026-12-01T00:00:00Z')`)
	u.asV1446()
	u.start()
	u.expect("nothing to keep working", "0", "", clipUpgradeNew)
	u.addConnection()
	u.start()
	u.expect("connections added later", "0", "", clipUpgradeNew)
}

// Business and Enterprise require desktop_clipboard=0. The upgrade must not turn it on, and
// must not do it later either, when the level is lowered.
func TestV1450ClipboardStricterLevels(t *testing.T) {
	set := func(level string) func(*testing.T, *upgradeDB) {
		return func(t *testing.T, u *upgradeDB) {
			u.exec(`INSERT INTO app_settings (key, value) VALUES ('security_level', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, level)
		}
	}
	for name, prepare := range map[string]func(*testing.T, *upgradeDB){
		"business":                 set("business"),
		"enterprise":               set("enterprise"),
		"level from environment":   func(t *testing.T, _ *upgradeDB) { t.Setenv("WRM_SECURITY_LEVEL", "business") },
		"initial level of service": func(t *testing.T, _ *upgradeDB) { t.Setenv(initialSecurityLevelEnv, "enterprise") },
		"-security-level": func(t *testing.T, _ *upgradeDB) {
			initialSecurityLevel = "business"
			t.Cleanup(func() { initialSecurityLevel = "" })
		},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpgradeDB(t)
			u.start()
			u.addConnection()
			u.asV1446()
			prepare(t, u)
			u.start()
			u.expect("upgrade", "0", "", clipUpgradeLevel)
			t.Setenv("WRM_SECURITY_LEVEL", "")
			t.Setenv(initialSecurityLevelEnv, "")
			initialSecurityLevel = ""
			set("home")(t, u)
			u.start()
			u.expect("level lowered later", "0", "", clipUpgradeLevel)
		})
	}
	t.Run("deviation stays", func(t *testing.T) {
		u := newUpgradeDB(t)
		u.start()
		u.addConnection()
		u.asV1446()
		set("business")(t, u)
		u.exec(`INSERT INTO app_settings (key, value) VALUES ('desktop_clipboard', '1')`)
		u.start()
		u.expect("upgrade", "1", "1", clipUpgradeAdmin)
	})
	t.Run("home chosen", func(t *testing.T) { // a stored level beats the initial one
		u := newUpgradeDB(t)
		u.start()
		u.addConnection()
		u.asV1446()
		set("home")(t, u)
		t.Setenv(initialSecurityLevelEnv, "business")
		u.start()
		u.expect("upgrade", "1", "1", clipUpgradeEnabled)
	})
}

func TestV1450ClipboardEnvironmentWins(t *testing.T) {
	for _, v := range []string{"0", "1"} {
		t.Run("forced "+v, func(t *testing.T) {
			u := newUpgradeDB(t)
			u.start()
			u.addConnection()
			u.asV1446()
			t.Setenv("WRM_DESKTOP_CLIPBOARD", v)
			u.start()
			u.expect("upgrade", v, "", clipUpgradeEnv)
			t.Setenv("WRM_DESKTOP_CLIPBOARD", "") // removing it later must not open the clipboard
			u.start()
			u.expect("variable removed", "0", "", clipUpgradeEnv)
		})
	}
	u := newUpgradeDB(t)
	u.preV1424()
	u.start()
	t.Setenv("WRM_DESKTOP_CLIPBOARD", "0")
	u.start()
	u.expect("over a migrated value", "0", "1", clipUpgradeEnabled)
	if p := guacParams(Connection{Protocol: "RDP"}, nil, "10.0.0.5", 3389, ""); p["disable-copy"] != "true" || p["disable-paste"] != "true" {
		t.Fatalf("guacd got the clipboard although the environment forbids it: %v", p)
	}
}

// The change is written to the audit log once, after the key of the hash chain is loaded.
func TestV1450ClipboardUpgradeAudited(t *testing.T) {
	count := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='security.setting_migrated' AND target='desktop_clipboard'`).Scan(&n)
		return n
	}
	old := getInternal(desktopClipboardMarker)
	t.Cleanup(func() { setInternal(desktopClipboardMarker, old) })
	before := count()
	auditDesktopClipboardUpgrade() // a new database: nothing changed, nothing to report
	if count() != before {
		t.Fatal("audit entry without a change")
	}
	setInternal(desktopClipboardMarker, clipUpgradeEnabled)
	auditDesktopClipboardUpgrade()
	auditDesktopClipboardUpgrade()
	if count() != before+1 || getInternal(desktopClipboardMarker) != clipUpgradeAudited {
		t.Fatalf("audit entries: %d, want 1 (marker %q)", count()-before, getInternal(desktopClipboardMarker))
	}
}

// ─── effective value: setting AND connection option ──

func setDesktopSettings(t *testing.T, clipboard, files string) {
	t.Helper()
	for k, v := range map[string]string{"desktop_clipboard": clipboard, "desktop_file_transfer": files} {
		k, old := k, getSetting(k)
		if _, err := setSetting(k, v); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { setSetting(k, old) })
	}
}

func TestV1450GuacParamsFollowBothSwitches(t *testing.T) {
	flag := map[bool]string{true: "true", false: ""}
	for _, proto := range []string{"RDP", "VNC", "TELNET"} {
		for _, setting := range []string{"0", "1"} {
			for _, option := range []string{"", "false", "true"} {
				setDesktopSettings(t, setting, setting)
				opts := map[string]string{}
				if option != "" {
					opts["clipboard"], opts["file_transfer"] = option, option
				}
				clip := setting == "1" && option != "false"                   // default on
				files := setting == "1" && option == "true" && proto == "RDP" // default off
				p := guacParams(Connection{Protocol: proto, Password: "pw"}, opts, "10.0.0.5", 3389, "")
				name := proto + " setting " + setting + " option " + firstNonEmpty(option, "unset")
				if p["disable-copy"] != flag[!clip] || p["disable-paste"] != flag[!clip] {
					t.Errorf("%s: disable-copy=%q disable-paste=%q, clipboard wanted %v", name, p["disable-copy"], p["disable-paste"], clip)
				}
				if p["enable-drive"] != flag[files] || p["enable-printing"] != flag[files] {
					t.Errorf("%s: enable-drive=%q enable-printing=%q, files wanted %v", name, p["enable-drive"], p["enable-printing"], files)
				}
				// guacd shares its whole file system when the path is empty.
				if files != strings.HasPrefix(p["drive-path"], "/tmp/wrm-drive-") || files != (p["create-drive-path"] == "true") {
					t.Errorf("%s: drive-path=%q create=%q", name, p["drive-path"], p["create-drive-path"])
				}
				if p["enable-sftp"] != "" {
					t.Errorf("%s: guacd would log in to SSH with the desktop password", name)
				}
			}
		}
	}
	setDesktopSettings(t, "1", "1")
	on := map[string]string{"file_transfer": "true"}
	a, b := guacParams(Connection{Protocol: "RDP"}, on, "h", 1, ""), guacParams(Connection{Protocol: "RDP"}, on, "h", 1, "")
	if a["drive-path"] == b["drive-path"] {
		t.Error("two sessions share one drive folder")
	}
}

func TestV1450SandboxStreams(t *testing.T) {
	setDesktopSettings(t, "1", "1")
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	pass := func(s *desktopSandbox, dir int, want bool, el ...string) desktopVerdict {
		t.Helper()
		v := s.check(dir, el)
		if v.pass != want {
			t.Fatalf("%v: pass=%v, want %v", el, v.pass, want)
		}
		return v
	}
	off := newDesktopSandbox("RDP", map[string]string{"clipboard": "false", "file_transfer": "false"})
	for dir := range off.streams {
		if v := pass(off, dir, false, "clipboard", "3", "text/plain"); string(v.reply) != string(guacEncode("ack", "3", "Refused by WRM", "771")) {
			t.Fatalf("refusal: %q", v.reply)
		}
		pass(off, dir, false, "blob", "3", b64("secret"))
		pass(off, dir, false, "blob", "03", b64("secret")) // the same stream for guacd
		pass(off, dir, false, "blob", "x3", b64("secret"))
		pass(off, dir, false, "end", "3")
		pass(off, dir, false, "file", "4", "text/plain", "a.txt")
		pass(off, dir, false, "blob", "4", b64("secret"))
		pass(off, dir, false, "clipboard", "-1", "text/plain")
		pass(off, dir, false, "clipboard")
		pass(off, dir, false, "filesystem", "0", "Shared Drive")
	}
	pass(off, fromBrowser, false, "put", "0", "5", "text/plain", "/a.txt")
	pass(off, fromBrowser, false, "get", "0", "/")
	pass(off, fromGuacd, false, "body", "0", "6", "text/plain", "/a.txt")
	pass(off, fromBrowser, true, "key", "65", "1")
	// A refused index is free again for the next stream: pictures still arrive.
	pass(off, fromGuacd, true, "img", "4", "15", "0", "image/png", "0", "0")
	pass(off, fromGuacd, true, "blob", "4", b64("png"))

	var files []*desktopFile
	on := newDesktopSandbox("RDP", map[string]string{"file_transfer": "true"})
	on.maxUpload = 10
	on.onFile = func(f *desktopFile) { files = append(files, f) }
	pass(on, fromBrowser, true, "file", "1", "text/plain", "ok.txt")
	if v := pass(on, fromBrowser, true, "blob", "1", b64("12345")); !v.data {
		t.Fatal("file content is not marked for the recording")
	}
	pass(on, fromBrowser, true, "end", "1")
	pass(on, fromBrowser, true, "file", "1", "text/plain", "big.txt")
	pass(on, fromBrowser, true, "blob", "1", b64("1234567890"))
	pass(on, fromBrowser, false, "blob", "1", b64("1"))
	pass(on, fromBrowser, false, "blob", "1", b64("1"))
	pass(on, fromBrowser, true, "end", "1") // guacd closes the file it opened
	pass(on, fromGuacd, true, "file", "2", "application/pdf", "print.pdf")
	pass(on, fromBrowser, true, "ack", "2", "no space", "512")
	pass(on, fromGuacd, true, "file", "7", "text/plain", "cut.txt")
	pass(on, fromGuacd, true, "body", "0", "8", "application/vnd.glyptodon.guacamole.stream-index+json", "/")
	pass(on, fromGuacd, true, "end", "8")
	on.closeAll()
	on.closeAll()
	sum := sha256.Sum256([]byte("12345"))
	if len(files) != 4 || files[0].Name != "ok.txt" || files[0].Err != "" || files[0].Size != 5 || files[0].sha256() != hex.EncodeToString(sum[:]) ||
		files[1].Name != "big.txt" || !strings.Contains(files[1].Err, "upload limit") || files[2].Err != "no space" || files[2].Upload || files[3].Err != "the session ended" {
		t.Fatalf("transfers: %+v", files)
	}

	// Turned off by the administrator during a session: it stops at once, both ways.
	pass(on, fromGuacd, true, "file", "9", "text/plain", "late.txt")
	setSetting("desktop_file_transfer", "0")
	setSetting("desktop_clipboard", "0")
	pass(on, fromGuacd, false, "blob", "9", b64("x"))
	pass(on, fromGuacd, false, "clipboard", "10", "text/plain")
	pass(on, fromBrowser, false, "clipboard", "10", "text/plain")
	if on.state("clipboard") != "policy" || on.state("file_transfer") != "policy" || off.state("clipboard") != "policy" {
		t.Fatal("the browser is not told that the administrator decided")
	}
}

// guacd counts the bytes of a broken character differently. A message that relies on it
// could hide an instruction, so it never reaches guacd.
func TestV1450InvalidUTF8Refused(t *testing.T) {
	for _, bad := range []string{"3.key,1.\xff;9.;", "3.key,1.\x80;", "3.key,2.\xf8a;"} {
		if ins, _, err := parseGuacMessage([]byte(bad)); err == nil {
			t.Errorf("accepted %q as %q", bad, ins)
		}
	}
}

// ─── a running session: owner, team member and share guest ───

func dialDesktop(t *testing.T, base string, connID int, query string, cookies ...*http.Cookie) *desktopClient {
	t.Helper()
	hdr := http.Header{"Origin": {base}}
	for _, c := range cookies {
		hdr.Add("Cookie", c.Name+"="+c.Value)
	}
	d := websocket.Dialer{Subprotocols: []string{"guacamole"}}
	ws, _, err := d.Dial("ws"+strings.TrimPrefix(base, "http")+"/ws/desktop?id="+strconv.Itoa(connID)+"&width=1280&height=720&dpi=96"+query, hdr)
	if err != nil {
		t.Fatal(err)
	}
	dc := &desktopClient{ws: ws, end: make(chan struct{})}
	go func() {
		defer close(dc.end)
		for {
			_, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			dc.mu.Lock()
			dc.out.Write(msg)
			if len(msg) == 0 {
				dc.out.WriteString("<<EMPTY MESSAGE>>")
			}
			dc.mu.Unlock()
		}
	}()
	return dc
}

func TestV1450DesktopSessionSandbox(t *testing.T) {
	remote := base64.StdEncoding.EncodeToString([]byte("copied on the remote desktop"))
	local := base64.StdEncoding.EncodeToString([]byte("from the browser"))
	g := startFakeGuacd(t, false)
	g.answer = func(el []string) []byte {
		if el[0] != "key" { // the remote desktop copies something and offers a file
			return nil
		}
		out := append(guacEncode("clipboard", "1", "text/plain"), guacEncode("blob", "1", remote)...)
		out = append(append(out, guacEncode("end", "1")...), guacEncode("file", "3", "text/plain", "report.txt")...)
		return append(append(out, guacEncode("blob", "3", remote)...), guacEncode("end", "3")...)
	}
	setSetting("guacd_address", g.addr)
	t.Cleanup(func() { setSetting("guacd_address", "127.0.0.1:4822") })
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "sandbox-owner", false)
	member := newTestUser(t, srv, "sandbox-member", false)
	var cv connView
	if code := owner.jsonDo("POST", "/api/connections", map[string]interface{}{"name": "win-sandbox", "protocol": "RDP", "host": "10.9.8.7",
		"username": "administrator", "auth_method": "PASSWORD", "password": "Secret!", "options": map[string]string{"ignore_cert": "true"}}, &cv); code != 201 {
		t.Fatalf("create: %d", code)
	}
	members := mustShare(t, owner.userID, "members", RoleViewer, "")
	link := mustShare(t, owner.userID, "link", RoleOperator, "")
	for _, s := range []ShareLink{members, link} {
		db.Exec(`INSERT INTO share_items(share_id,connection_id) VALUES(?,?)`, s.ID, cv.ID)
	}
	db.Exec(`INSERT INTO share_members(share_id,user_id,role) VALUES(?,?,?)`, members.ID, member.userID, RoleOperator)
	guest := &http.Cookie{Name: guestCookieName, Value: randomToken(24)}
	access := func(s ShareLink) *http.Cookie { // what the browser gets for opening the share link
		return &http.Cookie{Name: shareAccessCookieName(s.ID), Value: shareAccessCookieValue(s, time.Now().Add(time.Hour).Unix())}
	}

	people := []struct {
		name string
		open func() *desktopClient
	}{
		{"owner", func() *desktopClient { return dialDesktop(t, srv.URL, cv.ID, "", owner.cookie) }},
		{"member", func() *desktopClient {
			return dialDesktop(t, srv.URL, cv.ID, "&share_id="+strconv.Itoa(members.ID), member.cookie, access(members))
		}},
		{"guest", func() *desktopClient {
			return dialDesktop(t, srv.URL, cv.ID, "&share_id="+strconv.Itoa(link.ID), guest, access(link))
		}},
	}
	for _, c := range []struct {
		name, setting string
		option        string // both options of the connection
		clip, files   string // what the browser is told
	}{
		{"administrator off", "0", "true", "policy", "policy"},
		{"connection off", "1", "false", "off", "off"},
		{"option never chosen", "1", "", "on", "off"},
		{"both on", "1", "true", "on", "on"},
	} {
		setDesktopSettings(t, c.setting, c.setting)
		opts := "{}"
		if c.option != "" {
			opts = `{"clipboard":"` + c.option + `","file_transfer":"` + c.option + `"}`
		}
		db.Exec(`UPDATE connections SET options=? WHERE id=?`, opts, cv.ID)
		clipOn, filesOn := c.clip == "on", c.files == "on"
		for _, p := range people {
			name := c.name + ", " + p.name
			g.mu.Lock()
			g.received = nil
			g.mu.Unlock()
			dc := p.open()
			waitUntil(t, name+": session", func() bool { return strings.Contains(dc.text(), "4.sync,4.1000;") })
			if want := string(guacEncode("", c.clip, c.files)[2:]); !strings.Contains(dc.text(), want) {
				t.Fatalf("%s: the browser was not told %q: %q", name, want, dc.text())
			}
			g.mu.Lock()
			params := g.params
			g.mu.Unlock()
			if (params["disable-copy"] == "") != clipOn || (params["disable-paste"] == "") != clipOn || (params["enable-drive"] == "true") != filesOn ||
				(params["enable-printing"] == "true") != filesOn || params["enable-sftp"] != "" {
				t.Fatalf("%s: guacd parameters %v", name, params)
			}
			// A browser that sends clipboard and files whatever it was told.
			for _, m := range [][]byte{
				guacEncode("clipboard", "0", "text/plain"), guacEncode("blob", "0", local), guacEncode("end", "0"),
				guacEncode("file", "2", "text/plain", "upload.txt"), guacEncode("blob", "2", local), guacEncode("end", "2"),
				guacEncode("put", "0", "4", "text/plain", "/put.txt"), guacEncode("get", "0", "/"),
				guacEncode("key", "65", "1"),
			} {
				dc.ws.WriteMessage(websocket.TextMessage, m)
			}
			waitUntil(t, name+": answer of the desktop", func() bool { return strings.Contains(dc.text(), "4.sync,4.2000;") })
			for ins, want := range map[string]bool{"clipboard 0 text/plain": clipOn, "blob 0 " + local: clipOn, "file 2 text/plain upload.txt": filesOn,
				"blob 2 " + local: filesOn, "put 0 4 text/plain /put.txt": filesOn, "get 0 /": filesOn, "key 65 1": true} {
				if g.got(ins) != want {
					t.Errorf("%s: %q reached guacd: %v, want %v", name, ins, !want, want)
				}
			}
			txt := dc.text()
			if strings.Contains(txt, "9.clipboard,1.1,") != clipOn || strings.Contains(txt, "4.file,1.3,") != filesOn ||
				strings.Contains(txt, remote) != (clipOn || filesOn) {
				t.Errorf("%s: output of the desktop: %q", name, txt)
			}
			if refused := strings.Contains(txt, string(guacEncode("ack", "0", "Refused by WRM", "771"))); refused == clipOn {
				t.Errorf("%s: clipboard refusal sent to the browser: %v", name, refused)
			}
			if strings.Contains(txt, "EMPTY MESSAGE") {
				t.Errorf("%s: empty WebSocket message", name)
			}
			dc.ws.Close()
			<-dc.end
		}
	}

	// Only the last round moved files, for all three people, and each transfer is on record.
	sum := sha256.Sum256([]byte("from the browser"))
	for dir, path := range map[string]string{"upload": "dst_path", "download": "src_path"} {
		file := map[string]string{"upload": "upload.txt", "download": "report.txt"}[dir]
		n := 0
		waitUntil(t, dir+" records", func() bool {
			db.QueryRow(`SELECT COUNT(*) FROM file_transfers WHERE direction=? AND `+path+`=? AND status='ok' AND COALESCE(src_conn_id,dst_conn_id)=?`, dir, file, cv.ID).Scan(&n)
			return n == 3
		})
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM file_transfers WHERE dst_conn_id=? AND sha256=? AND size_bytes=16`, cv.ID, hex.EncodeToString(sum[:])).Scan(&n)
	if n != 3 {
		t.Errorf("uploads with the right checksum: %d, want 3", n)
	}

	// The recording of the last session has the clipboard text once and no file content.
	var rel string
	waitUntil(t, "recording", func() bool {
		db.QueryRow(`SELECT r.path FROM session_recordings r JOIN terminal_sessions s ON s.id=r.session_id WHERE s.conn_id=? AND s.status='closed'
			AND s.id=(SELECT MAX(id) FROM terminal_sessions WHERE conn_id=?)`, cv.ID, cv.ID).Scan(&rel)
		return rel != ""
	})
	f, err := os.Open(filepath.Join(recordingsDir(), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(zr)
	if strings.Count(string(data), remote) != 1 || !strings.Contains(string(data), "report.txt") {
		t.Errorf("recording: %q", data)
	}
}

// ─── the switches of the toolbar ─────────────────────

func TestV1450SandboxSwitchEndpoint(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "switch-owner", false)
	other := newTestUser(t, srv, "switch-other", false)
	admin := newTestUser(t, srv, "switch-admin", true)
	create := func(name, proto string, opts map[string]string) int {
		t.Helper()
		var cv connView
		if code := owner.jsonDo("POST", "/api/connections", map[string]interface{}{"name": name, "protocol": proto, "host": "10.1.2.3",
			"auth_method": "PASSWORD", "options": opts}, &cv); code != 201 {
			t.Fatalf("create %s: %d", name, code)
		}
		return cv.ID
	}
	rdp := create("sw-rdp", "RDP", map[string]string{"domain": "CORP", "winrm": "https"})
	vnc := create("sw-vnc", "VNC", nil)
	ssh := create("sw-ssh", "SSH", nil)
	path := func(id int) string { return "/api/connections/" + strconv.Itoa(id) + "/desktop-sandbox" }

	var out struct{ Options map[string]string }
	if code := owner.jsonDo("PUT", path(rdp), map[string]bool{"clipboard": false}, &out); code != 200 || out.Options["clipboard"] != "false" ||
		out.Options["domain"] != "CORP" || out.Options["winrm"] != "https" || out.Options["file_transfer"] != "" {
		t.Fatalf("clipboard off: %d %v", code, out.Options)
	}
	if code := owner.jsonDo("PUT", path(rdp), map[string]bool{"clipboard": true, "file_transfer": true}, nil); code != 200 {
		t.Fatalf("both on: %d", code)
	}
	if o := must(loadConnectionOptions(rdp)); o["clipboard"] != "true" || o["file_transfer"] != "true" || o["domain"] != "CORP" {
		t.Fatalf("stored options: %v", o)
	}
	if code := owner.jsonDo("PUT", path(vnc), map[string]bool{"clipboard": false}, nil); code != 200 || must(loadConnectionOptions(vnc))["clipboard"] != "false" {
		t.Fatalf("connection without options: %d %v", code, must(loadConnectionOptions(vnc)))
	}
	for name, c := range map[string]struct {
		u    *testClient
		id   int
		body interface{}
		code int
	}{
		"another user":          {other, rdp, map[string]bool{"clipboard": false}, 404},
		"an administrator":      {admin, rdp, map[string]bool{"clipboard": false}, 404},
		"SSH has no clipboard":  {owner, ssh, map[string]bool{"clipboard": true}, 400},
		"VNC has no file drive": {owner, vnc, map[string]bool{"file_transfer": true}, 400},
		"not a boolean":         {owner, rdp, map[string]string{"clipboard": "maybe"}, 400},
	} {
		if code := c.u.jsonDo("PUT", path(c.id), c.body, nil); code != c.code {
			t.Errorf("%s: %d, want %d", name, code, c.code)
		}
	}
	if code := owner.jsonDo("GET", path(rdp), nil, nil); code != 405 {
		t.Errorf("GET: %d", code)
	}
	if o := must(loadConnectionOptions(rdp)); o["clipboard"] != "true" {
		t.Fatalf("a refused request changed the option: %v", o)
	}

	audited := func(like string) (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='connection.updated' AND conn_id=? AND details LIKE ?`, rdp, like).Scan(&n)
		return n
	}
	if audited(`%"clipboard":false%`) != 1 || audited(`%"file_transfer":true%`) != 1 {
		t.Fatalf("switches in the audit log: %d %d", audited(`%"clipboard":false%`), audited(`%"file_transfer":true%`))
	}
	// The connection dialog writes the same options and is audited the same way.
	body := map[string]interface{}{"name": "sw-rdp", "protocol": "RDP", "host": "10.1.2.3", "auth_method": "PASSWORD",
		"options": map[string]string{"clipboard": "true", "file_transfer": "false"}}
	if code := owner.jsonDo("PUT", "/api/connections/"+strconv.Itoa(rdp), body, nil); code != 200 || audited(`%"file_transfer":false%`) != 1 {
		t.Fatalf("dialog: %d, audited %d", code, audited(`%"file_transfer":false%`))
	}
	if _, err := normalizeDesktopOptions("RDP", map[string]string{"file_transfer": "yes"}); err == nil {
		t.Fatal("invalid option value accepted")
	}
}
