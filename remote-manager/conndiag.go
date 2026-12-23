package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Connection diagnostics (v14.27.0): display-only stages, route and credential source
// for the Test connection result and the diagnostics panel. Nothing here changes the
// connection logic or reveals a secret (no password, key material or token is returned).

func diagStep(id, status string, ms int64, detail, fix string) map[string]interface{} {
	s := map[string]interface{}{"id": id, "status": status}
	if ms > 0 {
		s["ms"] = ms
	}
	if detail != "" {
		s["detail"] = detail
	}
	if fix != "" {
		s["fix"] = fix
	}
	return s
}

func routeLabel(route map[string]interface{}) string {
	if s, ok := route["label"].(string); ok && s != "" {
		return s
	}
	return "direct"
}

// connectionRouteView describes how WRM reaches the connection (direct, jump hosts,
// proxy, WRM tunnel), with names and hosts only.
func connectionRouteView(c Connection) map[string]interface{} {
	out := map[string]interface{}{"kind": "direct", "label": "direct"}
	chain, err := jumpChain(c)
	if err != nil {
		out["kind"] = "jump"
		out["label"] = "jump host unavailable"
		out["error"] = err.Error()
		return out
	}
	jumps := []map[string]string{}
	names := []string{}
	for _, j := range chain {
		jumps = append(jumps, map[string]string{"name": j.Name, "host": j.Host})
		names = append(names, j.Name)
	}
	if len(jumps) > 0 {
		out["jumps"] = jumps
	}
	rp, perr := proxyOf(c, len(chain) > 0)
	if perr != nil {
		out["error"] = perr.Error()
	}
	if rp != nil {
		p := rp.p
		pm := map[string]interface{}{"name": p.Name, "kind": p.Kind, "host": p.Host, "port": p.Port}
		if p.Kind == "wrm_tunnel" {
			pm["tunnel"] = nonEmpty(p.TunnelName, p.Name)
		}
		out["proxy"] = pm
	}
	switch {
	case len(names) > 0 && rp != nil:
		out["kind"] = "jump+proxy"
		out["label"] = "jump: " + strings.Join(names, " → ") + " → proxy: " + rp.p.Name
	case len(names) > 0:
		out["kind"] = "jump"
		out["label"] = "jump: " + strings.Join(names, " → ")
	case rp != nil && rp.p.Kind == "wrm_tunnel":
		out["kind"] = "tunnel"
		out["label"] = "tunnel: " + nonEmpty(rp.p.TunnelName, rp.p.Name)
	case rp != nil:
		out["kind"] = "proxy"
		out["label"] = "proxy: " + rp.p.Name + " (" + rp.p.Kind + " " + net.JoinHostPort(rp.p.Host, strconv.Itoa(rp.p.Port)) + ")"
	}
	return out
}

// connectionCredentialView names where the login comes from. It is built before
// resolveConnectionAuth replaces key-store and vault references by their secrets.
func connectionCredentialView(c Connection, userID int) map[string]interface{} {
	out := map[string]interface{}{"source": "none", "label": "No login method set"}
	if c.Username != "" {
		out["username"] = c.Username
	}
	switch c.AuthMethod {
	case "PASSWORD", "":
		if c.Password != "" {
			out["source"], out["label"] = "password", "Inline password"
		} else {
			out["label"] = "No password set"
		}
	case "KEY":
		if c.PrivateKey != "" {
			out["source"], out["label"] = "inline_key", "Inline private key"
		} else {
			out["source"], out["label"] = "key", "Private key"
		}
	case "KEY_FILE":
		out["source"], out["label"] = "key_file", "Key file on the WRM server"
		if c.KeyPath != "" {
			out["key_path"] = c.KeyPath
		}
	case "KEY_AUTO":
		out["source"], out["label"] = "key_auto", "Key from ~/.ssh/"
	case "KEY_REF":
		out["source"], out["label"] = "key_store", "SSH key store"
		if c.KeyID != nil && userID > 0 {
			if k, err := loadSSHKey(*c.KeyID, userID); err == nil {
				out["key_name"] = k.Name
				out["key_type"] = k.KeyType
				out["key_created_at"] = k.CreatedAt
				out["key_last_used_at"] = k.LastUsedAt
			}
		}
	case "CREDENTIAL":
		out["source"], out["label"] = "credential", "Credential vault"
		if cr, err := credentialFor(c); err == nil {
			out["credential_name"] = cr.Name
			if cr.Username != "" {
				out["username"] = cr.Username
			}
			if cr.KeyID != nil {
				out["key_store"] = true
			}
			if cr.RotateDays > 0 {
				out["rotate_days"] = cr.RotateDays
				out["rotation_due"] = cr.RotationDue
				out["rotated_at"] = cr.RotatedAt
			}
		}
	case "BITWARDEN":
		out["source"], out["label"] = "bitwarden", "Bitwarden"
	case "WRM_CA":
		out["source"], out["label"] = "wrm_ca", "WRM SSH certificate (CA)"
	}
	return out
}

