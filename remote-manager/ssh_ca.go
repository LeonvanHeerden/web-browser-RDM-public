package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// ─── WRM AS SSH CERTIFICATE AUTHORITY (v14.48.0, access platform A2) ───
//
// WRM keeps an ed25519 CA key in ssh_ca_keys (the private key is encrypted with
// encryptValue and never leaves the server). A connection with auth method WRM_CA
// gets a fresh ed25519 key pair in memory at dial time and a short-lived OpenSSH
// user certificate signed by the active CA key. The key ID names the acting WRM
// user and the session or job:
//
//   human: wrm:<username>:<session or job id>
//   AI/MCP: wrm-ai:<username>:<session id>
//
// Servers trust the public keys from GET /api/admin/ssh-ca/trusted
// (TrustedUserCAKeys). Keys rotate with overlap: a new key becomes active, the
// old one stays trusted until an administrator retires it. In that time a login
// offers the certificate of the active key first and, when the server refuses it,
// one of each old key (sshCASigners), so a server that has only the old key keeps
// working. Retired keys sign nothing and are in the OpenSSH KRL from
// GET /api/admin/ssh-ca/krl.

const (
	sshCAStateActive  = "active"
	sshCAStateTrusted = "trusted"
	sshCAStateRetired = "retired"

	// sshd ends the connection after six refused keys (MaxAuthTries).
	sshCAMaxOldKeys = 5
)

// sshCATimeNow can be replaced in tests to issue expired or not-yet-valid certificates.
var sshCATimeNow = time.Now

// sshCAActor is the WRM user and session/job the certificate is issued for.
type sshCAActor struct {
	UserID     int
	Username   string
	AISession  bool
	SessionID  string
	Tunnels    bool
	TunnelsSet bool
	signedBy   func(state string) // told the state of the key behind every certificate (test login)
}

func sshCAActorForUser(userID int, sessionID string) *sshCAActor {
	name := usernameOf(userID)
	if name == "" {
		name = fmt.Sprintf("user%d", userID)
	}
	if sessionID == "" {
		sessionID = "job"
	}
	return &sshCAActor{UserID: userID, Username: name, SessionID: sessionID}
}

func sshCAActorForConnection(c Connection) *sshCAActor {
	if c.caActor != nil {
		return c.caActor
	}
	return sshCAActorForUser(c.UserID, "job")
}

func sshCAActorForAI(s *aiSession) *sshCAActor {
	sessionID := s.UID
	if s.ID > 0 {
		sessionID = strconv.FormatInt(s.ID, 10)
	}
	if sessionID == "" {
		sessionID = "ai"
	}
	ai := &sshCAActor{UserID: s.UserID, Username: s.Username, AISession: true, SessionID: sessionID}
	if s.ShareID != 0 {
		// Shared sessions never get port forwarding in the certificate.
		ai.TunnelsSet = true
	}
	return ai
}

func (a *sshCAActor) tunnelsAllowed() bool {
	if a == nil {
		return false
	}
	if a.TunnelsSet {
		return a.Tunnels
	}
	return a.UserID > 0 && tunnelsAllowedFor(a.UserID) == nil
}

func sshCAAuthSessionID(r *http.Request) string {
	if r != nil {
		if s, err := lookupSession(r); err == nil && s.ID > 0 {
			return "s" + strconv.Itoa(s.ID)
		}
	}
	return "request"
}

// sshCASafePart keeps a key ID component free of separators and control characters.
func sshCASafePart(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '@', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 64 {
			break
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func sshCAKeyID(actor *sshCAActor) string {
	if actor == nil {
		actor = &sshCAActor{Username: "unknown", SessionID: "job"}
	}
	user := sshCASafePart(actor.Username)
	sid := sshCASafePart(actor.SessionID)
	if actor.AISession {
		return "wrm-ai:" + user + ":" + sid
	}
	return "wrm:" + user + ":" + sid
}

// ─── schema ──────────────────────────────────────────

func initSSHCASchema() {
	ensureTable("ssh_ca_keys", `CREATE TABLE IF NOT EXISTS ssh_ca_keys (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		public_key TEXT NOT NULL DEFAULT '',
		private_key TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL DEFAULT 'active',
		created_at TEXT NOT NULL DEFAULT '',
		retired_at TEXT NOT NULL DEFAULT '',
		next_serial INTEGER NOT NULL DEFAULT 1)`,
		"id", "public_key", "private_key", "state", "created_at", "retired_at", "next_serial")
	db.Exec(`CREATE INDEX IF NOT EXISTS ix_ssh_ca_keys_state ON ssh_ca_keys(state)`)
	ensureTable("ssh_ca_revocations", `CREATE TABLE IF NOT EXISTS ssh_ca_revocations (
		ca_id INTEGER NOT NULL DEFAULT 0,
		serial INTEGER NOT NULL,
		revoked_at TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (ca_id, serial))`,
		"ca_id", "serial", "revoked_at")
}

// ─── CA keys ─────────────────────────────────────────

type sshCAKey struct {
	ID          int    `json:"id"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"public_key"` // authorized_keys line
	State       string `json:"state"`
	CreatedAt   string `json:"created_at"`
	RetiredAt   string `json:"retired_at"`
	Issued      int64  `json:"issued"`
	nextSerial  int64
}

type sshCAKeyRow struct {
	sshCAKey
	private string // encrypted
}

func sshCAFingerprint(pubLine string) string {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pubLine))
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(pub)
}

