package main

// LDAP / Active Directory sign-in (v12.6.25).
//
//   - The connection is always encrypted: ldaps:// or ldap:// with StartTLS. Certificates
//     are checked against the system store and an optional CA certificate per directory.
//   - WRM searches with a service account and then binds as the user (the password is never
//     stored). Accounts are keyed by the directory's immutable ID (objectGUID, entryUUID…),
//     never by name.
//   - Groups (nested AD groups through LDAP_MATCHING_RULE_IN_CHAIN, otherwise followed level
//     by level) and attributes map to WRM roles and teams with the same rules as OIDC.
//   - A periodic sync checks every linked account: deleted, disabled, locked or expired
//     accounts and accounts that left all mapped groups lose their access at once.
//
// The service account password is encrypted at rest and never sent to the browser.

import (
	"crypto/subtle"
	"crypto/x509"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ldapDirectory struct {
	ID         int        `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"` // ad | ldap
	URL        string     `json:"url"`
	CAPEM      string     `json:"ca_pem"`
	BindDN     string     `json:"bind_dn"`
	bindPW     string     // decrypted service account password
	HasBindPW  bool       `json:"has_bind_password"`
	BaseDN     string     `json:"base_dn"`
	UserFilter string     `json:"user_filter"`
	LoginAttr  string     `json:"login_attr"`
	IDAttr     string     `json:"id_attr"`
	GroupBase  string     `json:"group_base"`
	Nested     bool       `json:"nested"`
	JIT        bool       `json:"jit"`
	Rules      []oidcRule `json:"rules"`
	Enabled    bool       `json:"enabled"`
	CreatedAt  string     `json:"created_at"`
	UpdatedAt  string     `json:"updated_at"`
	LastSyncAt string     `json:"last_sync_at"`
	LastSync   string     `json:"last_sync"`
}

const ldapDirectoryCols = `id, name, kind, url, ca_pem, bind_dn, bind_password, base_dn, user_filter, login_attr, id_attr, group_base, nested, jit, rules, enabled, created_at, updated_at, last_sync_at, last_sync`

// Defaults per directory type. {user} is replaced by the escaped sign-in name.
var ldapKindDefaults = map[string]struct{ Filter, Login, ID string }{
	"ad":   {"(&(objectCategory=person)(objectClass=user)(|(sAMAccountName={user})(userPrincipalName={user})))", "sAMAccountName", "objectGUID"},
	"ldap": {"(&(objectClass=person)(|(uid={user})(mail={user})))", "uid", "entryUUID"},
}

// ldapDialHook lets tests reach a fake server; nil uses the network.
var ldapDialHook func(network, addr string) (net.Conn, error)

func scanLDAPDirectory(sc interface{ Scan(...interface{}) error }) (*ldapDirectory, error) {
	var d ldapDirectory
	var pw, rules string
	var nested, jit, enabled int
	if err := sc.Scan(&d.ID, &d.Name, &d.Kind, &d.URL, &d.CAPEM, &d.BindDN, &pw, &d.BaseDN, &d.UserFilter, &d.LoginAttr, &d.IDAttr, &d.GroupBase,
		&nested, &jit, &rules, &enabled, &d.CreatedAt, &d.UpdatedAt, &d.LastSyncAt, &d.LastSync); err != nil {
		return nil, err
	}
	if pw != "" {
		d.bindPW = decryptValue(pw)
		d.HasBindPW = true
	}
	d.Nested, d.JIT, d.Enabled = nested == 1, jit == 1, enabled == 1
	json.Unmarshal([]byte(rules), &d.Rules)
	if d.Rules == nil {
		d.Rules = []oidcRule{}
	}
	return &d, nil
}

func loadLDAPDirectory(id int) (*ldapDirectory, error) {
	return scanLDAPDirectory(db.QueryRow(`SELECT `+ldapDirectoryCols+` FROM ldap_directories WHERE id=?`, id))
}

func ldapDirectories(enabledOnly bool) ([]*ldapDirectory, error) {
	q := `SELECT ` + ldapDirectoryCols + ` FROM ldap_directories`
	if enabledOnly {
		q += ` WHERE enabled=1`
	}
	var out []*ldapDirectory
	err := eachRow(q+` ORDER BY name`, func(row rowScanner) error {
		d, err := scanLDAPDirectory(row)
		out = append(out, d)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (d *ldapDirectory) filter() string {
	if d.UserFilter != "" {
		return d.UserFilter
	}
	return ldapKindDefaults[d.Kind].Filter
}

func (d *ldapDirectory) loginAttr() string {
	if d.LoginAttr != "" {
		return d.LoginAttr
	}
	return ldapKindDefaults[d.Kind].Login
}

func (d *ldapDirectory) idAttr() string {
	if d.IDAttr != "" {
		return d.IDAttr
	}
	return ldapKindDefaults[d.Kind].ID
}

func (d *ldapDirectory) groupBase() string {
	if d.GroupBase != "" {
		return d.GroupBase
	}
	return d.BaseDN
}

// connect opens a TLS connection and binds the service account.
func (d *ldapDirectory) connect() (*ldapConn, error) {
	c, err := ldapDial(ldapDialOptions{URL: d.URL, CAPEM: d.CAPEM, DialFunc: ldapDialHook})
	if err != nil {
		return nil, err
	}
	if err := c.Bind(d.BindDN, d.bindPW); err != nil {
		c.Close()
		if ldapInvalidCredentials(err) { // never taken for the password of the person who signs in
			return nil, fmt.Errorf("%w: %v", errLDAPServiceAccount, err)
		}
		return nil, fmt.Errorf("service account: %w", err)
	}
	return c, nil
}

// ldapLoginName strips a NetBIOS domain ("EXAMPLE\jdoe" → "jdoe").
func ldapLoginName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, `\`); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func (d *ldapDirectory) userAttrs() []string {
	attrs := []string{d.loginAttr(), d.idAttr(), "displayName", "cn", "mail", "userPrincipalName", "memberOf",
		"userAccountControl", "msDS-User-Account-Control-Computed", "accountExpires", "nsAccountLock", "pwdAccountLockedTime", "loginDisabled"}
	seen := map[string]bool{}
	for _, a := range attrs {
		seen[strings.ToLower(a)] = true
	}
	if d.Kind == "ad" {
		attrs = append(attrs, "primaryGroupID", "objectSid")
	}
	for _, r := range d.Rules {
		if k := strings.ToLower(r.Claim); k != "group" && k != "groups" && !seen[k] {
			seen[k] = true
			attrs = append(attrs, r.Claim)
		}
	}
	return attrs
}

var errLDAPNoUser = errors.New("no such directory user")

var errDirectoryDown = errors.New("the directory cannot be reached")

var errLDAPServiceAccount = errors.New("service account")

var errLDAPManyUsers = errors.New("the name matches more than one directory entry")

// findUser looks a sign-in name up with the user filter (exactly one entry must match).
func (d *ldapDirectory) findUser(c *ldapConn, login string) (*ldapEntry, error) {
	login = ldapLoginName(login)
	if login == "" || len(login) > 256 {
		return nil, errLDAPNoUser
	}
	f := strings.ReplaceAll(d.filter(), "{user}", ldapEscape(login))
	list, err := c.Search(d.BaseDN, ldapScopeSub, f, d.userAttrs(), 2)
	if err != nil {
		return nil, err
	}
	switch len(list) {
	case 0:
		return nil, errLDAPNoUser
	case 1:
		return list[0], nil
	}
	return nil, fmt.Errorf("%q: %w; make the user filter stricter", login, errLDAPManyUsers)
}

// immutableID returns the directory's stable key of an entry ("" when it has none).
func (d *ldapDirectory) immutableID(e *ldapEntry) string {
	attr := d.idAttr()
	v := e.raw(attr)
	if len(v) == 0 {
		return ""
	}
	if strings.EqualFold(attr, "objectGUID") || strings.EqualFold(attr, "msDS-ConsistencyGuid") {
		if len(v) != 16 {
			return ""
		}
		return "guid:" + hex.EncodeToString(v)
	}
	return strings.ToLower(attr) + ":" + string(v)
}

// findByID finds an entry by its immutable key (for the sync and for renamed accounts).
func (d *ldapDirectory) findByID(c *ldapConn, key string) (*ldapEntry, error) {
	var f string
	switch {
	case strings.HasPrefix(key, "guid:"):
		raw, err := hex.DecodeString(strings.TrimPrefix(key, "guid:"))
		if err != nil {
			return nil, err
		}
		f = "(" + d.idAttr() + "=" + ldapEscapeBytes(raw) + ")"
	default:
		i := strings.IndexByte(key, ':')
		if i < 0 {
			return nil, errors.New("bad directory key")
		}
		f = "(" + key[:i] + "=" + ldapEscape(key[i+1:]) + ")"
	}
	list, err := c.Search(d.BaseDN, ldapScopeSub, f, d.userAttrs(), 2)
	if err != nil {
		return nil, err
	}
	if len(list) != 1 {
		return nil, errLDAPNoUser
	}
	return list[0], nil
}

// accountBlocked explains why a directory account may not sign in ("" when it may).
func ldapAccountBlocked(e *ldapEntry) string {
	if e == nil {
		return ""
	}
	if v, err := strconv.ParseInt(e.get("userAccountControl"), 10, 64); err == nil && v&0x2 != 0 {
		return "the account is disabled in the directory"
	}
	if v, err := strconv.ParseInt(e.get("msDS-User-Account-Control-Computed"), 10, 64); err == nil && v&0x10 != 0 {
		return "the account is locked in the directory"
	}
	if v, err := strconv.ParseInt(e.get("accountExpires"), 10, 64); err == nil && v > 0 && v != 0x7FFFFFFFFFFFFFFF {
		// Windows FILETIME: 100 ns since 1601-01-01
		exp := time.Unix((v-116444736000000000)/10000000, 0)
		if time.Now().After(exp) {
			return "the account expired in the directory"
		}
	}
	for _, a := range []string{"nsAccountLock", "loginDisabled"} {
		if strings.EqualFold(e.get(a), "true") {
			return "the account is disabled in the directory"
		}
	}
	if e.get("pwdAccountLockedTime") != "" {
		return "the account is locked in the directory"
	}
	return ""
}

// groups returns the DNs of all groups of a user, nested ones included.
func (d *ldapDirectory) groups(c *ldapConn, e *ldapEntry) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(dn string) bool {
		k := ldapDNKey(dn)
		if dn == "" || seen[k] {
			return false
		}
		seen[k] = true
		out = append(out, dn)
		return true
	}
	if d.Kind == "ad" {
		primary, err := d.primaryGroup(c, e)
		if err != nil {
			return nil, err
		}
		for _, dn := range primary {
			add(dn)
		}
	}
	if d.Kind == "ad" && d.Nested {
		list, err := c.Search(d.groupBase(), ldapScopeSub, "(&(objectClass=group)(member:1.2.840.113556.1.4.1941:="+ldapEscape(e.DN)+"))", []string{"cn"}, 5000)
		if err != nil {
			return nil, err
		}
		for _, g := range list {
			add(g.DN)
		}
		return out, nil
	}
	memberOf := e.all("memberOf")
	var outside []string // these give nothing, but a group they are in may be under the base
	for _, dn := range memberOf {
		if ldapDNUnder(dn, d.GroupBase) {
			add(dn)
		} else {
			outside = append(outside, dn)
		}
	}
	// Outside AD memberOf names only the kinds of groups the server maintains it for, never
	// posixGroup, so the other kinds are searched also when it is there. In AD the service account
	// may not be allowed to read it.
	if d.Kind != "ad" || len(memberOf) == 0 {
		f := "(|(member=" + ldapEscape(e.DN) + ")(uniqueMember=" + ldapEscape(e.DN) + ")"
		if login := e.get(d.loginAttr()); login != "" {
			f += "(memberUid=" + ldapEscape(login) + ")"
		}
		list, err := c.Search(d.groupBase(), ldapScopeSub, f+")", []string{"cn"}, 5000)
		if err != nil {
			return nil, err
		}
		for _, g := range list {
			add(g.DN)
		}
	}
	if !d.Nested {
		return out, nil
	}
	// Follow groups that are members of other groups, level by level.
	frontier := append(outside, out...)
	for depth := 0; depth < 10 && len(frontier) > 0 && len(out) < 5000; depth++ {
		var next []string
		for _, g := range frontier {
			list, err := c.Search(d.groupBase(), ldapScopeSub, "(|(member="+ldapEscape(g)+")(uniqueMember="+ldapEscape(g)+"))", []string{"cn"}, 5000)
			if err != nil {
				return nil, err
			}
			for _, p := range list {
				if add(p.DN) {
					next = append(next, p.DN)
				}
			}
		}
		frontier = next
	}
	return out, nil
}

// primaryGroup is the group that Active Directory names only by its number in the user's entry
// (Domain Users for almost everybody); neither its member nor the user's memberOf shows it. With
// nested groups the ones it is in follow.
func (d *ldapDirectory) primaryGroup(c *ldapConn, e *ldapEntry) ([]string, error) {
	sid := e.raw("objectSid")
	rid, err := strconv.ParseUint(e.get("primaryGroupID"), 10, 32)
	if err != nil || len(sid) < 12 {
		return nil, nil
	}
	sid = binary.LittleEndian.AppendUint32(append([]byte{}, sid[:len(sid)-4]...), uint32(rid))
	if groups, known := c.primary[string(sid)]; known {
		return groups, nil
	}
	list, err := c.Search(d.groupBase(), ldapScopeSub, "(&(objectClass=group)(objectSid="+ldapEscapeBytes(sid)+"))", []string{"cn"}, 2)
	if err != nil {
		return nil, err
	}
	dn := ""
	if len(list) == 0 && d.GroupBase != "" && d.Nested { // it is outside the group base, a group it is in may not be
		if list, err = c.Search(d.BaseDN, ldapScopeSub, "(&(objectClass=group)(objectSid="+ldapEscapeBytes(sid)+"))", []string{"cn"}, 2); err != nil {
			return nil, err
		}
	}
	var out []string
	if len(list) == 1 {
		dn = list[0].DN
		if ldapDNUnder(dn, d.GroupBase) {
			out = append(out, dn)
		}
	}
	if dn != "" && d.Nested {
		if list, err = c.Search(d.groupBase(), ldapScopeSub, "(&(objectClass=group)(member:1.2.840.113556.1.4.1941:="+ldapEscape(dn)+"))", []string{"cn"}, 5000); err != nil {
			return nil, err
		}
		for _, g := range list {
			out = append(out, g.DN)
		}
	}
	if c.primary == nil {
		c.primary = map[string][]string{}
	}
	c.primary[string(sid)] = out
	return out, nil
}

// ldapDNPart reads the DN up to its first separator: the text with its escapes resolved
// (`\,` as AD writes them, `\2C` as OpenLDAP does), and what follows. Spaces around the part and
// around its first "=" do not count. more counts the further values of the part (cn=a+uid=b).
func ldapDNPart(dn string) (name, value, rest string, more int) {
	var b []byte
	end, eq := 0, -1 // end: up to where spaces stay
	i := 0
	for ; i < len(dn) && dn[i] != ','; i++ {
		c, kept := dn[i], dn[i] != ' '
		if c == '\\' && i+1 < len(dn) {
			i++
			c, kept = dn[i], true
			if i+1 < len(dn) {
				if v, err := strconv.ParseUint(dn[i:i+2], 16, 8); err == nil {
					c = byte(v)
					i++
				}
			}
		} else if c == '=' && eq < 0 {
			name, eq = strings.TrimSpace(string(b)), i
			b, end = nil, 0
			continue
		} else if c == '+' {
			more++
		}
		if !kept && len(b) == 0 {
			continue
		}
		if b = append(b, c); kept {
			end = len(b)
		}
	}
	return name, string(b[:end]), dn[min(i+1, len(dn)):], more
}

// ldapRDNValue is the value of the first RDN ("CN=WRM Admins,OU=…" → "WRM Admins").
func ldapRDNValue(dn string) string {
	_, v, _, _ := ldapDNPart(dn)
	return v
}

// ldapDNKey is the same for every way to write one DN.
func ldapDNKey(dn string) string {
	var b strings.Builder
	for dn != "" {
		var name, value string
		var more int
		name, value, dn, more = ldapDNPart(dn)
		fmt.Fprintf(&b, "%d%s=%q,", more, strings.ToLower(name), strings.ToLower(value))
	}
	return b.String()
}

// ldapDNUnder: the entry is base or below it ("" is above everything).
func ldapDNUnder(dn, base string) bool {
	k, b := ldapDNKey(dn), ldapDNKey(base)
	return k == b || b == "" || strings.HasSuffix(k, ","+b)
}

// claims turns an entry and its groups into the claim map the mapping rules read:
// "group" holds every group's DN and name; every other rule claim is an attribute.
func (d *ldapDirectory) claims(e *ldapEntry, groups []string) oidcClaims {
	c := oidcClaims{}
	var g []interface{}
	for _, dn := range groups {
		g = append(g, dn, ldapRDNValue(dn))
		for _, r := range d.Rules { // a rule may write the DN in another way than the server
			if strings.Contains(r.Value, "=") && ldapDNKey(r.Value) == ldapDNKey(dn) {
				g = append(g, r.Value)
			}
		}
	}
	c["group"], c["groups"] = g, g
	for _, r := range d.Rules {
		k := strings.ToLower(r.Claim)
		if k == "group" || k == "groups" {
			continue
		}
		var vals []interface{}
		for _, v := range e.all(r.Claim) {
			vals = append(vals, v)
		}
		c[r.Claim] = vals
	}
	c["dn"] = e.DN
	c["login"] = e.get(d.loginAttr())
	return c
}

func ldapDisplayName(e *ldapEntry) string {
	for _, a := range []string{"displayName", "cn"} {
		if v := e.get(a); v != "" {
			return v
		}
	}
	return ""
}

func ldapEmail(e *ldapEntry) string {
	if v := e.get("mail"); v != "" {
		return v
	}
	return e.get("userPrincipalName")
}

// ─── identities ──────────────────────────────────────

type ldapIdentity struct {
	ID          int
	UserID      int
	DirectoryID int
	Key         string
	DN          string
	Login       string
	LastOKAt    string
	Revoked     bool
}

func loadLDAPIdentity(where string, args ...interface{}) (*ldapIdentity, error) {
	var x ldapIdentity
	var revoked int
	err := db.QueryRow(`SELECT id, user_id, directory_id, object_key, dn, login, last_ok_at, revoked FROM ldap_identities WHERE `+where, args...).
		Scan(&x.ID, &x.UserID, &x.DirectoryID, &x.Key, &x.DN, &x.Login, &x.LastOKAt, &revoked)
	if err != nil {
		return nil, err
	}
	x.Revoked = revoked == 1
	return &x, nil
}

// userLDAPIdentity is the account's link to an enabled directory (nil when it has none).
// With an error WRM does not know how the account signs in.
func userLDAPIdentity(userID int) (*ldapIdentity, error) {
	id, err := loadLDAPIdentity(`user_id=? AND directory_id IN (SELECT id FROM ldap_directories WHERE enabled=1) ORDER BY id LIMIT 1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return id, err
}

func ldapSaveIdentity(tx *allOrNothing, userID int, d *ldapDirectory, key string, e *ldapEntry) int {
	now := nowRFC()
	var id, owner int
	tx.scan(`INSERT INTO ldap_identities (user_id, directory_id, object_key, dn, login, email, display, created_at, last_login_at, last_check_at, last_ok_at, last_error, revoked)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,'',0)
		ON CONFLICT(directory_id, object_key) DO UPDATE SET dn=excluded.dn, login=excluded.login, email=excluded.email, display=excluded.display,
		last_login_at=excluded.last_login_at, last_check_at=excluded.last_check_at, last_ok_at=excluded.last_ok_at, last_error='', revoked=0
		RETURNING id, user_id`,
		[]interface{}{userID, d.ID, key, truncateStr(e.DN, 500), truncateStr(e.get(d.loginAttr()), 200), truncateStr(ldapEmail(e), 200), truncateStr(ldapDisplayName(e), 100), now, now, now, now}, &id, &owner)
	if tx.err == nil && owner != userID {
		tx.err = errIdentityTaken
	}
	return id
}

// ldapUsername picks a free WRM username for a new directory user.
func ldapUsername(d *ldapDirectory, e *ldapEntry, key string) (string, error) {
	return oidcUsername(&oidcProvider{UsernameClaim: "preferred_username"}, oidcClaims{
		"preferred_username": e.get(d.loginAttr()), "email": ldapEmail(e), "name": ldapDisplayName(e), "iss": "ldap", "sub": key,
	})
}

// ─── sign-in ─────────────────────────────────────────

type ldapAuthResult struct {
	User     *userRow
	Identity int
	Status   int    // HTTP status when the sign-in is refused
	Reason   string // audit reason
	Message  string // shown to the user
}

// ldapVerify binds as the directory user and checks that the account may sign in.
// It returns the entry, its key and its groups.
func ldapVerify(d *ldapDirectory, login, password string, byKey string) (*ldapEntry, string, []string, error) {
	c, err := d.connect()
	if err != nil {
		return nil, "", nil, err
	}
	defer c.Close()
	var e *ldapEntry
	if byKey != "" {
		e, err = d.findByID(c, byKey)
	} else {
		e, err = d.findUser(c, login)
	}
	if err != nil {
		return nil, "", nil, err
	}
	key := d.immutableID(e)
	if key == "" {
		return nil, "", nil, fmt.Errorf("the entry has no %s attribute (the immutable ID WRM uses); set the ID attribute of this directory", d.idAttr())
	}
	// The user bind runs on its own connection, so the service account's searches stay theirs.
	uc, err := ldapDial(ldapDialOptions{URL: d.URL, CAPEM: d.CAPEM, DialFunc: ldapDialHook})
	if err != nil {
		return nil, "", nil, err
	}
	err = uc.Bind(e.DN, password)
	uc.Close()
	if err != nil {
		return e, key, nil, err
	}
	// OpenLDAP keeps the time of a lock that ran out until the next good bind: this one.
	if e.get("pwdAccountLockedTime") != "" {
		if e, err = d.findByID(c, key); err != nil {
			return nil, "", nil, err
		}
	}
	groups, err := d.groups(c, e)
	if err != nil {
		return e, key, nil, fmt.Errorf("groups: %w", err)
	}
	return e, key, groups, nil
}

// ldapErrorSummary describes a directory error with fixed text only (no server message,
// no names), for logs and audit entries written during a sign-in.
func ldapErrorSummary(err error) string {
	var le *ldapError
	var ne net.Error
	msg := err.Error()
	switch {
	case errors.As(err, &le):
		switch le.Code {
		case 4, 11:
			return "LDAP error: the server's size limit"
		case 10:
			return "LDAP error: referral to another server"
		case 32:
			return "LDAP error: no such object"
		case 49:
			return "LDAP error: invalid credentials"
		case 50:
			return "LDAP error: insufficient access rights"
		case 51, 52:
			return "LDAP error: server busy or unavailable"
		case 53:
			return "LDAP error: unwilling to perform"
		}
		return "LDAP error"
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.Is(err, errLDAPServiceAccount):
		return "the service account was refused"
	case ldapCertExpired(err):
		return "TLS certificate expired"
	case strings.Contains(msg, "x509") || strings.Contains(msg, "certificate"):
		return "TLS certificate not trusted"
	case strings.Contains(msg, "connection refused"):
		return "connection refused"
	case strings.Contains(msg, "no such host"):
		return "host not found"
	case errors.Is(err, io.EOF) || strings.Contains(msg, "connection reset"):
		return "connection closed by the server"
	}
	return "connection or protocol error"
}

func ldapCertExpired(err error) bool {
	var ce x509.CertificateInvalidError
	return errors.As(err, &ce) && ce.Reason == x509.Expired
}

func ldapInvalidCredentials(err error) bool {
	var le *ldapError
	return errors.As(err, &le) && le.Code == ldapResultInvalidCrd
}

// ldapSignIn handles a password sign-in for a directory account; false: the name has nothing to
// do with a directory. linked is the WRM account of the name (nil when there is none). When the
// database cannot say whether the account belongs to a directory, the sign-in is refused: a
// password it had in WRM before must not count.
func ldapSignIn(r *http.Request, typed, password string, linked *userRow) (*ldapAuthResult, bool) {
	refuse := func(status int, reason, msg string) (*ldapAuthResult, bool) {
		return &ldapAuthResult{Status: status, Reason: reason, Message: msg}, true
	}
	unknown := func(err error) (*ldapAuthResult, bool) {
		logLine("directory sign-in: %v", err)
		return refuse(http.StatusServiceUnavailable, "", databaseDownMessage)
	}
	dirs, err := ldapDirectories(true)
	if err != nil {
		return unknown(err)
	}
	if len(dirs) == 0 {
		return nil, false
	}
	var ident *ldapIdentity
	if linked != nil {
		if ident, err = userLDAPIdentity(linked.ID); err != nil {
			return unknown(err)
		} else if ident == nil {
			return nil, false
		}
		d, err := loadLDAPDirectory(ident.DirectoryID)
		if err != nil {
			return unknown(err)
		}
		dirs = []*ldapDirectory{d}
	}
	var down *ldapAuthResult // the first directory that could not say whether it knows the name
	for _, d := range dirs {
		byKey := ""
		if ident != nil {
			byKey = ident.Key
		}
		e, key, groups, err := ldapVerify(d, typed, password, byKey)
		if errors.Is(err, errLDAPNoUser) && ident == nil {
			continue
		}
		if err != nil {
			if ldapInvalidCredentials(err) {
				var le *ldapError
				errors.As(err, &le)
				why, right := le.adReason()
				if right {
					return refuse(403, why, "Your directory account may not sign in ("+why+").")
				}
				// Only the audit entry says that it was not the password: servers refuse a locked
				// or disabled account the same way.
				return refuse(401, firstNonEmpty(why, ldapAccountBlocked(e), "wrong directory credentials"), "Invalid credentials")
			}
			if errors.Is(err, errLDAPNoUser) {
				// The directory may have given the name to somebody else since, who has an account of
				// their own or gets one. The one of this name stays with the ID it is linked to.
				if res, handled := ldapSignIn(r, typed, password, nil); handled {
					return res, true
				}
				return refuse(401, "directory account not found", "Invalid credentials")
			}
			if errors.Is(err, errLDAPManyUsers) {
				return refuse(403, errLDAPManyUsers.Error(), "Your sign-in name is not unique in the directory "+d.Name+". Use another one, or ask your administrator.")
			}
			// the sign-in error can carry the typed name, so only its kind is logged and audited
			kind := ldapErrorSummary(err)
			log.Printf("LDAP %s: sign-in failed: %s", d.Name, kind)
			res, _ := refuse(502, "directory unreachable: "+kind, "WRM could not reach the directory "+d.Name+". Try again later or ask your administrator.")
			if e == nil && ident == nil { // another directory may know the name
				if down == nil {
					down = res
				}
				continue
			}
			return res, true
		}
		if why := ldapAccountBlocked(e); why != "" {
			return refuse(403, why, "Your directory account may not sign in ("+why+").")
		}
		claims := d.claims(e, groups)
		m := directoryMap(d.Rules, claims)
		hasRules := len(d.Rules) > 0
		existing, idErr := loadLDAPIdentity(`directory_id=? AND object_key=?`, d.ID, key)
		if idErr != nil && !errors.Is(idErr, sql.ErrNoRows) {
			return unknown(idErr) // it may well have an account
		}
		if hasRules && !m.Matched {
			if idErr == nil { // refused in any case; the sync ends it when this fails
				ldapEndIdentity(r, existing, nowRFC(), "no mapping rule matched", "the directory account is no longer in a group that may use WRM")
			}
			return refuse(403, "no mapping rule matched", "Your directory account is not in a group that may use WRM. Ask your administrator.")
		}
		userID, idID := 0, 0
		switch {
		case idErr == nil:
			userID = existing.UserID
		case !d.JIT || !hasRules:
			return refuse(403, "no linked account", "There is no WRM account for your directory account yet. Ask your administrator to create one or to allow automatic accounts.")
		default:
			username, err := ldapUsername(d, e, key)
			if err != nil {
				return unknown(err)
			}
			// The account and its identity together: an account without it would stay behind,
			// and the next sign-in would create another one.
			if err := inTx(func(tx *allOrNothing) {
				userID = directoryCreateUser(tx, username, m.Role, ldapDisplayName(e))
				idID = ldapSaveIdentity(tx, userID, d, key, e)
			}); err != nil {
				logLine("LDAP %s: create an account: %v", d.Name, err)
				return refuse(500, "the account could not be created", "WRM could not create your account. Try again, or ask your administrator.")
			}
			auditLogAs(r, userID, username, "ldap.account_created", username, map[string]string{"directory": d.Name, "role": m.Role, "dn": e.DN})
		}
		u, err := loadUser("id=?", userID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return unknown(err)
		} else if err != nil {
			return refuse(403, "account missing", "Your WRM account no longer exists. Ask your administrator.")
		}
		if u.BreakGlass {
			return refuse(403, "break-glass", "A break-glass account must use its local WRM sign-in.")
		}
		// Without the role and teams the directory gives now nobody is signed in.
		if err := inTx(func(tx *allOrNothing) {
			if hasRules {
				directoryStoreMapping(tx, r, userID, m, "ldap")
			}
			if idID == 0 {
				idID = ldapSaveIdentity(tx, userID, d, key, e)
			}
		}); err != nil {
			return unknown(err)
		}
		if u, err = loadUser("id=?", userID); err != nil {
			return unknown(err)
		}
		return &ldapAuthResult{User: u, Identity: idID}, true
	}
	return down, down != nil
}

// ldapEndIdentity ends the access of a directory account; with an error it still counts.
func ldapEndIdentity(r *http.Request, id *ldapIdentity, now, lastError, reason string) error {
	_, err := endUserAccess(r, id.UserID, 0, reason, func(tx *allOrNothing) {
		tx.Exec(`UPDATE ldap_identities SET revoked=1, last_check_at=?, last_error=? WHERE id=?`, now, truncateStr(lastError, 300), id.ID)
		revokeOffIdentities(tx, id.UserID)
	})
	if err != nil {
		logLine("end the directory access of user %d: %v", id.UserID, err)
	}
	return err
}

// ldapFinishLogin answers a directory password sign-in. g counts the attempt for the WRM account
// of the name, or for the typed name when WRM does not know it.
func ldapFinishLogin(w http.ResponseWriter, r *http.Request, g *guess, typed string, res *ldapAuthResult) {
	if res.Status == http.StatusServiceUnavailable { // not a failed attempt
		jsonError(w, res.Message, res.Status)
		return
	}
	if res.User == nil {
		uid, name := 0, typed
		if g.u != nil {
			uid, name = g.u.ID, g.u.Username
		}
		if res.Status == 401 || res.Reason == errLDAPManyUsers.Error() { // that one is told before the password is checked
			g.wrong("wrong directory password")
		}
		auditLogAs(r, uid, name, "auth.login_failed", "", map[string]string{"method": "ldap", "reason": res.Reason})
		jsonError(w, res.Message, res.Status)
		return
	}
	u := res.User
	if t, ok := parseTS(u.LockedUntil); ok && (g.u == nil || g.u.ID != u.ID) && time.Now().Before(t) {
		// The directory knows the account by another name than WRM, so the lock is seen only now.
		jsonError(w, fmt.Sprintf("Account temporarily locked after repeated failed sign-ins. Try again in %d min or ask an administrator.", int(time.Until(t).Minutes())+1), 429)
		return
	}
	if u.Disabled {
		auditLogAs(r, u.ID, u.Username, "auth.login_failed", "", map[string]string{"method": "ldap", "reason": "account disabled"})
		jsonError(w, "This account is disabled. Contact an administrator.", 403)
		return
	}
	if askSecondStep(w, u) {
		return
	}
	g.right()
	finishLogin(w, r, u, "ldap")
}

// ldapCheckPassword confirms a linked account's directory password (step-up, 2FA changes).
func ldapCheckPassword(ident *ldapIdentity, password string) (bool, error) {
	if ident.Revoked || password == "" {
		return false, nil
	}
	d, err := loadLDAPDirectory(ident.DirectoryID)
	if err != nil {
		return false, err
	}
	e, _, _, err := ldapVerify(d, "", password, ident.Key)
	if err != nil && !ldapInvalidCredentials(err) && !errors.Is(err, errLDAPNoUser) {
		return false, fmt.Errorf("%w (%s): %s", errDirectoryDown, d.Name, ldapErrorSummary(err)) // says nothing about the password
	}
	return err == nil && ldapAccountBlocked(e) == "", nil
}

// userCheckPassword checks the password an account signs in with: the directory's for a
// linked directory account, otherwise the local one. With an error WRM does not know which.
func userCheckPassword(u *userRow, password string) (bool, error) {
	ident, err := userLDAPIdentity(u.ID)
	if err != nil {
		return false, err
	}
	if ident != nil {
		return ldapCheckPassword(ident, password)
	}
	return checkPassword(u.Hash, password), nil
}

// userHasPassword: the account can confirm with a password (local or directory).
func userHasPassword(u *userRow) (bool, error) {
	if !u.SSOOnly {
		return true, nil
	}
	ident, err := userLDAPIdentity(u.ID)
	return ident != nil, err
}

// ─── sync ────────────────────────────────────────────

var ldapSyncMu sync.Mutex

func ldapSyncLoop() {
	for {
		time.Sleep(time.Minute)
		if !isLeader() {
			continue
		}
		every := time.Duration(settingInt("ldap_sync_minutes")) * time.Minute
		dirs, err := ldapDirectories(false)
		if err != nil {
			logLine("directory sync: %v", err) // again in a minute
		}
		for _, d := range dirs {
			if !d.Enabled {
				ldapEndOff(nil, d) // what saveLDAPDirectory could not end, and sign-ins that were on their way
				continue
			}
			if t, ok := parseTS(d.LastSyncAt); ok && time.Since(t) < every || !isLeader() {
				continue
			}
			ldapSync(nil, d)
		}
	}
}

// ldapEndOff ends the access of everybody who signs in only through a directory that is turned
// off: no sync would notice any more that it ended there. They sign in again when it is on. Who
// can also sign in through a directory or provider that is on keeps the access; it is checked there.
// With an error some still have access, and ldapSyncLoop repeats it.
func ldapEndOff(r *http.Request, d *ldapDirectory) error {
	ids, err := readIDs(db, `SELECT i.id FROM ldap_identities i JOIN users u ON u.id=i.user_id WHERE i.directory_id=? AND i.revoked=0 AND NOT `+localSignInSQL+`
		AND NOT `+enabledOIDCSQL+` AND NOT `+enabledLDAPSQL, d.ID, localLoginPolicy())
	if err != nil {
		logLine("LDAP %s: read the accounts of a directory that is off: %v", d.Name, err)
		return err
	}
	var failed error
	for _, iid := range ids {
		id, err := loadLDAPIdentity(`id=?`, iid)
		if err == nil {
			err = ldapEndIdentity(r, id, nowRFC(), "the directory is turned off", "the directory you sign in through was turned off")
		}
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			failed = err
			continue
		}
		username := usernameOf(id.UserID)
		auditLogAs(r, id.UserID, username, "ldap.access_ended", username, map[string]string{"directory": d.Name, "reason": "the directory is turned off"})
	}
	return failed
}

type ldapSyncReport struct {
	Checked int      `json:"checked"`
	Ended   []string `json:"ended"`
	Updated int      `json:"updated"`
	Error   string   `json:"error,omitempty"`
}

// ldapSync checks every account linked to a directory.
func ldapSync(r *http.Request, d *ldapDirectory) ldapSyncReport {
	ldapSyncMu.Lock()
	defer ldapSyncMu.Unlock()
	rep := ldapSyncReport{Ended: []string{}}
	ids, err := readIDs(db, `SELECT id FROM ldap_identities WHERE directory_id=? AND revoked=0`, d.ID)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	now := nowRFC()
	var failed error // a read or write of the database; the sync then runs again within a minute
	finish := func() ldapSyncReport {
		synced := now
		if failed != nil {
			logLine("LDAP %s: sync: %v", d.Name, failed)
			rep.Error, synced = nonEmpty(rep.Error, "the database did not answer; not every account was checked"), d.LastSyncAt
		}
		summary := fmt.Sprintf("%d checked, %d ended", rep.Checked, len(rep.Ended))
		if rep.Error != "" {
			summary = "error: " + truncateStr(rep.Error, 250)
		}
		db.Exec(`UPDATE ldap_directories SET last_sync_at=?, last_sync=? WHERE id=?`, synced, summary, d.ID)
		return rep
	}
	note := func(err error) {
		if err != nil && !errors.Is(err, sql.ErrNoRows) && failed == nil {
			failed = err
		}
	}
	end := func(id *ldapIdentity, reason string) {
		if err := ldapEndIdentity(r, id, now, reason, "your directory account may no longer use WRM ("+reason+")"); err != nil {
			note(err)
			return
		}
		username := usernameOf(id.UserID)
		auditLogAs(r, id.UserID, username, "ldap.access_ended", username, map[string]string{"directory": d.Name, "reason": reason})
		rep.Ended = append(rep.Ended, username)
	}
	// unverified: the directory did not say whether the account still counts.
	grace := time.Duration(settingInt("oidc_unverified_hours")) * time.Hour
	unverified := func(id *ldapIdentity, why string) {
		db.Exec(`UPDATE ldap_identities SET last_check_at=?, last_error=? WHERE id=?`, now, truncateStr(why, 300), id.ID)
		if t, ok := parseTS(id.LastOKAt); !ok || time.Since(t) > grace {
			open, err := userHasSessions(id.UserID)
			note(err)
			if open {
				end(id, "not verified with the directory for longer than oidc_unverified_hours")
			}
		}
	}
	if len(ids) == 0 {
		return finish()
	}
	c, err := d.connect()
	if err != nil {
		rep.Error = err.Error()
		for _, iid := range ids {
			id, err := loadLDAPIdentity(`id=?`, iid)
			if err != nil {
				note(err)
				continue
			}
			unverified(id, rep.Error)
		}
		return finish()
	}
	defer func() { c.Close() }()
	// A connection that is gone or hangs is not asked again. The next account gets a new one, so
	// that one slow answer does not keep all others signed in; after three in a row nobody does.
	var broken error
	lost := 0
	failedCheck := func(id *ldapIdentity, err error) {
		var le *ldapError
		if !errors.As(err, &le) && broken == nil {
			if lost++; lost == 3 {
				broken = err
			} else if again, cerr := d.connect(); cerr != nil {
				broken = err
			} else {
				c.Close()
				c = again
			}
		}
		rep.Error = nonEmpty(rep.Error, "not every account could be checked: "+err.Error())
		unverified(id, err.Error())
	}
	for _, iid := range ids {
		id, err := loadLDAPIdentity(`id=?`, iid)
		if err != nil {
			note(err)
			continue
		}
		if broken != nil {
			failedCheck(id, broken)
			continue
		}
		rep.Checked++
		e, err := d.findByID(c, id.Key)
		if errors.Is(err, errLDAPNoUser) {
			lost = 0
			end(id, "the account no longer exists in the directory")
			continue
		}
		if err != nil {
			failedCheck(id, err)
			continue
		}
		if why := ldapAccountBlocked(e); why != "" {
			end(id, why)
			continue
		}
		if len(d.Rules) > 0 {
			groups, err := d.groups(c, e)
			if err != nil {
				failedCheck(id, err)
				continue
			}
			m := directoryMap(d.Rules, d.claims(e, groups))
			if !m.Matched {
				end(id, "the account is no longer in a group that may use WRM")
				continue
			}
			if err := directoryApplyMapping(r, id.UserID, m, "ldap"); err != nil {
				note(err)
				continue
			}
		}
		db.Exec(`UPDATE ldap_identities SET dn=?, login=?, email=?, display=?, last_check_at=?, last_ok_at=?, last_error='' WHERE id=?`,
			truncateStr(e.DN, 500), truncateStr(e.get(d.loginAttr()), 200), truncateStr(ldapEmail(e), 200), truncateStr(ldapDisplayName(e), 100), now, now, id.ID)
		rep.Updated++
		lost = 0
	}
	return finish()
}

func userHasSessions(userID int) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE user_id=?`, userID).Scan(&n)
	return n > 0, err
}

// ─── admin API ───────────────────────────────────────

func ldapDirectoryJSON(d *ldapDirectory) map[string]interface{} {
	var linked int
	db.QueryRow(`SELECT COUNT(*) FROM ldap_identities WHERE directory_id=?`, d.ID).Scan(&linked)
	def := ldapKindDefaults[d.Kind]
	return map[string]interface{}{
		"id": d.ID, "name": d.Name, "kind": d.Kind, "url": d.URL, "ca_pem": d.CAPEM, "bind_dn": d.BindDN, "has_bind_password": d.HasBindPW,
		"base_dn": d.BaseDN, "user_filter": d.UserFilter, "login_attr": d.LoginAttr, "id_attr": d.IDAttr, "group_base": d.GroupBase,
		"nested": d.Nested, "jit": d.JIT, "rules": d.Rules, "enabled": d.Enabled, "linked_users": linked,
		"default_filter": def.Filter, "default_login_attr": def.Login, "default_id_attr": def.ID,
		"created_at": d.CreatedAt, "updated_at": d.UpdatedAt, "last_sync_at": d.LastSyncAt, "last_sync": d.LastSync,
	}
}

type ldapDirectoryInput struct {
	Name          *string     `json:"name"`
	Kind          *string     `json:"kind"`
	URL           *string     `json:"url"`
	CAPEM         *string     `json:"ca_pem"`
	BindDN        *string     `json:"bind_dn"`
	BindPassword  *string     `json:"bind_password"` // "" keeps the stored one
	BaseDN        *string     `json:"base_dn"`
	UserFilter    *string     `json:"user_filter"`
	LoginAttr     *string     `json:"login_attr"`
	IDAttr        *string     `json:"id_attr"`
	GroupBase     *string     `json:"group_base"`
	Nested        *bool       `json:"nested"`
	JIT           *bool       `json:"jit"`
	Rules         *[]oidcRule `json:"rules"`
	Enabled       *bool       `json:"enabled"`
	Directory     int         `json:"directory"` // check: use the stored password of this directory
	TestLogin     string      `json:"username"`
	TestPassword  string      `json:"password"`
	ClearBindPass bool        `json:"clear_bind_password"`
}

func (in *ldapDirectoryInput) apply(d *ldapDirectory) error {
	oldURL, hadPW := d.URL, d.bindPW != ""
	set := func(dst *string, v *string, max int) {
		if v != nil {
			*dst = truncateStr(strings.TrimSpace(*v), max)
		}
	}
	set(&d.Name, in.Name, 60)
	set(&d.Kind, in.Kind, 10)
	set(&d.URL, in.URL, 300)
	if in.CAPEM != nil {
		d.CAPEM = truncateStr(strings.TrimSpace(*in.CAPEM), 64<<10)
	}
	set(&d.BindDN, in.BindDN, 500)
	set(&d.BaseDN, in.BaseDN, 500)
	set(&d.UserFilter, in.UserFilter, 1000)
	set(&d.LoginAttr, in.LoginAttr, 60)
	set(&d.IDAttr, in.IDAttr, 60)
	set(&d.GroupBase, in.GroupBase, 500)
	if in.BindPassword != nil && *in.BindPassword != "" {
		d.bindPW = *in.BindPassword
	}
	if in.ClearBindPass {
		d.bindPW = ""
	}
	if in.Nested != nil {
		d.Nested = *in.Nested
	}
	if in.JIT != nil {
		d.JIT = *in.JIT
	}
	if in.Enabled != nil {
		d.Enabled = *in.Enabled
	}
	if in.Rules != nil {
		rules, err := validateOIDCRules(*in.Rules)
		if err != nil {
			return err
		}
		d.Rules = rules
	}
	// The stored service password only goes to the server it was entered for: a changed
	// address needs the password again.
	if hadPW && d.ID > 0 && !ldapSameServer(oldURL, d.URL) && (in.BindPassword == nil || *in.BindPassword == "") {
		return errors.New("enter the service account password again when you change the server address")
	}
	if d.Kind != "ad" && d.Kind != "ldap" {
		return errors.New("choose the directory type: Active Directory (ad) or another LDAP server (ldap)")
	}
	if _, _, _, err := ldapParseURL(d.URL); err != nil {
		return err
	}
	if d.UserFilter != "" {
		if !strings.Contains(d.UserFilter, "{user}") {
			return errors.New("the user filter must contain {user} where the sign-in name goes")
		}
		if _, err := ldapCompileFilter(strings.ReplaceAll(d.UserFilter, "{user}", "x")); err != nil {
			return fmt.Errorf("user filter: %w", err)
		}
	}
	for _, a := range []string{d.LoginAttr, d.IDAttr} {
		if a != "" && !ldapAttrName(a) {
			return fmt.Errorf("%q is not an attribute name", a)
		}
	}
	return nil
}

func ldapSameServer(a, b string) bool {
	ha, pa, ta, err1 := ldapParseURL(a)
	hb, pb, tb, err2 := ldapParseURL(b)
	return err1 == nil && err2 == nil && strings.EqualFold(ha, hb) && pa == pb && ta == tb
}

func ldapAttrName(s string) bool {
	if s == "" || len(s) > 60 {
		return false
	}
	for i, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && (c >= '0' && c <= '9' || c == '-' || c == ';')) {
			return false
		}
	}
	return true
}

// GET    /api/admin/ldap                  directories and linked accounts
// POST   /api/admin/ldap                  create a directory
// PUT    /api/admin/ldap/{id}             change a directory
// DELETE /api/admin/ldap/{id}             remove a directory and its links
// POST   /api/admin/ldap/check            step-by-step connection test (unsaved values allowed)
// POST   /api/admin/ldap/{id}/test        {username, password} what WRM would do (creates nothing)
// POST   /api/admin/ldap/{id}/sync        check every linked account now
// DELETE /api/admin/ldap/identities/{id}  unlink one account
func apiAdminLDAPHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/ldap"), "/")
	parts := strings.Split(rest, "/")
	decode := func() (*ldapDirectoryInput, bool) {
		var in ldapDirectoryInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			jsonError(w, "Bad JSON", 400)
			return nil, false
		}
		return &in, true
	}
	switch {
	case rest == "" && r.Method == http.MethodGet:
		list := []map[string]interface{}{}
		dirs, err := ldapDirectories(false)
		if err != nil {
			databaseDown(w, "list the directories", err)
			return
		}
		for _, d := range dirs {
			list = append(list, ldapDirectoryJSON(d))
		}
		jsonOK(w, map[string]interface{}{"directories": list, "identities": ldapIdentityList(0), "sync_minutes": settingInt("ldap_sync_minutes")})
	case rest == "check" && r.Method == http.MethodPost:
		in, ok := decode()
		if !ok {
			return
		}
		d := &ldapDirectory{Kind: "ad", Nested: true}
		if in.Directory > 0 {
			stored, err := loadLDAPDirectory(in.Directory)
			if err != nil {
				jsonError(w, "Not found", 404)
				return
			}
			d = stored
		}
		if err := in.apply(d); err != nil {
			jsonOK(w, map[string]interface{}{"ok": false, "steps": []oidcCheckStep{{Step: "settings", OK: false, Detail: err.Error()}}})
			return
		}
		jsonOK(w, ldapCheck(d, in.TestLogin))
	case rest == "" && r.Method == http.MethodPost:
		if !requireStepUp(w, r, "ldap.directory") {
			return
		}
		in, ok := decode()
		if !ok {
			return
		}
		saveLDAPDirectory(w, r, adminID, &ldapDirectory{Kind: "ad", Nested: true, JIT: true, Rules: []oidcRule{}}, in)
	case len(parts) == 2 && parts[0] == "identities" && r.Method == http.MethodDelete:
		if !requireStepUp(w, r, "ldap.unlink") {
			return
		}
		id, err := loadLDAPIdentity(`id=?`, atoiOr(parts[1], 0))
		if err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		if err := ldapUnlink(r, adminID, id); errors.Is(err, errLastAdmin) {
			noAdminLeft(w)
			return
		} else if err != nil {
			unchanged(w, "unlink a directory account", err)
			return
		}
		jsonOK(w, map[string]bool{"ok": true})
	case len(parts) == 2 && parts[1] == "test" && r.Method == http.MethodPost:
		d, err := loadLDAPDirectory(atoiOr(parts[0], 0))
		if err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		in, ok := decode()
		if !ok {
			return
		}
		if in.Rules != nil {
			rules, err := validateOIDCRules(*in.Rules)
			if err != nil {
				jsonError(w, err.Error(), 400)
				return
			}
			d.Rules = rules
		}
		jsonOK(w, ldapTestUser(r, adminID, d, in.TestLogin, in.TestPassword))
	case len(parts) == 2 && parts[1] == "sync" && r.Method == http.MethodPost:
		d, err := loadLDAPDirectory(atoiOr(parts[0], 0))
		if err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		rep := ldapSync(r, d)
		auditLog(r, adminID, "ldap.synced", d.Name, map[string]interface{}{"checked": rep.Checked, "ended": len(rep.Ended), "failed": rep.Error != ""})
		jsonOK(w, rep)
	case len(parts) == 1 && rest != "" && r.Method == http.MethodPut:
		if !requireStepUp(w, r, "ldap.directory") {
			return
		}
		d, err := loadLDAPDirectory(atoiOr(parts[0], 0))
		if err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		in, ok := decode()
		if !ok {
			return
		}
		saveLDAPDirectory(w, r, adminID, d, in)
	case len(parts) == 1 && rest != "" && r.Method == http.MethodDelete:
		if !requireStepUp(w, r, "ldap.directory") {
			return
		}
		d, err := loadLDAPDirectory(atoiOr(parts[0], 0))
		if err != nil {
			answerNotFound(w, "Not found", err)
			return
		}
		// Off first: nobody signs in through it while its accounts are unlinked.
		if err := inTx(func(tx *allOrNothing) {
			tx.keepsAdmin(func() { tx.Exec(`UPDATE ldap_directories SET enabled=0 WHERE id=?`, d.ID) })
		}); errors.Is(err, errLastAdmin) {
			noAdminLeft(w)
			return
		} else if err != nil {
			unchanged(w, "delete a directory", err)
			return
		}
		ids, err := readIDs(db, `SELECT id FROM ldap_identities WHERE directory_id=?`, d.ID)
		for _, iid := range ids {
			var id *ldapIdentity
			if id, err = loadLDAPIdentity(`id=?`, iid); err == nil {
				err = ldapUnlink(r, adminID, id)
			}
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			} else if err != nil {
				break
			}
		}
		if err == nil {
			_, err = db.Exec(`DELETE FROM ldap_directories WHERE id=?`, d.ID)
		}
		if err != nil {
			notStored(w, "delete a directory", "The directory is turned off but was not removed; some of its accounts may be unlinked.", err)
			return
		}
		auditLog(r, adminID, "ldap.directory_deleted", d.Name, nil)
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Not found", 404)
	}
}

func saveLDAPDirectory(w http.ResponseWriter, r *http.Request, adminID int, d *ldapDirectory, in *ldapDirectoryInput) {
	oldPW := d.bindPW
	if err := in.apply(d); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	if d.Name == "" {
		jsonError(w, "Enter a name", 400)
		return
	}
	if d.BaseDN == "" {
		jsonError(w, "Enter the base DN (where WRM searches for users)", 400)
		return
	}
	if d.Enabled {
		if d.BindDN == "" || d.bindPW == "" {
			jsonError(w, "Enter the service account (bind DN and password) before turning the directory on", 400)
			return
		}
		c, err := d.connect()
		if err != nil {
			jsonError(w, "WRM cannot sign in to the directory with the service account, so it stays off: "+err.Error(), 400)
			return
		}
		c.Close()
	}
	enc := ""
	if d.bindPW != "" {
		enc = encryptValue(d.bindPW)
	}
	rules, _ := json.Marshal(d.Rules)
	now := nowRFC()
	if d.ID == 0 {
		err := inTx(func(tx *allOrNothing) {
			tx.keepsAdmin(func() {
				d.ID = tx.insert(`INSERT INTO ldap_directories (name, kind, url, ca_pem, bind_dn, bind_password, base_dn, user_filter, login_attr, id_attr, group_base, nested, jit, rules, enabled, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, d.Name, d.Kind, d.URL, d.CAPEM, d.BindDN, enc, d.BaseDN, d.UserFilter, d.LoginAttr, d.IDAttr, d.GroupBase,
					boolToInt(d.Nested), boolToInt(d.JIT), string(rules), boolToInt(d.Enabled), now, now)
			})
		})
		if errors.Is(err, errLastAdmin) {
			noAdminLeft(w)
			return
		}
		if err != nil {
			jsonError(w, "A directory with this name already exists", 400)
			return
		}
		auditLog(r, adminID, "ldap.directory_created", d.Name, map[string]interface{}{"url": d.URL, "enabled": d.Enabled, "rules": len(d.Rules)})
	} else {
		if err := inTx(func(tx *allOrNothing) {
			tx.keepsAdmin(func() {
				tx.Exec(`UPDATE ldap_directories SET name=?, kind=?, url=?, ca_pem=?, bind_dn=?, bind_password=?, base_dn=?, user_filter=?, login_attr=?, id_attr=?, group_base=?, nested=?, jit=?, rules=?, enabled=?, updated_at=? WHERE id=?`,
					d.Name, d.Kind, d.URL, d.CAPEM, d.BindDN, enc, d.BaseDN, d.UserFilter, d.LoginAttr, d.IDAttr, d.GroupBase, boolToInt(d.Nested), boolToInt(d.JIT), string(rules), boolToInt(d.Enabled), now, d.ID)
			})
		}); errors.Is(err, errLastAdmin) {
			noAdminLeft(w)
			return
		} else if err != nil {
			jsonError(w, "A directory with this name already exists", 400)
			return
		}
		auditLog(r, adminID, "ldap.directory_updated", d.Name, map[string]interface{}{"url": d.URL, "enabled": d.Enabled, "rules": len(d.Rules),
			"cred_changed": subtle.ConstantTimeCompare([]byte(oldPW), []byte(d.bindPW)) != 1})
		if !d.Enabled {
			if err := ldapEndOff(r, d); err != nil {
				notStored(w, "end the access through a directory", "The directory is off, but some of its accounts still have access; WRM ends it within minutes.", err)
				return
			}
		}
	}
	saved, _ := loadLDAPDirectory(d.ID)
	if saved == nil {
		jsonError(w, "Server error", 500)
		return
	}
	jsonOK(w, ldapDirectoryJSON(saved))
}

