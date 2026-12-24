package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// pkDevice is an authenticator in software: it makes passkeys and signs like a browser with
// Windows Hello, a phone or a security key.
type pkDevice struct {
	id     []byte
	key    *ecdsa.PrivateKey
	rpID   string
	origin string
	handle string // base64url, as the browser returns it
	count  uint32 // 0: a synced passkey, which does not count
	flags  byte
	cross  bool
}

func cborInt(n int64) []byte {
	major, v := byte(0), uint64(n)
	if n < 0 {
		major, v = 0x20, uint64(-1-n)
	}
	switch {
	case v < 24:
		return []byte{major | byte(v)}
	case v < 256:
		return []byte{major | 24, byte(v)}
	}
	return []byte{major | 25, byte(v >> 8), byte(v)}
}

func cborBytes(b []byte) []byte {
	h := cborInt(int64(len(b)))
	h[0] |= 0x40
	return append(h, b...)
}

func cborText(s string) []byte {
	h := cborInt(int64(len(s)))
	h[0] |= 0x60
	return append(h, s...)
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func (d *pkDevice) cose() []byte {
	raw, _ := d.key.PublicKey.Bytes() // 4 || x || y
	return cat([]byte{0xa5}, cborInt(1), cborInt(2), cborInt(3), cborInt(coseAlgES256), cborInt(-1), cborInt(1),
		cborInt(-2), cborBytes(raw[1:33]), cborInt(-3), cborBytes(raw[33:65]))
}

func (d *pkDevice) authData(credential bool) []byte {
	h := sha256.Sum256([]byte(d.rpID))
	out := append(h[:], d.flags)
	if credential {
		out[32] |= waFlagAT
	}
	out = binary.BigEndian.AppendUint32(out, d.count)
	if credential {
		out = append(out, make([]byte, 16)...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(d.id)))
		out = cat(out, d.id, d.cose())
	}
	return out
}

func (d *pkDevice) clientData(typ, challenge string) []byte {
	return jsonMarshal(map[string]interface{}{"type": typ, "challenge": challenge, "origin": d.origin, "crossOrigin": d.cross})
}

type pkOptions struct {
	Ceremony  string
	PublicKey struct {
		Challenge        string
		RPID             string `json:"rpId"`
		UserVerification string
		RP               struct{ ID string }
		User             struct{ ID string }
		AllowCredentials []struct{ ID string }
	}
}

func (d *pkDevice) create(o pkOptions) map[string]interface{} {
	d.handle = o.PublicKey.User.ID
	att := cat([]byte{0xa3}, cborText("fmt"), cborText("none"), cborText("attStmt"), []byte{0xa0}, cborText("authData"), cborBytes(d.authData(true)))
	return map[string]interface{}{"id": waB64.EncodeToString(d.id), "response": map[string]interface{}{
		"clientDataJSON": waB64.EncodeToString(d.clientData("webauthn.create", o.PublicKey.Challenge)), "attestationObject": waB64.EncodeToString(att), "transports": []string{"internal"}}}
}

func (d *pkDevice) get(o pkOptions) map[string]interface{} {
	if d.count > 0 {
		d.count++
	}
	ad, cd := d.authData(false), d.clientData("webauthn.get", o.PublicKey.Challenge)
	h := sha256.Sum256(cd)
	sum := sha256.Sum256(cat(ad, h[:]))
	sig, _ := ecdsa.SignASN1(rand.Reader, d.key, sum[:])
	return map[string]interface{}{"id": waB64.EncodeToString(d.id), "response": map[string]interface{}{
		"clientDataJSON": waB64.EncodeToString(cd), "authenticatorData": waB64.EncodeToString(ad), "signature": waB64.EncodeToString(sig), "userHandle": d.handle}}
}

// pkBrowser is a browser on http://localhost:PORT, where passkeys work without HTTPS.
type pkBrowser struct {
	t      *testing.T
	srv    *httptest.Server
	host   string
	cookie *http.Cookie
}