func generateSSHCAKey() (pubLine, privPEM string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "wrm-ssh-ca")
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " wrm-ca", string(pem.EncodeToMemory(block)), nil
}

func scanSSHCAKey(sc interface{ Scan(...interface{}) error }, withPrivate bool) (sshCAKeyRow, error) {
	var r sshCAKeyRow
	var err error
	if withPrivate {
		err = sc.Scan(&r.ID, &r.PublicKey, &r.private, &r.State, &r.CreatedAt, &r.RetiredAt, &r.nextSerial)
	} else {
		err = sc.Scan(&r.ID, &r.PublicKey, &r.State, &r.CreatedAt, &r.RetiredAt, &r.nextSerial)
	}
	if err != nil {
		return r, err
	}
	r.Fingerprint = sshCAFingerprint(r.PublicKey)
	r.Issued = r.nextSerial - 1
	if r.Issued < 0 {
		r.Issued = 0
	}
	return r, nil
}

func loadSSHCAKeys() ([]sshCAKey, error) {
	rows, err := db.Query(`SELECT id, public_key, state, created_at, retired_at, next_serial FROM ssh_ca_keys
		ORDER BY CASE state WHEN 'active' THEN 0 WHEN 'trusted' THEN 1 ELSE 2 END, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sshCAKey{}
	for rows.Next() {
		r, err := scanSSHCAKey(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, r.sshCAKey)
	}
	return out, rows.Err()
}

func loadSSHCAKey(id int) (sshCAKey, error) {
	r, err := scanSSHCAKey(db.QueryRow(`SELECT id, public_key, state, created_at, retired_at, next_serial FROM ssh_ca_keys WHERE id=?`, id), false)
	return r.sshCAKey, err
}

func sshCAActiveKeyExists() (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM ssh_ca_keys WHERE state=?`, sshCAStateActive).Scan(&n)
	return n > 0, err
}

func sshCAInsertKey(state string) (sshCAKey, error) {
	pubLine, privPEM, err := generateSSHCAKey()
	if err != nil {
		return sshCAKey{}, err
	}
	enc := encryptValue(privPEM)
	if enc == "" {
		return sshCAKey{}, errors.New("the CA key could not be encrypted")
	}
	now := nowRFC()
	res, err := db.Exec(`INSERT INTO ssh_ca_keys (public_key, private_key, state, created_at, retired_at, next_serial) VALUES (?,?,?,?,'',1)`,
		pubLine, enc, state, now)
	if err != nil {
		return sshCAKey{}, err
	}
	id, _ := res.LastInsertId()
	k, err := loadSSHCAKey(int(id))
	if err != nil {
		return sshCAKey{}, err
	}
	return k, nil
}

func sshCACreateKey() (sshCAKey, error) {
	return sshCAInsertKey(sshCAStateActive)
}

