package main

// Faults found by a review of v14.63.2 before its release.

import (
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A service account that may not read memberOf finds the groups by their members, also when the
// primary group is known.
func TestV14632ReviewADWithoutMemberOf(t *testing.T) {
	const domain = "\x01\x05\x00\x00\x00\x00\x00\x05\x15\x00\x00\x00\xc6\xc7\x9f\x57\x2c\x0d\x41\x1b\x13\x06\x75\xd4"
	d := ldapLessonOf(t, true, map[string]interface{}{"nested": false})
	d.f.add("CN=Domain Users,CN=Users,"+fakeLDAPBase, "", map[string][]string{"objectClass": {"top", "group"}, "cn": {"Domain Users"}, "objectSid": {domain + "\x01\x02\x00\x00"}})
	ana := d.f.user("ana", "pw-ana", d.f.group("WRM Operators"))
	d.f.set(ana, "objectSid", domain+"\x4e\x04\x00\x00")
	d.f.set(ana, "primaryGroupID", "513")
	d.wantLogin("ana", "pw-ana", 200, "ana operator")
}

// A group outside the group base gives nothing itself, but it can be in one that counts.
func TestV14632ReviewGroupInsideAGroupOfTheBase(t *testing.T) {
	d := ldapLesson(t, map[string]interface{}{"group_base": "OU=Groups," + fakeLDAPBase})
	staff := "CN=staff,OU=Departments," + fakeLDAPBase
	d.f.add(staff, "", map[string][]string{"objectClass": {"groupOfNames"}, "cn": {"staff"}})
	d.f.addMember(d.f.group("WRM Operators"), staff)
	d.f.user("ana", "pw-ana", staff)
	d.wantLogin("ana", "pw-ana", 200, "ana operator")
	if got := d.test("ana", "pw-ana"); strings.Contains(got, "staff") {
		t.Errorf("a group outside the group base counts: %s", got)
	}
}

// slowAnswer lets WRM wait in vain for the answer to one write.
type slowAnswer struct {
	net.Conn
	at     *atomic.Int64 // which one
	writes int64
	slow   atomic.Bool
}

func (c *slowAnswer) Write(b []byte) (int, error) {
	if c.writes++; c.writes == c.at.Load() {
		c.at.Store(0)
		c.slow.Store(true)
	}
	return c.Conn.Write(b)
}

func (c *slowAnswer) Read(b []byte) (int, error) {
	if c.slow.Swap(false) {
		return 0, os.ErrDeadlineExceeded
	}
	return c.Conn.Read(b)
}

// One account whose check takes too long must not keep the others from being checked.
func TestV14632ReviewSyncGoesOnAfterASlowAnswer(t *testing.T) {
	d := ldapLesson(t, nil)
	g := d.f.group("WRM Operators")
	in := 0
	browsers := []*testClient{}
	for _, name := range []string{"ana", "eva"} {
		d.f.user(name, "pw-"+name, g)
		browsers = append(browsers, d.wantLogin(name, "pw-"+name, 200, name+" operator"))
	}
	for _, name := range []string{"ana", "eva"} {
		d.f.removeMember(g, "CN="+name+",OU=People,"+fakeLDAPBase)
	}
	hook, at := ldapDialHook, new(atomic.Int64)
	ldapDialHook = func(network, addr string) (net.Conn, error) {
		c, err := hook(network, addr)
		return &slowAnswer{Conn: c, at: at}, err
	}
	at.Store(4) // two for TLS, the bind, the account that comes first
	rep := d.sync()
	for _, b := range browsers {
		if signedIn(b) {
			in++
		}
	}
	if rep.Error == "" || len(rep.Ended) != 1 || in != 1 {
		t.Errorf("sync: %+v, %d still signed in", rep, in)
	}
}

// Files that could not be read are tried again, also when nothing but their rights changed.
func TestV14632ReviewCertificateThatCouldNotBeRead(t *testing.T) {
	t.Setenv("DB_PATH", t.TempDir()+"/wrm.db")
	certFile, keyFile, err := ensureSelfSignedCert()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := tlsFromFiles(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := cfg.GetCertificate(nil)
	f := &certFiles{certFile: certFile, keyFile: keyFile, pair: first}
	os.Remove(certFile)
	if _, _, err := ensureSelfSignedCert(); err != nil { // another key and certificate
		t.Fatal(err)
	}
	good, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(keyFile)
	put := func(b []byte) { // as a file that is read-protected at first: size and time stay
		t.Helper()
		if err := os.WriteFile(keyFile, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(keyFile, st.ModTime(), st.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	put(make([]byte, len(good)))
	now := time.Now()
	if f.current(now) != first {
		t.Fatal("the certificate that worked is gone")
	}
	put(good)
	if f.current(now.Add(time.Minute)) == first {
		t.Error("the renewed certificate is never used")
	}
}

// The list of uses says "host not allowed" only for a login that WRM refuses.
func TestV14632ReviewUsesOfACredentialWithPorts(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "rva-uses", false)
	var cr struct {
		ID int `json:"id"`
	}
	if code := u.jsonDo("POST", "/api/credentials", map[string]interface{}{"name": "rva vault", "username": "ops", "auth_method": "PASSWORD", "password": "hunter2x-demo",
		"hosts": "192.0.2.11:443, 2001:db8::/32"}, &cr); code != 200 {
		t.Fatal(code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), u.userID)
	conn := u.addConnection("rva-server", "192.0.2.10:22")
	db.Exec(`UPDATE connections SET bmc=? WHERE id=?`, fmt.Sprintf(`{"type":"redfish","host":"192.0.2.11","credential_id":%d}`, cr.ID), conn)
	if code := u.jsonDo("POST", "/api/proxies", map[string]interface{}{"name": "rva-proxy", "kind": "socks5", "host": "2001:db8::5", "port": 1080, "credential_id": cr.ID}, nil); code != 200 {
		t.Fatalf("proxy: %d", code)
	}
	var uses []credentialUse
	u.jsonDo("GET", fmt.Sprintf("/api/credentials/%d/usage", cr.ID), nil, &uses)
	if len(uses) != 2 || !uses[0].HostAllowed || !uses[1].HostAllowed || uses[0].Host != "[2001:db8::5]:1080" {
		t.Errorf("uses: %+v", uses)
	}
}

// mRemoteNG ends every row with the separator, but not always the line with the titles.
func TestV14632ReviewCSVWithSeparatorAtTheEnd(t *testing.T) {
	im := newImporter(1)
	im.dry = true
	if _, err := importMRemoteNGCSV(im, "Name;Id;Parent;NodeType;Username;Password;Hostname;Protocol\r\n"+
		"web;1;;Connection;ops;\"start;192.0.2.1;SSH2;\r\n"+
		"db;2;;Connection;ops;end\";192.0.2.2;SSH2;\r\n"); err != nil {
		t.Fatal(err)
	}
	if len(im.items) != 2 || im.items[0].c.Password != `"start` || im.items[1].c.Password != `end"` {
		t.Errorf("%d connections", len(im.items))
	}
}

// ssh takes a word that starts with # as the start of a comment, also behind an option.
func TestV14632ReviewSSHConfigComments(t *testing.T) {
	im := newImporter(1)
	im.dry = true
	if _, err := importSSHConfigWith(im, "Host web.example.com # my server\n User ops # note\n Port 2222 # high\n"+
		"Host db#1\n HostName db.example.com\n User \"a # b\" # c\n", ""); err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, it := range im.items {
		got += it.c.Name + "=" + it.c.Username + "@" + it.c.Host + ";"
	}
	if want := "web.example.com=ops@web.example.com:2222;db#1=a # b@db.example.com;"; got != want {
		t.Errorf("connections %s, expected %s", got, want)
	}
}
