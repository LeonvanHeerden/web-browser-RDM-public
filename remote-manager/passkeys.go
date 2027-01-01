package main

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ─── PASSKEYS (#286, v14.63.0) ───────────────────────
//
// A passkey is a key pair in a device: Windows Hello, Touch ID and Face ID, Android, a password
// manager, a FIDO2 security key, or a phone next to the computer. WRM keeps the public key. The
// fingerprint, face or PIN never leaves the device: it only unlocks the private key there, so
// a passkey is always something the person has together with something they are or know. WRM
// has no sign-in with a PIN alone.
//
// What a passkey does:
//   - signs in on its own (passkey_login=passwordless); the device must have checked the person,
//     so it also satisfies require_2fa;
//   - is the second step after the password, next to or instead of an authenticator app;
//   - unlocks the screen and confirms dangerous actions (step-up).
//
// Ceremonies keep no state on the server until they succeed: the challenge travels in a signed
// token, so any node can finish what another one began and nobody can fill the memory. A
// challenge that was used is remembered until it expires (passkey_used).

const (
	passkeyMax    = 20
	waCeremonyTTL = 5 * time.Minute
)

func initPasskeySchema() {
	ensureTable("passkeys", `CREATE TABLE IF NOT EXISTS passkeys (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		credential_id TEXT NOT NULL UNIQUE,
		public_key TEXT NOT NULL,
		sign_count INTEGER NOT NULL DEFAULT 0,
		rp_id TEXT NOT NULL,
		origin TEXT NOT NULL,
		name TEXT NOT NULL DEFAULT '',
		aaguid TEXT NOT NULL DEFAULT '',
		transports TEXT NOT NULL DEFAULT '',
		synced INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT '',
		last_used_at TEXT NOT NULL DEFAULT '',
		last_used_ip TEXT NOT NULL DEFAULT '')`,
		"id", "user_id", "credential_id", "public_key", "sign_count", "rp_id", "origin", "name", "aaguid", "transports", "synced", "created_at", "last_used_at", "last_used_ip")
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_passkeys_user ON passkeys(user_id)`)
	ensureTable("passkey_used", `CREATE TABLE IF NOT EXISTS passkey_used (
		challenge TEXT PRIMARY KEY,
		expires_at TEXT NOT NULL)`, "challenge", "expires_at")
	// What a passkey calls the account: random, so that it does not carry the user ID.
	db.Exec(`ALTER TABLE users ADD COLUMN webauthn_handle TEXT NOT NULL DEFAULT ''`)
}

func passkeysEnabled() bool { return settingBool("passkeys") }

// passkeyLoginMode: passwordless | second_factor | off (only unlocking and confirmations).
func passkeyLoginMode() string {
	if !passkeysEnabled() {
		return "off"
	}
	return getSetting("passkey_login")
}

func userPasskeyCount(userID int) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM passkeys WHERE user_id=?`, userID).Scan(&n)
	return n, err
}

// noSecondFactorSQL finds accounts (users without an alias) that have no second factor.
func noSecondFactorSQL() string {
	if passkeyLoginMode() == "off" {
		return `totp_enabled=0`
	}
	return `totp_enabled=0 AND NOT EXISTS (SELECT 1 FROM passkeys WHERE passkeys.user_id=users.id)`
}

// errFactorExists: the account got its second factor somewhere else in the meantime.
var errFactorExists = errors.New("Sign in again and confirm with your second factor")

// firstFactor belongs to the transaction in which a restricted session (signed in with only the
// password) sets up the first second factor of its account. It fails when the account has one
// already: whoever knows only the password must not add theirs next to it. Other sessions that
// wait for the same setup end. none is noSecondFactorSQL(), asked before the transaction.
func firstFactor(tx *allOrNothing, s *authSession, none string) {
	tx.Exec(`UPDATE users SET totp_enabled=totp_enabled WHERE id=?`, s.UserID) // one setup of an account at a time
	if tx.err != nil {
		return
	}
	var n int
	if tx.err = tx.QueryRow(`SELECT COUNT(*) FROM users WHERE id=? AND `+none, s.UserID).Scan(&n); tx.err == nil && n != 1 {
		tx.err = errFactorExists
	}
	tx.Exec(`DELETE FROM auth_sessions WHERE user_id=? AND restricted='mfa' AND id<>?`, s.UserID, s.ID)
	tx.Exec(`UPDATE auth_sessions SET restricted='' WHERE id=? AND restricted='mfa'`, s.ID)
}