// ldapUnlink removes a directory link and ends the account's access through it, unless the person
// can sign in through another directory. The last administrator who can sign in keeps the link.
func ldapUnlink(r *http.Request, adminID int, id *ldapIdentity) error {
	u, err := loadUser("id=?", id.UserID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	other, err := otherIdentity(id.UserID, 0, id.ID, "")
	if err != nil {
		return err
	}
	local, err := signsInLocally(db, id.UserID, id.ID)
	if err != nil {
		return err
	}
	ends := u != nil && !local && !other
	unlink := func(tx *allOrNothing) {
		tx.keepsAdmin(func() { tx.Exec(`DELETE FROM ldap_identities WHERE id=?`, id.ID) })
		if ends {
			revokeOffIdentities(tx, id.UserID)
		}
	}
	if ends {
		_, err = endUserAccess(r, id.UserID, adminID, "your directory sign-in was removed", unlink)
	} else {
		err = inTx(unlink)
	}
	if err != nil {
		return err
	}
	auditLog(r, adminID, "ldap.identity_unlinked", usernameOf(id.UserID), map[string]string{"dn": id.DN})
	return nil
}

// localPasswordOnly makes the local password the way to sign in again: a linked account
// signs in with the directory's password whatever WRM stores.
func localPasswordOnly(tx *allOrNothing, userID int) {
	tx.Exec(`UPDATE users SET sso_only=0 WHERE id=?`, userID)
	tx.Exec(`DELETE FROM ldap_identities WHERE user_id=?`, userID)
}

func ldapIdentityList(userID int) []map[string]interface{} {
	q := `SELECT i.id, i.user_id, COALESCE(u.username,''), i.directory_id, COALESCE(d.name,''), i.dn, i.login, i.email, i.display,
		i.last_login_at, i.last_check_at, i.last_ok_at, i.last_error, i.revoked FROM ldap_identities i
		LEFT JOIN users u ON u.id=i.user_id LEFT JOIN ldap_directories d ON d.id=i.directory_id`
	args := []interface{}{}
	if userID > 0 {
		q += ` WHERE i.user_id=?`
		args = append(args, userID)
	}
	out := []map[string]interface{}{}
	rows, err := db.Query(q+` ORDER BY COALESCE(u.username,'')`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, uid, did, revoked int
		var username, dname, dn, login, email, display, lastLogin, lastCheck, lastOK, lastErr string
		if rows.Scan(&id, &uid, &username, &did, &dname, &dn, &login, &email, &display, &lastLogin, &lastCheck, &lastOK, &lastErr, &revoked) != nil {
			continue
		}
		out = append(out, map[string]interface{}{
			"id": id, "user_id": uid, "username": username, "directory_id": did, "directory": dname, "dn": dn, "login": login, "email": email,
			"display": display, "last_login_at": lastLogin, "last_check_at": lastCheck, "last_ok_at": lastOK, "last_error": lastErr, "revoked": revoked == 1,
		})
	}
	return out
}

// ldapCheck tests a directory without a user password: address, TLS, service account,
// base DN, user filter and groups. With a sign-in name it also looks that user up.
func ldapCheck(d *ldapDirectory, login string) map[string]interface{} {
	steps := []oidcCheckStep{}
	add := func(step string, ok bool, detail, fix string) {
		steps = append(steps, oidcCheckStep{step, ok, detail, fix})
	}
	done := func() map[string]interface{} {
		ok := true
		for _, s := range steps {
			ok = ok && s.OK
		}
		return map[string]interface{}{"ok": ok, "steps": steps}
	}
	host, port, implicitTLS, _ := ldapParseURL(d.URL)
	mode := "StartTLS"
	if implicitTLS {
		mode = "LDAPS"
	}
	add("address", true, fmt.Sprintf("%s port %s, %s.", host, port, mode), "")
	c, err := ldapDial(ldapDialOptions{URL: d.URL, CAPEM: d.CAPEM, DialFunc: ldapDialHook})
	if err != nil {
		fix := "WRM must reach " + net.JoinHostPort(host, port) + " (DNS, firewall, the directory's LDAPS/StartTLS settings)."
		if strings.Contains(err.Error(), "x509") || strings.Contains(err.Error(), "certificate") {
			fix = "The directory's certificate is not trusted or does not name " + host + ". Paste the issuing CA certificate (PEM) and use the host name the certificate is issued to."
		}
		if ldapCertExpired(err) {
			fix = "Renew the certificate on the directory server; WRM has no setting to accept an expired one. When it is not expired, check the clock of the WRM server."
		}
		add("connect", false, err.Error(), fix)
		return done()
	}
	detail := "Encrypted connection."
	if c.TLS != nil && len(c.TLS.PeerCertificates) > 0 {
		cert := c.TLS.PeerCertificates[0]
		detail = fmt.Sprintf("Encrypted connection (TLS %s), certificate %s, valid until %s.", tlsVersionName(c.TLS.Version), cert.Subject.CommonName, cert.NotAfter.Format("2006-01-02"))
	}
	add("tls", true, detail, "")
	if d.BindDN == "" || d.bindPW == "" {
		c.Close()
		add("service", false, "No service account.", "Enter the DN and password of a read-only account that may search users and groups.")
		return done()
	}
	if err := c.Bind(d.BindDN, d.bindPW); err != nil {
		c.Close()
		add("service", false, err.Error(), "Check the service account's DN (for AD also user@domain works) and password, and that it is not locked or expired.")
		return done()
	}
	add("service", true, "Signed in as "+d.BindDN+".", "")
	defer c.Close()
	if _, err := c.Search(d.BaseDN, ldapScopeBase, "(objectClass=*)", []string{"objectClass"}, 1); err != nil {
		add("base", false, err.Error(), "The base DN must exist and be readable by the service account, for example DC=example,DC=com.")
		return done()
	}
	add("base", true, "Base DN "+d.BaseDN+" is readable.", "")
	sample := strings.ReplaceAll(d.filter(), "{user}", "*")
	users, err := c.Search(d.BaseDN, ldapScopeSub, sample, []string{d.loginAttr()}, 5)
	switch {
	case err != nil:
		add("users", false, err.Error(), "Check the user filter.")
	case len(users) == 0:
		add("users", false, "The user filter finds no users under the base DN.", "Check the base DN and the user filter.")
	default:
		var names []string
		for _, u := range users {
			names = append(names, u.get(d.loginAttr()))
		}
		add("users", true, "Found users, for example: "+strings.Join(names, ", ")+".", "")
	}
	if login != "" {
		e, err := d.findUser(c, login)
		if err != nil {
			add("user", false, err.Error(), "Check the sign-in name and the user filter.")
			return done()
		}
		key := d.immutableID(e)
		if key == "" {
			add("user", false, "Found "+e.DN+" but it has no "+d.idAttr()+".", "Set the ID attribute (objectGUID for AD, entryUUID for OpenLDAP, nsUniqueId for 389 DS, ipaUniqueID for FreeIPA).")
			return done()
		}
		add("user", true, "Found "+e.DN+" (immutable ID "+key+").", "")
		groups, err := d.groups(c, e)
		if err != nil {
			add("groups", false, err.Error(), "The service account must be able to read group memberships.")
			return done()
		}
		var names []string
		for _, g := range groups {
			names = append(names, ldapRDNValue(g))
		}
		add("groups", true, fmt.Sprintf("%d group(s): %s", len(groups), truncateStr(strings.Join(names, ", "), 500)), "")
	}
	return done()
}

// ldapTestUser shows what a sign-in would do for one user; it creates nothing.
func ldapTestUser(r *http.Request, adminID int, d *ldapDirectory, login, password string) map[string]interface{} {
	auditLog(r, adminID, "ldap.test_sign_in", d.Name, map[string]string{"login": truncateStr(login, 100)})
	out := map[string]interface{}{"ok": false}
	e, key, groups, err := ldapVerify(d, login, password, "")
	if err != nil {
		msg := err.Error()
		if ldapInvalidCredentials(err) {
			msg = "The directory refused the password."
			var le *ldapError
			errors.As(err, &le)
			if why, right := le.adReason(); right {
				msg = "The password is right, but the directory refuses the sign-in: " + why + "."
			} else if why = firstNonEmpty(why, ldapAccountBlocked(e)); why != "" {
				msg += " It refuses every password now: " + why + "."
			}
		} else if errors.Is(err, errLDAPNoUser) {
			msg = "The user filter finds no such user."
		}
		out["error"] = msg
		return out
	}
	claims := d.claims(e, groups)
	m := directoryMap(d.Rules, claims)
	var gnames []string
	for _, g := range groups {
		gnames = append(gnames, ldapRDNValue(g))
	}
	attrs := map[string]interface{}{}
	for k, v := range e.Attrs {
		if k == "objectguid" || k == "objectsid" || k == "msds-consistencyguid" {
			continue
		}
		var vals []string
		for _, x := range v {
			vals = append(vals, truncateStr(string(x), 300))
		}
		attrs[k] = vals
	}
	var linkedUser string
	if id, err := loadLDAPIdentity(`directory_id=? AND object_key=?`, d.ID, key); err == nil {
		linkedUser = usernameOf(id.UserID)
	}
	out["ok"] = true
	out["dn"], out["key"], out["groups"], out["group_dns"], out["attributes"] = e.DN, key, gnames, groups, attrs
	out["blocked"], out["mapping"], out["linked_user"] = ldapAccountBlocked(e), m, linkedUser
	return out
}

func tlsVersionName(v uint16) string {
	switch v {
	case 0x0304:
		return "1.3"
	case 0x0303:
		return "1.2"
	}
	return "0x" + strconv.FormatUint(uint64(v), 16)
}

// ─── self-service link ───────────────────────────────

// POST /api/me/ldap {directory, username, password}  link the signed-in account
// DELETE /api/me/ldap/{id}                           unlink (accounts with a local password only)
func apiMeLDAPHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/me/ldap"), "/")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		dirs := []map[string]interface{}{}
		enabled, err := ldapDirectories(true)
		if err != nil {
			databaseDown(w, "list the directories", err)
			return
		}
		for _, d := range enabled {
			dirs = append(dirs, map[string]interface{}{"id": d.ID, "name": d.Name})
		}
		jsonOK(w, map[string]interface{}{"identities": ldapIdentityList(userID), "directories": dirs})
	case rest == "" && r.Method == http.MethodPost:
		var in struct {
			Directory int    `json:"directory"`
			Username  string `json:"username"`
			Password  string `json:"password"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		u, err := loadUser("id=?", userID)
		if err != nil {
			databaseDown(w, "read the signed-in account", err)
			return
		}
		if u.BreakGlass {
			jsonError(w, "A break-glass account stays local; it cannot be linked to a directory account", 400)
			return
		}
		d, err := loadLDAPDirectory(in.Directory)
		if err != nil || !d.Enabled {
			answerNotFound(w, "Unknown or disabled directory", err)
			return
		}
		if _, err := loadLDAPIdentity(`user_id=? AND directory_id=?`, userID, d.ID); err == nil {
			jsonError(w, "Your account is already linked to this directory; unlink it first", 400)
			return
		} else if !errors.Is(err, sql.ErrNoRows) {
			databaseDown(w, "read a directory identity", err)
			return
		}
		// Linking adds a way to sign in, so a stolen session must not be enough.
		if !requireStepUpAlways(w, r, "ldap.link") {
			return
		}
		g, refused := startGuess(r, in.Username, nil)
		if refused != "" {
			jsonError(w, refused, 429)
			return
		}
		defer g.end()
		e, key, groups, err := ldapVerify(d, in.Username, in.Password, "")
		if err != nil {
			if ldapInvalidCredentials(err) || errors.Is(err, errLDAPNoUser) {
				g.wrong("directory link")
				jsonError(w, "The directory did not accept this name and password", 403)
				return
			}
			jsonError(w, "WRM could not check the directory: "+err.Error(), 502)
			return
		}
		if why := ldapAccountBlocked(e); why != "" {
			jsonError(w, "This directory account may not sign in: "+why, 403)
			return
		}
		if other, err := loadLDAPIdentity(`directory_id=? AND object_key=?`, d.ID, key); err == nil && other.UserID != userID {
			jsonError(w, "This directory account is already linked to another WRM account ("+usernameOf(other.UserID)+")", 409)
			return
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			databaseDown(w, "read a directory identity", err)
			return
		}
		g.right()
		// From now on the directory decides about this account. What it would refuse or take away
		// at the next sign-in is said now, while the account can still sign in without it.
		if len(d.Rules) > 0 {
			switch m := directoryMap(d.Rules, d.claims(e, groups)); {
			case !m.Matched:
				auditLog(r, userID, "ldap.link_refused", d.Name, map[string]string{"dn": e.DN, "reason": "no mapping rule matched"})
				jsonError(w, "Your account was not linked: this directory account is not in a group that may use WRM, so you could not sign in any more. Ask an administrator to add a rule for one of its groups.", 403)
				return
			case u.IsAdmin && m.Role != userRoleAdmin:
				auditLog(r, userID, "ldap.link_refused", d.Name, map[string]string{"dn": e.DN, "reason": "administrator role would be lost", "directory_role": m.Role})
				jsonError(w, "Your account was not linked: the rules of this directory give it the role "+m.Role+", so you would stop being an administrator at the next sign-in. Add a rule that gives one of its groups the role admin, or have another administrator change your role first.", 403)
				return
			}
		}
		if err := inTx(func(tx *allOrNothing) {
			ldapSaveIdentity(tx, userID, d, key, e)
			// From now on the account signs in with its directory password.
			tx.Exec(`UPDATE users SET password_hash='!sso', sso_only=1 WHERE id=?`, userID)
		}); err != nil {
			unchanged(w, "link a directory account", err)
			return
		}
		auditLog(r, userID, "ldap.identity_linked", d.Name, map[string]string{"dn": e.DN})
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Not found", 404)
	}
}

// ldapSignInOptions: the directories shown on the sign-in page (names only).
func ldapSignInOptions() []map[string]interface{} {
	out := []map[string]interface{}{}
	dirs, _ := ldapDirectories(true) // only names; a sign-in reads them again
	for _, d := range dirs {
		out = append(out, map[string]interface{}{"id": d.ID, "name": d.Name})
	}
	return out
}