func isSSHAuthError(err error) bool {
	s := strings.ToLower(fmt.Sprint(err))
	return strings.Contains(s, "unable to authenticate") || strings.Contains(s, "no supported methods remain") ||
		strings.Contains(s, "authentication failed") || strings.Contains(s, "permission denied")
}

// diagnoseSSH tests an SSH/SFTP connection stage by stage: route, DNS, TCP, SSH
// handshake, host key, authentication and a shell or SFTP session.
func diagnoseSSH(ctx context.Context, userID int, c Connection, credLabel string) (steps []map[string]interface{}, detail string, err error) {
	steps = []map[string]interface{}{}
	rv := connectionRouteView(c)
	label := routeLabel(rv)
	if err = validateJump(userID, c.ID, c.JumpID); err != nil {
		return append(steps, diagStep("route", "fail", 0, err.Error(), "Check the jump host of this connection or its folder.")), "", err
	}
	chain, cerr := jumpChain(c)
	if cerr != nil {
		return append(steps, diagStep("route", "fail", 0, cerr.Error(), "Check the jump host chain; a connection cannot include itself.")), "", cerr
	}
	if _, perr := proxyOf(c, len(chain) > 0); perr != nil {
		return append(steps, diagStep("route", "fail", 0, perr.Error(), "Check the proxy choice and the proxy settings.")), "", perr
	}
	steps = append(steps, diagStep("route", "ok", 0, label, ""))
	direct := len(chain) == 0 && (c.ProxyID == nil || *c.ProxyID <= 0)
	if direct {
		host := hostOnly(c.Host)
		if net.ParseIP(host) == nil {
			t0 := time.Now()
			lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			ips, derr := net.DefaultResolver.LookupHost(lookupCtx, host)
			cancel()
			ms := time.Since(t0).Milliseconds()
			if derr != nil {
				steps = append(steps, diagStep("dns", "fail", ms, "Resolving "+host+" failed: "+shortNetError(derr), "Check the host name and the DNS settings of the WRM server."))
				steps = append(steps, diagStep("tcp", "skip", 0, "", ""), diagStep("ssh", "skip", 0, "", ""), diagStep("hostkey", "skip", 0, "", ""), diagStep("auth", "skip", 0, "", ""), diagStep("session", "skip", 0, "", ""))
				return steps, "", fmt.Errorf("DNS lookup for %s failed: %s", host, shortNetError(derr))
			}
			steps = append(steps, diagStep("dns", "ok", ms, strings.Join(ips, ", "), ""))
		} else {
			steps = append(steps, diagStep("dns", "skip", 0, "IP address, no lookup needed", ""))
		}
		t0 := time.Now()
		conn, derr := dialLocalForUser(c.UserID, "tcp", c.Host, 5*time.Second)
		ms := time.Since(t0).Milliseconds()
		if derr != nil {
			steps = append(steps, diagStep("tcp", "fail", ms, shortNetError(derr), "Check that the service is running on this port and that firewalls or network policies allow the connection."))
			steps = append(steps, diagStep("ssh", "skip", 0, "", ""), diagStep("hostkey", "skip", 0, "", ""), diagStep("auth", "skip", 0, "", ""), diagStep("session", "skip", 0, "", ""))
			return steps, "", fmt.Errorf("TCP connection to %s failed: %s", c.Host, shortNetError(derr))
		}
		conn.Close()
		steps = append(steps, diagStep("tcp", "ok", ms, "Connected to "+c.Host, ""))
	} else {
		steps = append(steps, diagStep("dns", "skip", 0, "resolved on the route ("+label+")", ""))
		steps = append(steps, diagStep("tcp", "skip", 0, "opened through the route", ""))
	}
	t0 := time.Now()
	newKeys := []string{}
	client, derr := dialSSH(c, func(host, fp string) { newKeys = append(newKeys, host+" "+fp) })
	ms := time.Since(t0).Milliseconds()
	if derr != nil {
		hk := asHostKeyError(derr)
		switch {
		case hk != nil:
			steps = append(steps, diagStep("ssh", "ok", ms, "SSH handshake reached the server", ""))
			steps = append(steps, diagStep("hostkey", "fail", 0, hk.Error(), "Compare the fingerprint with the server and accept the host key if it is expected (Host keys)."))
			steps = append(steps, diagStep("auth", "skip", 0, "", ""), diagStep("session", "skip", 0, "", ""))
		case isSSHAuthError(derr):
			steps = append(steps, diagStep("ssh", "ok", ms, "SSH handshake OK", ""))
			steps = append(steps, diagStep("hostkey", "ok", 0, "Host key accepted", ""))
			steps = append(steps, diagStep("auth", "fail", 0, derr.Error(), "Check the user name and the password, key or credential source."))
			steps = append(steps, diagStep("session", "skip", 0, "", ""))
		default:
			steps = append(steps, diagStep("ssh", "fail", ms, shortNetError(derr), "Check that sshd is running on this port and supports this SSH client or host key type; check the jump host or proxy route."))
			steps = append(steps, diagStep("hostkey", "skip", 0, "", ""), diagStep("auth", "skip", 0, "", ""), diagStep("session", "skip", 0, "", ""))
		}
		return steps, "", derr
	}
	serverV := string(client.ServerVersion())
	steps = append(steps, diagStep("ssh", "ok", ms, "SSH handshake OK ("+serverV+")", ""))
	hkDetail := "Host key accepted"
	if len(newKeys) > 0 {
		hkDetail += "; new host key saved: " + strings.Join(newKeys, ", ")
	}
	steps = append(steps, diagStep("hostkey", "ok", 0, hkDetail, ""))
	authDetail := "Logged in as " + nonEmpty(c.Username, "(no user name)")
	if credLabel != "" {
		authDetail += " using " + credLabel
	}
	steps = append(steps, diagStep("auth", "ok", 0, authDetail, ""))
	t0 = time.Now()
	se, serr := client.NewSession()
	if serr == nil {
		if strings.EqualFold(c.Protocol, "SFTP") {
			serr = se.RequestSubsystem("sftp")
		} else {
			serr = se.RequestPty("xterm", 24, 80, ssh.TerminalModes{})
		}
		se.Close()
	}
	sms := time.Since(t0).Milliseconds()
	detail = "SSH login OK (" + serverV + ")"
	if route := jumpPath(c); route != "" {
		detail += " via " + route
	}
	if len(newKeys) > 0 {
		detail += " · new host key saved: " + strings.Join(newKeys, ", ")
	}
	if serr != nil {
		fix := "The server did not allow a shell session; check the account's shell and sshd settings."
		if strings.EqualFold(c.Protocol, "SFTP") {
			fix = "The server did not allow the SFTP subsystem; check sshd's Subsystem sftp setting."
		}
		steps = append(steps, diagStep("session", "fail", sms, shortNetError(serr), fix))
		client.Close()
		return steps, detail, fmt.Errorf("login OK, but the session failed: %s", shortNetError(serr))
	}
	okDetail := "Shell/PTY session opened"
	if strings.EqualFold(c.Protocol, "SFTP") {
		okDetail = "SFTP subsystem opened"
	}
	steps = append(steps, diagStep("session", "ok", sms, okDetail, ""))
	client.Close()
	return steps, detail, nil
}