// hasSecondFactor: the account has a factor that counts at sign-in.
func hasSecondFactor(u *userRow) (bool, error) {
	if u.TOTPEnabled || passkeyLoginMode() == "off" {
		return u.TOTPEnabled, nil
	}
	n, err := userPasskeyCount(u.ID)
	return n > 0, err
}

// secondSteps says which second step a correct password still needs; none = signed in. The
// authenticator app always counts. A passkey offers itself next to it, and is the second
// factor by itself where WRM requires one or where passkeys are only a second step. With an
// error the sign-in must not go on.
func secondSteps(u *userRow) ([]string, error) {
	pk := false
	if passkeyLoginMode() != "off" {
		n, err := userPasskeyCount(u.ID)
		if err != nil {
			return nil, err
		}
		pk = n > 0
	}
	switch {
	case u.TOTPEnabled && pk:
		return []string{"totp", "passkey"}, nil
	case u.TOTPEnabled:
		return []string{"totp"}, nil
	case pk && (passkeyLoginMode() == "second_factor" || mfaRequiredByPolicy(u.IsAdmin) || u.BreakGlass):
		return []string{"passkey"}, nil
	}
	return nil, nil
}

// askSecondStep answers a correct password when a second step follows (true: it answered).
func askSecondStep(w http.ResponseWriter, u *userRow) bool {
	steps, err := secondSteps(u)
	if err != nil {
		databaseDown(w, "read the second factors of an account", err)
		return true
	}
	if len(steps) == 0 {
		return false
	}
	jsonOK(w, map[string]interface{}{"mfa_required": true, "mfa_token": newMFAToken(u, 0), "mfa_methods": steps})
	return true
}

// ─── the address and the challenge ───────────────────

// passkeyHost is the host name the browser opened WRM with, and why passkeys cannot be used
// there ("" = they can). It only chooses what the browser is asked for: an answer is checked
// against the address stored with the passkey, never against request headers.
func passkeyHost(r *http.Request) (host, why string) {
	host = r.Host
	if proxyTrusted(r) {
		if h := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); h != "" {
			host = h
		}
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	switch {
	case net.ParseIP(host) != nil:
		return host, "WRM is opened by its IP address. Browsers allow passkeys only on a host name (for example wrm.example.com) with HTTPS."
	case !validRPID(host):
		return host, "The host name of this address cannot be used for passkeys."
	case !isHTTPS(r) && !localhostName(host) && !proxyTrusted(r) && r.Header.Get("X-Forwarded-Proto") != "":
		return host, "Passkeys need HTTPS, and WRM does not trust the proxy in front of it to say so. The administrator adds its address to WRM_TRUSTED_PROXIES."
	case !isHTTPS(r) && !localhostName(host):
		return host, "Passkeys need HTTPS. Open WRM with https:// (or on localhost)."
	}
	return host, ""
}

type waCeremony struct {
	Challenge string `json:"c"`
	Purpose   string `json:"p"` // register | login | mfa | unlock | step_up
	UserID    int    `json:"u"` // 0 for a sign-in where the passkey names the account
	SessionID int    `json:"s"`
	MFANonce  string `json:"n"`
	RPID      string `json:"r"`
	Expires   int64  `json:"x"`
}

// start draws the challenge and returns the signed token that brings it back.
func (c *waCeremony) start() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	c.Challenge, c.Expires = waB64.EncodeToString(b), time.Now().Add(waCeremonyTTL).Unix()
	body := waB64.EncodeToString(jsonMarshal(c))
	return body + "." + signValue("passkey", body), nil
}

func readCeremony(token, purpose string) *waCeremony {
	body, sig, ok := strings.Cut(token, ".")
	if !ok || !verifySigned(sig, "passkey", body) {
		return nil
	}
	var c waCeremony
	raw, err := b64url(body)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.Purpose != purpose || time.Now().Unix() > c.Expires {
		return nil
	}
	return &c
}

func (c *waCeremony) challenge() []byte {
	b, _ := b64url(c.Challenge)
	return b
}

var errPasskeyUsed = errors.New("this answer was already used; try again")

// use marks the challenge as used; a second use, on any node, is refused.
func (c *waCeremony) use() error {
	now := nowRFC()
	db.Exec(`DELETE FROM passkey_used WHERE expires_at < ?`, now)
	res, err := db.Exec(`INSERT INTO passkey_used (challenge, expires_at) VALUES (?,?) ON CONFLICT(challenge) DO NOTHING`,
		c.Challenge, time.Unix(c.Expires, 0).Add(time.Minute).UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errPasskeyUsed
	}
	return nil
}

