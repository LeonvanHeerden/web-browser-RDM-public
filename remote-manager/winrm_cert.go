package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// winrmCertInfo describes the certificate a WinRM HTTPS listener presents.
type winrmCertInfo struct {
	Pin        string   `json:"pin"` // SHA-256 of the public key (SPKI), hex
	Subject    string   `json:"subject"`
	Issuer     string   `json:"issuer"`
	NotAfter   string   `json:"not_after"`
	Names      []string `json:"names,omitempty"`
	Trusted    bool     `json:"trusted"` // chains to the system roots for the host name
	TrustError string   `json:"trust_error,omitempty"`
	Pinned     bool     `json:"pinned"` // matches the pin saved on the connection
	Address    string   `json:"address"`
}

// winrmFetchCert reads the server's certificate without authenticating: no credentials and
// no NTLM message are sent, so this is safe against an impostor.
func winrmFetchCert(ctx context.Context, t winrmTarget) (winrmCertInfo, error) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := t.Dial(dctx, t.addr())
	if err != nil {
		return winrmCertInfo{}, fmt.Errorf("cannot reach WinRM on %s: %v", t.addr(), err)
	}
	defer raw.Close()
	// Only reads the certificate; nothing is sent after the handshake.
	// No verification and no pin: any certificate is read, and nothing follows the handshake.
	tc := tls.Client(raw, winrmTLSConfig(winrmTarget{Host: t.Host}))
	tc.SetDeadline(time.Now().Add(15 * time.Second))
	if err := tc.HandshakeContext(dctx); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "protocol version") {
			msg += " (the server offers only TLS 1.0/1.1; enable TLS 1.2 on it)"
		}
		return winrmCertInfo{}, fmt.Errorf("TLS with %s failed: %s", t.addr(), msg)
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return winrmCertInfo{}, fmt.Errorf("the server sent no certificate")
	}
	leaf := certs[0]
	info := winrmCertInfo{Pin: winrmCertPin(leaf), Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String(),
		NotAfter: leaf.NotAfter.UTC().Format(time.RFC3339), Address: t.addr()}
	info.Names = append(info.Names, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		info.Names = append(info.Names, ip.String())
	}
	if err := winrmCertTrusted(t.Host, certs); err != nil {
		info.TrustError = err.Error()
	} else {
		info.Trusted = true
	}
	info.Pinned = t.Pin != "" && t.Pin == info.Pin
	return info, nil
}

// POST /api/connections/{id}/winrm-cert {"port": "5986"}: show the certificate of the
// connection's WinRM HTTPS listener so the user can pin it (the pin is saved with the
// connection's options and audited as winrm.pin_set).
func winrmCertHandler(w http.ResponseWriter, r *http.Request, userID int, connID int) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if !settingBool("ai_windows") {
		jsonError(w, "AI and MCP on Windows servers (ai_windows) is turned off", 403)
		return
	}
	var in struct {
		Port string `json:"port"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	c, err := loadConnection(connID)
	if err != nil {
		jsonError(w, "Not found", 404)
		return
	}
	if _, ok := jitRequire(w, r, userID, c.ID, "winrm_cert"); !ok {
		return
	}
	if !strings.EqualFold(c.Protocol, "RDP") {
		jsonError(w, "PowerShell remoting is available on RDP connections only", 400)
		return
	}
	c.authErr = "" // the certificate is read without the connection's credentials
	t, err := winrmTargetForMode(c, "https")
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	t.Port = 5986 // the dialog sends its port field; empty = the HTTPS default
	if p := strings.TrimSpace(in.Port); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			jsonError(w, "invalid WinRM port", 400)
			return
		}
		t.Port = n
	}
	info, err := winrmFetchCert(r.Context(), t)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, info)
}

// auditWinrmPin records a changed WinRM certificate pin (trust on first use, or a renewed key).
func auditWinrmPin(r *http.Request, userID int, name string, connID int, oldPin, newPin string) {
	action := "winrm.pin_set"
	if newPin == "" {
		action = "winrm.pin_removed"
	}
	short := func(p string) string {
		if len(p) > 16 {
			return p[:16] + "…"
		}
		return p
	}
	auditLogRef(r, userID, usernameOf(userID), action, name, map[string]interface{}{"conn_id": connID, "pin": short(newPin), "previous": short(oldPin)}, auditRef{ConnID: connID})
}

// winrmDomainAccount reports whether a WinRM login is a domain account (its NTLM answer
// opens more than this one server).
func winrmDomainAccount(user, domain string) bool {
	user, domain = strings.TrimSpace(user), strings.TrimSpace(domain)
	if domain != "" && domain != "." {
		return true
	}
	if i := strings.Index(user, `\`); i > 0 {
		return user[:i] != "."
	}
	return strings.Contains(user, "@")
}

// winrmInsecureConnections counts the RDP connections with PowerShell remoting over plain
// HTTP or unverified HTTPS, and how many of them log in with a domain account.
func winrmInsecureConnections() (n, domain int) {
	rows, err := db.Query(`SELECT COALESCE(username,''), COALESCE(options,'') FROM connections WHERE upper(protocol)='RDP' AND options LIKE '%"winrm":"http%'`)
	if err != nil {
		return 0, 0
	}
	defer rows.Close()
	for rows.Next() {
		var user, raw string
		if rows.Scan(&user, &raw) != nil {
			continue
		}
		opts := map[string]string{}
		if json.Unmarshal([]byte(raw), &opts) != nil {
			continue
		}
		mode := opts["winrm"]
		if mode != "http" && mode != "https" {
			continue
		}
		t := winrmTarget{HTTPS: mode == "https", Verify: opts["winrm_verify"] == "true", Pin: winrmPinNormalize(opts["winrm_pin"])}
		if winrmInsecure(t) == "" {
			continue
		}
		n++
		if winrmDomainAccount(user, opts["domain"]) {
			domain++
		}
	}
	return n, domain
}