func newPKBrowser(t *testing.T, srv *httptest.Server) *pkBrowser {
	return &pkBrowser{t: t, srv: srv, host: "localhost:" + srv.URL[strings.LastIndex(srv.URL, ":")+1:]}
}

func (b *pkBrowser) origin() string { return "http://" + b.host }

func (b *pkBrowser) call(method, path string, body, out interface{}) int {
	b.t.Helper()
	req, _ := http.NewRequest(method, b.srv.URL+path, bytes.NewReader(jsonMarshal(body)))
	req.Host = b.host
	req.Header.Set("Origin", b.origin())
	req.Header.Set("X-WRM-Request", "1")
	req.Header.Set("Content-Type", "application/json")
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	res, err := b.srv.Client().Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	for _, c := range res.Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			b.cookie = c
		}
	}
	if out != nil {
		json.Unmarshal(raw, out)
	}
	return res.StatusCode
}

func (b *pkBrowser) device() *pkDevice {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		b.t.Fatal(err)
	}
	id := make([]byte, 32)
	rand.Read(id)
	return &pkDevice{id: id, key: key, rpID: "localhost", origin: b.origin(), count: 1, flags: waFlagUP | waFlagUV}
}

// add registers the device for the signed-in account and returns the answer of the last step.
func (b *pkBrowser) add(d *pkDevice) int {
	b.t.Helper()
	var o pkOptions
	if code := b.call("POST", "/api/auth/passkeys/begin", nil, &o); code != 200 {
		return code
	}
	return b.call("POST", "/api/auth/passkeys/finish", map[string]interface{}{"ceremony": o.Ceremony, "name": "demo key", "credential": d.create(o)}, nil)
}

type pkMe struct {
	Error       string
	Username    string
	Restricted  string
	MFARequired bool     `json:"mfa_required"`
	MFAToken    string   `json:"mfa_token"`
	MFAMethods  []string `json:"mfa_methods"`
}

func (b *pkBrowser) signIn(d *pkDevice, mfa string) (int, pkMe) {
	b.t.Helper()
	var o pkOptions
	var me pkMe
	if code := b.call("POST", "/api/auth/passkey/begin", map[string]string{"mfa_token": mfa}, &o); code != 200 {
		return code, me
	}
	code := b.call("POST", "/api/auth/passkey/finish", map[string]interface{}{"ceremony": o.Ceremony, "mfa_token": mfa, "credential": d.get(o)}, &me)
	return code, me
}

func (b *pkBrowser) password(name string) (int, pkMe) {
	var me pkMe
	code := b.call("POST", "/api/auth/login", map[string]string{"username": name, "password": "pw-" + name + "-123456"}, &me)
	return code, me
}

func pkSetup(t *testing.T, name string, admin bool) (*httptest.Server, *testClient, *pkBrowser, *pkDevice) {
	t.Helper()
	srv := newTestServer(t)
	u := newTestUser(t, srv, name, admin)
	b := newPKBrowser(t, srv)
	b.cookie = u.cookie
	d := b.device()
	if code := b.add(d); code != 200 {
		t.Fatalf("add a passkey: %d", code)
	}
	t.Cleanup(func() { recordLoginResult("127.0.0.1", true) })
	return srv, u, b, d
}

