package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/bodgit/ntlmssp"
)

// ─── WinRM (WS-Management) client ────────────────────
//
// The AI assistant and the MCP server reach Windows servers through PowerShell remoting:
// WinRM on 5985 (HTTP) or 5986 (HTTPS), reusing an RDP connection's host and credentials.
// This is a small client for exactly what WRM needs: open a cmd shell, run one
// powershell.exe command, read its output, close the shell.
//
// Authentication is NTLM (Negotiate) on one TCP connection. Over plain HTTP every message
// is sealed with the NTLM session key (the "multipart/encrypted" message encryption that
// Windows requires while AllowUnencrypted is false, its default), so neither the
// credentials nor the commands and their output cross the network in clear text. Over
// HTTPS TLS protects the messages and the NTLM exchange carries the channel binding of the
// server certificate (Extended Protection).

const (
	winrmShellURI    = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell/cmd"
	winrmActionBase  = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell/"
	winrmDoneState   = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell/CommandState/Done"
	winrmSoapType    = "application/soap+xml;charset=UTF-8"
	winrmEncProtocol = "application/HTTP-SPNEGO-session-encrypted"
	winrmBoundary    = "Encrypted Boundary"
	winrmOutputMax   = 4 << 20
	// the server answers a Receive after this long when the command printed nothing
	winrmOperationTimeout = 20 * time.Second
)

// winrmTarget is where and how WRM reaches one Windows server.
type winrmTarget struct {
	Host     string // host name or address, without the port
	Port     int
	HTTPS    bool
	Verify   bool   // HTTPS: check the certificate against the system's trusted roots
	Pin      string // HTTPS: SHA-256 of the certificate's public key (SPKI), hex; accepted instead of Verify
	User     string
	Domain   string
	Password string
	// Dial opens the TCP connection (directly, or through the connection's jump host).
	Dial func(ctx context.Context, addr string) (net.Conn, error)
}

func (t winrmTarget) addr() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

func (t winrmTarget) url() string {
	scheme := "http"
	if t.HTTPS {
		scheme = "https"
	}
	return scheme + "://" + t.addr() + "/wsman"
}

