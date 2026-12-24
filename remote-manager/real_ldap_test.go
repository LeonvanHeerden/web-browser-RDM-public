package main

// LDAP / Active Directory sign-in against real servers: OpenLDAP (WRM_REAL_LDAP) and a Samba
// domain controller (WRM_REAL_AD), both started by tools/real-systems/ldap.sh. Without these
// variables the tests are skipped.

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

type realLDAP struct {
	t                *testing.T
	ad               bool
	url, port, dir   string
	caPEM, secret    string
	base, admin, svc string
	ou               string // the test's own part of the directory
	srv              *httptest.Server
	wrm              *testClient  // a WRM administrator
	id               int          // the directory in WRM
	afterWrites      atomic.Int64 // each connection breaks after so many writes (0 = never)
	hangs            atomic.Bool  // or it stays open and the server says nothing more
}

const realLDAPPlain = "dc=plain,dc=example,dc=org" // the part of OpenLDAP without memberOf and with a size limit

func openRealLDAP(t *testing.T, env string) *realLDAP {
	t.Helper()
	if os.Getenv(env) == "" {
		t.Skip("no real directory: run tools/real-systems/ldap.sh and set " + env)
	}
	keepRoleSettings(t)
	keepDirectorySettings(t)
	d := &realLDAP{t: t, ad: env == "WRM_REAL_AD", url: os.Getenv(env), dir: os.Getenv("WRM_REAL_LDAP_DIR")}
	u, err := url.Parse(d.url)
	if err != nil {
		t.Fatal(err)
	}
	d.port = u.Port()
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(d.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	d.caPEM, d.secret = read("ca.pem"), read("secret")
	if d.ad {
		d.base = "DC=ad,DC=example,DC=com"
		d.admin, d.svc = "Administrator@ad.example.com", "CN=svc-wrm,CN=Users,"+d.base
	} else {
		d.base = "dc=example,dc=com"
		d.admin, d.svc = "cn=admin,"+d.base, "cn=svc-wrm,"+d.base
	}
	// Every address leads to this machine.
	old := ldapDialHook
	ldapDialHook = func(network, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		c, err := net.Dial(network, "127.0.0.1:"+port)
		if err != nil {
			return nil, err
		}
		return &failingConn{Conn: c, d: d}, nil
	}
	t.Cleanup(func() { ldapDialHook = old })
	t.Cleanup(func() { db.Exec(`DELETE FROM users WHERE id IN (SELECT user_id FROM ldap_identities)`) })
	d.srv = newTestServer(t)
	d.wrm = newTestUser(t, d.srv, "real-admin", true)
	ensureTeam(t, d.wrm, "LDAP Ops")
	d.ou = d.ownOU(d.base)
	return d
}

type failingConn struct {
	net.Conn
	d      *realLDAP
	writes int64
}

func (c *failingConn) Write(b []byte) (int, error) {
	if n := c.d.afterWrites.Load(); n > 0 {
		if c.writes++; c.writes > n {
			if c.d.hangs.Load() {
				return len(b), nil // never reaches the server
			}
			c.Conn.Close()
		}
	}
	return c.Conn.Write(b)
}

func (d *realLDAP) ownOU(base string) string {
	d.t.Helper()
	ou := "ou=" + d.t.Name() + "," + base
	d.tool("ldapdelete", "", "-r", "-c", ou)
	d.change(ldifAdd(ou, "objectClass", "organizationalUnit"))
	d.t.Cleanup(func() { d.tool("ldapdelete", "", "-r", "-c", ou) })
	return ou
}

// tool runs a client of the distribution as the directory's administrator.
func (d *realLDAP) tool(name, stdin string, args ...string) (string, error) {
	cmd := exec.Command(name, append([]string{"-x", "-M", "-H", "ldaps://127.0.0.1:" + d.port, "-D", d.admin, "-y", filepath.Join(d.dir, "secret")}, args...)...)
	cmd.Env = append(os.Environ(), "LDAPTLS_CACERT="+filepath.Join(d.dir, "ca.pem"))
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (d *realLDAP) change(ldif ...string) {
	d.t.Helper()
	if out, err := d.tool("ldapmodify", strings.Join(ldif, "")); err != nil {
		d.t.Fatalf("ldapmodify: %v\n%s", err, out)
	}
}

func ldifLine(name, value string) string {
	return name + ":: " + base64.StdEncoding.EncodeToString([]byte(value)) + "\n"
}

// ldifAdd is a new entry; attrs are name, value, name, value…
func ldifAdd(dn string, attrs ...string) string {
	s := ldifLine("dn", dn) + "changetype: add\n"
	for i := 0; i+1 < len(attrs); i += 2 {
		s += ldifLine(attrs[i], attrs[i+1])
	}
	return s + "\n"
}

func ldifSet(dn, attr string, values ...string) string {
	s := ldifLine("dn", dn) + "changetype: modify\nreplace: " + attr + "\n"
	for _, v := range values {
		s += ldifLine(attr, v)
	}
	return s + "-\n\n"
}

func ldifDelete(dn string) string { return ldifLine("dn", dn) + "changetype: delete\n\n" }

func ldifMove(dn, name, parent string) string {
	return ldifLine("dn", dn) + "changetype: modrdn\n" + ldifLine("newrdn", "cn="+ldapDNEscape(name)) + "deleteoldrdn: 1\n" + ldifLine("newsuperior", parent) + "\n"
}

// ldapDNEscape writes a value for a DN.
func ldapDNEscape(v string) string {
	s := strings.NewReplacer(`\`, `\\`, `,`, `\,`, `+`, `\+`, `"`, `\"`, `<`, `\<`, `>`, `\>`, `;`, `\;`, `=`, `\=`).Replace(v)
	if strings.HasPrefix(s, " ") || strings.HasPrefix(s, "#") {
		s = `\` + s
	}
	return s
}

func (d *realLDAP) dn(name string) string { return "cn=" + ldapDNEscape(name) + "," + d.ou }

func adPassword(pw string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(`"` + pw + `"`)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return string(b)
}

// addUser adds a person who signs in as name, or with the mail address name@example.com.
func (d *realLDAP) addUser(name, pw string) string {
	d.t.Helper()
	dn, mail := d.dn(name), name+"@example.com"
	if strings.ContainsFunc(name, func(r rune) bool { return r > 126 }) {
		mail = fmt.Sprintf("%x@example.com", name)
	}
	if d.ad {
		d.change(ldifAdd(dn, "objectClass", "user", "sAMAccountName", name, "userPrincipalName", name+"@ad.example.com", "mail", mail,
			"unicodePwd", adPassword(pw), "userAccountControl", "512"))
	} else {
		d.change(ldifAdd(dn, "objectClass", "inetOrgPerson", "cn", name, "sn", name, "uid", name, "mail", mail, "userPassword", pw))
	}
	return dn
}

func (d *realLDAP) addGroup(name string, members ...string) string {
	d.t.Helper()
	class := "groupOfNames"
	if d.ad {
		class = "group"
	}
	attrs := []string{"objectClass", class, "cn", name}
	for _, m := range members {
		attrs = append(attrs, "member", m)
	}
	d.change(ldifAdd(d.dn(name), attrs...))
	return d.dn(name)
}

func (d *realLDAP) settings(more map[string]interface{}) map[string]interface{} {
	body := map[string]interface{}{"name": "Real directory", "kind": "ldap", "url": d.url, "ca_pem": d.caPEM, "bind_dn": d.svc, "bind_password": d.secret,
		"base_dn": d.base, "nested": true, "jit": true, "enabled": true}
	if d.ad {
		body["kind"] = "ad"
	}
	for k, v := range more {
		body[k] = v
	}
	return body
}

// save stores the directory in WRM with rules "group value" → role (operators also get a team).
func (d *realLDAP) save(more map[string]interface{}, rules ...string) int {
	d.t.Helper()
	body, list := d.settings(more), []map[string]interface{}{}
	for i := 0; i+1 < len(rules); i += 2 {
		rule := map[string]interface{}{"claim": "group", "value": rules[i], "role": rules[i+1]}
		if rules[i+1] == userRoleOperator {
			rule["teams"] = []string{"LDAP Ops"}
		}
		list = append(list, rule)
	}
	body["rules"] = list
	var out map[string]interface{}
	if code := d.wrm.jsonDo("POST", "/api/admin/ldap", body, &out); code != 200 {
		d.t.Fatalf("save the directory: %d %v", code, out)
	}
	id := int(out["id"].(float64))
	if d.id == 0 {
		d.id = id
	}
	return id
}

// login signs in at WRM: the status, the WRM user name with its role or the error, the session.
func (d *realLDAP) login(name, pw string) (int, string, *testClient) {
	d.t.Helper()
	resetLoginLimiter()
	code, out, cl := passwordLogin(d.t, d.srv, name, pw)
	if code == 200 {
		return code, fmt.Sprintf("%v %v", out["username"], out["role"]), cl
	}
	return code, fmt.Sprint(out["error"]), nil
}

func (d *realLDAP) wantLogin(name, pw string, code int, text string) *testClient {
	d.t.Helper()
	got, said, cl := d.login(name, pw)
	if got != code || !strings.Contains(said, text) {
		d.t.Errorf("sign-in as %q: %d %q, want %d %q", name, got, said, code, text)
	}
	return cl
}

func (d *realLDAP) test(name, pw string) string {
	d.t.Helper()
	var out map[string]interface{}
	d.wrm.jsonDo("POST", fmt.Sprintf("/api/admin/ldap/%d/test", d.id), map[string]string{"username": name, "password": pw}, &out)
	return fmt.Sprintf("%v %v groups=%v blocked=%v", out["ok"], out["error"], out["groups"], out["blocked"])
}

func (d *realLDAP) sync() ldapSyncReport {
	d.t.Helper()
	var rep ldapSyncReport
	if code := d.wrm.jsonDo("POST", fmt.Sprintf("/api/admin/ldap/%d/sync", d.id), nil, &rep); code != 200 {
		d.t.Fatalf("sync: %d", code)
	}
	return rep
}

func signedIn(c *testClient) bool {
	return c != nil && c.jsonDo("GET", "/api/auth/me", nil, &struct{}{}) == 200
}

func countSignedIn(all []*testClient) (n int) {
	for _, c := range all {
		n += boolInt(signedIn(c))
	}
	return n
}

func lastLoginReason(name string) string {
	var s string
	db.QueryRow(`SELECT COALESCE(details,'') FROM audit_log WHERE action='auth.login_failed' AND username=? ORDER BY id DESC LIMIT 1`, name).Scan(&s)
	return s
}

// ─── both servers ────────────────────────────────────

func TestRealDirectoryOpenLDAP(t *testing.T) { realDirectory(t, "WRM_REAL_LDAP") }
func TestRealDirectorySamba(t *testing.T)    { realDirectory(t, "WRM_REAL_AD") }

// realDirectory is what both kinds must do alike.
func realDirectory(t *testing.T, env string) {
	d := openRealLDAP(t, env)
	const pw = `Aa1! č,ć\š*(đ)ž+#ü"`
	ops := "Ops, noć (č) +1"
	ana, ivo, eva := d.addUser("ana", pw), d.addUser("ivo", pw), d.addUser("eva", pw)
	d.addUser("out", pw)
	inner := d.addGroup("Inner", ana, eva)
	d.addGroup(ops, inner, ivo) // ana is in it only through Inner
	d.addGroup("Bosses", eva)

	check := func(what, step, text string, more map[string]interface{}) {
		t.Helper()
		var out struct {
			OK    bool
			Steps []oidcCheckStep
		}
		d.wrm.jsonDo("POST", "/api/admin/ldap/check", d.settings(more), &out)
		last := out.Steps[len(out.Steps)-1]
		if got := last.Detail + " " + last.Fix; last.Step != step || !strings.Contains(got, text) || last.OK != out.OK {
			t.Errorf("check %s: %+v", what, out)
		}
	}
	plain := map[bool]string{false: "ldap://dir.example.com:21389", true: "ldap://dir.example.com:389"}[d.ad]
	named := map[bool]string{false: "ldap://ldap.example.com:21389", true: "ldap://dc1.ad.example.com:389"}[d.ad]
	check("LDAPS", "groups", ops, map[string]interface{}{"username": "ana"})
	check("StartTLS", "groups", ops, map[string]interface{}{"username": "ana", "url": named})
	check("another host name", "connect", "not dir.example.com", map[string]interface{}{"url": plain})
	check("no CA", "connect", "Paste the issuing CA", map[string]interface{}{"ca_pem": ""})
	check("another CA", "connect", "Paste the issuing CA", map[string]interface{}{"ca_pem": newFakeCA(t)})
	check("StartTLS at the LDAPS port", "connect", "StartTLS:", map[string]interface{}{"url": strings.Replace(d.url, "ldaps:", "ldap:", 1)})
	check("nobody listens", "connect", "refused", map[string]interface{}{"url": "ldaps://dir.example.com:21999"})
	check("wrong service password", "service", "invalid credentials", map[string]interface{}{"bind_password": "wrong"})
	check("no such base", "base", "no such object", map[string]interface{}{"base_dn": "ou=nowhere," + d.base})
	if !d.ad {
		plain := d.ownOU(realLDAPPlain)
		d.change(ldifAdd("cn=elsewhere,"+plain, "objectClass", "referral", "objectClass", "extensibleObject", "ref", "ldap://other.example.net/dc=x"))
		check("a base on another server", "base", "another server", map[string]interface{}{"base_dn": "cn=elsewhere," + plain})
	}
	check("nobody of this name", "user", "no such directory user", map[string]interface{}{"username": "nobody"})

	d.save(nil, "Bosses", "admin", strings.ToUpper(strings.Replace(d.dn(ops), ",", " , ", 1)), "user", ops, "operator")
	// Somebody with a WRM account links the directory account, signs in and confirms with its password.
	local := newTestUser(t, d.srv, "real-local", false)
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), local.userID)
	if code := local.jsonDo("POST", "/api/me/ldap", map[string]interface{}{"directory": d.id, "username": "ivo", "password": pw}, nil); code != 200 {
		t.Errorf("link: %d", code)
	}
	d.wantLogin("real-local", pw, 200, "real-local operator")
	u, _ := loadUser("id=?", local.userID)
	for given, want := range map[string]bool{pw: true, pw + "x": false} {
		if ok, err := userCheckPassword(u, given); ok != want || err != nil {
			t.Errorf("confirming with the directory password: %v %v", ok, err)
		}
	}
	db.Exec(`DELETE FROM users WHERE id=?`, local.userID)
	db.Exec(`DELETE FROM ldap_identities WHERE user_id=?`, local.userID)

	anaIn := d.wantLogin("ana", pw, 200, "ana operator")
	ivoIn := d.wantLogin(`EXAMPLE\ivo`, pw, 200, "ivo operator")
	evaIn := d.wantLogin("EVA", pw, 200, "eva admin")
	if d.ad {
		d.wantLogin("ana@ad.example.com", pw, 200, "ana operator")
	} else {
		d.wantLogin("ana@example.com", pw, 200, "ana operator")
	}
	d.wantLogin("ana", pw+"x", 401, "Invalid credentials")
	d.wantLogin("ana", "", 401, "Invalid credentials")
	d.wantLogin("out", pw, 403, "not in a group")
	d.wantLogin("*", pw, 401, "Invalid credentials")
	d.wantLogin("an*", pw, 401, "Invalid credentials")
	d.wantLogin("ana)(cn=*", pw, 401, "Invalid credentials")
	if !signedIn(anaIn) || !signedIn(ivoIn) || !signedIn(evaIn) {
		t.Fatal("no session after the sign-in")
	}

	// Renamed and moved: still the same accounts; the old group name means nothing any more.
	sub := "ou=Moved," + d.ou
	d.change(ldifAdd(sub, "objectClass", "organizationalUnit"), ldifMove(ana, "Ana Nova", sub), ldifMove(d.dn("Bosses"), "Former bosses", sub))
	if rep := d.sync(); rep.Checked != 3 || len(rep.Ended) != 0 || rep.Error != "" {
		t.Errorf("sync after the move: %+v", rep)
	}
	d.wantLogin("ana", pw, 200, "ana operator")
	d.wantLogin("eva", pw, 200, "eva operator")

	// Out of the group, deleted, and deleted and made again under the same name.
	d.change(ldifSet(d.dn(ops), "member", inner), ldifDelete(eva), ldifDelete("cn=Ana Nova,"+sub))
	again := d.addUser("ana", pw)
	rep := d.sync()
	if len(rep.Ended) != 3 || signedIn(anaIn) || signedIn(ivoIn) || signedIn(evaIn) {
		t.Errorf("sync after people left: %+v, sessions %v %v %v", rep, signedIn(anaIn), signedIn(ivoIn), signedIn(evaIn))
	}
	d.wantLogin("ana", pw, 403, "not in a group") // the new ana has none of the old one's groups
	d.change(ldifSet(inner, "member", again))
	d.wantLogin("ana", pw, 200, "ana-2 operator") // and gets an account of her own
	d.wantLogin("eva", pw, 401, "Invalid credentials")
}

func newFakeCA(t *testing.T) string {
	old := ldapDialHook
	defer func() { ldapDialHook = old }()
	return newFakeLDAP(t, false).caPEM
}

// ─── what the kinds do differently ───────────────────

func TestRealDirectoryOpenLDAPNames(t *testing.T) {
	d := openRealLDAP(t, "WRM_REAL_LDAP")
	d.save(nil, "Everyone", "user")
	var members []string
	names := []string{"Ana (IT)", "star*", "Kos, Ana", "plus+sign", "#hash", `quo"te`, "a<b>;c=d", "Jürgen Größe", "čćšđž ČĆŠĐŽ", strings.Repeat("dugoime", 30), "日本"}
	for _, n := range names {
		members = append(members, d.addUser(n, "pw "+n))
	}
	d.addGroup("Everyone", members...)
	for _, n := range names {
		d.wantLogin(n, "pw "+n, 200, "")
		d.wantLogin(n, "pw "+n+" ", 401, "Invalid")
	}
	twin := d.addUser("twin", "pw twin")
	d.change(ldifSet(twin, "mail", "#hash@example.com"))
	d.wantLogin("#hash@example.com", "pw #hash", 403, "not unique")
	d.wantLogin("#hash", "pw #hash", 200, "")
}

func TestRealDirectoryOpenLDAPLocks(t *testing.T) {
	d := openRealLDAP(t, "WRM_REAL_LDAP")
	ana := d.addUser("ana", "pw ana")
	d.save(nil)
	d.wrm.jsonDo("PUT", fmt.Sprintf("/api/admin/ldap/%d", d.id), map[string]interface{}{"rules": []map[string]string{{"claim": "uid", "value": "ana", "role": "user"}}}, &struct{}{})
	in := d.wantLogin("ana", "pw ana", 200, "ana user")
	for i := 0; i < 3; i++ {
		d.wantLogin("ana", "wrong", 401, "Invalid credentials")
	}
	d.wantLogin("ana", "pw ana", 401, "Invalid credentials")
	if why := lastLoginReason("ana"); !strings.Contains(why, "locked in the directory") {
		t.Errorf("audit entry of a locked account: %s", why)
	}
	if got := d.test("ana", "pw ana"); !strings.Contains(got, "locked in the directory") {
		t.Errorf("test sign-in of a locked account: %s", got)
	}
	time.Sleep(4 * time.Second) // pwdLockoutDuration is 3; the attribute stays
	d.wantLogin("ana", "pw ana", 200, "ana user")
	d.change(ldifSet(ana, "pwdAccountLockedTime", "000001010000Z"))
	if rep := d.sync(); len(rep.Ended) != 1 || signedIn(in) {
		t.Errorf("sync with a locked account: %+v", rep)
	}
	d.wantLogin("ana", "pw ana", 401, "Invalid credentials")

	// A service account that no longer works is no wrong password of the person.
	d.change(ldifSet(ana, "pwdAccountLockedTime"))
	db.Exec(`UPDATE ldap_directories SET bind_password=? WHERE id=?`, encryptValue("old"), d.id)
	d.wantLogin("ana", "pw ana", 502, "could not reach the directory")
	if got := d.test("ana", "pw ana"); !strings.Contains(got, "service account") {
		t.Errorf("test sign-in with a refused service account: %s", got)
	}
}

func TestRealDirectoryOpenLDAPGroups(t *testing.T) {
	d := openRealLDAP(t, "WRM_REAL_LDAP")
	ana := d.addUser("ana", "pw ana")
	d.save(nil)
	want := func(what string, groups ...string) {
		t.Helper()
		if got := d.test("ana", "pw ana"); !strings.HasPrefix(got, fmt.Sprintf("true <nil> groups=%v ", groups)) {
			t.Errorf("%s: %s, want %v", what, got, groups)
		}
	}
	d.change(ldifAdd(d.dn("posix"), "objectClass", "posixGroup", "cn", "posix", "gidNumber", "7001", "memberUid", "ana"),
		ldifAdd(d.dn("unique"), "objectClass", "groupOfUniqueNames", "cn", "unique", "uniqueMember", ana))
	want("groups without memberOf", "posix", "unique")
	names := d.addGroup("names", ana)
	want("a group with memberOf beside them", "names", "posix", "unique")
	outer := d.addGroup("outer", names)
	d.change(ldifSet(names, "member", ana, outer))
	want("groups in a circle", "names", "posix", "unique", "outer")
	d.wrm.jsonDo("PUT", fmt.Sprintf("/api/admin/ldap/%d", d.id), map[string]interface{}{"group_base": realLDAPPlain}, &struct{}{})
	if got := d.test("ana", "pw ana"); !strings.Contains(got, "groups=<nil>") {
		t.Errorf("a group base elsewhere: %s", got)
	}

	// More groups than the server gives: no half of them.
	plain := d.ownOU(realLDAPPlain)
	ldif := ldifAdd("uid=ana,"+plain, "objectClass", "inetOrgPerson", "uid", "ana", "cn", "ana", "sn", "ana", "userPassword", "pw ana") +
		ldifAdd("cn=elsewhere,"+plain, "objectClass", "referral", "objectClass", "extensibleObject", "ref", "ldap://other.example.net/dc=x")
	for i := 0; i < 60; i++ {
		ldif += ldifAdd(fmt.Sprintf("cn=g%d,%s", i, plain), "objectClass", "groupOfNames", "member", "uid=ana,"+plain)
	}
	d.change(ldif)
	d.wrm.jsonDo("PUT", fmt.Sprintf("/api/admin/ldap/%d", d.id), map[string]interface{}{"base_dn": realLDAPPlain, "group_base": ""}, &struct{}{})
	if got := d.test("ana", "pw ana"); !strings.Contains(got, "size limit") {
		t.Errorf("more groups than the size limit: %s", got)
	}
}

func TestRealDirectoryOpenLDAPFailures(t *testing.T) {
	d := openRealLDAP(t, "WRM_REAL_LDAP")
	expired := strings.Replace(d.url, d.port, "21637", 1)
	var out map[string]interface{}
	d.wrm.jsonDo("POST", "/api/admin/ldap/check", d.settings(map[string]interface{}{"url": expired}), &out)
	if s := fmt.Sprint(out["steps"]); !strings.Contains(s, "has expired") || !strings.Contains(s, "Renew the certificate") {
		t.Errorf("expired certificate: %s", s)
	}
	names := []string{"ana", "ivo", "eva"}
	var members []string
	for _, n := range names {
		members = append(members, d.addUser(n, "pw "+n))
	}
	d.addGroup("People", members...)
	d.save(nil, "People", "user")
	var in []*testClient
	for _, n := range names {
		in = append(in, d.wantLogin(n, "pw "+n, 200, n+" user"))
	}
	for _, hangs := range []bool{false, true} {
		d.hangs.Store(hangs)
		d.afterWrites.Store(6) // two for TLS, the bind, the first account with its groups
		start := time.Now()
		rep := d.sync()
		if rep.Error == "" || len(rep.Ended) != 0 || time.Since(start) > 25*time.Second {
			t.Errorf("sync over a failing connection (hangs %v) after %v: %+v", hangs, time.Since(start), rep)
		}
		d.afterWrites.Store(3) // breaks before the person is found
		d.wantLogin("ana", "pw ana", 502, "could not reach the directory")
	}
	d.afterWrites.Store(6)
	// Nobody keeps the access for longer than oidc_unverified_hours without a check.
	db.Exec(`UPDATE ldap_identities SET last_ok_at='2020-01-01T00:00:00Z'`)
	d.hangs.Store(false)
	if rep := d.sync(); len(rep.Ended) != 1 || countSignedIn(in) != 2 { // the second; the third got a new connection
		t.Errorf("sync long after the last check: %+v", rep)
	}
	d.afterWrites.Store(0)

	// Another directory that does not answer keeps nobody out.
	d.save(map[string]interface{}{"name": "A dead one", "enabled": false, "url": "ldaps://dir.example.com:21999"})
	db.Exec(`UPDATE ldap_directories SET enabled=1`)
	d.wantLogin("ivo@example.com", "pw ivo", 200, "ivo user")
	d.wantLogin("nobody", "pw", 502, "A dead one")
}

func TestRealDirectorySambaAccounts(t *testing.T) {
	d := openRealLDAP(t, "WRM_REAL_AD")
	const pw = "Aa1!Password"
	d.save(nil, "Staff", "user")
	var members []string
	set := func(name, attr, value string) {
		dn := d.addUser(name, pw)
		members = append(members, dn)
		if attr != "" {
			d.change(ldifSet(dn, attr, value))
		}
	}
	set("ana", "", "")
	set("off", "userAccountControl", "514")
	set("expired", "accountExpires", "132000000000000000") // 2019
	set("change", "pwdLastSet", "0")
	set("hours", "logonHours", string(make([]byte, 21)))
	staff := d.addGroup("Staff", members...)
	in := d.wantLogin("ana", pw, 200, "ana user")
	for name, why := range map[string]string{"off": "disabled", "expired": "expired", "change": "must be changed", "hours": "at this hour"} {
		d.wantLogin(name, pw, 403, why)
		d.wantLogin(name, pw+"x", 401, "Invalid credentials")
		if got := d.test(name, pw); !strings.Contains(got, "The password is right") || !strings.Contains(got, why) {
			t.Errorf("test sign-in as %s: %s", name, got)
		}
	}
	// More groups than one page of results.
	var ldif strings.Builder
	for i := 0; i < 1100; i++ {
		ldif.WriteString(ldifAdd(d.dn(fmt.Sprintf("g%04d", i)), "objectClass", "group", "member", staff))
	}
	d.change(ldif.String())
	d.wrm.jsonDo("PUT", fmt.Sprintf("/api/admin/ldap/%d", d.id), map[string]interface{}{"rules": []map[string]string{{"claim": "group", "value": "g1099", "role": "user"}}}, &struct{}{})
	d.wantLogin("ana", pw, 200, "ana user")
	d.wrm.jsonDo("PUT", fmt.Sprintf("/api/admin/ldap/%d", d.id), map[string]interface{}{"rules": []map[string]string{{"claim": "group", "value": "Domain Users", "role": "operator"}}}, &struct{}{})
	d.wantLogin("ana", pw, 200, "ana operator") // the primary group
	d.change(ldifSet(members[0], "userAccountControl", "514"))
	if rep := d.sync(); len(rep.Ended) != 1 || signedIn(in) {
		t.Errorf("sync with a disabled account: %+v", rep)
	}
}