func TestPasskeySignIn(t *testing.T) {
	srv, u, _, d := pkSetup(t, "pk-alone", false)
	guest := newPKBrowser(t, srv)
	code, me := guest.signIn(d, "")
	if code != 200 || me.Username != "pk-alone" || me.Restricted != "" || guest.cookie == nil {
		t.Fatalf("sign-in: %d %+v", code, me)
	}
	if code := guest.call("GET", "/api/connections", nil, nil); code != 200 {
		t.Fatalf("the session does not work: %d", code)
	}

	// The device must have checked the person: a stolen key that only needs a touch is not enough.
	bad := func(what string, change func(d *pkDevice)) {
		t.Helper()
		x := *d
		change(&x)
		if code, me := newPKBrowser(t, srv).signIn(&x, ""); code != 401 {
			t.Errorf("%s: %d %+v", what, code, me)
		}
	}
	bad("no check of the person", func(d *pkDevice) { d.flags = waFlagUP })
	bad("nobody touched the device", func(d *pkDevice) { d.flags = waFlagUV })
	bad("another site", func(d *pkDevice) { d.rpID = "example.com" })
	bad("a page of another site", func(d *pkDevice) { d.origin = "https://phish.example.com" })
	bad("another port of the host", func(d *pkDevice) { d.origin = "http://localhost:1" })
	bad("a subdomain", func(d *pkDevice) { d.origin = strings.Replace(d.origin, "localhost", "app-1.localhost", 1) })
	bad("a frame in another page", func(d *pkDevice) { d.cross = true })
	bad("another key", func(d *pkDevice) { d.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader) })
	bad("another account's name", func(d *pkDevice) { d.handle = waB64.EncodeToString([]byte("somebody")) })
	bad("a copied key", func(d *pkDevice) { d.count = 1 })
	bad("an unknown passkey", func(d *pkDevice) { d.id = []byte("unknown") })
	recordLoginResult("127.0.0.1", true)

	// Headers of the request cannot move the check to another address.
	evil := newPKBrowser(t, srv)
	evil.host = "app-1.localhost:1"
	x := *d
	x.origin = evil.origin()
	if code, _ := evil.signIn(&x, ""); code != 401 {
		t.Errorf("a forged Host header: %d", code)
	}

	// An answer counts once, also when two arrive together.
	var o pkOptions
	guest.call("POST", "/api/auth/passkey/begin", nil, &o)
	d.count += 10
	answer := map[string]interface{}{"ceremony": o.Ceremony, "credential": d.get(o)}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 6 {
		wg.Go(func() {
			if newPKBrowser(t, srv).call("POST", "/api/auth/passkey/finish", answer, nil) == 200 {
				mu.Lock()
				won++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("one answer signed in %d times", won)
	}
	recordLoginResult("127.0.0.1", true)

	// What stops a password sign-in stops this one.
	refused := func(what, set, back string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE users SET `+set+` WHERE id=?`, u.userID); err != nil {
			t.Fatal(err)
		}
		if code, _ := newPKBrowser(t, srv).signIn(d, ""); code != 403 {
			t.Errorf("%s: %d", what, code)
		}
		db.Exec(`UPDATE users SET `+back+` WHERE id=?`, u.userID)
	}
	refused("disabled", `disabled=1`, `disabled=0`)
	refused("locked", `locked_until='2999-01-01T00:00:00Z'`, `locked_until=''`)
	refused("only through the organisation", `sso_only=1`, `sso_only=0`)
	reportSetting(t, "passkey_login", "second_factor")
	if code, _ := newPKBrowser(t, srv).signIn(d, ""); code != 403 {
		t.Errorf("a passkey alone with second_factor: %d", code)
	}
	// By its IP address the browser could not use it; the page is told why.
	ip := newPKBrowser(t, srv)
	ip.host = strings.TrimPrefix(srv.URL, "http://")
	ip.cookie = u.cookie
	var state struct {
		Available bool
		Reason    string
	}
	if ip.call("GET", "/api/auth/passkeys", nil, &state); state.Available || state.Reason == "" {
		t.Errorf("by IP address: %+v", state)
	}
}

func TestPasskeySecondFactor(t *testing.T) {
	srv, u, own, d := pkSetup(t, "pk-second", true)
	// Not required: the password signs in as before.
	if code, me := newPKBrowser(t, srv).password("pk-second"); code != 200 || me.MFARequired {
		t.Fatalf("2FA off: %d %+v", code, me)
	}
	reportSetting(t, "require_2fa", "admins")
	b := newPKBrowser(t, srv)
	code, me := b.password("pk-second")
	if code != 200 || !me.MFARequired || strings.Join(me.MFAMethods, ",") != "passkey" || b.cookie != nil {
		t.Fatalf("the password alone: %d %+v", code, me)
	}
	touch := *d
	touch.flags = waFlagUP // after the password, holding the key is the other factor
	touch.count += 5
	if code, me := b.signIn(&touch, me.MFAToken); code != 200 || me.Restricted != "" {
		t.Fatalf("second step: %d %+v", code, me)
	}
	d.count = touch.count
	// Another account's passkey is no second factor for this one.
	other := newTestUser(t, srv, "pk-other", false)
	ob := newPKBrowser(t, srv)
	ob.cookie = other.cookie
	od := ob.device()
	if code := ob.add(od); code != 200 {
		t.Fatal(code)
	}
	if code, _ := newPKBrowser(t, srv).signIn(od, me.MFAToken); code != 401 {
		t.Fatalf("the passkey of another account: %d", code)
	}

	// The only second factor stays while one is required, and the password alone confirms nothing.
	var list struct{ Passkeys []struct{ ID int } }
	own.call("GET", "/api/auth/passkeys", nil, &list)
	path := "/api/auth/passkeys/" + itoa(list.Passkeys[0].ID)
	if code := own.call("DELETE", path, nil, nil); code != 403 {
		t.Fatalf("removed the only second factor: %d", code)
	}
	if code := own.call("POST", "/api/auth/step-up", map[string]string{"password": "pw-pk-second-123456"}, nil); code != 403 {
		t.Fatalf("step-up with the password alone: %d", code)
	}
	if code := ob.call("DELETE", path, nil, nil); code != 404 {
		t.Fatalf("somebody else's passkey: %d", code)
	}
	reportSetting(t, "require_2fa", "off")
	if code := own.call("DELETE", path, nil, nil); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	if code, _ := newPKBrowser(t, srv).signIn(d, ""); code != 401 {
		t.Fatalf("a removed passkey: %d", code)
	}

	// Required and none: the session may do nothing but add one, and is free afterwards.
	reportSetting(t, "require_2fa", "all")
	fresh := newPKBrowser(t, srv)
	if _, me := fresh.password("pk-second"); me.Restricted != "mfa" {
		t.Fatalf("no second factor: %+v", me)
	}
	if code := fresh.call("GET", "/api/connections", nil, nil); code != 403 {
		t.Fatalf("restricted session: %d", code)
	}
	if code := fresh.add(fresh.device()); code != 200 {
		t.Fatalf("add in a restricted session: %d", code)
	}
	if code := fresh.call("GET", "/api/connections", nil, nil); code != 200 {
		t.Fatalf("after adding: %d", code)
	}
	// An older restricted session of the same password cannot add another one past it.
	if _, err := db.Exec(`UPDATE auth_sessions SET restricted='mfa' WHERE user_id=?`, u.userID); err != nil {
		t.Fatal(err)
	}
	if code := fresh.add(fresh.device()); code != 403 {
		t.Fatalf("a second passkey without the first: %d", code)
	}
	// The administrator's reset of 2FA removes passkeys too.
	reportSetting(t, "require_2fa", "off")
	admin := newTestUser(t, srv, "pk-admin", true)
	if code := admin.jsonDo("POST", "/api/admin/users/"+itoa(u.userID)+"/reset-2fa", nil, nil); code != 200 {
		t.Fatal(code)
	}
	if n, _ := userPasskeyCount(u.userID); n != 0 {
		t.Fatalf("%d passkeys after the reset", n)
	}
}

// Whoever knows only the password and signed in before the owner had a second factor cannot
// add theirs next to it, in either direction.
func TestPasskeyFirstFactorOnly(t *testing.T) {
	srv := newTestServer(t)
	totp := func(b *pkBrowser) int {
		t.Helper()
		var setup struct{ Secret string }
		if code := b.call("POST", "/api/auth/2fa/setup", nil, &setup); code != 200 {
			return code
		}
		key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.Secret)
		return b.call("POST", "/api/auth/2fa/enable", map[string]string{"code": totpCodeAt(key, time.Now().Unix()/30)}, nil)
	}
	passkey := func(b *pkBrowser) int { return b.add(b.device()) }
	reportSetting(t, "require_2fa", "all")
	for name, c := range map[string]struct{ owner, thief func(*pkBrowser) int }{
		"pk-ff-totp": {totp, passkey}, "pk-ff-passkey": {passkey, totp},
	} {
		newTestUser(t, srv, name, false)
		thief, owner := newPKBrowser(t, srv), newPKBrowser(t, srv)
		thief.password(name)
		owner.password(name)
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(thief.cookie)
		s, err := lookupSession(req)
		if err != nil {
			t.Fatal(err)
		}
		if code := c.owner(owner); code != 200 {
			t.Fatalf("%s: the owner: %d", name, code)
		}
		if code := owner.call("GET", "/api/connections", nil, nil); code != 200 {
			t.Fatalf("%s: the owner afterwards: %d", name, code)
		}
		if code := c.thief(thief); code == 200 {
			t.Errorf("%s: a session without the second factor added its own", name)
		}
		if code := thief.call("GET", "/api/connections", nil, nil); code == 200 {
			t.Errorf("%s: the session without the second factor works", name)
		}
		none := noSecondFactorSQL()
		if err := inTx(func(tx *allOrNothing) { firstFactor(tx, s, none) }); err != errFactorExists {
			t.Errorf("%s: the write itself: %v", name, err)
		}
	}
}

// With "second step only" a passkey is asked for after the password also where 2FA is not required.
func TestPasskeySecondStepOnly(t *testing.T) {
	srv, _, own, d := pkSetup(t, "pk-step", false)
	reportSetting(t, "passkey_login", "second_factor")
	b := newPKBrowser(t, srv)
	_, me := b.password("pk-step")
	if strings.Join(me.MFAMethods, ",") != "passkey" || b.cookie != nil {
		t.Fatalf("the password alone: %+v", me)
	}
	if code, _ := b.signIn(d, me.MFAToken); code != 200 {
		t.Fatalf("second step: %d", code)
	}
	var list struct{ Passkeys []struct{ ID int } }
	own.call("GET", "/api/auth/passkeys", nil, &list)
	if code := own.call("DELETE", "/api/auth/passkeys/"+itoa(list.Passkeys[0].ID), nil, nil); code != 200 {
		t.Fatalf("remove where 2FA is not required: %d", code)
	}
	if code, me := newPKBrowser(t, srv).password("pk-step"); code != 200 || me.MFARequired {
		t.Fatalf("afterwards: %d %+v", code, me)
	}
}

func TestPasskeyDevices(t *testing.T) {
	srv, _, own, _ := pkSetup(t, "pk-devices", false)
	touch := own.device()
	touch.flags = waFlagUP
	if code := own.add(touch); code != 400 {
		t.Errorf("a device that does not check the person: %d", code)
	}
	bad := own.device()
	bad.flags |= waFlagBS
	if code := own.add(bad); code != 400 {
		t.Errorf("backed up but not eligible: %d", code)
	}
	big := own.device()
	big.count = 3000000000 // a legal counter above the 32-bit integer of PostgreSQL
	if code := own.add(big); code != 200 {
		t.Fatal(code)
	}
	if code, me := newPKBrowser(t, srv).signIn(big, ""); code != 200 {
		t.Errorf("a high counter: %d %+v", code, me)
	}
	synced := own.device()
	synced.flags |= waFlagBE | waFlagBS
	synced.count = 0
	if code := own.add(synced); code != 200 {
		t.Fatal(code)
	}
	for range 2 {
		if code, _ := newPKBrowser(t, srv).signIn(synced, ""); code != 200 {
			t.Errorf("a synced passkey: %d", code)
		}
	}
	synced.flags = waFlagUP | waFlagUV
	if code, _ := newPKBrowser(t, srv).signIn(synced, ""); code != 401 {
		t.Errorf("a synced passkey that says it is not: %d", code)
	}
	recordLoginResult("127.0.0.1", true)
}

// A directory account signs in with its passkey only while the directory lets it use WRM.
func TestPasskeyDirectory(t *testing.T) {
	keepRoleSettings(t)
	keepDirectorySettings(t)
	srv := newTestServer(t)
	f := newFakeLDAP(t, true)
	admin := newTestUser(t, srv, "pk-ld-admin", true)
	ensureTeam(t, admin, "LDAP Ops")
	ops, admins := f.group("WRM Operators"), f.group("WRM Admins")
	dn := f.user("pkdir", "pw-pkdir", ops).dn
	newLDAPDirectory(t, admin, f, nil)
	_, _, u := passwordLogin(t, srv, "pkdir", "pw-pkdir")
	if u == nil {
		t.Fatal("directory sign-in")
	}
	b := newPKBrowser(t, srv)
	b.cookie = u.cookie
	d := b.device()
	if code := b.add(d); code != 200 {
		t.Fatal(code)
	}
	role := func() string {
		t.Helper()
		pk, err := loadPasskey(`credential_id=?`, waB64.EncodeToString(d.id))
		if err != nil {
			t.Fatal(err)
		}
		u, err := loadUser("id=?", pk.UserID)
		if err != nil {
			t.Fatal(err)
		}
		return u.Role
	}
	f.addMember(admins, dn)
	if code, me := newPKBrowser(t, srv).signIn(d, ""); code != 200 || role() != "admin" {
		t.Fatalf("a new role: %d %+v %s", code, me, role())
	}
	f.removeMember(admins, dn)
	if code, _ := newPKBrowser(t, srv).signIn(d, ""); code != 200 || role() != "operator" {
		t.Fatalf("the role taken away: %d %s", code, role())
	}
	f.removeMember(ops, dn)
	if code, _ := newPKBrowser(t, srv).signIn(d, ""); code != 403 {
		t.Fatalf("no longer in a group: %d", code)
	}
	if code := b.call("GET", "/api/connections", nil, nil); code == 200 {
		t.Fatal("the open session went on")
	}
	resetLoginLimiter()
}

func TestPasskeyConfirm(t *testing.T) {
	_, u, b, d := pkSetup(t, "pk-confirm", false)
	answer := func(purpose string, d *pkDevice) map[string]interface{} {
		t.Helper()
		var o pkOptions
		if code := b.call("POST", "/api/auth/passkey/confirm", map[string]string{"purpose": purpose}, &o); code != 200 {
			t.Fatalf("%s: %d", purpose, code)
		}
		if o.PublicKey.UserVerification != "required" {
			t.Fatal("the device is not asked to check the person")
		}
		return map[string]interface{}{"passkey": map[string]interface{}{"ceremony": o.Ceremony, "credential": d.get(o)}}
	}
	b.call("POST", "/api/auth/lock", nil, nil)
	if code := b.call("GET", "/api/connections", nil, nil); code != 423 {
		t.Fatalf("not locked: %d", code)
	}
	if code := b.call("POST", "/api/auth/lock/verify", answer("step_up", d), nil); code != 403 {
		t.Fatalf("an answer for something else unlocked: %d", code)
	}
	touch := *d
	touch.flags = waFlagUP
	if code := b.call("POST", "/api/auth/lock/verify", answer("unlock", &touch), nil); code != 403 {
		t.Fatalf("unlocked with a touch: %d", code)
	}
	if code := b.call("POST", "/api/auth/lock/verify", answer("unlock", d), nil); code != 200 {
		t.Fatalf("unlock: %d", code)
	}
	if code := b.call("GET", "/api/connections", nil, nil); code != 200 {
		t.Fatalf("after unlocking: %d", code)
	}
	db.Exec(`UPDATE auth_sessions SET step_up_at='' WHERE user_id=?`, u.userID)
	if code := b.add(b.device()); code != 403 {
		t.Fatalf("added without a confirmation: %d", code)
	}
	if code := b.call("POST", "/api/auth/step-up", answer("step_up", d), nil); code != 200 {
		t.Fatalf("step-up: %d", code)
	}
	synced := b.device()
	synced.flags |= waFlagBE | waFlagBS
	synced.count = 0
	reportSetting(t, "passkey_synced", "0")
	if code := b.add(synced); code != 400 {
		t.Fatalf("a synced passkey: %d", code)
	}
	reportSetting(t, "passkey_synced", "1")
	if code := b.add(synced); code != 200 {
		t.Fatalf("a synced passkey: %d", code)
	}
	if code := b.add(synced); code != 400 {
		t.Fatalf("the same passkey twice: %d", code)
	}
	foreign := b.device()
	foreign.origin = "http://localhost:1"
	if code := b.add(foreign); code != 400 {
		t.Fatalf("added from another page: %d", code)
	}
	reportSetting(t, "passkeys", "0")
	if code := b.add(b.device()); code != 403 {
		t.Fatalf("passkeys off: %d", code)
	}
}

func TestPasskeyCeremony(t *testing.T) {
	c := &waCeremony{Purpose: "login", RPID: "localhost"}
	tok, err := c.start()
	if err != nil || readCeremony(tok, "login") == nil {
		t.Fatal(err)
	}
	if readCeremony(tok, "unlock") != nil || readCeremony(tok+"x", "login") != nil || readCeremony("x"+tok, "login") != nil || readCeremony("", "login") != nil {
		t.Fatal("a changed ceremony was accepted")
	}
	c.Expires = time.Now().Add(-time.Second).Unix()
	body := waB64.EncodeToString(jsonMarshal(c))
	if readCeremony(body+"."+signValue("passkey", body), "login") != nil {
		t.Fatal("an expired ceremony was accepted")
	}
	if readCeremony(body+"."+signValue("mfa", body), "login") != nil {
		t.Fatal("a signature for something else was accepted")
	}
}

func TestPasskeyKeysAndCBOR(t *testing.T) {
	msg := []byte("demo")
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	ed := cat([]byte{0xa4}, cborInt(1), cborInt(1), cborInt(3), cborInt(coseAlgEdDSA), cborInt(-1), cborInt(6), cborInt(-2), cborBytes(pub))
	if k, err := parseCOSEKey(ed); err != nil || !k.verify(msg, ed25519.Sign(priv, msg)) || k.verify([]byte("x"), ed25519.Sign(priv, msg)) {
		t.Fatalf("Ed25519: %v", err)
	}
	rsaKey := func(bits int) []byte {
		n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		return cat([]byte{0xa4}, cborInt(1), cborInt(3), cborInt(3), cborInt(coseAlgRS256), cborInt(-1), cborBytes(n.Bytes()), cborInt(-2), cborBytes([]byte{1, 0, 1}))
	}
	if _, err := parseCOSEKey(rsaKey(1024)); err == nil {
		t.Fatal("a weak RSA key was accepted")
	}
	if k, err := parseCOSEKey(rsaKey(2048)); err != nil || k.rsa == nil || k.rsa.E != 65537 {
		t.Fatalf("RSA: %v", err)
	}
	off := cat([]byte{0xa5}, cborInt(1), cborInt(2), cborInt(3), cborInt(coseAlgES256), cborInt(-1), cborInt(1), cborInt(-2), cborBytes(make([]byte, 32)), cborInt(-3), cborBytes(make([]byte, 32)))
	if _, err := parseCOSEKey(off); err == nil {
		t.Fatal("a point that is not on the curve was accepted")
	}
	for _, bad := range [][]byte{nil, {0x9f}, {0xbf}, {0x5f}, {0x1c}, {0xc0, 0x01}, {0x5b, 255, 255, 255, 255, 255, 255, 255, 255}, {0x9b, 0, 0, 0, 1, 0, 0, 0, 0}, {0xa1, 0x80, 0x01}, bytes.Repeat([]byte{0x81}, 40)} {
		if v, _, err := cborDecode(bad); err == nil {
			t.Errorf("% x decoded to %v", bad, v)
		}
	}
}

func FuzzPasskeyAnswer(f *testing.F) {
	f.Add([]byte{0xa1, 0x01, 0x02}, []byte("x"))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		cborDecode(a)
		parseCOSEKey(a)
		parseAuthData(append(bytes.Repeat([]byte{0x41}, 37), a...), true)
		parseAuthData(b, false)
		clientOrigin(waB64.EncodeToString(b))
	})
}