// winrmSplitUser turns DOMAIN\user or user@domain into the user and the domain; an
// explicit domain (the RDP connection's domain option) wins.
func winrmSplitUser(user, domain string) (string, string) {
	user = strings.TrimSpace(user)
	if i := strings.Index(user, `\`); i > 0 {
		d := user[:i]
		user = user[i+1:]
		if domain == "" {
			domain = d
		}
	} else if i := strings.LastIndex(user, "@"); i > 0 && domain == "" {
		// UPN: NTLM accepts it as the user name with an empty domain
		return user, ""
	}
	if domain == "." {
		domain = ""
	}
	return user, strings.TrimSpace(domain)
}

// winrmConn is one authenticated connection to a WinRM listener.
type winrmConn struct {
	t       winrmTarget
	conn    net.Conn
	br      *bufio.Reader
	session *ntlmssp.SecuritySession // nil over HTTPS
}

// winrmTestNoAuth lets the tests talk to a fake WS-Management server without NTLM.
var winrmTestNoAuth bool

func winrmOpen(ctx context.Context, t winrmTarget) (*winrmConn, error) {
	if t.Password == "" || t.User == "" {
		return nil, fmt.Errorf("WinRM needs the user name and password of the connection")
	}
	if err := winrmTransportAllowed(t); err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := t.Dial(dctx, t.addr())
	if err != nil {
		return nil, fmt.Errorf("cannot reach WinRM on %s: %v", t.addr(), err)
	}
	c := &winrmConn{t: t, conn: raw}
	var cbt *ntlmssp.ChannelBindings
	if t.HTTPS {
		tc := tls.Client(raw, winrmTLSConfig(t))
		tc.SetDeadline(time.Now().Add(15 * time.Second))
		if err := tc.HandshakeContext(dctx); err != nil {
			raw.Close()
			msg := err.Error()
			if strings.Contains(msg, "protocol version") {
				msg += " (the server offers only TLS 1.0/1.1; enable TLS 1.2 on it)"
			}
			if strings.Contains(msg, "failed to verify certificate") {
				msg += " (the certificate is not trusted: fetch and pin it in the connection's PowerShell remoting settings, or install a certificate from a trusted CA)"
			}
			return nil, fmt.Errorf("TLS with %s failed: %s", t.addr(), msg)
		}
		tc.SetDeadline(time.Time{})
		c.conn = tc
		if certs := tc.ConnectionState().PeerCertificates; len(certs) > 0 {
			cbt = winrmChannelBindings(certs[0])
		}
	}
	c.br = bufio.NewReader(c.conn)
	stop := context.AfterFunc(ctx, func() { c.conn.Close() })
	defer stop()
	if winrmTestNoAuth {
		return c, nil
	}
	if err := c.authenticate(cbt); err != nil {
		c.conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *winrmConn) Close() { c.conn.Close() }

// ─── transport security ───────────────────────────────
//
// NTLM answers with a response derived from the account's password hash. Whoever answers
// on host:5985/5986 (ARP or DNS spoofing in the LAN) receives it and can crack it offline
// or relay it, so the server's identity matters before WRM authenticates. HTTPS is
// trusted when the certificate chains to the system's roots for the host name (Verify) or
// when its public key matches the pin stored on the connection (Pin, trust on first use).
// Plain HTTP and unverified HTTPS stay possible for labs and local accounts unless the
// setting winrm_require_tls is on (forced on Business and Enterprise).

// winrmPinNormalize turns a SHA-256 fingerprint (hex, any case, with or without colons or
// spaces, optionally prefixed sha256:) into 64 lowercase hex digits; "" when invalid.
func winrmPinNormalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "sha256:")
	s = strings.NewReplacer(":", "", " ", "", "-", "").Replace(s)
	if len(s) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(s); err != nil {
		return ""
	}
	return s
}

// winrmCertPin is the pin of a certificate: SHA-256 of its SubjectPublicKeyInfo, so a
// certificate renewed with the same key keeps its pin.
func winrmCertPin(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// winrmCertTrusted reports whether certs chain to the system roots for host.
func winrmCertTrusted(host string, certs []*x509.Certificate) error {
	if len(certs) == 0 {
		return fmt.Errorf("the server sent no certificate")
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	_, err := certs[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter})
	return err
}

// winrmVerifyPeer accepts the server's certificate when it is trusted by the system roots
// (t.Verify) or matches the pin; with neither it accepts any certificate, which
// winrmTransportAllowed only lets through while winrm_require_tls is off.
func winrmVerifyPeer(t winrmTarget, rawCerts [][]byte) error {
	certs := make([]*x509.Certificate, 0, len(rawCerts))
	for _, raw := range rawCerts {
		c, err := x509.ParseCertificate(raw)
		if err != nil {
			return fmt.Errorf("unreadable certificate: %v", err)
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return fmt.Errorf("the server sent no certificate")
	}
	if !t.Verify && t.Pin == "" {
		return nil
	}
	if t.Pin != "" && subtle.ConstantTimeCompare([]byte(winrmCertPin(certs[0])), []byte(t.Pin)) == 1 {
		return nil
	}
	if t.Verify {
		err := winrmCertTrusted(t.Host, certs)
		if err == nil {
			return nil
		}
		if t.Pin == "" {
			return fmt.Errorf("the WinRM certificate of %s is not trusted (%v); fetch and pin it in the connection's PowerShell remoting settings, or install a certificate from a trusted CA", t.Host, err)
		}
	}
	return fmt.Errorf("the WinRM certificate of %s (key sha256:%s) does not match the pinned key; if the server got a new certificate, fetch and pin it again in the connection's settings", t.Host, winrmCertPin(certs[0]))
}

// winrmTLSConfig checks the certificate itself (VerifyConnection), so the standard
// verification is switched off in favour of winrmVerifyPeer: system roots or the pin.
func winrmTLSConfig(t winrmTarget) *tls.Config {
	// The standard check stays on when only the system roots count; with a pin (or with
	// nothing, which winrmTransportAllowed governs) winrmVerifyPeer decides.
	insecureSkipVerify := !t.Verify || t.Pin != ""
	return &tls.Config{
		ServerName:         t.Host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: insecureSkipVerify, // #nosec G402 -- verified in VerifyConnection (system roots or the pinned key)
		// VerifyConnection also runs on resumed sessions (VerifyPeerCertificate would not).
		VerifyConnection: func(cs tls.ConnectionState) error {
			raw := make([][]byte, 0, len(cs.PeerCertificates))
			for _, c := range cs.PeerCertificates {
				raw = append(raw, c.Raw)
			}
			return winrmVerifyPeer(t, raw)
		},
	}
}

// winrmInsecure names what is unprotected about a target's transport ("" when it is HTTPS
// with a verified or pinned certificate).
func winrmInsecure(t winrmTarget) string {
	switch {
	case !t.HTTPS:
		return "http"
	case !t.Verify && t.Pin == "":
		return "unverified"
	}
	return ""
}

// winrmTransportAllowed refuses plain HTTP and unverified HTTPS while winrm_require_tls is on.
func winrmTransportAllowed(t winrmTarget) error {
	if !settingBool("winrm_require_tls") {
		return nil
	}
	switch winrmInsecure(t) {
	case "http":
		return fmt.Errorf("WinRM over plain HTTP is not allowed here (setting winrm_require_tls): switch the connection to HTTPS 5986 with a verified or pinned certificate")
	case "unverified":
		return fmt.Errorf("WinRM over HTTPS without a verified or pinned certificate is not allowed here (setting winrm_require_tls): fetch and pin the certificate in the connection's settings")
	}
	return nil
}

func winrmChannelBindings(cert *x509.Certificate) *ntlmssp.ChannelBindings {
	h := crypto.SHA256
	switch cert.SignatureAlgorithm {
	case x509.SHA384WithRSA, x509.ECDSAWithSHA384, x509.SHA384WithRSAPSS:
		h = crypto.SHA384
	case x509.SHA512WithRSA, x509.ECDSAWithSHA512, x509.SHA512WithRSAPSS:
		h = crypto.SHA512
	}
	d := h.New()
	d.Write(cert.Raw)
	return &ntlmssp.ChannelBindings{ApplicationData: append([]byte(ntlmssp.TLSServerEndPoint+":"), d.Sum(nil)...)}
}

// roundTrip sends one HTTP request on the connection and reads the whole answer.
func (c *winrmConn) roundTrip(body []byte, contentType, auth string, timeout time.Duration) (*http.Response, []byte, error) {
	req, err := http.NewRequest("POST", c.t.url(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "WRM PRO WinRM client")
	req.Header.Set("Connection", "Keep-Alive")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.ContentLength = int64(len(body))
	c.conn.SetDeadline(time.Now().Add(timeout))
	defer c.conn.SetDeadline(time.Time{})
	if err := req.Write(c.conn); err != nil {
		return nil, nil, err
	}
	resp, err := http.ReadResponse(c.br, req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2*winrmOutputMax))
	return resp, data, err
}

func (c *winrmConn) authenticate(cbt *ntlmssp.ChannelBindings) error {
	user, domain := winrmSplitUser(c.t.User, c.t.Domain)
	nc, err := ntlmssp.NewClient(ntlmssp.SetCompatibilityLevel(3), ntlmssp.SetUserInfo(user, c.t.Password), ntlmssp.SetDomain(domain), ntlmssp.SetWorkstation("WRM"))
	if err != nil {
		return err
	}
	neg, err := nc.Authenticate(nil, nil)
	if err != nil {
		return err
	}
	resp, _, err := c.roundTrip(nil, winrmSoapType, "Negotiate "+base64.StdEncoding.EncodeToString(neg), 20*time.Second)
	if err != nil {
		return fmt.Errorf("WinRM on %s did not answer: %v", c.t.addr(), err)
	}
	challenge, ok := winrmNegotiateToken(resp.Header.Values("WWW-Authenticate"))
	if resp.StatusCode != http.StatusUnauthorized || !ok {
		if resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("the WinRM listener on %s does not offer Negotiate (NTLM) authentication (offers: %s)", c.t.addr(), strings.Join(resp.Header.Values("WWW-Authenticate"), ", "))
		}
		return fmt.Errorf("the WinRM listener on %s answered HTTP %d to the login", c.t.addr(), resp.StatusCode)
	}
	am, err := nc.Authenticate(challenge, cbt)
	if err != nil {
		return fmt.Errorf("NTLM: %v", err)
	}
	resp, _, err = c.roundTrip(nil, winrmSoapType, "Negotiate "+base64.StdEncoding.EncodeToString(am), 20*time.Second)
	if err != nil {
		return fmt.Errorf("WinRM on %s closed the connection during the login: %v", c.t.addr(), err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return fmt.Errorf("WinRM login refused for %s: wrong user name or password, or the account may not use WinRM ("+winrmAccounts+")", nonEmpty(c.t.User, "?"))
	default:
		return fmt.Errorf("WinRM login on %s answered HTTP %d", c.t.addr(), resp.StatusCode)
	}
	if !c.t.HTTPS {
		if c.session = nc.SecuritySession(); c.session == nil {
			return fmt.Errorf("NTLM did not agree on message encryption")
		}
	}
	return nil
}

func winrmNegotiateToken(values []string) ([]byte, bool) {
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "Negotiate ") {
				b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(part[len("Negotiate "):]))
				return b, err == nil
			}
		}
	}
	return nil, false
}

// winrmSeal wraps a SOAP message as multipart/encrypted with the NTLM session.
func winrmSeal(s *ntlmssp.SecuritySession, msg []byte) ([]byte, error) {
	sealed, sig, err := s.Wrap(msg)
	if err != nil {
		return nil, err
	}
	if len(sig) != 16 {
		return nil, fmt.Errorf("NTLM produced a %d-byte signature", len(sig))
	}
	var b bytes.Buffer
	b.WriteString("--" + winrmBoundary + "\r\n")
	b.WriteString("\tContent-Type: " + winrmEncProtocol + "\r\n")
	b.WriteString("\tOriginalContent: type=" + winrmSoapType + ";Length=" + strconv.Itoa(len(msg)) + "\r\n")
	b.WriteString("--" + winrmBoundary + "\r\n")
	b.WriteString("\tContent-Type: application/octet-stream\r\n")
	l := make([]byte, 4)
	binary.LittleEndian.PutUint32(l, 16) // the NTLM signature is always 16 bytes
	b.Write(l)
	b.Write(sig)
	b.Write(sealed)
	b.WriteString("--" + winrmBoundary + "--\r\n")
	return b.Bytes(), nil
}

// winrmUnseal reads a multipart/encrypted answer.
func winrmUnseal(s *ntlmssp.SecuritySession, body []byte) ([]byte, error) {
	marker := []byte("application/octet-stream\r\n")
	i := bytes.Index(body, marker)
	if i < 0 {
		return nil, fmt.Errorf("the encrypted WinRM answer has no payload")
	}
	data := body[i+len(marker):]
	data = bytes.TrimSuffix(data, []byte("--"+winrmBoundary+"--\r\n"))
	if len(data) < 4 {
		return nil, fmt.Errorf("the encrypted WinRM answer is too short")
	}
	n := int(binary.LittleEndian.Uint32(data[:4]))
	if n <= 0 || n > 64 || len(data) < 4+n {
		return nil, fmt.Errorf("the encrypted WinRM answer has a bad signature length")
	}
	return s.Unwrap(data[4+n:], data[4:4+n])
}

// post sends one SOAP message and returns the SOAP answer (decrypted).
func (c *winrmConn) post(msg string, timeout time.Duration) ([]byte, error) {
	body, ct := []byte(msg), winrmSoapType
	if c.session != nil {
		sealed, err := winrmSeal(c.session, body)
		if err != nil {
			return nil, err
		}
		body, ct = sealed, `multipart/encrypted;protocol="`+winrmEncProtocol+`";boundary="`+winrmBoundary+`"`
	}
	resp, data, err := c.roundTrip(body, ct, "", timeout)
	if err != nil {
		return nil, err
	}
	if c.session != nil && strings.Contains(resp.Header.Get("Content-Type"), "multipart/encrypted") {
		if data, err = winrmUnseal(c.session, data); err != nil {
			return nil, fmt.Errorf("could not decrypt the WinRM answer: %v", err)
		}
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("WinRM refused the request (HTTP 401)")
	}
	if resp.StatusCode != http.StatusOK {
		if f := winrmFault(data); f.Text != "" {
			return data, f
		}
		return nil, fmt.Errorf("WinRM answered HTTP %d", resp.StatusCode)
	}
	return data, nil
}

// ─── SOAP messages ───────────────────────────────────

func winrmEnvelope(t winrmTarget, action string, selector, options, body string) string {
	var b strings.Builder
	b.WriteString(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" ` +
		`xmlns:w="http://schemas.dmtf.org/wbem/wsman/1/wsman.xsd" xmlns:p="http://schemas.microsoft.com/wbem/wsman/1/wsman.xsd" ` +
		`xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Header>`)
	b.WriteString(`<a:To>` + xmlEscape(t.url()) + `</a:To>`)
	b.WriteString(`<a:ReplyTo><a:Address s:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</a:Address></a:ReplyTo>`)
	b.WriteString(`<w:MaxEnvelopeSize s:mustUnderstand="true">512000</w:MaxEnvelopeSize>`)
	b.WriteString(`<a:MessageID>uuid:` + winrmUUID() + `</a:MessageID>`)
	b.WriteString(`<w:Locale xml:lang="en-US" s:mustUnderstand="false"/><p:DataLocale xml:lang="en-US" s:mustUnderstand="false"/>`)
	b.WriteString(`<w:OperationTimeout>PT` + strconv.Itoa(int(winrmOperationTimeout/time.Second)) + `S</w:OperationTimeout>`)
	b.WriteString(`<w:ResourceURI s:mustUnderstand="true">` + winrmShellURI + `</w:ResourceURI>`)
	b.WriteString(`<a:Action s:mustUnderstand="true">` + action + `</a:Action>`)
	if selector != "" {
		b.WriteString(`<w:SelectorSet><w:Selector Name="ShellId">` + xmlEscape(selector) + `</w:Selector></w:SelectorSet>`)
	}
	b.WriteString(options)
	b.WriteString(`</s:Header><s:Body>` + body + `</s:Body></s:Envelope>`)
	return b.String()
}

func winrmUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// winrmReply holds what WRM reads from an answer.
type winrmReply struct {
	ShellID   string
	CommandID string
	Stdout    []byte
	Stderr    []byte
	Done      bool
	ExitCode  int
}

type winrmFaultErr struct {
	Code string
	Text string
}

func (f winrmFaultErr) Error() string {
	if f.Code != "" {
		return "WinRM error " + f.Code + ": " + f.Text
	}
	return "WinRM error: " + f.Text
}

func winrmFault(data []byte) winrmFaultErr {
	var f winrmFaultErr
	dec := xml.NewDecoder(bytes.NewReader(data))
	in := ""
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch e := tok.(type) {
		case xml.StartElement:
			in = e.Name.Local
			if e.Name.Local == "WSManFault" {
				for _, a := range e.Attr {
					if a.Name.Local == "Code" {
						f.Code = a.Value
					}
				}
			}
		case xml.CharData:
			if txt := strings.TrimSpace(string(e)); txt != "" && (in == "Message" || in == "Text") && len(f.Text) < 600 {
				if f.Text != "" {
					f.Text += " "
				}
				f.Text += txt
			}
		case xml.EndElement:
			in = ""
		}
	}
	return f
}

func winrmParse(data []byte) (winrmReply, error) {
	var r winrmReply
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.StartElement
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return r, fmt.Errorf("unreadable WinRM answer: %v", err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			stack = append(stack, e)
			if e.Name.Local == "CommandState" {
				for _, a := range e.Attr {
					if a.Name.Local == "State" && a.Value == winrmDoneState {
						r.Done = true
					}
				}
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			top := stack[len(stack)-1]
			txt := strings.TrimSpace(string(e))
			switch top.Name.Local {
			case "ShellId":
				r.ShellID = txt
			case "Selector":
				if r.ShellID == "" {
					r.ShellID = txt
				}
			case "CommandId":
				r.CommandID = txt
			case "ExitCode":
				r.ExitCode, _ = strconv.Atoi(txt)
			case "Stream":
				if txt == "" {
					continue
				}
				dec, err := base64.StdEncoding.DecodeString(txt)
				if err != nil {
					continue
				}
				name := ""
				for _, a := range top.Attr {
					if a.Name.Local == "Name" {
						name = a.Value
					}
				}
				if name == "stderr" {
					r.Stderr = append(r.Stderr, dec...)
				} else {
					r.Stdout = append(r.Stdout, dec...)
				}
			}
		}
	}
	return r, nil
}