// ─── stored passkeys ─────────────────────────────────

type passkeyRow struct {
	ID        int
	UserID    int
	PublicKey []byte
	SignCount int64
	RP        waRelyingParty
	Name      string
	Synced    bool
}

func loadPasskey(where string, args ...interface{}) (*passkeyRow, error) {
	var p passkeyRow
	var key string
	var synced int
	err := db.QueryRow(`SELECT id, user_id, public_key, sign_count, rp_id, origin, name, synced FROM passkeys WHERE `+where, args...).
		Scan(&p.ID, &p.UserID, &key, &p.SignCount, &p.RP.ID, &p.RP.Origin, &p.Name, &synced)
	p.Synced = synced == 1
	if err == nil {
		p.PublicKey, err = base64.StdEncoding.DecodeString(key)
	}
	return &p, err
}

// webauthnHandle returns what the passkeys of an account call it, and makes it the first time.
func webauthnHandle(userID int) (string, error) {
	var h string
	err := db.QueryRow(`SELECT webauthn_handle FROM users WHERE id=?`, userID).Scan(&h)
	if err != nil || h != "" {
		return h, err
	}
	if _, err := db.Exec(`UPDATE users SET webauthn_handle=? WHERE id=? AND webauthn_handle=''`, randomToken(32), userID); err != nil {
		return "", err
	}
	err = db.QueryRow(`SELECT webauthn_handle FROM users WHERE id=?`, userID).Scan(&h)
	return h, err
}

// passkeyDescriptors names the passkeys of an account for a host, for the browser.
func passkeyDescriptors(userID int, host string) ([]map[string]interface{}, error) {
	out := []map[string]interface{}{}
	err := eachRow(`SELECT credential_id, transports FROM passkeys WHERE user_id=? AND rp_id=? ORDER BY id`, func(sc rowScanner) error {
		var id, tr string
		err := sc.Scan(&id, &tr)
		d := map[string]interface{}{"type": "public-key", "id": id}
		if tr != "" {
			d["transports"] = strings.Split(tr, ",")
		}
		out = append(out, d)
		return err
	}, userID, host)
	return out, err
}

func passkeyList(userID int) ([]map[string]interface{}, error) {
	out := []map[string]interface{}{}
	err := eachRow(`SELECT id, name, origin, synced, created_at, last_used_at, last_used_ip FROM passkeys WHERE user_id=? ORDER BY id`, func(sc rowScanner) error {
		var id, synced int
		var name, origin, created, used, ip string
		err := sc.Scan(&id, &name, &origin, &synced, &created, &used, &ip)
		out = append(out, map[string]interface{}{"id": id, "name": name, "origin": origin, "synced": synced == 1, "created_at": created, "last_used_at": used, "last_used_ip": ip})
		return err
	}, userID)
	return out, err
}

type waCredentialIn struct {
	ID       string              `json:"id"`
	Response waAssertionResponse `json:"response"`
}

// errPasskeyRefused is an answer that is wrong; other errors mean that WRM could not check it.
type errPasskeyRefused struct{ why string }

func (e errPasskeyRefused) Error() string { return e.why }

