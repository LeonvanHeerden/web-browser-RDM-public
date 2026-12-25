package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── ADDONS: servers.read, connection fields and connection secrets ───
//
// A connection can carry addon fields: non-secret key/value pairs such as
// demo.env=test or demo.url=rtmp://ingest.example.com/live, and named addon secrets
// (encrypted, never shown again, never logged). An addon with servers.read lists the
// viewer's connections that carry one of its declared tags, with only the fields its
// manifest names (panel side: wrm:servers). An app.proxy addon may also declare a push
// path: WRM then sends those connections of the instance's configuring administrator,
// with the declared secrets resolved, to the app through the proxy (server to server,
// never through the browser) on window open, when fields change and every 10 minutes.

const (
	connFieldsMax       = 50
	connFieldValueMax   = 1024
	connSecretsMax      = 20
	connSecretValueMax  = 4096
	addonServersMax     = 500
	addonServersPushGap = 10 * time.Minute
)

var (
	connFieldKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	addonFieldGlob      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}\*?$`)
	addonTagPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)
)

// addonServers is the servers block of addon.json.
type addonServers struct {
	Tags    []string `json:"tags"`
	Fields  []string `json:"fields,omitempty"`  // field names or prefixes ending in *
	Secrets []string `json:"secrets,omitempty"` // connection secret names sent by push
	Push    string   `json:"push,omitempty"`    // app path WRM PUTs the list to (app.proxy)
}

func initConnFieldsSchema() {
	ensureTable("connection_fields", `CREATE TABLE IF NOT EXISTS connection_fields (
		conn_id INTEGER NOT NULL,
		key TEXT NOT NULL,
		value TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (conn_id, key)
	)`)
	ensureTable("connection_secrets", `CREATE TABLE IF NOT EXISTS connection_secrets (
		conn_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		value TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT '',
		updated_by TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (conn_id, name)
	)`)
}

func addonValidateServers(m *addonManifest, seen map[string]bool) error {
	s := m.Servers
	if s != nil && !seen["servers.read"] {
		return addonErrf("E_MANIFEST", "a servers block requires the servers.read capability")
	}
	if !seen["servers.read"] {
		return nil
	}
	if s == nil || len(s.Tags) == 0 || len(s.Tags) > 8 {
		return addonErrf("E_MANIFEST", "servers.read needs servers.tags: 1-8 connection tags")
	}
	for _, t := range s.Tags {
		if !addonTagPattern.MatchString(t) {
			return addonErrf("E_MANIFEST", "servers.tags entry %q is not a tag (letters, digits, dot, dash, underscore)", t)
		}
	}
	if len(s.Fields) > 16 || len(s.Secrets) > 8 {
		return addonErrf("E_MANIFEST", "servers lists at most 16 fields and 8 secrets")
	}
	for _, f := range s.Fields {
		if !addonFieldGlob.MatchString(f) {
			return addonErrf("E_MANIFEST", "servers.fields entry %q must be a field name or a prefix ending in *", f)
		}
	}
	for _, n := range s.Secrets {
		if !connFieldKeyPattern.MatchString(n) {
			return addonErrf("E_MANIFEST", "servers.secrets entry %q is not a valid name", n)
		}
	}
	if s.Push != "" && (!seen["app.proxy"] || !addonAppSafePath(s.Push)) {
		return addonErrf("E_MANIFEST", "servers.push is an absolute path of the app and needs the app.proxy capability")
	}
	if len(s.Secrets) > 0 && s.Push == "" {
		return addonErrf("E_MANIFEST", "servers.secrets are only sent to the app (servers.push); a panel never gets them")
	}
	return nil
}

func addonServersPermissions(s *addonServers) []string {
	if s == nil {
		return nil
	}
	out := []string{"servers:" + strings.Join(s.Tags, ",")}
	for _, f := range s.Fields {
		out = append(out, "servers.fields:"+f)
	}
	if s.Push != "" {
		out = append(out, "servers.push:"+s.Push)
	}
	if len(s.Secrets) > 0 {
		out = append(out, "servers.secrets:"+strings.Join(s.Secrets, ","))
	}
	return out
}

func addonServersAllowed(userID int) bool {
	switch getSetting("addon_servers") {
	case "off":
		return false
	case "admins":
		return isAdminUser(userID)
	}
	return true
}

func addonFieldWanted(globs []string, key string) bool {
	for _, g := range globs {
		if g == key || (strings.HasSuffix(g, "*") && strings.HasPrefix(key, strings.TrimSuffix(g, "*"))) {
			return true
		}
	}
	return false
}

func connFields(connID int) (map[string]string, error) {
	out := map[string]string{}
	err := eachRow(`SELECT key, value FROM connection_fields WHERE conn_id=? ORDER BY key`, func(s rowScanner) error {
		var k, v string
		err := s.Scan(&k, &v)
		out[k] = v
		return err
	}, connID)
	return out, err
}

func connSecretValue(connID int, name string) (string, error) {
	var v string
	if err := db.QueryRow(`SELECT value FROM connection_secrets WHERE conn_id=? AND name=?`, connID, name).Scan(&v); err != nil || v == "" {
		return "", noRow(err)
	}
	return decryptValue(v), nil
}

// addonServerItem is one connection as an addon sees it.
type addonServerItem struct {
	ID      int               `json:"id"`
	Name    string            `json:"name"`
	Tags    []string          `json:"tags"`
	Folder  string            `json:"folder,omitempty"`
	Fields  map[string]string `json:"fields"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

