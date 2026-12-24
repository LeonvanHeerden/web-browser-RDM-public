package main

// What real directory servers showed (real_ldap_test.go), kept with the fake one.

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
)

type realLDAPLesson struct {
	*realLDAP
	f *fakeLDAP
}

// ldapLesson is an OpenLDAP-like directory without rules, saved in WRM.
func ldapLesson(t *testing.T, extra map[string]interface{}) realLDAPLesson {
	t.Helper()
	return ldapLessonOf(t, false, extra)
}

func ldapLessonOf(t *testing.T, ad bool, extra map[string]interface{}) realLDAPLesson {
	t.Helper()
	keepRoleSettings(t)
	keepDirectorySettings(t)
	t.Cleanup(func() { db.Exec(`DELETE FROM users WHERE id IN (SELECT user_id FROM ldap_identities)`) })
	d := realLDAPLesson{&realLDAP{t: t, srv: newTestServer(t)}, newFakeLDAP(t, ad)}
	d.wrm = newTestUser(t, d.srv, "rl-admin", true)
	ensureTeam(t, d.wrm, "LDAP Ops")
	d.id = newLDAPDirectory(t, d.wrm, d.f, extra)
	return d
}

func TestV14632LDAPNamesOfGroups(t *testing.T) {
	for dn, want := range map[string]string{
		`cn=Ops\2C no\C4\87 \2B1,ou=x`: "Ops, noć +1", // as OpenLDAP writes it
		`CN=Ops\, noć \+1,OU=x`:        "Ops, noć +1", // as Active Directory does
		`cn=back\5Cslash,ou=x`:         `back\slash`,
		`cn=back\\slash`:               `back\slash`,
		`cn=\20lead\20, ou=x`:          " lead ",
		` CN = a=b  c , ou=x`:          "a=b  c",
		`cn=end\`:                      `end\`,
		"":                             "",
	} {
		if got := ldapRDNValue(dn); got != want {
			t.Errorf("name in %q: %q, want %q", dn, got, want)
		}
	}
	if ldapDNKey(`CN=Ops\, noć, OU=Groups,DC=example`) != ldapDNKey(`cn=ops\2C no\C4\87,ou=groups,dc=example`) {
		t.Error("one DN written in two ways")
	}
	for dn, under := range map[string]bool{"cn=a,ou=Groups,dc=example": true, "OU=groups, dc=example": true, "cn=a,ou=other groups,dc=example": false,
		`cn=a\,ou=groups,dc=example`: false, "dc=example": false} {
		if ldapDNUnder(dn, "ou=groups,dc=example") != under {
			t.Errorf("%q under the group base: %v", dn, !under)
		}
	}
	d := ldapLesson(t, map[string]interface{}{"rules": []map[string]interface{}{
		{"claim": "group", "value": "Ops, night", "role": "operator"}, {"claim": "group", "value": `CN=Bosses\, all, OU=Groups, ` + fakeLDAPBase, "role": "admin"}}})
	d.f.user("ana", "pw-ana", d.f.group(`Ops\2C night`))
	d.f.user("eva", "pw-eva", d.f.group(`Bosses\2C all`))
	d.wantLogin("ana", "pw-ana", 200, "ana operator")
	d.wantLogin("eva", "pw-eva", 200, "eva admin")
}

// OpenLDAP keeps pwdAccountLockedTime of a lock that ran out until the next good bind.
func TestV14632LDAPLockThatRanOut(t *testing.T) {
	d := ldapLesson(t, nil)
	ana := d.f.user("ana", "pw-ana", d.f.group("WRM Operators"))
	d.f.set(ana, "pwdAccountLockedTime", "20260101000000Z")
	d.f.onBind = func(e *fakeLDAPEntry) { delete(e.attrs, "pwdaccountlockedtime") }
	d.wantLogin("ana", "pw-ana", 200, "ana operator")
	// The person hears of a refused password only that it was refused, the administrator why.
	d.f.set(ana, "pwdAccountLockedTime", "000001010000Z")
	d.wantLogin("ana", "wrong", 401, "Invalid credentials")
	if why := lastLoginReason("ana"); !strings.Contains(why, "locked in the directory") {
		t.Errorf("audit entry: %s", why)
	}
	if got := d.test("ana", "wrong"); !strings.Contains(got, "locked in the directory") {
		t.Errorf("test sign-in: %s", got)
	}
}

// A service account that stopped working is no wrong password of the people.
func TestV14632LDAPServiceAccountRefused(t *testing.T) {
	d := ldapLesson(t, nil)
	d.f.user("ana", "pw-ana", d.f.group("WRM Operators"))
	ana := d.wantLogin("ana", "pw-ana", 200, "ana operator")
	d.f.entries[1].password = "changed"
	d.wantLogin("ana", "pw-ana", 502, "could not reach the directory")
	d.wantLogin("nobody", "pw-ana", 502, "could not reach the directory")
	var failed int
	db.QueryRow(`SELECT failed_logins FROM users WHERE username='ana'`).Scan(&failed)
	if why := lastLoginReason("ana"); failed != 0 || !strings.Contains(why, "service account") {
		t.Errorf("%d failed sign-ins counted, audit entry %s", failed, why)
	}
	if got := d.test("ana", "pw-ana"); !strings.Contains(got, "service account") {
		t.Errorf("test sign-in: %s", got)
	}
	u, _ := loadUser("id=?", ana.userID)
	if ok, err := userCheckPassword(u, "pw-ana"); ok || !errors.Is(err, errDirectoryDown) {
		t.Errorf("confirming with the password: %v %v", ok, err)
	}
}

func TestV14632LDAPKindsOfGroups(t *testing.T) {
	d := ldapLesson(t, map[string]interface{}{"rules": []map[string]interface{}{{"claim": "group", "value": "posix-ops", "role": "operator"}}})
	d.f.user("ana", "pw-ana", d.f.group("Newsletter")) // memberOf names only this one
	d.f.add("CN=posix-ops,OU=Groups,"+fakeLDAPBase, "", map[string][]string{"objectClass": {"posixGroup"}, "memberUid": {"ana"}})
	d.wantLogin("ana", "pw-ana", 200, "ana operator")
	// The group base counts for the groups in memberOf too.
	d.wrm.jsonDo("PUT", fmt.Sprintf("/api/admin/ldap/%d", d.id), map[string]interface{}{"group_base": "ou=elsewhere, " + fakeLDAPBase}, &struct{}{})
	if got := d.test("ana", "pw-ana"); !strings.Contains(got, "groups=<nil>") {
		t.Errorf("groups outside the group base: %s", got)
	}
}

// A server that gives only some of the groups must not cost anybody their access.
func TestV14632LDAPSizeLimit(t *testing.T) {
	d := ldapLesson(t, map[string]interface{}{"nested": false, "rules": []map[string]interface{}{{"claim": "group", "value": "g9", "role": "user"}}})
	add := func(i int) {
		d.f.add(fmt.Sprintf("CN=g%d,OU=Groups,%s", i, fakeLDAPBase), "", map[string][]string{"objectClass": {"posixGroup"}, "memberUid": {"ana"}})
	}
	d.f.user("ana", "pw-ana")
	for i := 0; i < 10; i++ {
		add(i)
	}
	ana := d.wantLogin("ana", "pw-ana", 200, "ana user")
	d.f.limit = 5
	if rep := d.sync(); len(rep.Ended) != 0 || !strings.Contains(rep.Error, "size limit") || !signedIn(ana) {
		t.Errorf("sync: %+v", rep)
	}
	d.wantLogin("ana", "pw-ana", 502, "")
	if why := lastLoginReason("ana"); !strings.Contains(why, "size limit") {
		t.Errorf("audit entry: %s", why)
	}
}

func TestV14632LDAPSyncOverABrokenConnection(t *testing.T) {
	d := ldapLesson(t, nil)
	g := d.f.group("WRM Operators")
	var in []*testClient
	for _, n := range []string{"ana", "eva", "ivo"} {
		d.f.user(n, "pw-"+n, g)
		in = append(in, d.wantLogin(n, "pw-"+n, 200, n+" operator"))
	}
	hook := ldapDialHook
	ldapDialHook = func(network, addr string) (net.Conn, error) {
		c, err := hook(network, addr)
		return &failingConn{Conn: c, d: d.realLDAP}, err
	}
	d.afterWrites.Store(3) // every connection breaks after two for TLS and the bind
	if rep := d.sync(); rep.Error == "" || rep.Updated != 0 || len(rep.Ended) != 0 {
		t.Errorf("sync: %+v", rep)
	}
	d.afterWrites.Store(6) // or after the first account with its groups; the third gets a new one
	db.Exec(`UPDATE ldap_identities SET last_ok_at='2020-01-01T00:00:00Z'`)
	if rep := d.sync(); rep.Updated != 2 || len(rep.Ended) != 1 || countSignedIn(in) != 2 {
		t.Errorf("sync long after the last check: %+v", rep)
	}
}

// The directory gives the name of somebody who left to a new person.
func TestV14632LDAPNameGivenAgain(t *testing.T) {
	d := ldapLesson(t, nil)
	g := d.f.group("WRM Operators")
	d.f.user("ana", "pw-old", g)
	old := d.wantLogin("ana", "pw-old", 200, "ana operator")
	d.f.mu.Lock()
	d.f.entries = d.f.entries[:len(d.f.entries)-1]
	d.f.mu.Unlock()
	d.wantLogin("ana", "pw-old", 401, "Invalid credentials")
	d.f.user("ana", "pw-new", g)
	d.wantLogin("ana", "pw-old", 401, "Invalid credentials")
	if again := d.wantLogin("ana", "pw-new", 200, "ana-2 operator"); again == nil || again.userID == old.userID {
		t.Error("the new person has the account of the old one")
	}
	db.Exec(`UPDATE users SET locked_until='2099-01-01T00:00:00Z' WHERE username='ana-2'`)
	d.wantLogin("ana", "pw-new", 429, "locked")
}

func TestV14632LDAPOneDirectoryDown(t *testing.T) {
	d := ldapLesson(t, nil)
	d.f.user("ana", "pw-ana", d.f.group("WRM Operators"))
	newLDAPDirectory(t, d.wrm, d.f, map[string]interface{}{"name": "A dead one", "url": "ldaps://down.example.com", "enabled": false})
	db.Exec(`UPDATE ldap_directories SET enabled=1`)
	d.wantLogin("ana", "pw-ana", 200, "ana operator")
	d.wantLogin("nobody", "pw-ana", 502, "A dead one")
}

func TestV14632LDAPErrorTexts(t *testing.T) {
	expired := fmt.Errorf("TLS: %w", x509.CertificateInvalidError{Reason: x509.Expired})
	if got := ldapErrorSummary(expired); got != "TLS certificate expired" {
		t.Errorf("expired certificate: %s", got)
	}
	if got := (&ldapError{Code: 10}).Error(); !strings.Contains(got, "another server") {
		t.Errorf("referral: %s", got)
	}
	d := ldapLesson(t, nil)
	g := d.f.group("WRM Operators")
	d.f.set(d.f.user("ana", "pw-ana", g), "mail", "shared@example.com")
	d.f.set(d.f.user("eva", "pw-eva", g), "mail", "shared@example.com")
	d.wantLogin("shared@example.com", "pw-ana", 403, "not unique")
}

// Active Directory names the primary group, Domain Users for almost everybody, only by its number.
func TestV14632ADPrimaryGroup(t *testing.T) {
	const domain = "\x01\x05\x00\x00\x00\x00\x00\x05\x15\x00\x00\x00\xc6\xc7\x9f\x57\x2c\x0d\x41\x1b\x13\x06\x75\xd4"
	rules := []map[string]interface{}{{"claim": "group", "value": "Domain Users", "role": "user"}, {"claim": "group", "value": "Everybody", "role": "operator"}}
	for name, c := range map[string]struct {
		extra map[string]interface{}
		want  string
	}{
		"nested":                   {nil, "ana operator"},
		"not nested":               {map[string]interface{}{"nested": false}, "ana user"},
		"outside the group base":   {map[string]interface{}{"group_base": "OU=Groups," + fakeLDAPBase}, "ana operator"},
		"outside and not nested":   {map[string]interface{}{"group_base": "OU=Groups," + fakeLDAPBase, "nested": false}, ""},
		"an entry without numbers": {map[string]interface{}{"name": "none"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			extra := map[string]interface{}{"rules": rules}
			for k, v := range c.extra {
				extra[k] = v
			}
			d := ldapLessonOf(t, true, extra)
			users := "CN=Domain Users,CN=Users," + fakeLDAPBase
			d.f.add(users, "", map[string][]string{"objectClass": {"top", "group"}, "cn": {"Domain Users"}, "objectSid": {domain + "\x01\x02\x00\x00"}})
			d.f.addMember(d.f.group("Everybody"), users)
			ana := d.f.user("ana", "pw-ana")
			if extra["name"] != "none" {
				d.f.set(ana, "objectSid", domain+"\x4e\x04\x00\x00")
				d.f.set(ana, "primaryGroupID", "513")
			}
			if c.want == "" {
				d.wantLogin("ana", "pw-ana", 403, "not in a group")
				return
			}
			in := d.wantLogin("ana", "pw-ana", 200, c.want)
			if rep := d.sync(); rep.Checked != 1 || len(rep.Ended) != 0 || !signedIn(in) {
				t.Errorf("sync: %+v", rep)
			}
			d.f.set(ana, "primaryGroupID", "514")
			if rep := d.sync(); len(rep.Ended) != 1 || signedIn(in) {
				t.Errorf("sync after the primary group changed: %+v", rep)
			}
		})
	}
}

// Whoever sent the right password learns why Active Directory refuses it; nobody else does.
func TestV14632ADReasons(t *testing.T) {
	d := ldapLessonOf(t, true, map[string]interface{}{"rules": []map[string]interface{}{}})
	for code, c := range map[string]struct {
		status      int
		said, audit string
	}{
		"530": {403, "at this hour", "at this hour"}, "531": {403, "from this computer", "from this computer"}, "532": {403, "the password has expired", "password has expired"},
		"533": {403, "disabled", "disabled"}, "701": {403, "expired", "account has expired"}, "773": {403, "must be changed first", "must be changed"},
		"775": {401, "Invalid credentials", "locked"}, "52e": {401, "Invalid credentials", "wrong directory credentials"}, "999": {401, "Invalid credentials", "wrong directory credentials"},
	} {
		name := "u" + code
		d.f.set(d.f.user(name, "pw-right"), "fake-refusal", code)
		d.wantLogin(name, "pw-right", c.status, c.said)
		if got := lastLoginReason(name); !strings.Contains(got, c.audit) {
			t.Errorf("audit of %s: %s", code, got)
		}
		d.wantLogin(name, "pw-wrong", 401, "Invalid credentials")
		if got := d.test(name, "pw-right"); (c.status == 403) != strings.Contains(got, "The password is right") || c.status == 403 && !strings.Contains(got, c.said) {
			t.Errorf("test sign-in of %s: %s", code, got)
		}
	}
	if got := (&ldapError{Code: 49, Message: "AcceptSecurityContext error, data 532, v1db1"}).Error(); !strings.Contains(got, "the password has expired") {
		t.Error("the reason is missing where an administrator reads the error: " + got)
	}
}