// ─── running PowerShell ──────────────────────────────

// psEncode is the -EncodedCommand form of a script (base64 of UTF-16LE).
func psEncode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// psScriptMax is the longest script run_powershell accepts (the same limit as run_command).
// The script travels on standard input, so the command line stays short whatever its size.
const psScriptMax = 8000

// psBootstrap is the whole command line: it reads the wrapped script, base64 of UTF-8, from
// standard input and runs it. A long script on the command line itself fails on older
// Windows long before PowerShell's own limit.
const psBootstrap = `$wrmIn = ($input | Out-String) -replace '\s',''; Invoke-Expression ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($wrmIn)))`

// winrmStdinChunk is how many base64 characters go in one Send message, well under the
// smallest default MaxEnvelopeSizekb (150 KB on Windows Server 2012 R2).
const winrmStdinChunk = 32000

// psWrap runs a script so that errors are part of the text output and the exit code says
// whether anything failed; no progress bars, no CLIXML.
func psWrap(script string) string {
	// The script travels as base64 and becomes a script block on the server, so nothing in
	// it can change the wrapper around it.
	b64 := base64.StdEncoding.EncodeToString([]byte(script))
	return `$ProgressPreference='SilentlyContinue'; $ErrorActionPreference='Continue'; try { [Console]::OutputEncoding=[Text.Encoding]::UTF8 } catch {}
$global:wrmFailed = $false
try {
$wrmBlock = [ScriptBlock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + b64 + `')))
& $wrmBlock 2>&1 | ForEach-Object { if ($_ -is [System.Management.Automation.ErrorRecord]) { $global:wrmFailed = $true; 'ERROR: ' + $_.ToString() } else { $_ } } | Out-String -Stream -Width 220
} catch { 'ERROR: ' + $_.Exception.Message; exit 1 }
if ($global:wrmFailed) { exit 1 }
if ($LASTEXITCODE) { exit $LASTEXITCODE }
exit 0`
}

// psClixmlText turns the error stream of powershell.exe into plain text. Errors, warnings and
// verbose messages come as CLIXML. What a program writes to stderr stands around them as it is,
// or in the middle, because PowerShell sends its XML in blocks; so this is no XML parser.
func psClixmlText(s string) string {
	if !strings.Contains(s, "#< CLIXML") {
		return s
	}
	var out []string
	last, depth, label, message := 0, 0, "", false
	upTo := func(end int) { // what stands between the last tag and this one
		text := s[last:end]
		if message {
			text = label + psUnescape(text)
		} else {
			text = strings.TrimLeft(text, "\r\n")
		}
		if text = strings.TrimRight(text, "\r\n "); text != "" && depth == 0 {
			out = append(out, text)
		}
	}
	for _, m := range rePSClixml.FindAllStringSubmatchIndex(s, -1) {
		tag := s[m[0]:m[1]]
		switch {
		case strings.HasPrefix(tag, "<Obj "): // a progress record, with other objects inside
			upTo(m[0])
			depth++
		case tag == "</Obj>":
			depth = max(0, depth-1)
		case depth > 0:
		case tag == "</S>":
			if !message {
				continue
			}
			upTo(m[0])
			message = false
		default: // the mark, <Objs …>, </Objs> or the start of a message
			upTo(m[0])
			message = m[2] >= 0
			if message {
				label = psStreams[strings.ToLower(s[m[2]:m[3]])]
			}
		}
		last = m[1]
	}
	depth = 0
	upTo(len(s))
	return strings.Join(out, "\n")
}

var (
	rePSClixml = regexp.MustCompile(`#< CLIXML|<Objs [^<>]*>|</Objs>|<Obj [^<>]*>|</Obj>|<S S="(\w+)">|</S>`)
	rePSEscape = regexp.MustCompile(`(?:_x[0-9A-Fa-f]{4}_)+`)
)