// checkAssertion verifies an answer, uses up its challenge and returns the passkey. The
// passkey is also returned with a refusal when it is known, for the audit log. uv: the device
// must have checked the person, not only their presence.
func checkAssertion(r *http.Request, c *waCeremony, cred waCredentialIn, uv bool) (*passkeyRow, error) {
	refuse := func(pk *passkeyRow, why string) (*passkeyRow, error) { return pk, errPasskeyRefused{why} }
	raw, err := b64url(cred.ID)
	if err != nil || len(raw) == 0 || len(raw) > 1023 {
		return refuse(nil, "unknown passkey")
	}
	pk, err := loadPasskey(`credential_id=?`, waB64.EncodeToString(raw))
	if errors.Is(err, sql.ErrNoRows) {
		return refuse(nil, "WRM does not know this passkey; it may have been removed")
	} else if err != nil {
		return nil, err
	}
	if c.UserID > 0 && pk.UserID != c.UserID {
		return refuse(nil, "this passkey belongs to another account")
	}
	if pk.RP.ID != c.RPID {
		return refuse(pk, "this passkey is for "+pk.RP.ID)
	}
	if cred.Response.UserHandle != "" {
		want, err := webauthnHandle(pk.UserID)
		if err != nil {
			return pk, err
		}
		if h, err := b64url(cred.Response.UserHandle); err != nil || subtle.ConstantTimeCompare(h, []byte(want)) != 1 {
			return refuse(pk, "the passkey names another account")
		}
	}
	a, err := verifyAssertion(cred.Response, c.challenge(), pk.RP, pk.PublicKey, uv)
	if err != nil {
		return refuse(pk, err.Error())
	}
	if a.Backup != pk.Synced {
		return refuse(pk, "the passkey changed between synced and bound to one device")
	}
	if err := c.use(); errors.Is(err, errPasskeyUsed) {
		return refuse(pk, err.Error())
	} else if err != nil {
		return pk, err
	}
	// A counter that does not go up points to a copied key; synced passkeys always send 0. The
	// condition is part of the update, so that two answers at once cannot both pass.
	counter := `sign_count < ?`
	if a.SignCount == 0 {
		counter = `sign_count = ?`
	}
	res, err := db.Exec(`UPDATE passkeys SET sign_count=?, last_used_at=?, last_used_ip=? WHERE id=? AND `+counter,
		int64(a.SignCount), nowRFC(), truncateStr(clientIP(r), 60), pk.ID, int64(a.SignCount))
	if err != nil {
		return pk, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return pk, err
	} else if n != 1 {
		auditLogAs(r, pk.UserID, usernameOf(pk.UserID), "auth.passkey_counter", pk.Name, map[string]interface{}{"stored": pk.SignCount, "got": a.SignCount})
		return refuse(pk, "the counter of this passkey did not go up: it may have been copied. Remove it and add a new one")
	}
	return pk, nil
}

// ─── the own passkeys ────────────────────────────────

// GET    /api/auth/passkeys                       the passkeys, and whether this address can use them
// POST   /api/auth/passkeys/begin                 options for navigator.credentials.create()
// POST   /api/auth/passkeys/finish {ceremony, name, credential}
// PATCH  /api/auth/passkeys/{id} {name}
// DELETE /api/auth/passkeys/{id}
func apiAuthPasskeysHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil {
		notSignedIn(w, err)
		return
	}
	// Somebody who must set up a second factor first may add a passkey as that factor.
	if s.Restricted != "" && s.Restricted != "mfa" {
		jsonError(w, restrictedMessage(s.Restricted), 403)
		return
	}
	if screenLockRefuses(s, r) {
		writeScreenLocked(w)
		return
	}
	u, err := loadUser("id=?", s.UserID)
	if err != nil {
		databaseDown(w, "read the signed-in account", err)
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/auth/passkeys"), "/")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		list, err := passkeyList(u.ID)
		if err != nil {
			databaseDown(w, "read the passkeys", err)
			return
		}
		host, why := passkeyHost(r)
		jsonOK(w, map[string]interface{}{"enabled": passkeysEnabled(), "available": why == "" && passkeysEnabled(), "reason": why, "host": host,
			"login": passkeyLoginMode(), "passkeys": list})
	case rest == "begin" && r.Method == http.MethodPost:
		beginPasskey(w, r, s, u)
	case rest == "finish" && r.Method == http.MethodPost:
		finishPasskey(w, r, s, u)
	default:
		id, _ := strconv.Atoi(rest)
		if id <= 0 || s.Restricted != "" {
			jsonError(w, "Not found", 404)
			return
		}
		pk, err := loadPasskey(`id=? AND user_id=?`, id, u.ID)
		if errors.Is(err, sql.ErrNoRows) {
			jsonError(w, "Passkey not found", 404)
			return
		} else if err != nil {
			databaseDown(w, "read a passkey", err)
			return
		}
		switch r.Method {
		case http.MethodPatch:
			var in struct {
				Name string `json:"name"`
			}
			json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
			name := truncateStr(strings.TrimSpace(in.Name), 60)
			if name == "" {
				jsonError(w, "Enter a name", 400)
				return
			}
			if _, err := db.Exec(`UPDATE passkeys SET name=? WHERE id=?`, name, pk.ID); err != nil {
				unchanged(w, "rename a passkey", err)
				return
			}
			auditLog(r, u.ID, "auth.passkey_renamed", name, map[string]string{"before": pk.Name})
			jsonOK(w, map[string]bool{"ok": true})
		case http.MethodDelete:
			removePasskey(w, r, u, pk)
		default:
			jsonError(w, "Method not allowed", 405)
		}
	}
}

