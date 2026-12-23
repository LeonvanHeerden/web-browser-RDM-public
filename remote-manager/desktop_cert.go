package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// ─── REMOTE DESKTOP: THE CERTIFICATE OF AN RDP SERVER ───
//
// Whoever answers at the address of an RDP server can ask for the password, so the server has
// to prove who it is. Its certificate is nearly always self-signed, and guacd cannot ask the
// user about it. WRM therefore reads the certificate itself before guacd connects and treats
// it like an SSH host key (hostkeys.go): valid for the name, or remembered on first use as
// rdp://host:port, or refused when it changed. guacd 1.6.0 and later then gets the fingerprint
// in cert-fingerprints and accepts only that certificate.
//
// The option ignore_cert turns the check off. It counts as on where it is missing, because
// connections made before v14.54.0 were never checked; every new connection stores "false"
// (newConnectionCertCheck).

// Protocols in the negotiation of an RDP connection (MS-RDPBCGR 2.2.1.1.1 and 2.2.1.2.1).
const (
	rdpProtocolTLS   = 1
	rdpProtocolNLA   = 2
	rdpProtocolNLAEx = 8
)

var errRDPNoTLS = errors.New("the server offers only the old RDP security without a certificate, so WRM cannot check that it is the right server. " +
	"Turn on TLS or NLA on the server. To connect without this check, turn on “Accept any certificate” in the connection's remote desktop options")

// newConnectionCertCheck turns the certificate check on for a new RDP connection that does not
// say anything about it.
func newConnectionCertCheck(c *Connection) {
	if !strings.EqualFold(c.Protocol, "RDP") || c.Options["ignore_cert"] != "" {
		return
	}
	if c.Options == nil {
		c.Options = map[string]string{}
	}
	c.Options["ignore_cert"] = "false"
}

// changedConnectionCertCheck does the same for a changed connection: one that was not RDP is
// new, and one that was keeps its choice when the change does not name it.
func changedConnectionCertCheck(c *Connection, oldProtocol string, old map[string]string) {
	if !strings.EqualFold(oldProtocol, "RDP") {
		newConnectionCertCheck(c)
	} else if c.Options != nil && c.Options["ignore_cert"] == "" && old["ignore_cert"] != "" && strings.EqualFold(c.Protocol, "RDP") {
		c.Options["ignore_cert"] = old["ignore_cert"]
	}
}

// desktopCertChecked reports whether WRM checks the certificate of this desktop's server.
func desktopCertChecked(c Connection, opts map[string]string) bool {
	return strings.EqualFold(c.Protocol, "RDP") && !desktopOption(opts, "ignore_cert", true) && opts["security"] != "rdp"
}

// rdpConnectionsUnchecked counts the RDP connections whose certificate nobody checks.
func rdpConnectionsUnchecked() (n int) {
	rows, err := db.Query(`SELECT COALESCE(options,'') FROM connections WHERE upper(protocol)='RDP'`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		opts := map[string]string{}
		json.Unmarshal([]byte(raw), &opts)
		if !desktopCertChecked(Connection{Protocol: "RDP"}, opts) {
			n++
		}
	}
	return n
}