// sshCARotateKey makes a new key active and keeps the previous active key trusted
// so servers that still trust it keep working until the overlap ends.
func sshCARotateKey() (sshCAKey, sshCAKey, error) {
	prev, err := scanSSHCAKey(db.QueryRow(`SELECT id, public_key, state, created_at, retired_at, next_serial FROM ssh_ca_keys WHERE state=? ORDER BY id DESC LIMIT 1`, sshCAStateActive), false)
	if errors.Is(err, sql.ErrNoRows) {
		return sshCAKey{}, sshCAKey{}, errors.New("there is no active CA key to rotate; create one first")
	}
	if err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	pubLine, privPEM, err := generateSSHCAKey()
	if err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	enc := encryptValue(privPEM)
	if enc == "" {
		return sshCAKey{}, sshCAKey{}, errors.New("the CA key could not be encrypted")
	}
	tx, err := db.Begin()
	if err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE ssh_ca_keys SET state=? WHERE state=?`, sshCAStateTrusted, sshCAStateActive); err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	res, err := tx.Exec(`INSERT INTO ssh_ca_keys (public_key, private_key, state, created_at, retired_at, next_serial) VALUES (?,?,?,?,'',1)`,
		pubLine, enc, sshCAStateActive, nowRFC())
	if err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	nk, err := loadSSHCAKey(int(id))
	if err != nil {
		return sshCAKey{}, sshCAKey{}, err
	}
	return nk, prev.sshCAKey, nil
}

func sshCARetireKey(id int) (sshCAKey, error) {
	k, err := loadSSHCAKey(id)
	if err != nil {
		return k, err
	}
	if k.State != sshCAStateTrusted {
		if k.State == sshCAStateActive {
			return k, errors.New("rotate the active CA key first; only a trusted old key can be retired")
		}
		return k, errors.New("this CA key is already retired")
	}
	if _, err := db.Exec(`UPDATE ssh_ca_keys SET state=?, retired_at=? WHERE id=? AND state=?`,
		sshCAStateRetired, nowRFC(), id, sshCAStateTrusted); err != nil {
		return k, err
	}
	return loadSSHCAKey(id)
}

func sshCATrustedKeysText() (string, error) {
	keys, err := loadSSHCAKeys()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, k := range keys {
		if k.State != sshCAStateActive && k.State != sshCAStateTrusted {
			continue
		}
		line := strings.TrimSpace(k.PublicKey)
		if line == "" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// ─── settings validation ─────────────────────────────

func validSSHCAPrincipalLiteral(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '@', r == '-':
		default:
			return false
		}
	}
	return true
}

func validateSSHCAPrincipals(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("use at least {conn_user}")
	}
	if len(v) > 1024 {
		return "", fmt.Errorf("the list is too long")
	}
	tokens := strings.Split(v, ",")
	out := []string{}
	for _, raw := range tokens {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if len(tok) > 256 {
			return "", fmt.Errorf("principal template too long")
		}
		rest := tok
		for len(rest) > 0 {
			i := strings.IndexByte(rest, '{')
			if i < 0 {
				if !validSSHCAPrincipalLiteral(rest) {
					return "", fmt.Errorf("principal %q has characters that are not allowed", tok)
				}
				break
			}
			if i > 0 && !validSSHCAPrincipalLiteral(rest[:i]) {
				return "", fmt.Errorf("principal %q has characters that are not allowed", tok)
			}
			j := strings.IndexByte(rest[i:], '}')
			if j < 0 {
				return "", fmt.Errorf("principal %q has an unclosed {placeholder}", tok)
			}
			ph := rest[i+1 : i+j]
			switch {
			case ph == "conn_user" || ph == "wrm_user":
			case strings.HasPrefix(ph, "team:"):
				name := strings.TrimSpace(strings.TrimPrefix(ph, "team:"))
				if !teamNameRe.MatchString(name) {
					return "", fmt.Errorf("team name %q in %s is not valid", name, tok)
				}
			default:
				return "", fmt.Errorf("unknown placeholder {%s}; use {conn_user}, {wrm_user} or {team:<name>}", ph)
			}
			rest = rest[i+j+1:]
		}
		out = append(out, tok)
	}
	if len(out) == 0 {
		return "", fmt.Errorf("use at least {conn_user}")
	}
	return strings.Join(out, ","), nil
}

func validateSSHCASourceAddress(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	out := []string{}
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if strings.Contains(f, "/") {
			if _, _, err := net.ParseCIDR(f); err != nil {
				return "", fmt.Errorf("%q is not an IP address or CIDR", f)
			}
		} else if net.ParseIP(f) == nil {
			return "", fmt.Errorf("%q is not an IP address or CIDR", f)
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return "", nil
	}
	if len(out) > 64 {
		return "", fmt.Errorf("use at most 64 addresses or networks")
	}
	return strings.Join(out, ","), nil
}

func expandSSHCAPrincipalToken(tok string, c Connection, actor *sshCAActor) (string, bool) {
	if actor == nil {
		actor = &sshCAActor{}
	}
	var b strings.Builder
	rest := tok
	for len(rest) > 0 {
		i := strings.IndexByte(rest, '{')
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		j := strings.IndexByte(rest[i:], '}')
		if j < 0 {
			return "", false
		}
		ph := rest[i+1 : i+j]
		rest = rest[i+j+1:]
		switch {
		case ph == "conn_user":
			b.WriteString(c.Username)
		case ph == "wrm_user":
			b.WriteString(actor.Username)
		case strings.HasPrefix(ph, "team:"):
			name := strings.TrimSpace(strings.TrimPrefix(ph, "team:"))
			if name == "" || actor.UserID <= 0 || !userInTeamNamed(actor.UserID, name) {
				return "", false
			}
			b.WriteString(name)
		default:
			return "", false
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || len(out) > 256 || !validSSHCAPrincipalLiteral(out) {
		return "", false
	}
	return out, true
}

func sshCAPrincipalsFor(c Connection, actor *sshCAActor) []string {
	raw := strings.TrimSpace(getSetting("ssh_ca_principals"))
	if raw == "" {
		raw = "{conn_user}"
	}
	out := []string{}
	seen := map[string]bool{}
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, tok := range strings.Split(raw, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if p, ok := expandSSHCAPrincipalToken(tok, c, actor); ok {
			add(p)
		}
	}
	// No fallback to the connection user here: an administrator may restrict logins
	// to an explicit team principal, and a non-member must not silently get in.
	return out
}

// ─── who may get which certificate ───────────────────
//
// Every server that trusts the CA accepts any principal the CA signs, so the user name of a
// connection decides who somebody is there. The owner of a connection chooses that name. A
// certificate is therefore only signed when an administrator owns the connection, or when the
// policy ssh_ca_users covers its owner and ssh_ca_user_principals lists every principal.
// Members of a share use the owner's connection; they cannot change its user name and keep
// the certificate login (share_team.go).

// validateSSHCAUserPrincipals normalises the list of names and patterns ("deploy, app-*").
func validateSSHCAUserPrincipals(v string) (string, error) {
	out := []string{}
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' }) {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if _, err := path.Match(p, ""); err != nil || len(p) > 256 || strings.ContainsAny(p, " \t\r\x00") {
			return "", fmt.Errorf("%q is not a user name or a pattern such as app-*", p)
		}
		out = append(out, p)
	}
	if len(out) > 100 {
		return "", fmt.Errorf("use at most 100 names")
	}
	return strings.Join(out, ","), nil
}

// sshCAUserPrincipalAllowed: a pattern never covers root, it must be listed by name.
func sshCAUserPrincipalAllowed(principal string) bool {
	for _, p := range strings.Split(getSetting("ssh_ca_user_principals"), ",") {
		if p == "" {
			continue
		}
		if p == principal {
			return true
		}
		if ok, err := path.Match(p, principal); err == nil && ok && !strings.EqualFold(principal, "root") {
			return true
		}
	}
	return false
}

// sshCAMayUse reports why the owner of a connection may not use certificates at all.
func sshCAMayUse(ownerID int) error {
	if ownerID <= 0 || !policyWhoAllows(ownerID, "ssh_ca_users") {
		return errors.New("the owner of this connection may not log in with WRM SSH certificates (policy ssh_ca_users in Admin → SSH CA)")
	}
	return nil
}

// sshCAMayIssue is the check before every certificate.
func sshCAMayIssue(ownerID int, principals []string) error {
	if err := sshCAMayUse(ownerID); err != nil {
		return err
	}
	if isAdminUser(ownerID) {
		return nil
	}
	for _, p := range principals {
		if !sshCAUserPrincipalAllowed(p) {
			return fmt.Errorf("WRM may not issue a certificate for %q to connections of users who are not administrators; an administrator can add the name in Admin → SSH CA (ssh_ca_user_principals)", p)
		}
	}
	return nil
}

// ─── issuing certificates ────────────────────────────

// sshCASigners are the certificates for one login: that of the active key and, for servers that do
// not know this key yet, one of each trusted old key, the newest first. Those are signed only when
// the server has refused the ones before, so the audit log shows who still needs an old key.
func sshCASigners(c Connection, actor *sshCAActor) ([]ssh.Signer, error) {
	first, _, err := sshCAIssueCert(c, actor)
	if err != nil {
		return nil, err
	}
	old, err := readIDs(db, `SELECT id FROM ssh_ca_keys WHERE state=? ORDER BY id DESC LIMIT ?`, sshCAStateTrusted, sshCAMaxOldKeys)
	if err != nil {
		return nil, fmt.Errorf("cannot read the old CA keys: %v", err)
	}
	signers := []ssh.Signer{first}
	for _, id := range old {
		signers = append(signers, &sshCALateSigner{issue: func() (ssh.Signer, error) {
			s, _, err := sshCAIssueWith(c, actor, id)
			return s, err
		}})
	}
	return signers, nil
}

// sshCALateSigner signs its certificate when its turn comes: the SSH client asks a signer for its
// public key only after the server has refused the signers before it.
type sshCALateSigner struct {
	issue func() (ssh.Signer, error)
	once  sync.Once
	cert  ssh.Signer
}

func (l *sshCALateSigner) signer() ssh.Signer {
	l.once.Do(func() {
		var err error
		if l.cert, err = l.issue(); err != nil {
			logLine("SSH CA: certificate of an old key: %v", err)
			_, throwaway, _ := ed25519.GenerateKey(rand.Reader) // no server knows this key: it is refused
			l.cert, _ = ssh.NewSignerFromKey(throwaway)
		}
	})
	return l.cert
}

func (l *sshCALateSigner) PublicKey() ssh.PublicKey { return l.signer().PublicKey() }

func (l *sshCALateSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	return l.signer().Sign(r, data)
}

// sshCAIssueCert creates an in-memory key pair and signs a short-lived user
// certificate with the active CA key. It returns the certificate signer and the
// certificate (for audit and tests). The ephemeral private key is never stored.
func sshCAIssueCert(c Connection, actor *sshCAActor) (ssh.Signer, *ssh.Certificate, error) {
	return sshCAIssueWith(c, actor, 0)
}

// sshCAIssueWith signs with the trusted old key oldID; 0 stands for the active key.
func sshCAIssueWith(c Connection, actor *sshCAActor, oldID int) (ssh.Signer, *ssh.Certificate, error) {
	if !settingBool("ssh_ca_enabled") {
		return nil, nil, errors.New("the WRM SSH certificate authority is turned off (setting ssh_ca_enabled)")
	}
	if actor == nil {
		actor = sshCAActorForConnection(c)
	}
	principals := sshCAPrincipalsFor(c, actor)
	if len(principals) == 0 {
		return nil, nil, errors.New("no SSH certificate principal matches this connection and user; check ssh_ca_principals")
	}
	owner := c.UserID
	if owner == 0 {
		owner = actor.UserID
	}
	if err := sshCAMayIssue(owner, principals); err != nil {
		auditLogRef(nil, actor.UserID, actor.Username, "ssh_ca.refused", c.Name, map[string]interface{}{"principals": principals, "conn_id": c.ID, "owner_id": owner, "reason": err.Error()}, auditRef{ConnID: c.ID})
		return nil, nil, err
	}
	var keyID int
	var serial int64
	// The UPDATE is a single atomic statement: the old next_serial is the serial
	// of this certificate and the row is incremented once.
	state := sshCAStateActive
	if oldID > 0 {
		state = sshCAStateTrusted // not any more when somebody has just retired it
	}
	err := db.QueryRow(`UPDATE ssh_ca_keys SET next_serial = next_serial + 1
		WHERE state=? AND id=(SELECT id FROM ssh_ca_keys WHERE state=? AND (?=0 OR id=?) ORDER BY id DESC LIMIT 1)
		RETURNING id, next_serial - 1`, state, state, oldID, oldID).Scan(&keyID, &serial)
	if errors.Is(err, sql.ErrNoRows) && oldID > 0 {
		return nil, nil, errors.New("the old key was retired")
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, errors.New("there is no active WRM SSH CA key; create one in Admin → SSH CA")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("cannot allocate a certificate serial: %v", err)
	}
	var pubLine, encPriv string
	if err := db.QueryRow(`SELECT public_key, private_key FROM ssh_ca_keys WHERE id=?`, keyID).Scan(&pubLine, &encPriv); err != nil {
		return nil, nil, errors.New("the CA key is missing")
	}
	privPEM := decryptValue(encPriv)
	if strings.TrimSpace(privPEM) == "" {
		return nil, nil, errors.New("the CA key cannot be decrypted; create a new CA key")
	}
	caSigner, err := ssh.ParsePrivateKey([]byte(privPEM))
	if err != nil {
		return nil, nil, errors.New("the CA key cannot be read")
	}
	storedPub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pubLine))
	if err != nil || !bytes.Equal(storedPub.Marshal(), caSigner.PublicKey().Marshal()) {
		return nil, nil, errors.New("the CA key does not match its stored public key")
	}
	_, userPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	userSigner, err := ssh.NewSignerFromKey(userPriv)
	if err != nil {
		return nil, nil, err
	}
	ttl := settingInt("ssh_ca_ttl_seconds")
	if ttl < 60 {
		ttl = 60
	}
	if ttl > 3600 {
		ttl = 3600
	}
	now := sshCATimeNow()
	cert := &ssh.Certificate{
		Key:             userSigner.PublicKey(),
		Serial:          uint64(serial), // #nosec G115 -- serial comes from next_serial, allocated at 1 and only incremented
		CertType:        ssh.UserCert,
		KeyId:           sshCAKeyID(actor),
		ValidPrincipals: principals,
		ValidAfter:      uint64(now.Add(-60 * time.Second).Unix()),                // #nosec G115 -- Unix time is positive for any current clock
		ValidBefore:     uint64(now.Add(time.Duration(ttl) * time.Second).Unix()), // #nosec G115 -- ttl is bounded to 60-3600 s
		Permissions: ssh.Permissions{
			Extensions: map[string]string{"permit-pty": ""},
		},
	}
	if actor.tunnelsAllowed() {
		cert.Permissions.Extensions["permit-port-forwarding"] = ""
	}
	if src := strings.TrimSpace(getSetting("ssh_ca_source_address")); src != "" {
		cert.Permissions.CriticalOptions = map[string]string{"source-address": src}
	}
	if err := cert.SignCert(rand.Reader, caSigner); err != nil {
		return nil, nil, fmt.Errorf("cannot sign the SSH certificate: %v", err)
	}
	cs, err := ssh.NewCertSigner(cert, userSigner)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot use the SSH certificate: %v", err)
	}
	details := map[string]interface{}{
		"serial":       serial,
		"key_id":       cert.KeyId,
		"principals":   principals,
		"conn_id":      c.ID,
		"conn":         c.Name,
		"valid_after":  certTime(cert.ValidAfter),
		"valid_before": certTime(cert.ValidBefore),
		"ca":           ssh.FingerprintSHA256(caSigner.PublicKey()),
		"ca_state":     state,
		"user":         actor.Username,
	}
	auditLogRef(nil, actor.UserID, actor.Username, "ssh_ca.issue", c.Name, details, auditRef{ConnID: c.ID})
	if actor.signedBy != nil {
		actor.signedBy(state)
	}
	return cs, cert, nil
}

// ─── KRL ─────────────────────────────────────────────

type sshCARevocation struct {
	CAID   int
	Serial int64
}

func loadSSHCARevocations() ([]sshCARevocation, error) {
	rows, err := db.Query(`SELECT ca_id, serial FROM ssh_ca_revocations ORDER BY ca_id, serial`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sshCARevocation{}
	for rows.Next() {
		var r sshCARevocation
		if e := rows.Scan(&r.CAID, &r.Serial); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func sshCARevokeSerial(caID int, serial int64) (sshCAKey, error) {
	if serial <= 0 {
		return sshCAKey{}, errors.New("serial must be a positive number")
	}
	k, err := loadSSHCAKey(caID)
	if err != nil {
		return k, errors.New("CA key not found")
	}
	if _, err := db.Exec(`INSERT INTO ssh_ca_revocations (ca_id, serial, revoked_at) VALUES (?,?,?)
		ON CONFLICT(ca_id, serial) DO UPDATE SET revoked_at=excluded.revoked_at`, caID, serial, nowRFC()); err != nil {
		return k, err
	}
	return k, nil
}

func krlPutString(b *bytes.Buffer, s []byte) {
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(s))) // #nosec G115 -- KRL sections are small in-memory buffers, never over 4 GiB
	b.Write(l[:])
	b.Write(s)
}

func krlSection(b *bytes.Buffer, typ byte, data []byte) {
	b.WriteByte(typ)
	krlPutString(b, data)
}

// buildSSHCAKRL returns an OpenSSH KRL (PROTOCOL.krl) that revokes the retired CA
// keys themselves, every certificate serial they issued, and any explicitly
// revoked serials of active or trusted keys. sshd looks up the CA key of a
// certificate among the revoked keys too, so a certificate that somebody signs
// with a stolen retired key is refused whatever serial it has.
func buildSSHCAKRL() ([]byte, error) {
	keys, err := loadSSHCAKeys()
	if err != nil {
		return nil, err
	}
	revocations, err := loadSSHCARevocations()
	if err != nil {
		return nil, err
	}
	byCA := map[int][]int64{}
	var global []int64
	for _, r := range revocations {
		if r.CAID == 0 {
			global = append(global, r.Serial)
		} else {
			byCA[r.CAID] = append(byCA[r.CAID], r.Serial)
		}
	}
	var b bytes.Buffer
	b.WriteString("SSHKRL\n\x00")
	var u32 [4]byte
	var u64 [8]byte
	putU32 := func(n uint32) { binary.BigEndian.PutUint32(u32[:], n); b.Write(u32[:]) }
	putU64 := func(n uint64) { binary.BigEndian.PutUint64(u64[:], n); b.Write(u64[:]) }
	now := uint64(time.Now().Unix()) // #nosec G115 -- Unix time is positive for any current clock
	putU32(1)                        // KRL_FORMAT_VERSION
	putU64(now)                      // krl_version
	putU64(now)                      // generated_date
	putU64(0)                        // flags
	krlPutString(&b, nil)            // reserved
	krlPutString(&b, []byte("WRM SSH certificate authority revocation list"))

	addCertSection := func(caBlob []byte, rangeLo, rangeHi uint64, serials []int64) {
		if rangeLo == 0 && len(serials) == 0 {
			return
		}
		var data bytes.Buffer
		krlPutString(&data, caBlob)
		krlPutString(&data, nil) // reserved
		if rangeLo > 0 && rangeHi >= rangeLo {
			var sub bytes.Buffer
			var tmp [8]byte
			binary.BigEndian.PutUint64(tmp[:], rangeLo)
			sub.Write(tmp[:])
			binary.BigEndian.PutUint64(tmp[:], rangeHi)
			sub.Write(tmp[:])
			data.WriteByte(0x21) // KRL_SECTION_CERT_SERIAL_RANGE
			krlPutString(&data, sub.Bytes())
		}
		if len(serials) > 0 {
			var sub bytes.Buffer
			var tmp [8]byte
			for _, s := range serials {
				if s <= 0 {
					continue
				}
				binary.BigEndian.PutUint64(tmp[:], uint64(s))
				sub.Write(tmp[:])
			}
			if sub.Len() > 0 {
				data.WriteByte(0x20) // KRL_SECTION_CERT_SERIAL_LIST
				krlPutString(&data, sub.Bytes())
			}
		}
		if data.Len() > 0 {
			krlSection(&b, 1, data.Bytes()) // KRL_SECTION_CERTIFICATES
		}
	}
	used := map[int]bool{}
	var retired bytes.Buffer
	for _, k := range keys {
		pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.PublicKey))
		if err != nil {
			continue
		}
		caBlob := pub.Marshal()
		if k.State == sshCAStateRetired {
			var lo, hi uint64
			if k.nextSerial > 1 {
				lo, hi = 1, uint64(k.nextSerial-1)
			}
			addCertSection(caBlob, lo, hi, nil)
			krlPutString(&retired, caBlob)
			used[k.ID] = true
			continue
		}
		if list := byCA[k.ID]; len(list) > 0 {
			addCertSection(caBlob, 0, 0, list)
			used[k.ID] = true
		}
	}
	// Revocations for a CA row that no longer exists (or a global one) still
	// revoke the serial for every CA when no CA key is named.
	var leftover []int64
	for caID, list := range byCA {
		if !used[caID] {
			leftover = append(leftover, list...)
		}
	}
	leftover = append(leftover, global...)
	if len(leftover) > 0 {
		addCertSection(nil, 0, 0, leftover)
	}
	if retired.Len() > 0 {
		krlSection(&b, 2, retired.Bytes()) // KRL_SECTION_EXPLICIT_KEY
	}
	return b.Bytes(), nil
}

// ─── admin API ───────────────────────────────────────

func sshCAConnectionList() []map[string]interface{} {
	out := []map[string]interface{}{}
	rows, err := db.Query(`SELECT c.id, c.name, c.host, c.username, c.auth_method, COALESCE(u.username,'')
		FROM connections c LEFT JOIN users u ON u.id=c.user_id
		WHERE UPPER(c.protocol) IN ('SSH','SFTP') ORDER BY c.name COLLATE NOCASE, c.id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var name, host, user, auth, owner string
		if rows.Scan(&id, &name, &host, &user, &auth, &owner) == nil {
			out = append(out, map[string]interface{}{"id": id, "name": name, "host": host, "username": user,
				"auth_method": auth, "owner": owner, "uses_ca": auth == "WRM_CA"})
		}
	}
	return out
}

func apiAdminSSHCAHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	sub := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/ssh-ca"), "/")
	switch sub {
	case "":
		switch r.Method {
		case http.MethodGet:
			keys, err := loadSSHCAKeys()
			if err != nil {
				jsonError(w, "Database error", 500)
				return
			}
			jsonOK(w, map[string]interface{}{
				"enabled":        settingBool("ssh_ca_enabled"),
				"ttl_seconds":    settingInt("ssh_ca_ttl_seconds"),
				"principals":     getSetting("ssh_ca_principals"),
				"source_address": getSetting("ssh_ca_source_address"),
				"keys":           keys,
				"connections":    sshCAConnectionList(),
			})
		case http.MethodPost:
			if !requireStepUp(w, r, "ssh_ca_create") {
				return
			}
			if exists, err := sshCAActiveKeyExists(); err != nil {
				jsonError(w, "Database error", 500)
				return
			} else if exists {
				jsonError(w, "An active CA key already exists; rotate it instead", 409)
				return
			}
			key, err := sshCACreateKey()
			if err != nil {
				jsonError(w, err.Error(), 500)
				return
			}
			auditLog(r, adminID, "ssh_ca.create", key.Fingerprint, map[string]interface{}{
				"ca_id": key.ID, "fingerprint": key.Fingerprint, "algorithm": "ssh-ed25519", "state": key.State})
			jsonOK(w, map[string]interface{}{"ok": true, "key": key})
		default:
			jsonError(w, "Method not allowed", 405)
		}
	case "rotate":
		if r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		if !requireStepUp(w, r, "ssh_ca_rotate") {
			return
		}
		nk, prev, err := sshCARotateKey()
		if err != nil {
			jsonError(w, err.Error(), 409)
			return
		}
		auditLog(r, adminID, "ssh_ca.rotate", nk.Fingerprint, map[string]interface{}{
			"ca_id": nk.ID, "fingerprint": nk.Fingerprint, "previous_id": prev.ID, "previous_fingerprint": prev.Fingerprint})
		jsonOK(w, map[string]interface{}{"ok": true, "key": nk, "previous": prev})
	case "retire":
		if r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		if !requireStepUp(w, r, "ssh_ca_retire") {
			return
		}
		var in struct {
			ID int `json:"id"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID <= 0 {
			jsonError(w, "Use {\"id\": <CA key id>}", 400)
			return
		}
		k, err := loadSSHCAKey(in.ID)
		if errors.Is(err, sql.ErrNoRows) {
			jsonError(w, "CA key not found", 404)
			return
		}
		if err != nil {
			jsonError(w, "Database error", 500)
			return
		}
		nk, err := sshCARetireKey(in.ID)
		if err != nil {
			code := 409
			if errors.Is(err, sql.ErrNoRows) {
				code = 404
			}
			jsonError(w, err.Error(), code)
			return
		}
		auditLog(r, adminID, "ssh_ca.retire", nk.Fingerprint, map[string]interface{}{
			"ca_id": nk.ID, "fingerprint": nk.Fingerprint, "issued": k.Issued, "state": nk.State})
		jsonOK(w, map[string]interface{}{"ok": true, "key": nk})
	case "trusted":
		if r.Method != http.MethodGet {
			jsonError(w, "Method not allowed", 405)
			return
		}
		text, err := sshCATrustedKeysText()
		if err != nil {
			jsonError(w, "Database error", 500)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(text))
	case "krl":
		if r.Method != http.MethodGet {
			jsonError(w, "Method not allowed", 405)
			return
		}
		krl, err := buildSSHCAKRL()
		if err != nil {
			jsonError(w, "Database error", 500)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="wrm-ssh-ca.krl"`)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(krl)
	case "install":
		sshCAInstallAPI(w, r, adminID)
	case "test-login":
		if r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		if !requireStepUp(w, r, "ssh_ca_test_login") {
			return
		}
		var in struct {
			ConnID int `json:"conn_id"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ConnID <= 0 {
			jsonError(w, "conn_id is required", 400)
			return
		}
		c, err := loadConnectionRaw(in.ConnID)
		if err != nil {
			jsonError(w, "Connection not found", 404)
			return
		}
		if !isSSHProtocol(c) {
			jsonError(w, "The WRM SSH CA works with SSH and SFTP connections", 400)
			return
		}
		if _, ok := jitRequire(w, r, adminID, c.ID, "ssh_ca"); !ok {
			return
		}
		actor := sshCAActorForUser(adminID, sshCAAuthSessionID(r))
		oldKey := false // the server took the certificate of an old key: it does not know the active one
		actor.signedBy = func(state string) { oldKey = state == sshCAStateTrusted }
		err = sshCATestLogin(in.ConnID, actor)
		if err != nil {
			auditLog(r, adminID, "ssh_ca.test_login_failed", c.Name, map[string]interface{}{
				"conn_id": c.ID, "error": truncateStr(err.Error(), 300)})
			jsonError(w, "WRM CA login failed: "+err.Error(), 502)
			return
		}
		auditLog(r, adminID, "ssh_ca.test_login", c.Name, map[string]interface{}{"conn_id": c.ID, "old_key": oldKey})
		jsonOK(w, map[string]interface{}{"ok": true, "message": "WRM CA login succeeded", "conn_id": c.ID, "old_key": oldKey})
	case "revoke":
		if r.Method != http.MethodPost {
			jsonError(w, "Method not allowed", 405)
			return
		}
		if !requireStepUp(w, r, "ssh_ca_revoke") {
			return
		}
		var in struct {
			CAID   int   `json:"ca_id"`
			Serial int64 `json:"serial"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.CAID <= 0 || in.Serial <= 0 {
			jsonError(w, "ca_id and serial are required", 400)
			return
		}
		k, err := sshCARevokeSerial(in.CAID, in.Serial)
		if err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		auditLog(r, adminID, "ssh_ca.revoke", k.Fingerprint, map[string]interface{}{
			"ca_id": k.ID, "fingerprint": k.Fingerprint, "serial": in.Serial})
		jsonOK(w, map[string]interface{}{"ok": true})
	default:
		jsonError(w, "Not found", 404)
	}
}
