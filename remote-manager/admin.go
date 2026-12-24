package main

import (
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var startedAt = time.Now()

// ─── ACTIVE TERMINAL REGISTRY ────────────────────────
// Every open SSH terminal is registered so administrators can see and end it, and so
// access can be revoked instantly (user disabled, share removed, role downgraded).

type termSession struct {
	ID       string    `json:"id"`
	UserID   int       `json:"user_id"`
	User     string    `json:"user"`
	GrantID  int       `json:"grant_id,omitempty"`
	ShareID  int       `json:"share_id,omitempty"`
	Share    string    `json:"share,omitempty"`
	ConnID   int       `json:"conn_id"`
	ConnName string    `json:"connection"`
	Host     string    `json:"host"`
	IP       string    `json:"ip"`
	Started  time.Time `json:"started"`
	Node     string    `json:"node,omitempty"` // where it runs, with several nodes
	Desktop  bool      `json:"desktop,omitempty"`
	access   liveAccess
	kill     func(reason string)
}

// newTermSession describes a terminal or desktop for the registry; the caller sets kill.
func newTermSession(r *http.Request, acc *connAccess, c Connection) *termSession {
	uid, name := acc.actor()
	ts := &termSession{ID: randomToken(9), UserID: uid, User: name, GrantID: acc.GrantID, ConnID: c.ID, ConnName: c.Name, Host: c.Host,
		IP: clientIP(r), Started: time.Now(), Node: clusterNodeName(), access: acc.live(c.ID, PermTerminal)}
	if acc.Share != nil {
		ts.ShareID, ts.Share = acc.Share.Share.ID, acc.Share.Share.Name
	}
	return ts
}

var terms = struct {
	sync.Mutex
	m map[string]*termSession
}{m: map[string]*termSession{}}

func registerTerminal(t *termSession) {
	terms.Lock()
	terms.m[t.ID] = t
	terms.Unlock()
}

func unregisterTerminal(id string) {
	terms.Lock()
	delete(terms.m, id)
	terms.Unlock()
}

// killTerminals ends every terminal matching filter and returns how many were ended.
func killTerminals(filter func(*termSession) bool, reason string) int {
	terms.Lock()
	var ends []func()
	for _, t := range terms.m {
		if filter(t) {
			ends = append(ends, func() { t.kill(reason) })
		}
	}
	terms.Unlock()
	runEnds(ends)
	return len(ends)
}

// waitTerminalsEnded waits until no session is registered any more, and reports whether that
// happened within limit. killTerminals only cuts the connections; each session's own handler then
// closes the recording, writes the end of the session and leaves the registry. The database must
// stay open until then.
func waitTerminalsEnded(limit time.Duration) bool {
	for deadline := time.Now().Add(limit); ; time.Sleep(10 * time.Millisecond) {
		terms.Lock()
		n := len(terms.m)
		terms.Unlock()
		if n == 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

const wsCloseWait = 2 * time.Second

// wsHangUp ends a WebSocket after its close message. A connection that is closed while data of
// the browser is still unread is reset: the browser then sees neither the close message nor the
// last output, and reports a lost connection instead of the reason. So WRM reads on until the
// browser has answered. reading ends with the goroutine that reads ws; nil when there is none.
func wsHangUp(ws *websocket.Conn, reading <-chan struct{}) {
	defer ws.Close()
	defer time.AfterFunc(wsCloseWait, func() { ws.Close() }).Stop()
	if reading != nil {
		<-reading
	}
	for {
		if _, _, err := ws.NextReader(); err != nil {
			return
		}
	}
}

// wsCloseRevoked tells the browser not to reconnect automatically.
const wsCloseRevoked = 4003

func closeWSRevoked(ws *websocket.Conn, reason string) {
	code := wsCloseRevoked
	if goesOnElsewhere(reason) {
		code = wsCloseElsewhere
	}
	ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, truncateStr(reason, 120)), time.Now().Add(2*time.Second))
}

// userOnline tells whether somebody used WRM in the last minutes. connected = usersConnected().
func userOnline(userID int, connected map[int]bool) bool {
	if connected[userID] {
		return true
	}
	var n int
	db.QueryRow(`SELECT COUNT(1) FROM auth_sessions WHERE user_id=? AND last_active_at > ?`, userID, time.Now().Add(-3*time.Minute).UTC().Format(time.RFC3339)).Scan(&n)
	return n > 0
}

// ─── STATUS ──────────────────────────────────────────

// GET /api/admin/status
func apiAdminStatusHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	live, silent := liveEverywhere()
	var users, admins, with2FA, shares, conns int
	db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(is_admin),0), COALESCE(SUM(totp_enabled),0) FROM users WHERE disabled=0`).Scan(&users, &admins, &with2FA)
	db.QueryRow(`SELECT COUNT(*) FROM share_links`).Scan(&shares)
	db.QueryRow(`SELECT COUNT(*) FROM connections`).Scan(&conns)
	dbSize := databaseSize()
	warnings := []string{}
	if !isHTTPS(r) && !strings.HasPrefix(hostOnly(r.Host), "127.") && hostOnly(r.Host) != "localhost" {
		warnings = append(warnings, "no_https")
	}
	if getSetting("registration") == "open" {
		warnings = append(warnings, "registration_open")
	}
	if getSetting("host_key_policy") == "off" {
		warnings = append(warnings, "host_keys_off")
	}
	if getSetting("require_2fa") == "off" && with2FA < admins {
		warnings = append(warnings, "admins_without_2fa")
	}
	if os.Getenv("WRM_ALLOW_ANY_ORIGIN") == "1" {
		warnings = append(warnings, "any_origin")
	}
	vault := mergeCounts(mergeCounts(keysSummary(), credentialsSummary()), proxiesSummary())
	if vault["rotation_incomplete"] > 0 {
		warnings = append(warnings, "credential_rotation_incomplete")
	}
	if vault["rotation_due"] > 0 {
		warnings = append(warnings, "credential_rotation_due")
	}
	out := map[string]interface{}{
		"version": AppVersion, "go": runtime.Version(), "os": runtime.GOOS + "/" + runtime.GOARCH,
		"uptime_s": int(time.Since(startedAt).Seconds()), "db_path": databaseName(), "db_size": dbSize,
		"encryption_key": encryptionKeySource, "https": isHTTPS(r), "trust_proxy": trustProxy, "trusted_proxies": len(trustedProxyNets),
		"users": users, "admins": admins, "users_2fa": with2FA, "shares": shares, "connections": conns,
		"terminals": live.Terminals, "rooms": live.Rooms, "turn": turnStatus(), "warnings": warnings, "security_level": securityLevel(),
		"tunnels": live.Tunnels,
		"guacd":   guacdStatus(),
		"vault":   vault,
		"notify":  notifySummary(),
		"ipmitool": func() string {
			if p, err := exec.LookPath(ipmitoolPath); err == nil {
				return p
			}
			return ""
		}(),
	}
	if c := cluster; c != nil {
		out["node"], out["nodes_running"], out["nodes_silent"] = c.name, len(c.others())+1, silent
	}
	jsonOK(w, out)
}

// POST /api/admin/terminals/{id}/kill
func apiAdminTerminalsHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	id := strings.TrimSuffix(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/terminals/"), "/"), "/kill")
	target, silent := findTerminal(id)
	if target == nil {
		msg := "Terminal not found"
		if len(silent) > 0 {
			msg += ". These nodes did not answer: " + strings.Join(silent, ", ")
		}
		jsonError(w, msg, 404)
		return
	}
	res := everyNode(nodeOrder{Do: orderTerminal, Key: id, By: adminID, Reason: "The session was ended by an administrator"})
	det := map[string]interface{}{"user": target.User, "host": target.Host}
	if target.Node != "" {
		det["node"] = target.Node
	}
	auditLog(r, adminID, "admin.terminal_killed", target.ConnName, det)
	if res[endedCount] == 0 {
		if res[countNotReached] > 0 {
			jsonError(w, nodeOrderWaits, http.StatusConflict)
			return
		}
		jsonError(w, "The session ended by itself a moment ago. Look at the list again.", http.StatusConflict)
		return
	}
	jsonOK(w, map[string]bool{"ok": true})
}

// findTerminal looks for an open terminal here and at the other nodes.
func findTerminal(id string) (t *termSession, silent []string) {
	terms.Lock()
	t = terms.m[id]
	terms.Unlock()
	if t != nil || cluster == nil {
		return t, nil
	}
	all, silent := liveEverywhere()
	for _, x := range all.Terminals {
		if x.ID == id {
			return x, silent
		}
	}
	return nil, silent
}

// guacdStatus reports the remote desktop proxy for the admin overview.
func guacdStatus() map[string]interface{} {
	st := onThisNode(map[string]interface{}{"enabled": settingBool("desktop_enabled"), "address": getSetting("guacd_address")})
	for k, v := range guacdManagedStatus() {
		st[k] = v
	}
	if !settingBool("desktop_enabled") {
		return st
	}
	if v, err := guacdCheck(); err != nil {
		st["ok"], st["error"] = false, truncateStr(err.Error(), 200)
	} else {
		st["ok"], st["version"], st["outdated"] = true, v, guacdOutdated(v)
	}
	return st
}

// POST /api/admin/guacd — start the managed guacd container now.
func apiAdminGuacdHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if !settingBool("desktop_enabled") {
		jsonError(w, "Remote desktop is turned off.", 400)
		return
	}
	if _, err := guacdCheck(); err == nil {
		jsonOK(w, map[string]interface{}{"started": false, "guacd": guacdStatus()})
		return
	}
	if !guacdAutoEnabled() {
		jsonError(w, "Automatic guacd setup is available on Windows and macOS when guacd_auto is on and guacd_address is local (127.0.0.1:4822).", 400)
		return
	}
	started := guacdStartAsync()
	auditLog(r, adminID, "admin.guacd_setup", guacdManagedContainer, map[string]interface{}{"address": getSetting("guacd_address")})
	jsonOK(w, map[string]interface{}{"started": started, "guacd": guacdStatus()})
}

func mergeCounts(maps ...map[string]int) map[string]int {
	out := map[string]int{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}