// desktopCertParams checks the certificate of the RDP server that guacd will reach at host and
// port, and returns the guacd parameters that make guacd accept only this one.
func desktopCertParams(c Connection, opts map[string]string, host string, port int) (map[string]string, error) {
	if !desktopCertChecked(c, opts) {
		return nil, nil
	}
	mode := opts["security"]
	if mode == "any" {
		mode = ""
	}
	// Where WRM cannot see the certificate, guacd remembers it on first use in its own store.
	remember := ""
	if getSetting("host_key_policy") != "strict" {
		remember = "true"
	}
	dial := func(what, addr string) (net.Conn, error) {
		conn, err := dialLocalForUser(c.UserID, "tcp", addr, 10*time.Second)
		if err != nil {
			return nil, fmt.Errorf("WRM cannot reach %s to check its certificate: %s", what, shortNetError(err))
		}
		return conn, nil
	}
	if gw := strings.Trim(opts["gateway_host"], "[]"); gw != "" {
		addr := net.JoinHostPort(gw, firstNonEmpty(opts["gateway_port"], "443"))
		conn, err := dial("the RD Gateway "+addr, addr)
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		sum, err := tlsCertHash(conn, c, "rdgw://", addr)
		if err != nil {
			return nil, err
		}
		// The old RDP security has no certificate. guacd has no mode "NLA or TLS", so without
		// an own choice it is NLA, which Windows uses.
		return map[string]string{"cert-fingerprints": guacFingerprint(sum), "cert-tofu": remember, "security": firstNonEmpty(mode, "nla")}, nil
	}
	if mode == "vmconnect" { // no negotiation that WRM could take part in
		return map[string]string{"cert-tofu": remember}, nil
	}
	name := ensurePort(c.Host, c.Protocol)
	if dockerHostNames[strings.ToLower(host)] {
		if _, err := net.LookupHost(host); err != nil {
			host = "127.0.0.1" // guacd's name for the machine WRM runs on
		}
	}
	conn, err := dial(name, net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	sum, security, err := rdpServerCert(conn, c, name, mode)
	if err != nil {
		return nil, err
	}
	return map[string]string{"cert-fingerprints": guacFingerprint(sum), "security": security}, nil
}

// testRDPCertificate is the certificate step of the connection test, on an open connection to
// the server. Without a check (another protocol, turned off, behind an RD Gateway) it is nil.
func testRDPCertificate(conn net.Conn, c Connection) (map[string]interface{}, error) {
	mode := c.Options["security"]
	if !desktopCertChecked(c, c.Options) || c.Options["gateway_host"] != "" || mode == "vmconnect" {
		return nil, nil
	}
	if mode == "any" {
		mode = ""
	}
	defer time.AfterFunc(20*time.Second, func() { conn.Close() }).Stop() // a channel of a jump host has no deadline
	t0 := time.Now()
	sum, security, err := rdpServerCert(conn, c, ensurePort(c.Host, c.Protocol), mode)
	ms := time.Since(t0).Milliseconds()
	switch {
	case asHostKeyError(err) != nil:
		return diagStep("certificate", "fail", ms, err.Error(), "Compare the fingerprint with the server and accept the certificate if it is expected."), err
	case err != nil:
		return diagStep("certificate", "fail", ms, err.Error(), "Check the Security mode and “Accept any certificate” in the remote desktop options."), err
	}
	return diagStep("certificate", "ok", ms, strings.ToUpper(security)+", SHA256:"+base64.RawStdEncoding.EncodeToString(sum), ""), nil
}

// rdpServerCert negotiates with the RDP server on conn like guacd will, checks its certificate
// and returns its SHA-256 and the security mode for guacd. No mode ("any") becomes the one
// the server chose, so nobody can talk guacd into the old RDP security later. No user name or
// password is sent.
func rdpServerCert(conn net.Conn, c Connection, name, mode string) (sum []byte, security string, err error) {
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	want := uint32(rdpProtocolTLS | rdpProtocolNLA)
	switch mode {
	case "tls":
		want = rdpProtocolTLS
	case "nla-ext":
		want |= rdpProtocolNLAEx
	}
	got, err := rdpNegotiate(conn, want)
	if errors.Is(err, errRDPNoTLS) {
		return nil, "", fmt.Errorf("%s: %w", name, err)
	} else if err != nil {
		return nil, "", fmt.Errorf("%s does not answer like an RDP server: %s", name, shortNetError(err))
	}
	security = firstNonEmpty(mode, "nla")
	if mode == "" && got == rdpProtocolTLS {
		security = "tls"
	}
	sum, err = tlsCertHash(conn, c, "rdp://", name)
	return sum, security, err
}

// rdpNegotiate sends the first message of an RDP connection and returns the protocol the
// server chose.
func rdpNegotiate(conn net.Conn, want uint32) (uint32, error) {
	req := []byte{3, 0, 0, 19, // TPKT: version, length
		14, 0xE0, 0, 0, 0, 0, 0, // X.224 connection request
		1, 0, 8, 0, 0, 0, 0, 0} // RDP_NEG_REQ, requestedProtocols
	binary.LittleEndian.PutUint32(req[15:], want)
	if _, err := conn.Write(req); err != nil {
		return 0, err
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return 0, err
	}
	n := int(binary.BigEndian.Uint16(head[2:]))
	if head[0] != 3 || n < 11 || n > 512 {
		return 0, errors.New("unexpected answer")
	}
	body := make([]byte, n-4)
	if _, err := io.ReadFull(conn, body); err != nil {
		return 0, err
	}
	if body[1]&0xF0 != 0xD0 {
		return 0, errors.New("unexpected answer")
	}
	if len(body) < 15 || body[7] != 2 { // no negotiation response, or a failure (3)
		if len(body) >= 15 && body[7] == 3 && body[11] != 2 && body[11] != 3 { // not: TLS not allowed, no certificate
			return 0, fmt.Errorf("the server refuses this security mode (code %d); try another Security mode", body[11])
		}
		return 0, errRDPNoTLS
	}
	got := binary.LittleEndian.Uint32(body[11:])
	if got == 0 {
		return 0, errRDPNoTLS
	}
	return got, nil
}

// tlsCertHash makes the TLS handshake on conn, checks the certificate like WRM's other pinned
// certificates and returns its SHA-256. c is the desktop connection it is for.
func tlsCertHash(conn net.Conn, c Connection, prefix, addr string) ([]byte, error) {
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	tc := tls.Client(conn, pinnedTLSConfig(prefix, addr, c))
	if err := tc.Handshake(); err != nil {
		if asHostKeyError(err) != nil {
			return nil, err
		}
		return nil, fmt.Errorf("WRM cannot read the certificate of %s: %v. A server that is too old for TLS 1.2 needs “Accept any certificate” in the connection", addr, err)
	}
	sum := sha256.Sum256(tc.ConnectionState().PeerCertificates[0].Raw)
	return sum[:], nil
}

// guacFingerprint writes a fingerprint for cert-fingerprints, the way FreeRDP compares it.
func guacFingerprint(sum []byte) string {
	return "sha256:" + strings.ReplaceAll(fmt.Sprintf("% x", sum), " ", ":")
}
