package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// POST /api/connections/test
// Body: a Connection (as in the edit form). When "id" is set and password/key fields are
// empty, the stored secrets of that connection are used.
func apiConnectionTestHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if isAuditorUser(userID) {
		jsonError(w, "Security auditors cannot open connections", 403)
		return
	}
	var c Connection
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	c.Host = strings.TrimSpace(c.Host)
	if c.Host == "" {
		jsonError(w, "Host is required", 400)
		return
	}
	if c.Name == "" {
		c.Name = c.Host
	}
	if err := normalizeConnection(&c); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	var stored Connection
	if c.ID > 0 && userOwnsConnection(c.ID, userID) {
		var err error
		if stored, err = loadConnectionRaw(c.ID); errors.As(err, &errDatabaseDown{}) {
			databaseDown(w, "read the tested connection", err)
			return
		}
		if err == nil {
			tested := c
			tested.UserID = userID
			if err := applyFolderDefaults(&tested); err != nil {
				databaseDown(w, "read the folder defaults", err)
				return
			}
			// Editing a saved connection's target or route must not silently send its
			// saved password or private key to a different endpoint.
			targetChanged := !strings.EqualFold(tested.Host, stored.Host) ||
				!strings.EqualFold(tested.Protocol, stored.Protocol) || tested.Username != stored.Username ||
				!strings.EqualFold(tested.AuthMethod, stored.AuthMethod) ||
				!intPtrEq(tested.JumpID, stored.JumpID) || !intPtrEq(tested.ProxyID, stored.ProxyID)
			if targetChanged && reusesStoredConnectionAuth(c, stored) {
				jsonError(w, "Saved credentials are not reused for a changed target. Save the new target before testing saved credentials, or enter the password or private key again.", http.StatusConflict)
				return
			}
			if c.Password == "" {
				c.Password = stored.Password
			}
			if c.PrivateKey == "" {
				c.PrivateKey = stored.PrivateKey
			}
		}
	}
	if err := checkAuthRefs(&c, userID); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	c.UserID = userID
	c.caActor = sshCAActorForUser(userID, sshCAAuthSessionID(r))
	if c.FolderID != nil && !userOwnsFolder(*c.FolderID, userID) {
		c.FolderID = nil
	}
	ownID := 0
	if c.ID > 0 && userOwnsConnection(c.ID, userID) {
		ownID = c.ID
	}
	c.ID = ownID
	if ownID > 0 {
		grantID, ok := jitRequire(w, r, userID, ownID, "test")
		if !ok {
			return
		}
		c.by = requestLive(r, userID, ownID, grantID)
	}
	rc := c
	rc.ID, rc.UserID = ownID, userID
	if err := applyFolderDefaults(&rc); err != nil {
		databaseDown(w, "read the folder defaults", err)
		return
	}
	if ownID == 0 || connAddress(stored) != connAddress(rc) || routeChanged(stored, rc) {
		// not saved like this: an access rule may still protect the server it reaches
		if _, err := jitAllowsConn(userID, rc); err != nil {
			jitWriteError(w, err)
			return
		}
	}
	rc.BMC = nil // not part of this test
	if !confirmVaultUse(w, r, stored, rc) {
		return
	}
	routeView := connectionRouteView(rc)
	credView := connectionCredentialView(rc, userID)
	// The proxy (own or folder default) must be one the user may use: "proxy not found"
	// otherwise, without its name.
	if err := validateRoute(userID, ownID, &c); err != nil {
		jsonOK(w, map[string]interface{}{"ok": false, "message": err.Error(), "route": routeView, "credential": credView,
			"steps": []map[string]interface{}{diagStep("route", "fail", 0, err.Error(), "Check the proxy and jump route of this connection or its folder.")}})
		return
	}
	if err := applyFolderDefaults(&c); err != nil { // test the route the connection would use
		databaseDown(w, "read the folder defaults", err)
		return
	}
	c.Host = ensurePort(c.Host, c.Protocol)
	credView = connectionCredentialView(c, userID)
	resolveConnectionAuth(&c)
	if c.Username != "" {
		credView["username"] = c.Username
	}
	if c.authErr != "" {
		jsonOK(w, map[string]interface{}{"ok": false, "error": c.authErr, "message": c.authErr, "route": routeView, "credential": credView,
			"steps": []map[string]interface{}{diagStep("route", "ok", 0, routeLabel(routeView), ""), diagStep("auth", "fail", 0, c.authErr, "Check the key or credential of this connection.")}})
		return
	}

	start := time.Now()
	var detail string
	var err error
	steps := []map[string]interface{}{}
	if isFTP(c) {
		steps = append(steps, diagStep("route", "ok", 0, routeLabel(routeView), ""))
		t0 := time.Now()
		fc, done, e := dialFTP(c)
		if e == nil {
			if wd, e2 := fc.CurrentDir(); e2 == nil {
				detail = "FTP login OK, working directory " + wd
			}
			done()
		}
		err = e
		if err == nil {
			steps = append(steps, diagStep("ftp", "ok", time.Since(t0).Milliseconds(), detail, ""))
		} else {
			steps = append(steps, diagStep("ftp", "fail", time.Since(t0).Milliseconds(), shortNetError(err), "Check the FTP login, the server and the route to it."))
		}
	} else if c.Protocol == "SERIAL" {
		steps = append(steps, diagStep("route", "ok", 0, "local serial device", ""))
		t0 := time.Now()
		if !serialAllowed(userID) {
			err = fmt.Errorf("serial ports of the WRM server are not allowed for this account")
		} else if tio, e := openSerialPath(serialDevDir+hostOnly(c.Host), serialOptionsFrom(c.Options)); e != nil {
			err = e
		} else {
			detail = tio.banner + " Opened."
			tio.close()
		}
		if err == nil {
			steps = append(steps, diagStep("serial", "ok", time.Since(t0).Milliseconds(), detail, ""))
		} else {
			steps = append(steps, diagStep("serial", "fail", time.Since(t0).Milliseconds(), shortNetError(err), "Check the serial device path, its permissions and the serial options."))
		}
	} else if isWeb(c) || isDesktopProtocol(c.Protocol) {
		// Web interfaces and remote desktops: check that the port answers (through the jump hosts, if any).
		steps = append(steps, diagStep("route", "ok", 0, routeLabel(routeView), ""))
		t0 := time.Now()
		var conn net.Conn
		conn, err = dialConnectionTarget(c)
		if err == nil {
			defer conn.Close()
			steps = append(steps, diagStep("tcp", "ok", time.Since(t0).Milliseconds(), "Port "+c.Host+" is reachable", ""))
			detail = "Port " + c.Host + " is reachable"
			if route := jumpPath(c); route != "" {
				detail += " via " + route
			}
			var step map[string]interface{}
			if step, err = testRDPCertificate(conn, c); step != nil {
				steps = append(steps, step)
			}
			if isDesktopProtocol(c.Protocol) {
				if v, gerr := guacdCheck(); gerr != nil {
					detail += " · ⚠ guacd (remote desktop proxy) is not reachable at " + getSetting("guacd_address")
					steps = append(steps, diagStep("guacd", "warn", 0, "guacd is not reachable at "+getSetting("guacd_address"), "Install or start guacd, or fix guacd_address in the settings."))
				} else if guacdOutdated(v) {
					detail += " · guacd " + v + " ready"
					steps = append(steps, diagStep("guacd", "warn", 0, "guacd "+v+" ready", guacdOldText+"."))
				} else {
					detail += " · guacd " + v + " ready"
					steps = append(steps, diagStep("guacd", "ok", 0, "guacd "+v+" ready", ""))
				}
			}
		} else {
			steps = append(steps, diagStep("tcp", "fail", time.Since(t0).Milliseconds(), shortNetError(err), "Check that the service is running on this port and that the route, firewall or proxy allows the connection."))
		}
	} else {
		steps, detail, err = diagnoseSSH(r.Context(), userID, c, fmt.Sprint(credView["label"]))
	}
	ms := time.Since(start).Milliseconds()
	if err != nil {
		out := map[string]interface{}{"ok": false, "message": err.Error(), "latency_ms": ms, "steps": steps, "route": routeView, "credential": credView}
		if hk := asHostKeyError(err); hk != nil {
			out["hostkey"] = hk
			out["message"] = hk.Error()
		}
		jsonOK(w, out)
		return
	}
	jsonOK(w, map[string]interface{}{"ok": true, "message": detail, "latency_ms": ms, "steps": steps, "route": routeView, "credential": credView})
}

// reusesStoredConnectionAuth reports whether a connection test would use stored
// authentication material without a fresh value being supplied in the request.
func reusesStoredConnectionAuth(c, stored Connection) bool {
	// Some protocol handlers consume password/private-key fields directly even
	// when the request supplies a mismatched auth_method (for example FTP).
	// Account for inherited fields before looking at the selected auth method.
	if (c.Password == "" && stored.Password != "") || (c.PrivateKey == "" && stored.PrivateKey != "") {
		return true
	}
	if c.AuthMethod != stored.AuthMethod {
		return false
	}
	switch c.AuthMethod {
	case "PASSWORD":
		return false
	case "KEY":
		return false
	case "KEY_FILE":
		return c.KeyPath == stored.KeyPath
	case "KEY_AUTO":
		return true
	case "KEY_REF":
		return intPtrEq(c.KeyID, stored.KeyID)
	case "CREDENTIAL":
		return intPtrEq(c.CredentialID, stored.CredentialID)
	case "BITWARDEN":
		return c.Options["bitwarden_item"] == stored.Options["bitwarden_item"]
	default:
		return false
	}
}