// mayAddPasskey: passkeys are on, and a session that lacks its second factor may only add the
// first one, and only where it counts as a second factor.
func mayAddPasskey(s *authSession, u *userRow) (string, error) {
	if !passkeysEnabled() {
		return "The administrator turned passkeys off", nil
	}
	n, err := userPasskeyCount(u.ID)
	if err != nil {
		return "", err
	}
	has, err := hasSecondFactor(u)
	switch {
	case err != nil:
		return "", err
	case s.Restricted != "" && passkeyLoginMode() == "off":
		return "A passkey does not count as a second factor here. Set up an authenticator app.", nil
	case s.Restricted != "" && has:
		return errFactorExists.Error(), nil
	case n >= passkeyMax:
		return fmt.Sprintf("An account can have at most %d passkeys; remove one first", passkeyMax), nil
	}
	return "", nil
}

func beginPasskey(w http.ResponseWriter, r *http.Request, s *authSession, u *userRow) {
	host, why := passkeyHost(r)
	if why != "" {
		jsonError(w, why, 400)
		return
	}
	if why, err := mayAddPasskey(s, u); err != nil {
		databaseDown(w, "read the passkeys", err)
		return
	} else if why != "" {
		jsonError(w, why, 403)
		return
	}
	// A passkey is a key to the account: nobody adds theirs at an unattended browser.
	if s.Restricted == "" && !requireStepUpAlways(w, r, "passkey_add") {
		return
	}
	handle, err := webauthnHandle(u.ID)
	var exclude []map[string]interface{}
	if err == nil {
		exclude, err = passkeyDescriptors(u.ID, host)
	}
	if err != nil {
		databaseDown(w, "prepare a passkey", err)
		return
	}
	c := &waCeremony{Purpose: "register", UserID: u.ID, SessionID: s.ID, RPID: host}
	token, err := c.start()
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	params := []map[string]interface{}{}
	for _, alg := range []int{coseAlgES256, coseAlgEdDSA, coseAlgRS256} {
		params = append(params, map[string]interface{}{"type": "public-key", "alg": alg})
	}
	jsonOK(w, map[string]interface{}{"ceremony": token, "publicKey": map[string]interface{}{
		"challenge": c.Challenge, "rp": map[string]string{"id": host, "name": "WRM PRO"},
		"user":             map[string]string{"id": waB64.EncodeToString([]byte(handle)), "name": u.Username, "displayName": firstNonEmpty(u.DisplayName, u.Username)},
		"pubKeyCredParams": params, "timeout": 180000, "attestation": "none", "excludeCredentials": exclude,
		"authenticatorSelection": map[string]interface{}{"residentKey": "preferred", "userVerification": "required"},
	}})
}

func finishPasskey(w http.ResponseWriter, r *http.Request, s *authSession, u *userRow) {
	var in struct {
		Ceremony   string `json:"ceremony"`
		Name       string `json:"name"`
		Credential struct {
			Response waAttestationResponse `json:"response"`
		} `json:"credential"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	c := readCeremony(in.Ceremony, "register")
	if c == nil || c.UserID != u.ID || c.SessionID != s.ID {
		jsonError(w, "The request expired. Start adding the passkey again.", 400)
		return
	}
	if why, err := mayAddPasskey(s, u); err != nil {
		databaseDown(w, "read the passkeys", err)
		return
	} else if why != "" {
		jsonError(w, why, 403)
		return
	}
	refuse := func(why string) {
		auditLog(r, u.ID, "auth.passkey_add_failed", "", map[string]string{"reason": truncateStr(why, 200)})
		jsonError(w, "The passkey was not accepted: "+why, 400)
	}
	// The page must be this WRM; its address is stored and is the only one the passkey works on.
	rp := waRelyingParty{ID: c.RPID, Origin: clientOrigin(in.Credential.Response.ClientDataJSON)}
	if !originAllowedMode(r, rp.Origin, false) {
		refuse("the browser was not on a page of this WRM")
		return
	}
	// The device must check the person (fingerprint, face or its PIN): unlocking and confirming need it.
	nc, err := verifyRegistration(in.Credential.Response, c.challenge(), rp, true)
	if err != nil {
		refuse(err.Error())
		return
	}
	if nc.Backup && !settingBool("passkey_synced") {
		refuse("the administrator allows only passkeys that stay on one device, such as a security key; this one is synced to a cloud or password manager")
		return
	}
	if err := c.use(); errors.Is(err, errPasskeyUsed) {
		jsonError(w, "The request expired. Start adding the passkey again.", 400)
		return
	} else if err != nil {
		unchanged(w, "add a passkey", err)
		return
	}
	name := firstNonEmpty(truncateStr(strings.TrimSpace(in.Name), 60), passkeyDefaultName(r, nc))
	id := waB64.EncodeToString(nc.ID)
	var taken int
	if err := db.QueryRow(`SELECT COUNT(*) FROM passkeys WHERE credential_id=?`, id).Scan(&taken); err != nil {
		databaseDown(w, "read the passkeys", err)
		return
	} else if taken > 0 {
		jsonError(w, "This passkey is already in WRM", 400)
		return
	}
	none := noSecondFactorSQL()
	if err := inTx(func(tx *allOrNothing) {
		if s.Restricted == "mfa" {
			firstFactor(tx, s, none)
		}
		tx.Exec(`INSERT INTO passkeys (user_id, credential_id, public_key, sign_count, rp_id, origin, name, aaguid, transports, synced, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			u.ID, id, base64.StdEncoding.EncodeToString(nc.PublicKey), int64(nc.SignCount), rp.ID, rp.Origin, name, hex.EncodeToString(nc.AAGUID), strings.Join(nc.Transports, ","), boolToInt(nc.Backup), nowRFC())
	}); errors.Is(err, errFactorExists) {
		jsonError(w, err.Error(), 403)
		return
	} else if err != nil {
		unchanged(w, "add a passkey", err)
		return
	}
	auditLog(r, u.ID, "auth.passkey_added", name, map[string]interface{}{"address": rp.Origin, "synced": nc.Backup})
	jsonOK(w, map[string]interface{}{"ok": true, "name": name})
}