// addonServerList lists the connections of userID carrying one of tags, with the
// fields the addon declared and (withSecrets) the declared secrets resolved. An error is not an
// empty list: the app would drop its servers.
func addonServerList(userID int, s *addonServers, tags []string, withSecrets bool) ([]addonServerItem, error) {
	out := []addonServerItem{}
	rows, err := db.Query(`SELECT c.id, c.name, COALESCE(c.tags,''), COALESCE(f.name,'') FROM connections c
		LEFT JOIN folders f ON f.id=c.folder_id WHERE c.user_id=? ORDER BY c.name COLLATE NOCASE, c.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it addonServerItem
		var rawTags string
		if err := rows.Scan(&it.ID, &it.Name, &rawTags, &it.Folder); err != nil {
			return nil, err
		}
		it.Tags = parseTags(rawTags)
		match := false
		for _, t := range it.Tags {
			for _, want := range tags {
				if strings.EqualFold(t, want) {
					match = true
				}
			}
		}
		if match {
			out = append(out, it)
		}
		if len(out) >= addonServersMax {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		out[i].Fields = map[string]string{}
		fields, err := connFields(out[i].ID)
		if err != nil {
			return nil, err
		}
		for k, v := range fields {
			if addonFieldWanted(s.Fields, k) {
				out[i].Fields[k] = v
			}
		}
		if withSecrets {
			out[i].Secrets = map[string]string{}
			for _, n := range s.Secrets {
				v, err := connSecretValue(out[i].ID, n)
				if err != nil {
					return nil, err
				}
				if v != "" {
					out[i].Secrets[n] = v
				}
			}
		}
	}
	return out, nil
}

// addonServersHandler serves GET /api/addons/{key}/instances/{iid}/servers?tag=… (panel side).
func addonServersHandler(w http.ResponseWriter, r *http.Request, userID int, rec addonRecord) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if !addonHasCap(rec, "servers.read") || rec.Servers == nil {
		addonFail(w, addonErrf("E_CAPABILITY", "The addon does not declare the servers.read capability"), 403)
		return
	}
	if !addonServersAllowed(userID) {
		addonFail(w, addonErrf("E_SERVERS_OFF", "An administrator turned server lists for addons off (addon_servers)"), 403)
		return
	}
	tags := rec.Servers.Tags
	if t := strings.TrimSpace(r.URL.Query().Get("tag")); t != "" {
		ok := false
		for _, x := range rec.Servers.Tags {
			if strings.EqualFold(x, t) {
				ok = true
			}
		}
		if !ok {
			addonFail(w, addonErrf("E_CAPABILITY", "The tag %q is not in servers.tags", truncateStr(t, 40)), 403)
			return
		}
		tags = []string{t}
	}
	list, err := addonServerList(userID, rec.Servers, tags, false)
	if err != nil {
		databaseDown(w, "list the servers for an addon", err)
		return
	}
	jsonOK(w, map[string]interface{}{"servers": list})
}

// ── connection side: GET/PUT /api/connections/{id}/addon-fields ──

func connAddonFieldsHandler(w http.ResponseWriter, r *http.Request, userID int, c Connection) {
	switch r.Method {
	case http.MethodGet:
		type sec struct {
			Name      string `json:"name"`
			UpdatedAt string `json:"updated_at"`
			UpdatedBy string `json:"updated_by"`
		}
		secrets := []sec{}
		fields, err := connFields(c.ID)
		if err == nil {
			err = eachRow(`SELECT name, updated_at, updated_by FROM connection_secrets WHERE conn_id=? AND value<>'' ORDER BY name`, func(row rowScanner) error {
				var s sec
				err := row.Scan(&s.Name, &s.UpdatedAt, &s.UpdatedBy)
				secrets = append(secrets, s)
				return err
			}, c.ID)
		}
		if err != nil { // saving an empty form would delete them
			databaseDown(w, "read the addon fields of a connection", err)
			return
		}
		jsonOK(w, map[string]interface{}{"fields": fields, "secrets": secrets, "wanted": addonWantedNames()})
	case http.MethodPut:
		var in struct {
			Fields  map[string]string  `json:"fields"`
			Secrets map[string]*string `json:"secrets"` // value sets, "" or null clears
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&in); err != nil {
			jsonError(w, "Invalid request", 400)
			return
		}
		if in.Fields != nil {
			if len(in.Fields) > connFieldsMax {
				jsonError(w, fmt.Sprintf("At most %d fields", connFieldsMax), 400)
				return
			}
			for k, v := range in.Fields {
				if !connFieldKeyPattern.MatchString(k) || len(v) > connFieldValueMax || strings.ContainsAny(v, "\x00\r\n") {
					jsonError(w, fmt.Sprintf("Field %q: names are lowercase letters, digits, dot, dash, underscore; values one line of up to %d characters", truncateStr(k, 70), connFieldValueMax), 400)
					return
				}
			}
		}
		for n, v := range in.Secrets {
			if !connFieldKeyPattern.MatchString(n) || (v != nil && len(*v) > connSecretValueMax) {
				jsonError(w, fmt.Sprintf("Secret %q: invalid name or value too long", truncateStr(n, 70)), 400)
				return
			}
		}
		username := usernameOf(userID)
		tooMany := errors.New("too many addon secrets")
		set, cleared := []string{}, []string{}
		if err := inTx(func(tx *allOrNothing) {
			if in.Fields != nil {
				tx.Exec(`DELETE FROM connection_fields WHERE conn_id=?`, c.ID)
				for k, v := range in.Fields {
					tx.Exec(`INSERT INTO connection_fields (conn_id, key, value) VALUES (?,?,?)`, c.ID, k, v)
				}
			}
			for n, v := range in.Secrets {
				if v == nil || *v == "" {
					tx.Exec(`DELETE FROM connection_secrets WHERE conn_id=? AND name=?`, c.ID, n)
					cleared = append(cleared, n)
					continue
				}
				tx.Exec(`INSERT INTO connection_secrets (conn_id, name, value, updated_at, updated_by) VALUES (?,?,?,?,?)
					ON CONFLICT(conn_id, name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at, updated_by=excluded.updated_by`,
					c.ID, n, encryptValue(*v), nowRFC(), username)
				set = append(set, n)
			}
			var n int
			if tx.scan(`SELECT COUNT(*) FROM connection_secrets WHERE conn_id=?`, []interface{}{c.ID}, &n) && n > connSecretsMax {
				tx.err = tooMany
			}
		}); errors.Is(err, tooMany) {
			jsonError(w, fmt.Sprintf("At most %d addon secrets per connection", connSecretsMax), 400)
			return
		} else if err != nil {
			unchanged(w, "save the addon fields of a connection", err)
			return
		}
		sort.Strings(set)
		sort.Strings(cleared)
		det := map[string]interface{}{"names_set": strings.Join(set, ","), "names_cleared": strings.Join(cleared, ",")}
		if in.Fields != nil {
			keys := make([]string, 0, len(in.Fields))
			for k := range in.Fields {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			det["fields"] = strings.Join(keys, ",")
		}
		auditLogRef(r, userID, username, "connection.addon_fields", c.Name, det, auditRef{ConnID: c.ID})
		everyNode(nodeOrder{Do: orderAppServers, Reason: "connection fields changed"})
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// addonWantedNames tells the connection dialog which fields and secrets enabled addons use.
func addonWantedNames() map[string][]string {
	f, s := map[string]bool{}, map[string]bool{}
	for _, rec := range addonRecords(true) {
		if rec.Servers == nil || !addonHasCap(rec, "servers.read") {
			continue
		}
		for _, x := range rec.Servers.Fields {
			f[x] = true
		}
		for _, x := range rec.Servers.Secrets {
			s[x] = true
		}
	}
	return map[string][]string{"fields": sortedKeys(f), "secrets": sortedKeys(s)}
}

// ── app side: push the list to the app ───────────────

type addonPushState struct {
	At     time.Time
	Status string
	Count  int
	hash   string
}

var addonPushes = struct {
	sync.Mutex
	m map[int]addonPushState
}{m: map[int]addonPushState{}}

func addonPushStateOf(iid int) (addonPushState, bool) {
	addonPushes.Lock()
	defer addonPushes.Unlock()
	s, ok := addonPushes.m[iid]
	return s, ok
}

// addonServersPush sends the tagged connections of the instance's configuring user to the app.
// force pushes even when nothing changed since the last successful push.
func addonServersPush(iid int, force bool) error {
	acc, ok := addonAppInstanceRecord(iid)
	if !ok || acc.rec.Servers == nil || acc.rec.Servers.Push == "" || acc.rec.App == nil {
		return nil
	}
	conf := acc.conf
	if !conf.Configured() || conf.ServersOwner <= 0 || userRole(conf.ServersOwner) == "" || !addonServersAllowed(conf.ServersOwner) {
		return nil
	}
	list, err := addonServerList(conf.ServersOwner, acc.rec.Servers, acc.rec.Servers.Tags, true)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]interface{}{"source": "wrm", "instance": iid, "tags": acc.rec.Servers.Tags, "servers": list})
	sum := sha256.Sum256(body)
	h := hex.EncodeToString(sum[:])
	if prev, ok := addonPushStateOf(iid); ok && !force && prev.hash == h && prev.Status == "ok" && time.Since(prev.At) < addonServersPushGap {
		return nil
	}
	rt := addonAppRT(iid)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return rt.dial(ctx, conf, acc.rec.App.Port)
	}, DisableKeepAlives: true}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://"+net.JoinHostPort("127.0.0.1", strconv.Itoa(acc.rec.App.Port))+acc.rec.Servers.Push, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WRM-Instance", strconv.Itoa(iid))
	if k := addonAppKey(iid); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	st := addonPushState{At: time.Now(), Count: len(list), hash: h}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		st.Status = "error: " + truncateStr(err.Error(), 200)
	} else {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		st.Status = "ok"
		if resp.StatusCode >= 300 {
			st.Status = "HTTP " + strconv.Itoa(resp.StatusCode)
		}
	}
	addonPushes.Lock()
	addonPushes.m[iid] = st
	addonPushes.Unlock()
	if st.Status != "ok" {
		return fmt.Errorf("%s", st.Status)
	}
	return nil
}

// addonServersPushAll pushes to every instance whose transport is up.
func addonServersPushAll(why string) {
	addonApps.Lock()
	ids := make([]int, 0, len(addonApps.m))
	for id := range addonApps.m {
		ids = append(ids, id)
	}
	addonApps.Unlock()
	for _, id := range ids {
		if addonAppRT(id).transportUp(addonAppLoadConf(id)) {
			if err := addonServersPush(id, false); err != nil {
				log.Printf("Addon app instance %d: server list not delivered (%s): %s", id, logSafe(why), logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
			}
		}
	}
}

func addonServersPushLoop() {
	for {
		time.Sleep(addonServersPushGap)
		addonServersPushAll("periodic")
	}
}

// addonAppInstanceRecord loads the addon record and app configuration of an instance.
func addonAppInstanceRecord(iid int) (addonAppAccess, bool) {
	var addonOwner int
	var addonID string
	if db.QueryRow(`SELECT addon_owner, addon_id FROM addon_instances WHERE id=?`, iid).Scan(&addonOwner, &addonID) != nil {
		return addonAppAccess{}, false
	}
	rec, ok := addonGetRef(addonRef{Owner: addonOwner, ID: addonID})
	if !ok || !rec.Enabled || rec.Personal {
		return addonAppAccess{}, false
	}
	return addonAppAccess{rec: rec, conf: addonAppLoadConf(iid)}, true
}
