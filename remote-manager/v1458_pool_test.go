package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// onePoolConnection leaves db a single connection: code that needs a second one while it holds
// the first waits for ever, and does not only do so when 32 requests come together.
func onePoolConnection(t *testing.T) {
	t.Helper()
	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if dbPostgres {
			db.SetMaxOpenConns(0)
			db.SetMaxIdleConns(32)
		} else {
			db.SetMaxOpenConns(liteConnections)
			db.SetMaxIdleConns(liteConnections / 2)
		}
		db.Ping() // a new connection, which goes on to a request that still waits
	})
}

// quick is a request that must have an answer; the limit only ends a test that would hang.
func (c *testClient) quick(method, path string, body interface{}) (int, string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, method, c.srv.URL+path, bytes.NewReader(b))
	req.AddCookie(c.cookie)
	req.Header.Set("Origin", c.srv.URL)
	req.Header.Set("X-WRM-Request", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s has no answer with one free connection to the database: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func TestV1458ListsNeedOneConnection(t *testing.T) {
	keepJIT(t)
	srv := newTestServer(t)
	u := newTestUser(t, srv, "v1458-pool", true)
	id := strconv.Itoa(u.userID)
	insert := func(query string, args ...interface{}) int {
		t.Helper()
		res, err := db.Exec(query, args...)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		n, _ := res.LastInsertId()
		return int(n)
	}
	now := nowRFC()
	folder := insert(`INSERT INTO folders (name, user_id) VALUES ('v1458 pool folder', ?)`, u.userID)
	conn := u.addConnection("v1458-pool-conn", "192.0.2.58:22")
	tunnel := insert(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode, sort, created_at)
		VALUES (?,?,'socks','dynamic','127.0.0.1',0,'',0,'','','manual',0,?)`, conn, u.userID, now)
	proxy := insert(`INSERT INTO proxies (owner_id,name,kind,host,port,username,password,remote_dns,tunnel_id,description,shared_all,created_at,updated_at)
		VALUES (?,'v1458 pool proxy','wrm_tunnel','',0,'','',1,?,'',0,?,?)`, u.userID, tunnel, now, now)
	insert(`UPDATE folders SET proxy_id=? WHERE id=?`, proxy, folder)
	insert(`UPDATE connections SET folder_id=? WHERE id=?`, folder, conn)
	insert(`INSERT INTO sessions (name,created_at,locked,pane1_conn_id,pane1_mode,user_id,layout) VALUES ('v1458 pool',?,0,?,'terminal',?,'')`, now, conn, u.userID)
	insert(`INSERT INTO access_requests (user_id, conn_id, reason, status, requested_at, expires_at, decided_by) VALUES (?,?,'pool test','approved',?,?,?)`,
		u.userID, conn, now, time.Now().Add(time.Hour).UTC().Format(time.RFC3339), u.userID)
	insert(`INSERT INTO known_hosts (host, key_type, fingerprint, public_key, first_seen, last_seen) VALUES (?,'ssh-ed25519','SHA256:v1458','bm9uZQ==',?,?)`, "user-"+id+"://192.0.2.58:22", now, now)
	src := insert(`INSERT INTO git_sources (user_id, kind, name, url, token, info, created_at) VALUES (?,'gitlab','v1458 pool','https://git.example.com','','',?)`, u.userID, now)
	insert(`INSERT INTO git_relay_meta (source_id, enabled) VALUES (?,1)`, src)
	insert(`INSERT INTO git_server_health (user_id, conn_id, data) VALUES (?,?,'{}')`, u.userID, conn)
	chain := insert(`INSERT INTO chains (user_id, name, definition, enabled, created_at, updated_at) VALUES (?,'v1458 pool','{"name":"v1458 pool","interval_s":3600}',1,?,?)`, u.userID, now, now)
	insert(`INSERT INTO ai_sessions (user_id, username, conn_id, conn_name, status, started_at) VALUES (?,'v1458-pool',?,'v1458-pool-conn','active',?)`, u.userID, conn, now)
	insert(`INSERT INTO addons_personal (owner_id, id, version, enabled, manifest) VALUES (?,'v1458-pool','1.0.0',0,?)`, u.userID,
		`{"api_version":2,"id":"v1458-pool","name":"Pool","version":"1.0.0","capabilities":["http"],"http":{"origins":["https://api.example.com"]}}`)
	onePoolConnection(t)

	for path, want := range map[string]string{
		"/api/access/requests":    "v1458-pool-conn",
		"/api/access/grants":      "v1458-pool-conn",
		"/api/access/pending":     `"pending"`,
		"/api/connections":        "v1458-pool-conn",
		"/api/folders":            "v1458 pool folder",
		"/api/sessions":           "v1458-pool-conn",
		"/api/proxies":            "wrm-tunnel(v1458-pool-conn)",
		"/api/tunnels":            "socks",
		"/api/config/export":      "v1458 pool proxy",
		"/api/git":                "v1458 pool",
		"/api/addons":             "v1458-pool",
		"/api/chains":             "v1458 pool",
		"/api/ai/sessions":        "v1458-pool-conn",
		"/api/mcp/config":         "v1458-pool-conn",
		"/api/admin/users":        "v1458-pool",
		"/api/admin/known-hosts":  `"only_for":"v1458-pool"`,
		"/api/admin/ai/summary":   "effective_profile",
		"/api/admin/security":     `"`,
		"/api/admin/access-rules": `[`,
		"/api/admin/settings":     `"`,
		"/api/shares":             `[`,
		"/api/auth/me":            "v1458-pool",
	} {
		if code, body := u.quick("GET", path, nil); code != 200 || !strings.Contains(body, want) {
			t.Errorf("GET %s: %d, want 200 with %q: %.300s", path, code, want, body)
		}
	}

	// An import asks for the folders, keys and vault logins it finds, inside its transaction.
	code, body := u.quick("POST", "/api/config/import", map[string]interface{}{
		"folders": []map[string]interface{}{{"id": 1, "name": "v1458 pool folder"}, {"id": 2, "name": "v1458 inner", "parent_id": 1}},
		"connections": []map[string]interface{}{
			{"id": 7, "name": "v1458 imported", "protocol": "SSH", "host": "192.0.2.59", "username": "root", "auth_method": "KEY_REF", "key_ref": "none", "folder_id": 2},
			{"id": 8, "name": "v1458 vault", "protocol": "SSH", "host": "192.0.2.60", "username": "root", "auth_method": "CREDENTIAL"}},
		"tunnels": []map[string]interface{}{{"id": 3, "conn_id": 7, "kind": "local", "bind_host": "127.0.0.1", "bind_port": 0, "target_host": "db.example.com", "target_port": 5432}},
	})
	if code != 200 || !strings.Contains(body, `"imported":2`) || !strings.Contains(body, `"tunnels":1`) {
		t.Errorf("import: %d %s", code, body)
	}

	done := make(chan []int, 1)
	go func() {
		cleanupAuthSessions()
		chainDraftStatus(u.userID)
		done <- dueChains()
	}()
	select {
	case due := <-done:
		found := false
		for _, d := range due {
			found = found || d == chain
		}
		if !found {
			t.Errorf("the chain %d is due, got %v", chain, due)
		}
	case <-time.After(30 * time.Second):
		t.Error("the background work hangs with one free connection to the database")
	}
}