func removePasskey(w http.ResponseWriter, r *http.Request, u *userRow, pk *passkeyRow) {
	if !requireStepUpAlways(w, r, "passkey_remove") {
		return
	}
	// As with turning 2FA off: where a second factor is required, the last one stays.
	last := ""
	if !u.TOTPEnabled && passkeyLoginMode() != "off" && (mfaRequiredByPolicy(u.IsAdmin) || u.BreakGlass) {
		last = ` AND (SELECT COUNT(*) FROM passkeys x WHERE x.user_id=passkeys.user_id) > 1`
	}
	res, err := db.Exec(`DELETE FROM passkeys WHERE id=?`+last, pk.ID)
	if err != nil {
		unchanged(w, "remove a passkey", err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		jsonError(w, "This is your only second factor, and the security policy requires one. Add an authenticator app or another passkey first.", 403)
		return
	}
	auditLog(r, u.ID, "auth.passkey_removed", pk.Name, nil)
	jsonOK(w, map[string]bool{"ok": true})
}

func passkeyDefaultName(r *http.Request, nc *waNewCredential) string {
	ua, dev := r.UserAgent(), "Passkey"
	for _, p := range [][2]string{{"Windows", "Windows"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Macintosh", "Mac"}, {"Android", "Android"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, p[0]) {
			dev = p[1]
			break
		}
	}
	for _, t := range nc.Transports {
		if (t == "usb" || t == "nfc") && !nc.Backup {
			dev = "Security key"
		}
	}
	return dev + " " + time.Now().Format("2006-01-02")
}

// ─── sign-in ─────────────────────────────────────────

// passkeyConfig is what the sign-in page may offer at this address.
func passkeyConfig(r *http.Request) bool {
	if passkeyLoginMode() != "passwordless" {
		return false
	}
	host, why := passkeyHost(r)
	var n int
	return why == "" && db.QueryRow(`SELECT COUNT(*) FROM passkeys WHERE rp_id=?`, host).Scan(&n) == nil && n > 0
}

// POST /api/auth/passkey/begin  {mfa_token?}
// POST /api/auth/passkey/finish {ceremony, credential, mfa_token?}
// Without mfa_token the passkey signs in on its own. With it, it is the second step after the
// password or after a directory sign-in.
func apiAuthPasskeyLoginHandler(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if msg := signInTransportError(r); msg != "" {
		jsonError(w, msg, 403)
		return
	}
	ip := clientIP(r)
	if blocked, wait := loginBlocked(ip); blocked {
		jsonError(w, fmt.Sprintf("Too many failed attempts. Try again in %d s.", int(wait.Seconds())+1), 429)
		return
	}
	var in struct {
		Ceremony   string         `json:"ceremony"`
		MFAToken   string         `json:"mfa_token"`
		Credential waCredentialIn `json:"credential"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	want := waCeremony{Purpose: "login"}
	var tok mfaToken
	if in.MFAToken != "" {
		var ok bool
		if tok, ok = parseMFAToken(in.MFAToken); !ok {
			jsonError(w, mfaStepExpired, 401)
			return
		}
		want = waCeremony{Purpose: "mfa", UserID: tok.UserID, MFANonce: tok.Nonce}
	}
	if mode := passkeyLoginMode(); mode == "off" || want.UserID == 0 && mode != "passwordless" {
		jsonError(w, "Signing in with a passkey is turned off", 403)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/begin") {
		beginPasskeySignIn(w, r, &want)
		return
	}

	c := readCeremony(in.Ceremony, want.Purpose)
	if c == nil || c.UserID != want.UserID || c.MFANonce != want.MFANonce {
		jsonError(w, "The sign-in request expired. Try again.", 400)
		return
	}
	pk, err := checkAssertion(r, c, in.Credential, c.UserID == 0)
	var refused errPasskeyRefused
	if errors.As(err, &refused) {
		recordLoginResult(ip, false)
		uid := c.UserID
		if pk != nil {
			uid = pk.UserID
		}
		if uid > 0 {
			auditLogAs(r, uid, usernameOf(uid), "auth.login_failed", "", map[string]string{"method": "passkey", "reason": truncateStr(refused.why, 200)})
		}
		jsonError(w, "The passkey was not accepted: "+refused.why, 401)
		return
	} else if err != nil {
		databaseDown(w, "check a passkey", err)
		return
	}
	u, err := loadUser("id=?", pk.UserID)
	if err != nil {
		databaseDown(w, "sign-in with a passkey", err)
		return
	}
	why, err := passkeySignInRefusal(r, u, c.UserID == 0)
	if err != nil {
		databaseDown(w, "sign-in with a passkey", err)
		return
	}
	if why != "" {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"method": "passkey", "reason": truncateStr(why, 200)})
		jsonError(w, why, 403)
		return
	}
	if c.UserID == 0 {
		if u, err = loadUser("id=?", u.ID); err != nil { // the directory may have changed the role
			databaseDown(w, "sign-in with a passkey", err)
			return
		}
		finishLogin(w, r, u, "passkey")
		return
	}
	if valid, err := tok.stillValid(u); err != nil {
		databaseDown(w, "sign-in with a passkey", err)
		return
	} else if !valid {
		jsonError(w, mfaStepExpired, 401)
		return
	}
	if tok.Identity > 0 {
		proof := signedInNow()
		proof.Identity = tok.Identity
		finishLoginAs(w, r, u, "oidc+passkey", proof)
		return
	}
	finishLogin(w, r, u, "password+passkey")
}

func beginPasskeySignIn(w http.ResponseWriter, r *http.Request, c *waCeremony) {
	host, why := passkeyHost(r)
	if why != "" {
		jsonError(w, why, 400)
		return
	}
	c.RPID = host
	var allow []map[string]interface{}
	uv := "required"
	if c.UserID > 0 {
		var err error
		if allow, err = passkeyDescriptors(c.UserID, host); err != nil {
			databaseDown(w, "read the passkeys", err)
			return
		}
		if len(allow) == 0 {
			jsonError(w, "This account has no passkey for this address", 400)
			return
		}
		uv = "preferred" // the password was the other factor
	}
	answerPasskeyOptions(w, c, allow, uv)
}

func answerPasskeyOptions(w http.ResponseWriter, c *waCeremony, allow []map[string]interface{}, uv string) {
	token, err := c.start()
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	o := map[string]interface{}{"challenge": c.Challenge, "rpId": c.RPID, "timeout": 120000, "userVerification": uv}
	if allow != nil {
		o["allowCredentials"] = allow
	}
	jsonOK(w, map[string]interface{}{"ceremony": token, "publicKey": o})
}

// passkeySignInRefusal applies what a password sign-in checks about the account.
func passkeySignInRefusal(r *http.Request, u *userRow, alone bool) (string, error) {
	if u.Disabled {
		return "This account is disabled. Contact an administrator.", nil
	}
	if t, ok := parseTS(u.LockedUntil); ok && time.Now().Before(t) {
		return fmt.Sprintf("Account temporarily locked after repeated failed sign-ins. Try again in %d min or ask an administrator.", int(time.Until(t).Minutes())+1), nil
	}
	if u.BreakGlass && !breakGlassIPAllowed(clientIP(r)) {
		return "This emergency (break-glass) account may only sign in from the networks the administrator allowed.", nil
	}
	if !alone {
		return "", nil
	}
	if limited, err := localLoginLimited(); err != nil {
		return "", err
	} else if limited && !u.BreakGlass {
		return "Sign in with your organisation's account. Signing in to WRM itself is kept for emergency administrators only.", nil
	}
	// Where a directory decides who may use WRM, it is asked every time.
	id, err := userLDAPIdentity(u.ID)
	if err != nil {
		return "", err
	}
	if id != nil {
		return ldapStillAllowed(r, id), nil
	}
	if u.SSOOnly {
		return "Your account signs in through your organisation: use its button. Your passkey still unlocks the screen and confirms actions.", nil
	}
	return "", nil
}

// ldapStillAllowed looks a linked account up in its directory ("" = it may sign in). As at a
// sign-in with the directory password, the mapping rules decide, and give the role and teams.
func ldapStillAllowed(r *http.Request, id *ldapIdentity) string {
	const unavailable = "WRM could not check your account in the directory. Try again later or sign in with your password."
	if id.Revoked {
		return "Your directory account may no longer use WRM."
	}
	d, err := loadLDAPDirectory(id.DirectoryID)
	if err != nil {
		logLine("passkey sign-in: read a directory: %v", err)
		return unavailable
	}
	c, err := d.connect()
	if err != nil {
		logLine("passkey sign-in: directory %s: %v", d.Name, err)
		return unavailable
	}
	defer c.Close()
	e, err := d.findByID(c, id.Key)
	if err != nil || e == nil {
		return "Your directory account was not found."
	}
	if why := ldapAccountBlocked(e); why != "" {
		return "Your directory account may not sign in (" + why + ")."
	}
	if len(d.Rules) == 0 {
		return ""
	}
	groups, err := d.groups(c, e)
	if err != nil {
		logLine("passkey sign-in: directory %s: read the groups: %v", d.Name, err)
		return unavailable
	}
	m := directoryMap(d.Rules, d.claims(e, groups))
	if !m.Matched {
		ldapEndIdentity(r, id, nowRFC(), "no mapping rule matched", "the directory account is no longer in a group that may use WRM")
		return "Your directory account is not in a group that may use WRM. Ask your administrator."
	}
	if err := inTx(func(tx *allOrNothing) { directoryStoreMapping(tx, r, id.UserID, m, "ldap") }); err != nil {
		logLine("passkey sign-in: directory %s: store the role and teams: %v", d.Name, err)
		return unavailable
	}
	return ""
}

// ─── unlock and step-up ──────────────────────────────

// POST /api/auth/passkey/confirm {purpose: "unlock" | "step_up"} → options for the signed-in
// account. The answer goes to /api/auth/lock/verify or /api/auth/step-up as "passkey".
func apiAuthPasskeyConfirmHandler(w http.ResponseWriter, r *http.Request) {
	s, err := lookupSession(r)
	if err != nil || s.Restricted != "" {
		notSignedIn(w, err)
		return
	}
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var in struct {
		Purpose string `json:"purpose"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in)
	if in.Purpose != "unlock" && in.Purpose != "step_up" {
		jsonError(w, "Unknown purpose", 400)
		return
	}
	if !passkeysEnabled() {
		jsonError(w, "The administrator turned passkeys off", 403)
		return
	}
	host, why := passkeyHost(r)
	if why != "" {
		jsonError(w, why, 400)
		return
	}
	allow, err := passkeyDescriptors(s.UserID, host)
	if err != nil {
		databaseDown(w, "read the passkeys", err)
		return
	}
	if len(allow) == 0 {
		jsonError(w, "You have no passkey for this address", 400)
		return
	}
	answerPasskeyOptions(w, &waCeremony{Purpose: in.Purpose, UserID: s.UserID, SessionID: s.ID, RPID: host}, allow, "required")
}

type passkeyProof struct {
	Ceremony   string         `json:"ceremony"`
	Credential waCredentialIn `json:"credential"`
}

// check verifies the answer for this sign-in session. An errPasskeyRefused is a wrong answer.
func (p *passkeyProof) check(r *http.Request, s *authSession, purpose string) (*passkeyRow, error) {
	if !passkeysEnabled() {
		return nil, errPasskeyRefused{"passkeys are turned off"}
	}
	c := readCeremony(p.Ceremony, purpose)
	if c == nil || c.UserID != s.UserID || c.SessionID != s.ID {
		return nil, errPasskeyRefused{"the request expired; try again"}
	}
	return checkAssertion(r, c, p.Credential, true)
}

// passkeyConfirms: the page may offer the passkey for unlocking and confirming.
func passkeyConfirms(userID int) bool {
	n, err := userPasskeyCount(userID)
	return passkeysEnabled() && err == nil && n > 0
}