// psStreams are the streams of PowerShell, with the label PowerShell gives them on the screen.
var psStreams = map[string]string{"warning": "WARNING: ", "verbose": "VERBOSE: ", "debug": "DEBUG: "}

// psUnescape turns a string of CLIXML back: XML entities, and _xHHHH_ for UTF-16 units.
func psUnescape(s string) string {
	return rePSEscape.ReplaceAllStringFunc(html.UnescapeString(s), func(run string) string {
		var units []uint16
		for ; run != ""; run = run[7:] {
			n, _ := strconv.ParseUint(run[2:6], 16, 16)
			if n != '\r' && n != 0x1b {
				units = append(units, uint16(n))
			}
		}
		return string(utf16.Decode(units))
	})
}

// winrmRunPS runs one PowerShell script on the target: stdout and stderr together, the
// exit code, cancellation by the context and a time limit.
func winrmRunPS(ctx context.Context, t winrmTarget, script string, timeout time.Duration) (string, int, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, err := winrmOpen(ctx, t)
	if err != nil {
		return "", -1, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.conn.Close() })
	defer stop()
	call := func(action, sel, opts, body string, wait time.Duration) (winrmReply, error) {
		data, err := c.post(winrmEnvelope(t, action, sel, opts, body), wait)
		if err != nil {
			if ctx.Err() != nil {
				return winrmReply{}, ctx.Err()
			}
			return winrmReply{}, err
		}
		return winrmParse(data)
	}
	shell, err := call("http://schemas.xmlsoap.org/ws/2004/09/transfer/Create", "",
		`<w:OptionSet><w:Option Name="WINRS_NOPROFILE">TRUE</w:Option><w:Option Name="WINRS_CODEPAGE">65001</w:Option></w:OptionSet>`,
		`<rsp:Shell><rsp:InputStreams>stdin</rsp:InputStreams><rsp:OutputStreams>stdout stderr</rsp:OutputStreams></rsp:Shell>`, 30*time.Second)
	if err != nil {
		return "", -1, winrmExplain(err)
	}
	if shell.ShellID == "" {
		return "", -1, fmt.Errorf("WinRM did not open a shell")
	}
	commandID := ""
	defer func() {
		if ctx.Err() == nil {
			call(winrmActionDelete, shell.ShellID, "", "", 10*time.Second)
			return
		}
		// Stopped, or too late: the connection is closed by now, and the server would go on with
		// the command. Another connection ends it.
		go func() {
			defer recoverGo("end a stopped WinRM command")
			winrmEnd(t, shell.ShellID, commandID)
		}()
	}()
	args := "-NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + psEncode(psBootstrap)
	cmd, err := call(winrmActionBase+"Command", shell.ShellID,
		`<w:OptionSet><w:Option Name="WINRS_CONSOLEMODE_STDIN">FALSE</w:Option><w:Option Name="WINRS_SKIP_CMD_SHELL">TRUE</w:Option></w:OptionSet>`,
		`<rsp:CommandLine><rsp:Command>powershell.exe</rsp:Command><rsp:Arguments>`+xmlEscape(args)+`</rsp:Arguments></rsp:CommandLine>`, 30*time.Second)
	if err != nil {
		return "", -1, winrmExplain(err)
	}
	if cmd.CommandID == "" {
		return "", -1, fmt.Errorf("WinRM did not start the command")
	}
	commandID = cmd.CommandID
	// the wrapped script on standard input, in lines of base64, the last one closing stdin
	payload := base64.StdEncoding.EncodeToString([]byte(psWrap(script)))
	for len(payload) > 0 {
		n := min(len(payload), winrmStdinChunk)
		line, end := payload[:n]+"\r\n", ""
		payload = payload[n:]
		if len(payload) == 0 {
			end = ` End="true"`
		}
		if _, err := call(winrmActionBase+"Send", shell.ShellID, "",
			`<rsp:Send><rsp:Stream Name="stdin" CommandId="`+xmlEscape(cmd.CommandID)+`"`+end+`>`+base64.StdEncoding.EncodeToString([]byte(line))+`</rsp:Stream></rsp:Send>`, 30*time.Second); err != nil {
			return "", -1, winrmExplain(err)
		}
	}
	out := &capBuffer{max: winrmOutputMax}
	errOut := &capBuffer{max: winrmOutputMax}
	for {
		r, err := call(winrmActionBase+"Receive", shell.ShellID, "",
			`<rsp:Receive><rsp:DesiredStream CommandId="`+xmlEscape(cmd.CommandID)+`">stdout stderr</rsp:DesiredStream></rsp:Receive>`, winrmOperationTimeout+30*time.Second)
		if err != nil {
			var f winrmFaultErr
			if errors.As(err, &f) && f.Code == "2150858793" {
				continue // the operation timed out without output: ask again
			}
			text := out.String() + psClixmlText(errOut.String())
			if errors.Is(err, context.DeadlineExceeded) {
				return text, -1, fmt.Errorf("the command did not finish within %s", timeout)
			}
			if errors.Is(err, context.Canceled) {
				return text, -1, errAIStopped
			}
			return text, -1, winrmExplain(err)
		}
		out.Write(r.Stdout)
		errOut.Write(r.Stderr)
		if r.Done {
			text := strings.TrimRight(out.String(), "\r\n ")
			if e := strings.TrimSpace(psClixmlText(errOut.String())); e != "" {
				text += "\n" + e
			}
			return strings.ReplaceAll(text, "\r\n", "\n"), r.ExitCode, nil
		}
	}
}

