package main

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ─── ROTATION LIST ───────────────────────────────────
//
// After a compromise of the WRM server every secret it stored must be treated as known to the
// attacker. The rotation list names all of them, what each one opens and how to replace it,
// and never contains a value:
//
//	GET /api/admin/rotation-list[?format=csv]   (administrator, step-up, audited)
//	wrm -rotation-list [-format csv|json]       (reads the database, also of a stopped WRM)
//
// Each kind of secret has a query below. A new encrypted column that nobody added here is not
// forgotten: whatever encrypted value the queries do not cover is counted under "other".

// rotationItem is one secret, or several of one object that are replaced together.
type rotationItem struct {
	Kind       string   `json:"kind"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Owner      string   `json:"owner,omitempty"`
	Secrets    []string `json:"secrets"`          // which ones: password, private_key, token …
	Target     string   `json:"target,omitempty"` // where the secret is valid
	UsedBy     []string `json:"used_by,omitempty"`
	UsedCount  int      `json:"used_by_count"`
	AutoRotate bool     `json:"auto_rotate"` // WRM can change it on the servers itself
	Changed    string   `json:"last_changed,omitempty"`
	Count      int      `json:"count,omitempty"` // for groups of values without a name of their own
	Action     string   `json:"action"`
}

type rotationList struct {
	GeneratedAt string         `json:"generated_at"`
	WRMVersion  string         `json:"wrm_version"`
	Summary     map[string]int `json:"summary"`
	Items       []rotationItem `json:"items"`
	Skipped     []string       `json:"skipped,omitempty"` // parts an older database does not have
}

const rotationUsedByMax = 100

// rotationKinds is the order of the list, most far-reaching first, and what to do.
var rotationKinds = []struct{ kind, action string }{
	{"encryption_key", "Stop WRM and run wrm -rotate-encryption-key. It also renews the secret that signs short-lived tokens. Do this first: new secrets must not be stored with the old key."},
	{"keystore_login", "Give WRM a new login in the key store and withdraw the old one."},
	{"tls_key", "Get a new certificate with a new private key; delete a self-signed pair and restart WRM to make a new one."},
	{"environment", "Create a new value where it comes from and replace it in the environment of the service."},
	{"ssh_ca", "Admin panel → SSH CA: rotate the CA, install the new one on every server, then remove the old one from them."},
	{"ssh_key", "Keys: create a new key, deploy it, then remove the old public key from every server (authorized_keys)."},
	{"credential", "Credentials: rotate it (WRM changes the password on the servers) or change it on the servers and here."},
	{"connection", "Change it on the server, then in the connection."},
	{"connection_secret", "Change it where it is valid, then in the connection."},
	{"bmc", "Change the password of the management controller, then in the connection."},
	{"proxy", "Change it on the proxy, then in WRM."},
	{"oidc_client", "Create a new client secret at the identity provider, enter it in WRM and delete the old one."},
	{"ldap", "Change the password of the bind account in the directory, then in WRM."},
	{"storage", "Create a new access key at the provider, enter it in WRM and delete the old one."},
	{"git_source", "Revoke the token on the Git server and enter a new one; renew the webhook."},
	{"git_feed", "Revoke the value of the header where it is valid and enter a new one."},
	{"git_pipeline", "Revoke the token on the CI server and enter a new one."},
	{"inventory", "Revoke the token in the inventory system and enter a new one."},
	{"monitoring", "Revoke the API token in the monitoring system and enter a new one."},
	{"ai_provider", "Revoke the API key at the provider and enter a new one."},
	{"siem", "Replace the token on the receiving side, then in WRM."},
	{"notify_channel", "Replace the token, password or webhook address, then in WRM."},
	{"mail", "Change the password of the mail account, then in WRM."},
	{"addon_secret", "Replace the value where it is valid, then in the settings of the addon."},
	{"bitwarden_profile", "The user changes the Bitwarden master password and ends all Bitwarden sessions."},
	{"medium_profile", "The user replaces the tokens in the Medium preferences."},
	{"user_password", "The user sets a new password (Admin panel → Users → reset password); the hash can be attacked offline."},
	{"user_2fa", "Turn two-factor authentication off and on again for the account, with a new secret and new recovery codes."},
	{"directory_session", "End the sessions of the user at the identity provider (revoke refresh tokens)."},
	{"access_token", "Revoke the AI connection or token and connect again."},
	{"scim_token", "Create a new SCIM token, enter it at the identity provider and revoke the old one."},
	{"report_token", "Admin panel → Backups: replace the report token."},
	{"share_link", "Create the share again with a new link, or delete it."},
	{"stored_content", "Encrypted history. Look for passwords and tokens in it, for example in edited configuration files, and replace those too."},
	{"other", "Encrypted values this list has no name for. Check where they are used."},
}

func rotationKindOrder(kind string) int {
	return slices.IndexFunc(rotationKinds, func(k struct{ kind, action string }) bool { return k.kind == kind })
}

// rotationSource finds the secrets of one table. The query returns id, name, owner, target,
// last change and then one number per secret: whether it is set. With json the last column is
// a JSON text instead, and every encrypted value inside is a secret named by its key.
type rotationSource struct {
	kind    string
	secrets []string
	columns []string // table.column, encrypted: covered here
	json    bool
	query   string
}

const rotationOwner = `COALESCE((SELECT username FROM users WHERE id=%s),'')`

func rotationSources() []rotationSource {
	owner := func(col string) string { return fmt.Sprintf(rotationOwner, col) }
	return []rotationSource{
		{kind: "ssh_ca", secrets: []string{"private_key"}, columns: []string{"ssh_ca_keys.private_key"},
			query: `SELECT id, state, '', '', created_at, private_key<>'' FROM ssh_ca_keys WHERE private_key<>''`},
		{kind: "ssh_key", secrets: []string{"private_key"}, columns: []string{"ssh_keys.private_key"},
			query: `SELECT id, name, ` + owner("user_id") + `, fingerprint, created_at, private_key<>'' FROM ssh_keys WHERE private_key<>''`},
		{kind: "credential", secrets: []string{"password", "pending_password"}, columns: []string{"credentials.password", "credentials.pending_password"},
			query: `SELECT id, name, ` + owner("owner_id") + `, username, COALESCE(NULLIF(rotated_at,''),updated_at), password<>'', pending_password<>'' FROM credentials WHERE password<>'' OR pending_password<>''`},
		{kind: "connection", secrets: []string{"password", "private_key", "private_key_file"}, columns: []string{"connections.password", "connections.private_key"},
			query: `SELECT id, name, ` + owner("user_id") + `, UPPER(COALESCE(protocol,'')) || ' ' || CASE WHEN COALESCE(username,'')<>'' THEN username || '@' ELSE '' END || COALESCE(host,''), '',
				COALESCE(password,'')<>'', COALESCE(private_key,'')<>'', COALESCE(key_path,'')<>'' FROM connections
				WHERE COALESCE(password,'')<>'' OR COALESCE(private_key,'')<>'' OR COALESCE(key_path,'')<>''`},
		{kind: "bmc", json: true, columns: []string{"connections.options"},
			query: `SELECT id, name, ` + owner("user_id") + `, COALESCE(host,''), '', options FROM connections WHERE instr(COALESCE(options,''),'ENC:')>0`},
		{kind: "connection_secret", secrets: []string{"value"}, columns: []string{"connection_secrets.value"},
			query: `SELECT s.conn_id || '/' || s.name, c.name || ': ' || s.name, ` + owner("c.user_id") + `, COALESCE(c.host,''), s.updated_at, 1
				FROM connection_secrets s JOIN connections c ON c.id=s.conn_id WHERE s.value<>''`},
		{kind: "proxy", secrets: []string{"password"}, columns: []string{"proxies.password"},
			query: `SELECT id, name, ` + owner("owner_id") + `, COALESCE(username,'') || '@' || host || ':' || port, updated_at, 1 FROM proxies WHERE COALESCE(password,'')<>''`},
		{kind: "oidc_client", secrets: []string{"client_secret"}, columns: []string{"oidc_providers.client_secret"},
			query: `SELECT id, name, '', issuer || ' (' || client_id || ')', updated_at, 1 FROM oidc_providers WHERE COALESCE(client_secret,'')<>''`},
		{kind: "ldap", secrets: []string{"bind_password"}, columns: []string{"ldap_directories.bind_password"},
			query: `SELECT id, name, '', url || ' (' || bind_dn || ')', updated_at, 1 FROM ldap_directories WHERE COALESCE(bind_password,'')<>''`},
		{kind: "storage", secrets: []string{"secret_key"}, columns: []string{"storages.secret"},
			query: `SELECT id, name, ` + owner("user_id") + `, endpoint || '/' || bucket || ' (' || access_key || ')', updated_at, 1 FROM storages WHERE COALESCE(secret,'')<>''`},
		{kind: "git_source", secrets: []string{"token", "write_token", "webhook_secret"}, columns: []string{"git_sources.token", "git_sources.write_token", "git_sources.hook_secret"},
			query: `SELECT id, name, ` + owner("user_id") + `, url, created_at, COALESCE(token,'')<>'', COALESCE(write_token,'')<>'', COALESCE(hook_secret,'')<>'' FROM git_sources
				WHERE COALESCE(token,'')<>'' OR COALESCE(write_token,'')<>'' OR COALESCE(hook_secret,'')<>''`},
		{kind: "git_feed", secrets: []string{"header_value"}, columns: []string{"git_feeds.header_value"},
			query: `SELECT id, name, ` + owner("user_id") + `, url || ' (' || header_name || ')', created_at, 1 FROM git_feeds WHERE COALESCE(header_value,'')<>''`},
		{kind: "git_pipeline", secrets: []string{"token"}, columns: []string{"git_pipelines.token"},
			query: `SELECT user_id || '/' || app, app, ` + owner("user_id") + `, url, updated_at, 1 FROM git_pipelines WHERE COALESCE(token,'')<>''`},
		{kind: "inventory", secrets: []string{"token"}, columns: []string{"inventory_sources.token"},
			query: `SELECT id, kind, ` + owner("user_id") + `, url, '', 1 FROM inventory_sources WHERE COALESCE(token,'')<>''`},
		{kind: "ai_provider", secrets: []string{"api_key"}, columns: []string{"ai_providers.secret"},
			query: `SELECT id, name, CASE WHEN scope='user' THEN ` + owner("user_id") + ` ELSE '' END, kind || CASE WHEN COALESCE(base_url,'')<>'' THEN ' ' || base_url ELSE '' END, updated_at, 1 FROM ai_providers WHERE COALESCE(secret,'')<>''`},
		{kind: "siem", secrets: []string{"token"}, columns: []string{"siem_destinations.secret"},
			query: `SELECT id, name, '', kind || ' ' || url, created_at, 1 FROM siem_destinations WHERE COALESCE(secret,'')<>''`},
		{kind: "notify_channel", json: true, columns: []string{"notify_channels.config"},
			query: `SELECT id, name, '', kind, updated_at, config FROM notify_channels WHERE instr(COALESCE(config,''),'ENC:')>0`},
		{kind: "mail", secrets: []string{"password"}, columns: []string{"mail_settings.password_enc"},
			query: `SELECT id, username, '', host || ':' || port, updated_at, 1 FROM mail_settings WHERE COALESCE(password_enc,'')<>''`},
		{kind: "addon_secret", secrets: []string{"value"}, columns: []string{"addon_secrets.value"},
			query: `SELECT s.instance_id || '/' || s.user_id || '/' || s.name, COALESCE(i.name,'?') || ': ' || s.name, ` + owner("s.user_id") + `, COALESCE(i.addon_id,''), s.updated_at, 1
				FROM addon_secrets s LEFT JOIN addon_instances i ON i.id=s.instance_id WHERE s.value<>''`},
		{kind: "user_password", secrets: []string{"password_hash"},
			query: `SELECT id, username, username, CASE WHEN is_admin=1 THEN 'WRM administrator' ELSE 'WRM' END || CASE WHEN disabled=1 THEN ' (disabled)' ELSE '' END, COALESCE(password_changed_at,''), 1
				FROM users WHERE COALESCE(password_hash,'')<>'' AND COALESCE(sso_only,0)=0 AND NOT EXISTS (SELECT 1 FROM ldap_identities l WHERE l.user_id=users.id)`},
		{kind: "user_2fa", secrets: []string{"totp_secret", "recovery_codes"}, columns: []string{"users.totp_secret", "users.totp_pending"},
			query: `SELECT id, username, username, 'WRM', '', COALESCE(totp_secret,'')<>'', COALESCE(recovery_codes,'')<>'' FROM users WHERE COALESCE(totp_secret,'')<>''`},
		{kind: "directory_session", secrets: []string{"refresh_token"}, columns: []string{"user_identities.refresh_token"},
			query: `SELECT i.id, COALESCE(NULLIF(i.email,''),i.subject), ` + owner("i.user_id") + `, COALESCE((SELECT issuer FROM oidc_providers WHERE id=i.provider_id),''), COALESCE(i.last_login_at,''), 1
				FROM user_identities i WHERE COALESCE(i.refresh_token,'')<>''`},
		{kind: "access_token", secrets: []string{"token_hash"},
			query: `SELECT id, name, ` + owner("user_id") + `, COALESCE(NULLIF(client_name,''),kind), created_at, 1 FROM mcp_tokens WHERE COALESCE(revoked_at,'')='' AND (COALESCE(expires_at,'')='' OR expires_at > strftime('%Y-%m-%dT%H:%M:%SZ','now'))`},
		{kind: "scim_token", secrets: []string{"token_hash"},
			query: `SELECT id, name, COALESCE(created_by,''), 'WRM /scim/v2', created_at, 1 FROM scim_clients WHERE COALESCE(revoked_at,'')=''`},
		{kind: "share_link", secrets: []string{"link", "password_hash"},
			query: `SELECT id, name, ` + owner("owner_id") + `, 'WRM', created_at, 1, COALESCE(password_hash,'')<>'' FROM share_links WHERE active=1`},
	}
}

// rotationContent are encrypted texts that are not credentials but may contain some.
var rotationContent = map[string]string{
	"file_edits.diff":           "history of edited files",
	"file_objects.file_key":     "keys of the encrypted recordings and addons in the file storage",
	"medium_activity.steps":     "output of Medium deploys",
	"medium_activity.output":    "output of Medium deploys",
	"git_relay_cache.response":  "answers of the Git server kept for the relay",
	"git_review_manifests.data": "reviewed manifests",
	"git_config_profiles.data":  "configuration profiles",
	"log_settings.config":       "log settings",
	"monitor_profiles.config":   "", // read by rotationMonitoring
}

// buildRotationList reads d. key opens the monitoring settings, which say only then whether
// they hold a token; it may be nil.
func buildRotationList(ctx context.Context, d dbHandle, key []byte) (*rotationList, error) {
	l := &rotationList{GeneratedAt: nowRFC(), WRMVersion: AppVersion, Summary: map[string]int{}, Items: rotationOwnSecrets()}
	covered := map[string]bool{}
	for _, s := range rotationSources() {
		items, err := s.items(ctx, d)
		if rotationMissing(err) {
			l.Skipped = append(l.Skipped, s.kind)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.kind, err)
		}
		for _, c := range s.columns { // what a skipped query cannot read is counted under "other"
			covered[c] = true
		}
		l.Items = append(l.Items, items...)
	}
	for _, part := range []struct {
		name string
		read func() ([]rotationItem, error)
	}{
		{"usage", func() ([]rotationItem, error) { return nil, rotationUsage(ctx, d, l.Items) }},
		{"monitoring", func() ([]rotationItem, error) { return rotationMonitoring(ctx, d, key) }},
		{"report_token", func() ([]rotationItem, error) { return rotationReportToken(ctx, d) }},
	} {
		items, err := part.read()
		if rotationMissing(err) {
			l.Skipped = append(l.Skipped, part.name)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", part.name, err)
		}
		l.Items = append(l.Items, items...)
	}
	rest, err := rotationRest(ctx, d, covered)
	if err != nil {
		return nil, err
	}
	l.Items = append(l.Items, rest...)
	l.Items = append(l.Items, rotationProfileFiles(ctx, d)...)

	sort.SliceStable(l.Items, func(i, j int) bool {
		a, b := l.Items[i], l.Items[j]
		if x, y := rotationKindOrder(a.Kind), rotationKindOrder(b.Kind); x != y {
			return x < y
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	for i := range l.Items {
		it := &l.Items[i]
		it.Action = rotationKinds[rotationKindOrder(it.Kind)].action
		l.Summary[it.Kind] += max(it.Count, 1)
	}
	return l, nil
}

// rotationMissing: an older database (a restored backup) does not have every table.
func rotationMissing(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "no such table") || strings.Contains(err.Error(), "no such column"))
}

func (s rotationSource) items(ctx context.Context, d dbHandle) ([]rotationItem, error) {
	rows, err := d.QueryContext(ctx, s.query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rotationItem
	for rows.Next() {
		it := rotationItem{Kind: s.kind}
		var name, owner, target, changed, raw sql.NullString
		set := make([]sql.NullBool, len(s.secrets))
		dest := []interface{}{&it.ID, &name, &owner, &target, &changed}
		if s.json {
			dest = append(dest, &raw)
		}
		for i := range set {
			dest = append(dest, &set[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		it.Name, it.Owner, it.Target, it.Changed = name.String, owner.String, target.String, changed.String
		for i, n := range s.secrets {
			if set[i].Bool {
				it.Secrets = append(it.Secrets, n)
			}
		}
		if s.json {
			var v interface{}
			if json.Unmarshal([]byte(raw.String), &v) != nil {
				v = raw.String
			}
			it.Secrets = encryptedKeys(v, "")
		}
		it.AutoRotate = s.kind == "credential" && slices.Contains(it.Secrets, "password")
		if len(it.Secrets) > 0 {
			out = append(out, it)
		}
	}
	return out, rows.Err()
}

// encryptedKeys names the encrypted values inside a JSON document by their path.
func encryptedKeys(v interface{}, path string) []string {
	var out []string
	switch x := v.(type) {
	case string:
		if encTokenRe.MatchString(x) {
			out = append(out, firstNonEmpty(path, "value"))
		}
	case map[string]interface{}:
		for k, sub := range x {
			out = append(out, encryptedKeys(sub, strings.TrimPrefix(path+"."+k, "."))...)
		}
	case []interface{}:
		for _, sub := range x {
			out = append(out, encryptedKeys(sub, path)...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// rotationUsage fills in which connections use a key, a credential or the SSH CA.
func rotationUsage(ctx context.Context, d dbHandle, items []rotationItem) error {
	const label = `c.name || CASE WHEN COALESCE(c.host,'')<>'' THEN ' (' || c.host || ')' ELSE '' END`
	queries := map[string]string{
		"credential": `SELECT ` + label + ` FROM connections c WHERE c.credential_id=? AND UPPER(COALESCE(c.auth_method,''))='CREDENTIAL' ORDER BY 1`,
		"ssh_key": `SELECT ` + label + ` FROM connections c WHERE c.key_id=?1 OR c.id IN (SELECT conn_id FROM ssh_key_deployments WHERE key_id=?1)
			OR (UPPER(COALESCE(c.auth_method,''))='CREDENTIAL' AND c.credential_id IN (SELECT id FROM credentials WHERE key_id=?1)) ORDER BY 1`,
	}
	for i := range items {
		it := &items[i]
		q, args := queries[it.Kind], []interface{}{it.ID}
		switch {
		case it.Kind == "ssh_ca" && it.Name == "active":
			q, args = `SELECT `+label+` FROM connections c WHERE UPPER(COALESCE(c.auth_method,''))='WRM_CA' ORDER BY 1`, nil
		case q == "":
			continue
		}
		names, err := queryStrings(ctx, d, q, args...)
		if err != nil {
			return err
		}
		it.UsedCount, it.UsedBy = len(names), names[:min(len(names), rotationUsedByMax)]
	}
	return nil
}

// rotationMonitoring lists the monitoring settings that hold an API token.
func rotationMonitoring(ctx context.Context, d dbHandle, key []byte) ([]rotationItem, error) {
	rows, err := d.QueryContext(ctx, `SELECT p.conn_id, COALESCE(c.name,''), `+fmt.Sprintf(rotationOwner, "p.user_id")+`, COALESCE(c.host,''), p.updated_at, p.config
		FROM monitor_profiles p LEFT JOIN connections c ON c.id=p.conn_id WHERE p.config<>''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rotationItem
	for rows.Next() {
		it := rotationItem{Kind: "monitoring", Secrets: []string{"api_token"}}
		var cfg string
		if err := rows.Scan(&it.ID, &it.Name, &it.Owner, &it.Target, &it.Changed, &cfg); err != nil {
			return nil, err
		}
		if plain, err := decryptWith(key, cfg); len(key) > 0 && err == nil {
			var c monitorConfig
			if json.Unmarshal([]byte(plain), &c) == nil && c.APIToken == "" {
				continue
			}
			it.Target = firstNonEmpty(c.APIURL, it.Target)
		} else if strings.HasPrefix(cfg, encPrefix) {
			it.Secrets = []string{"api_token (if one was entered)"}
		} else {
			continue
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func rotationReportToken(ctx context.Context, d dbHandle) ([]rotationItem, error) {
	raw, err := readInternalSetting(ctx, d, "backup_state")
	if err != nil || raw == "" {
		return nil, err
	}
	var st backupState
	if json.Unmarshal([]byte(raw), &st) != nil || st.ReportHash == "" {
		return nil, nil
	}
	return []rotationItem{{Kind: "report_token", ID: "1", Name: "restore test reports", Owner: st.ReportBy, Secrets: []string{"token_hash"}, Target: "WRM " + backupReportPath, Changed: st.ReportAt}}, nil
}

// rotationRest counts the encrypted values in every column no query above covers.
func rotationRest(ctx context.Context, d dbHandle, covered map[string]bool) ([]rotationItem, error) {
	tables, err := queryStrings(ctx, d, `SELECT name FROM sqlite_master WHERE type='table' AND substr(name,1,7) != 'sqlite_' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []rotationItem
	for _, t := range tables {
		if rotationSkipsTable(t) {
			continue
		}
		cols, err := queryStrings(ctx, d, `SELECT name FROM pragma_table_xinfo(?) WHERE hidden=0 ORDER BY cid`, t)
		if err != nil {
			return nil, err
		}
		for _, c := range cols {
			name := t + "." + c
			content, known := rotationContent[name]
			if covered[name] || known && content == "" {
				continue
			}
			// #nosec G202 -- table and column names come from the schema and are quoted
			q := `SELECT CAST(` + quoteIdent(c) + ` AS TEXT) FROM ` + quoteIdent(t) + ` WHERE instr(CAST(` + quoteIdent(c) + ` AS BLOB), x'454E433A') > 0`
			if t == "app_settings" { // the records of a key rotation go with the encryption key
				q += ` AND key NOT IN ('_` + auditChainKeysSetting + `','_` + previousKeysSetting + `')`
			}
			vals, err := d.QueryContext(ctx, q)
			if err != nil {
				return nil, err
			}
			n := 0
			for vals.Next() {
				var v string
				if err := vals.Scan(&v); err != nil {
					vals.Close()
					return nil, err
				}
				if encTokenRe.MatchString(v) {
					n++
				}
			}
			vals.Close()
			if err := vals.Err(); err != nil {
				return nil, err
			}
			if n == 0 {
				continue
			}
			it := rotationItem{Kind: "other", ID: name, Name: name, Secrets: []string{"encrypted_value"}, Count: n}
			if known {
				it.Kind, it.Name, it.Secrets = "stored_content", content, []string{"text"}
			}
			out = append(out, it)
		}
	}
	return out, nil
}

// rotationProfileFiles lists the encrypted files outside the database.
func rotationProfileFiles(ctx context.Context, d dbHandle) []rotationItem {
	kinds := map[string]string{"data.json.enc": "bitwarden_profile", "preferences.enc": "medium_profile"}
	var out []rotationItem
	for _, k := range encryptedFileKinds() {
		dirs, _ := os.ReadDir(k.root)
		for _, dir := range dirs {
			fi, err := os.Stat(filepath.Join(k.root, dir.Name(), k.name))
			if err != nil {
				continue
			}
			var owner string
			d.QueryRowContext(ctx, `SELECT username FROM users WHERE id=?`, dir.Name()).Scan(&owner)
			kind := kinds[k.name]
			if kind == "" {
				kind = "other"
			}
			out = append(out, rotationItem{Kind: kind, ID: dir.Name(), Name: firstNonEmpty(owner, "user "+dir.Name()), Owner: owner, Secrets: []string{k.name}, Changed: fi.ModTime().UTC().Format(time.RFC3339)})
		}
	}
	return out
}

// rotationOwnSecrets are the secrets of WRM itself: its key, the login of the key store, the
// certificate key, and variables of the environment by name.
func rotationOwnSecrets() []rotationItem {
	out := []rotationItem{{Kind: "encryption_key", ID: "1", Name: "encryption key for stored secrets", Secrets: []string{"key", "signing_secret"}, Target: "every stored secret"}}
	if keystoreEnabled() {
		out[0].Target += " (wrapped by " + truncateStr(strings.TrimSpace(os.Getenv("WRM_KEYSTORE")), 40) + ")"
		out = append(out, rotationItem{Kind: "keystore_login", ID: "1", Name: truncateStr(os.Getenv("WRM_KEYSTORE"), 40), Secrets: []string{"login"}, Target: truncateStr(firstNonEmpty(os.Getenv("WRM_KEYSTORE_URL"), os.Getenv("WRM_KEYSTORE_KEY")), 200)})
	}
	if p := os.Getenv("HTTPS_KEY_FILE"); p != "" {
		out = append(out, rotationItem{Kind: "tls_key", ID: "1", Name: p, Secrets: []string{"private_key"}, Target: "HTTPS"})
	} else if p := filepath.Join(filepath.Dir(resolveDBPath()), "wrm-selfsigned.key"); isRegularFile(p) {
		out = append(out, rotationItem{Kind: "tls_key", ID: "1", Name: p, Secrets: []string{"private_key"}, Target: "HTTPS"})
	}
	for _, kv := range os.Environ() {
		n, v, _ := strings.Cut(kv, "=")
		if v != "" && rotationSecretEnv(n) {
			out = append(out, rotationItem{Kind: "environment", ID: n, Name: n, Secrets: []string{"value"}, Target: "environment of WRM"})
		}
	}
	return out
}

// rotationSecretEnv reports variables of WRM that hold a secret, by their name.
func rotationSecretEnv(name string) bool {
	if name == "ENCRYPTION_KEY" {
		return true
	}
	if !strings.HasPrefix(name, "WRM_") && !(strings.HasPrefix(name, "AWS_") && keystoreSecretEnv(name)) || strings.HasSuffix(name, "_FILE") {
		return false
	}
	for _, s := range []string{"PASSWORD", "SECRET", "TOKEN", "PRIVATE"} {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

func isRegularFile(p string) bool {
	fi, err := os.Stat(p) // #nosec G703 -- file of this installation
	return err == nil && !fi.IsDir()
}

func (l *rotationList) writeCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{"kind", "id", "name", "owner", "secrets", "target", "used_by_count", "used_by", "auto_rotate", "last_changed", "count", "action", "done"})
	for _, it := range l.Items {
		used := strings.Join(it.UsedBy, "; ")
		if it.UsedCount > len(it.UsedBy) {
			used += "; …"
		}
		cw.Write([]string{it.Kind, csvSafe(it.ID), csvSafe(it.Name), csvSafe(it.Owner), csvSafe(strings.Join(it.Secrets, " ")), csvSafe(it.Target), strconv.Itoa(it.UsedCount), csvSafe(used),
			strconv.FormatBool(it.AutoRotate), it.Changed, strconv.Itoa(max(it.Count, 1)), it.Action, ""})
	}
	cw.Flush()
	return cw.Error()
}

// apiAdminRotationListHandler: the list names every account and address WRM can reach, so it
// asks for the password again and is in the audit log.
func apiAdminRotationListHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	format := r.URL.Query().Get("format")
	if format != "" && format != "json" && format != "csv" {
		jsonError(w, "format must be json or csv", 400)
		return
	}
	if !requireStepUpAlways(w, r, "security.rotation_list") {
		return
	}
	l, err := buildRotationList(r.Context(), db, getEncryptionKey())
	if err != nil {
		jsonError(w, "The list could not be made: "+err.Error(), 500)
		return
	}
	auditLog(r, adminID, "security.rotation_list", "", map[string]interface{}{"items": len(l.Items), "format": firstNonEmpty(format, "json")})
	w.Header().Set("Cache-Control", "no-store")
	name := "wrm-rotation-list-" + time.Now().UTC().Format("20060102-150405")
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", attachmentHeader(name+".csv"))
		l.writeCSV(w)
		return
	}
	w.Header().Set("Content-Disposition", attachmentHeader(name+".json"))
	jsonOK(w, l)
}

// rotationListCLI prints the list from the database of this environment, without changing it.
func rotationListCLI(format string, out io.Writer) error {
	if format != "json" && format != "csv" {
		return errors.New("-format must be json or csv")
	}
	dbPath := resolveDBPath()
	if _, err := os.Stat(dbPath); err != nil { // #nosec G703 -- operator-supplied DB_PATH
		return fmt.Errorf("no database at %s (set DB_PATH, or use -env-file with the environment of the service): %v", dbPath, err)
	}
	d, err := doctorOpenDB(dbPath)
	if err != nil {
		return err
	}
	defer d.Close()
	ctx := context.Background()
	// The key only tells whether monitoring settings hold a token; the list works without it.
	var key []byte
	if check, err := readInternalSetting(ctx, d, keyCheckSetting); err == nil {
		if k, err := loadDataKey(check, keyLoadOptions{readOnly: true, attempts: 1}); err == nil && k != nil {
			key = k.Key
		}
	}
	l, err := buildRotationList(ctx, d, key)
	if err != nil {
		return err
	}
	if format == "csv" {
		return l.writeCSV(out)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(l)
}