const winrmActionDelete = "http://schemas.xmlsoap.org/ws/2004/09/transfer/Delete"

// winrmEnd terminates a command and closes its shell, over a connection of its own.
func winrmEnd(t winrmTarget, shellID, commandID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := winrmOpen(ctx, t)
	if err != nil {
		logLine("WinRM %s: a stopped command may still run: %v", logSafe(t.Host), err)
		return
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.conn.Close() })
	defer stop()
	send := func(action, body string) error {
		data, err := c.post(winrmEnvelope(t, action, shellID, "", body), 10*time.Second)
		if err == nil {
			_, err = winrmParse(data)
		}
		return err
	}
	if commandID != "" {
		if err := send(winrmActionBase+"Signal", `<rsp:Signal CommandId="`+xmlEscape(commandID)+`"><rsp:Code>http://schemas.microsoft.com/wbem/wsman/1/windows/shell/signal/terminate</rsp:Code></rsp:Signal>`); err != nil {
			logLine("WinRM %s: stop a command: %v", logSafe(t.Host), err)
		}
	}
	if err := send(winrmActionDelete, ""); err != nil { // it ends what still runs in the shell
		logLine("WinRM %s: a stopped command may still run: %v", logSafe(t.Host), err)
	}
}

// winrmAccounts says who may run commands over WinRM. The group Remote Management Users is not
// enough: Windows lets it into PowerShell sessions and WMI, not into the command shell used here.
const winrmAccounts = "it must be a local administrator, or have the rights Read and Execute from \"winrm configSDDL default\" on the server"

// winrmExplain adds what a sysadmin can check to the usual WinRM errors.
func winrmExplain(err error) error {
	var f winrmFaultErr
	if errors.As(err, &f) {
		switch f.Code {
		case "5":
			return fmt.Errorf("%v (access denied: "+winrmAccounts+")", err)
		case "2150859046", "2150858843":
			return fmt.Errorf("%v (the server limits WinRM shells per user; close other sessions or raise MaxShellsPerUser)", err)
		}
	}
	return err
}
