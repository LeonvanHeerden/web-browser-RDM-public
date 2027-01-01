package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

// ─── REMOTE DESKTOP: RDP / VNC / TELNET via guacd ────
//
// WRM speaks the Guacamole protocol to guacd, the proxy daemon of Apache Guacamole that
// implements RDP, VNC and Telnet, and relays it over a WebSocket to the browser, where
// guacamole-common-js draws the remote screen and sends keyboard and mouse input:
//
//   browser ──/ws/desktop (WebSocket)── WRM ──TCP 4822── guacd ──RDP / VNC / Telnet── server
//
// The browser never chooses the target. WRM performs the handshake itself with the
// stored connection (host, port, user, password, domain and options); afterwards only
// display and input instructions pass, and input instructions are checked against an
// allow-list. Behind a jump host WRM opens a temporary tunnel through the jump hosts and
// gives guacd its local address, so guacd must run on the WRM machine (or in the same
// network namespace — see docker-compose.yml).
//
// The display stream (guacd → browser) is the session recording: it is stored like
// terminal recordings (gzip, SHA-256 in the database) and replayed in the browser.

const guacRecordingFormat = "guacamole+gzip"

// guacReadIdle ends a desktop session whose browser sent nothing (not even its internal
// pings) for this long. Chrome throttles timers of a hidden tab to about once a minute, so
// the limit stays well above that.
const guacReadIdle = 3 * time.Minute

var errGuacSyntax = errors.New("guacamole protocol error")

// guacEncode builds one instruction: LENGTH.VALUE,LENGTH.VALUE,…; (lengths in characters).
func guacEncode(op string, args ...string) []byte {
	var b bytes.Buffer
	el := func(s string) {
		b.WriteString(strconv.Itoa(utf8.RuneCountInString(s)))
		b.WriteByte('.')
		b.WriteString(s)
	}
	el(op)
	for _, a := range args {
		b.WriteByte(',')
		el(a)
	}
	b.WriteByte(';')
	return b.Bytes()
}

// guacReader reads complete instructions from a stream.
type guacReader struct {
	r   *bufio.Reader
	max int
}

func newGuacReader(r io.Reader) *guacReader {
	return &guacReader{r: bufio.NewReaderSize(r, 64*1024), max: 4 << 20}
}

// next returns the raw bytes of the next instruction and its elements (opcode first).
func (g *guacReader) next() ([]byte, []string, error) {
	var raw bytes.Buffer
	var elems []string
	for {
		n, digits := 0, 0
		for {
			c, err := g.r.ReadByte()
			if err != nil {
				return nil, nil, err
			}
			raw.WriteByte(c)
			if c == '.' {
				break
			}
			if c < '0' || c > '9' || digits >= 9 {
				return nil, nil, errGuacSyntax
			}
			n = n*10 + int(c-'0')
			digits++
		}
		if digits == 0 || raw.Len()+n > g.max {
			return nil, nil, errGuacSyntax
		}
		start := raw.Len()
		for i := 0; i < n; i++ { // n characters, each 1–4 bytes of UTF-8
			b0, err := g.r.ReadByte()
			if err != nil {
				return nil, nil, err
			}
			raw.WriteByte(b0)
			extra := 0
			switch {
			case b0 >= 0xF0:
				extra = 3
			case b0 >= 0xE0:
				extra = 2
			case b0 >= 0xC0:
				extra = 1
			}
			for ; extra > 0; extra-- {
				b, err := g.r.ReadByte()
				if err != nil {
					return nil, nil, err
				}
				raw.WriteByte(b)
			}
		}
		elems = append(elems, string(raw.Bytes()[start:]))
		term, err := g.r.ReadByte()
		if err != nil {
			return nil, nil, err
		}
		raw.WriteByte(term)
		switch term {
		case ';':
			return raw.Bytes(), elems, nil
		case ',':
		default:
			return nil, nil, errGuacSyntax
		}
	}
}

// parseGuacMessage splits a WebSocket message from the browser into instructions. Invalid
// UTF-8 is refused: guacd may count its characters differently, and an instruction WRM does
// not allow could then hide inside an element.
func parseGuacMessage(msg []byte) ([][]string, [][]byte, error) {
	if !utf8.Valid(msg) {
		return nil, nil, errGuacSyntax
	}
	g := &guacReader{r: bufio.NewReader(bytes.NewReader(msg)), max: 4 << 20}
	var all [][]string
	var raws [][]byte
	for {
		raw, el, err := g.next()
		if err == io.EOF && len(all) > 0 {
			return all, raws, nil
		}
		if err != nil {
			return nil, nil, errGuacSyntax
		}
		all = append(all, el)
		raws = append(raws, append([]byte(nil), raw...))
	}
}

// Instructions the browser may send after the handshake (input, clipboard, file and
// audio streams, acknowledgements). Everything else is dropped.
var guacClientOps = map[string]bool{
	"ack": true, "argv": true, "audio": true, "blob": true, "clipboard": true, "disconnect": true, "end": true,
	"file": true, "get": true, "key": true, "mouse": true, "nest": true, "nop": true, "pipe": true, "put": true,
	"size": true, "sync": true, "touch": true,
}

// Input instructions (not allowed for read-only viewers).
var guacInputOps = map[string]bool{"key": true, "mouse": true, "touch": true, "clipboard": true, "file": true, "pipe": true, "put": true, "argv": true, "audio": true}

// desktopClientOpAllowed is the administrator's half of the connection sandbox: clipboard
// and file streams need the setting. desktopSandbox adds the connection's own switches.
func desktopClientOpAllowed(op string) bool {
	if !guacClientOps[op] {
		return false
	}
	switch op {
	case "clipboard":
		return settingBool("desktop_clipboard")
	case "file", "put", "get":
		return settingBool("desktop_file_transfer")
	}
	return true
}

func isDesktopProtocol(p string) bool {
	switch strings.ToUpper(p) {
	case "RDP", "VNC", "TELNET":
		return true
	}
	return false
}

// ─── connection options ───────────────────────────────

// desktopOptionSpec lists the options a connection may set, with allowed values ("" = free text).
var desktopOptionSpec = map[string]map[string][]string{
	"RDP": {
		"domain": nil, "security": {"any", "nla", "nla-ext", "tls", "rdp", "vmconnect"}, "ignore_cert": {"true", "false"},
		"console": {"true", "false"}, "color_depth": {"8", "16", "24", "32"}, "resize": {"display-update", "reconnect", "none"},
		"layout": {"en-us-qwerty", "en-gb-qwerty", "de-de-qwertz", "de-ch-qwertz", "fr-fr-azerty", "fr-ch-qwertz", "fr-be-azerty",
			"it-it-qwerty", "es-es-qwerty", "es-latam-qwerty", "pt-br-qwerty", "pt-pt-qwerty", "sv-se-qwerty", "da-dk-qwerty",
			"no-no-qwerty", "fi-fi-qwerty", "hu-hu-qwertz", "ja-jp-qwerty", "tr-tr-qwerty", "failsafe"},
		"audio": {"true", "false"}, "clipboard": {"true", "false"}, "file_transfer": {"true", "false"}, "wallpaper": {"true", "false"}, "initial_program": nil,
		"gateway_host": nil, "gateway_port": nil, "gateway_user": nil, "gateway_domain": nil,
		// PowerShell remoting for the AI assistant and MCP (ai_winrm.go)
		"winrm": {"off", "http", "https"}, "winrm_port": nil, "winrm_verify": {"true", "false"},
		"winrm_pin": nil, // SHA-256 of the WinRM certificate's public key (winrm.go)
	},
	"VNC": {
		"color_depth": {"8", "16", "24", "32"}, "read_only": {"true", "false"}, "clipboard": {"true", "false"},
		"cursor": {"local", "remote"},
		// The protocol has ISO 8859-1 only, and servers such as TigerVNC keep to it; x11vnc sends UTF-8.
		"clipboard_encoding": {"UTF-8", "ISO8859-1", "CP1252"},
		"status_check":       {"true", "false"}, // status.go
	},
	"TELNET": {
		"font_size": {"10", "11", "12", "13", "14", "16", "18", "20"}, "color_scheme": {"gray-black", "black-white", "green-black", "white-black"},
		"username_regex": nil, "password_regex": nil, "clipboard": {"true", "false"},
	},
}

// normalizeDesktopOptions keeps the options valid for the protocol.
func normalizeDesktopOptions(protocol string, in map[string]string) (map[string]string, error) {
	spec := desktopOptionSpec[strings.ToUpper(protocol)]
	out := map[string]string{}
	for k, v := range in {
		v = strings.TrimSpace(v)
		allowed, ok := spec[k]
		if !ok || v == "" {
			continue
		}
		if len(v) > 200 || strings.ContainsAny(v, "\r\n") {
			return nil, fmt.Errorf("option %s is too long", k)
		}
		if allowed != nil {
			found := false
			for _, a := range allowed {
				found = found || a == v
			}
			if !found {
				return nil, fmt.Errorf("invalid value for %s", k)
			}
		}
		if k == "gateway_port" || k == "winrm_port" {
			if p, err := strconv.Atoi(v); err != nil || p < 1 || p > 65535 {
				return nil, fmt.Errorf("invalid gateway port")
			}
		}
		if k == "winrm_pin" {
			if v = winrmPinNormalize(v); v == "" {
				return nil, fmt.Errorf("invalid WinRM certificate pin: expected the SHA-256 fingerprint (64 hex digits)")
			}
		}
		out[k] = v
	}
	return out, nil
}

// guacParams builds the guacd connection parameters for c.
func guacParams(c Connection, opts map[string]string, host string, port int, tz string) map[string]string {
	on := func(k string, def bool) bool { return desktopOption(opts, k, def) }
	tf := func(b bool) string {
		if b {
			return "true"
		}
		return ""
	}
	p := map[string]string{"hostname": host, "port": strconv.Itoa(port), "username": c.Username, "password": c.Password}
	// guacd's SFTP is a second login to an SSH server: without WRM's host key check, with the
	// desktop's own password by default, and the desktop fails when it fails. It stays off
	// whatever the switches say; files of SSH servers have the file manager.
	p["enable-sftp"] = ""
	sandbox := newDesktopSandbox(c.Protocol, opts)
	clipboard, files := sandbox.clipboardOn(), sandbox.filesOn()
	switch strings.ToUpper(c.Protocol) {
	case "RDP":
		p["domain"] = opts["domain"]
		p["security"] = firstNonEmpty(opts["security"], "any")
		p["ignore-cert"] = tf(on("ignore_cert", true))
		p["console"] = tf(on("console", false))
		p["color-depth"] = opts["color_depth"]
		p["resize-method"] = firstNonEmpty(opts["resize"], "display-update")
		if opts["resize"] == "none" {
			p["resize-method"] = ""
		}
		p["server-layout"] = opts["layout"]
		p["disable-audio"] = tf(!on("audio", false))
		p["disable-copy"] = tf(!clipboard)
		p["disable-paste"] = tf(!clipboard)
		p["enable-wallpaper"] = tf(on("wallpaper", false))
		p["enable-font-smoothing"] = "true"
		p["initial-program"] = opts["initial_program"]
		p["client-name"] = "WRM"
		p["timezone"] = tz
		p["gateway-hostname"] = opts["gateway_host"]
		p["gateway-port"] = opts["gateway_port"]
		p["gateway-username"] = opts["gateway_user"]
		p["gateway-domain"] = opts["gateway_domain"]
		if opts["gateway_host"] != "" { // the RD Gateway uses the same password
			p["gateway-password"] = c.Password
		}
		p["enable-drive"] = tf(files)
		p["enable-printing"] = tf(files)
		if files {
			// The drive is a new folder on guacd's machine for this session only. guacd must
			// never get an empty drive-path: it would share its whole file system.
			p["drive-name"] = "WRM"
			p["drive-path"] = desktopDrivePrefix + randomToken(12)
			p["create-drive-path"] = "true"
			p["printer-name"] = "WRM PDF"
		}
	case "VNC":
		p["color-depth"] = opts["color_depth"]
		p["read-only"] = tf(on("read_only", false))
		p["cursor"] = firstNonEmpty(opts["cursor"], "local")
		if p["cursor"] == "local" {
			p["cursor"] = ""
		}
		p["disable-copy"] = tf(!clipboard)
		p["disable-paste"] = tf(!clipboard)
		// No "autoretry": guacd would repeat a wrong password too, and a VNC server blocks the
		// address after a few of them.
		p["clipboard-encoding"] = firstNonEmpty(opts["clipboard_encoding"], "UTF-8")
	case "TELNET":
		p["disable-copy"] = tf(!clipboard)
		p["disable-paste"] = tf(!clipboard)
		p["font-size"] = firstNonEmpty(opts["font_size"], "12")
		p["color-scheme"] = opts["color_scheme"]
		p["terminal-type"] = "xterm-256color"
		p["scrollback"] = "2000"
		p["username-regex"] = opts["username_regex"]
		p["password-regex"] = opts["password_regex"]
	}
	return p
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// guacHandshake selects the protocol, answers guacd's "args" with the parameters and
// waits for "ready". It returns guacd's connection id and the protocol version.
func guacHandshake(conn net.Conn, gr *guacReader, protocol string, params map[string]string, width, height, dpi int, tz string) (string, string, error) {
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	defer conn.SetDeadline(time.Time{})
	if _, err := conn.Write(guacEncode("select", strings.ToLower(protocol))); err != nil {
		return "", "", err
	}
	// guacd answers "select" at once. A paused Docker Desktop still accepts the TCP
	// connection on the published port but never answers: say so before the browser
	// gives up on its own (15 s without data).
	conn.SetReadDeadline(time.Now().Add(time.Duration(guacdAnswerTimeout.Load())))
	_, el, err := gr.next()
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return "", "", fmt.Errorf("guacd at %s accepted the connection but does not answer. If guacd runs in Docker Desktop, check that Docker is running and not paused (Resume)", conn.RemoteAddr())
		}
		return "", "", fmt.Errorf("guacd: %v", err)
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	if el[0] == "error" {
		return "", "", fmt.Errorf("guacd: %s", strings.Join(el[1:], " "))
	}
	if el[0] != "args" {
		return "", "", fmt.Errorf("guacd: unexpected %q", el[0])
	}
	if params["cert-fingerprints"] != "" && params["gateway-hostname"] == "" && !slices.Contains(el, "cert-fingerprints") {
		// guacd before 1.6.0 cannot compare fingerprints and would refuse every self-signed
		// certificate: WRM's own check a moment ago has to do.
		params["ignore-cert"] = "true"
	}
	version := ""
	values := make([]string, len(el)-1)
	for i, name := range el[1:] {
		if strings.HasPrefix(name, "VERSION_") {
			version, values[i] = name, name
			continue
		}
		values[i] = params[name]
	}
	var hs bytes.Buffer
	hs.Write(guacEncode("size", strconv.Itoa(width), strconv.Itoa(height), strconv.Itoa(dpi)))
	hs.Write(guacEncode("audio", "audio/L8", "audio/L16"))
	hs.Write(guacEncode("video"))
	hs.Write(guacEncode("image", "image/png", "image/jpeg", "image/webp"))
	if version != "" && tz != "" { // protocol 1.1+
		hs.Write(guacEncode("timezone", tz))
	}
	hs.Write(guacEncode("connect", values...))
	if _, err := conn.Write(hs.Bytes()); err != nil {
		return "", "", err
	}
	for {
		_, el, err = gr.next()
		if err != nil {
			return "", "", fmt.Errorf("guacd: %v", err)
		}
		switch el[0] {
		case "ready":
			id := ""
			if len(el) > 1 {
				id = el[1]
			}
			return id, version, nil
		case "error":
			return "", "", fmt.Errorf("%s", guacErrorText(el))
		}
	}
}

// guacErrorText turns an "error" instruction into a readable message.
func guacErrorText(el []string) string {
	msg, code := "", 0
	if len(el) > 1 {
		msg = el[1]
	}
	if len(el) > 2 {
		code, _ = strconv.Atoi(el[2])
	}
	known := map[int]string{
		512: "remote desktop proxy error", 513: "the remote desktop proxy is busy", 514: "the server did not respond in time",
		515: "the server reported an error", 516: "not found", 518: "the connection was closed", 519: "the server is not reachable",
		520: "the server is unavailable", 521: "another session took over", 522: "the session timed out", 523: "the session was closed",
		769: "login failed (wrong user name or password)", 771: "access denied by the server", 776: "the browser did not respond in time",
	}
	if k, ok := known[code]; ok {
		if msg != "" && !strings.EqualFold(msg, k) {
			return k + " (" + msg + ")"
		}
		return k
	}
	if msg == "" {
		return "remote desktop error " + strconv.Itoa(code)
	}
	return msg
}

// guacdCheck tells whether guacd answers (for the admin overview and error messages).
func guacdCheck() (string, error) { return guacdCheckAt(getSetting("guacd_address")) }

func guacdCheckAt(addr string) (string, error) {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	conn.Write(guacEncode("select", "rdp"))
	_, el, err := newGuacReader(conn).next()
	if err != nil {
		return "", err
	}
	if el[0] != "args" {
		return "", fmt.Errorf("unexpected answer %q", el[0])
	}
	return guacdVersion(el[1:]), nil
}

// guacdCurrent is what guacdVersion says about guacd 1.6.0 and later.
const guacdCurrent = "1.6+"

// guacdVersion names the version of guacd by the parameters it accepts for RDP. guacd does
// not tell its version: the protocol version it sends first is 1.5.0 in 1.5.x and 1.6.0.
func guacdVersion(args []string) string {
	v := "1.0"
	for i, a := range args {
		if a == "cert-fingerprints" { // new in 1.6.0
			return guacdCurrent
		}
		if p, ok := strings.CutPrefix(a, "VERSION_"); ok && i == 0 {
			if n := strings.Split(p, "_"); len(n) >= 2 {
				v = n[0] + "." + n[1]
			}
		}
	}
	return v
}

func guacdOutdated(version string) bool { return version != guacdCurrent }

const guacdOldText = "guacd is older than 1.6.0. Versions up to 1.5.5 have a known security hole (CVE-2024-35164: a Telnet server can run code in guacd), and they cannot be told which RDP certificate to accept. Update guacd: with Docker use the image guacamole/guacd:1.6.0; for the container wrm-guacd run the WRM program with -setup-guacd"

// ─── recording ────────────────────────────────────────

type guacRecorder struct {
	relPath   string
	file      *os.File
	gz        *gzip.Writer
	sum       hash.Hash
	stored    int64
	data      int64
	max       int64
	limit     int64 // the next size that watch hears of; 0 = none
	truncated bool
	start     time.Time
	err       error
	watch     recWatch
}

func (rf *recFile) guacRecorder(maxBytes int64, watch recWatch) *guacRecorder {
	g := &guacRecorder{relPath: rf.rel, file: rf.f, sum: sha256.New(), max: maxBytes, limit: maxBytes, start: time.Now(), watch: watch}
	g.gz, _ = gzip.NewWriterLevel(countWriter{&hashingWriter{w: rf.f, h: g.sum}, &g.stored}, gzip.BestSpeed)
	return g
}

func (g *guacRecorder) stop(err error) {
	if g.err == nil && err != nil {
		g.err = err
		g.watch.failed(err)
	}
}

func (g *guacRecorder) write(raw []byte) {
	if g.truncated || g.err != nil {
		return
	}
	if g.limit > 0 && g.stored >= g.limit {
		if !g.watch.atLimit(g.limit) {
			g.truncated = true
			return
		}
		g.limit += g.max
	}
	n, err := g.gz.Write(raw)
	g.data += int64(n)
	g.stop(err)
}

func (g *guacRecorder) close() recordingInfo {
	g.stop(g.gz.Close())
	g.stop(g.file.Close())
	return recordingInfo{RelPath: g.relPath, Size: g.stored, DataBytes: g.data, SHA256: hex.EncodeToString(g.sum.Sum(nil)),
		DurationMs: time.Since(g.start).Milliseconds(), Truncated: g.truncated}
}

// ─── WebSocket ───────────────────────────────────────

var desktopUpgrader = websocket.Upgrader{CheckOrigin: checkWSOrigin, ReadBufferSize: 32 * 1024, WriteBufferSize: 128 * 1024,
	Subprotocols: []string{"guacamole"}}

// GET /ws/desktop?id=&width=&height=&dpi=&tz=[&share_token=]
func desktopWSHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("share_id") != "" && !exactShareWSOrigin(r) {
		http.Error(w, "WebSocket origin rejected", http.StatusForbidden)
		return
	}
	id, _ := strconv.Atoi(q.Get("id"))
	acc, _, denyMsg := authorizeConnection(r, id, PermTerminal)
	ws, err := desktopUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	closeWS := func() {
		ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(2*time.Second))
	}
	defer func() { closeWS(); wsHangUp(ws, nil) }()
	ws.SetReadLimit(8 << 20)
	var wsMu sync.Mutex
	send := func(b []byte) error {
		wsMu.Lock()
		defer wsMu.Unlock()
		ws.SetWriteDeadline(time.Now().Add(30 * time.Second))
		return ws.WriteMessage(websocket.TextMessage, b)
	}
	fail := func(msg string, code int) {
		send(guacEncode("", "wrm"))
		send(guacEncode("error", msg, strconv.Itoa(code)))
	}
	if acc == nil {
		fail(denyMsg, 771)
		return
	}
	if !settingBool("desktop_enabled") {
		fail("Remote desktop is turned off by the administrator.", 771)
		return
	}
	c, err := loadConnection(id)
	if err != nil || !isDesktopProtocol(c.Protocol) {
		fail("This is not a remote desktop connection.", 768)
		return
	}
	c = acc.withConnection(c, "")
	if c.authErr != "" {
		fail(c.authErr, 769)
		return
	}
	width, _ := strconv.Atoi(q.Get("width"))
	height, _ := strconv.Atoi(q.Get("height"))
	dpi, _ := strconv.Atoi(q.Get("dpi"))
	if width < 200 || width > 8192 {
		width = 1280
	}
	if height < 150 || height > 8192 {
		height = 800
	}
	if dpi < 48 || dpi > 480 {
		dpi = 96
	}
	tz := q.Get("tz")
	if len(tz) > 64 || strings.ContainsAny(tz, " \r\n,;") {
		tz = ""
	}

	touchQuick(c.ID)
	ta, err := startDesktopSession(r, acc, c)
	if err != nil {
		fail(err.Error()+".", 519)
		return
	}
	actorID, actorName := acc.actor()
	route := jumpPath(c)

	// Target address as guacd sees it: the server itself, or a tunnel through the jump hosts.
	addr := ensurePort(c.Host, c.Protocol)
	host, portS, err := net.SplitHostPort(addr)
	if err != nil {
		ta.failed("invalid host")
		fail("Invalid host in the connection.", 768)
		return
	}
	port, _ := strconv.Atoi(portS)
	var tunnelKey string
	if needsRoute(c) {
		// guacd connects to a local relay that goes through the jump hosts and / or the proxy.
		tunnelKey = "g" + ta.UID
		def := tunnelDef{ConnID: c.ID, UserID: c.UserID, Name: c.Name, Kind: "local", BindHost: firstNonEmpty(getSetting("desktop_tunnel_bind"), "127.0.0.1"),
			TargetHost: host, TargetPort: port, StartMode: "manual"}
		t, err := tunnelMgr.startEphemeral(tunnelKey, def, c, acc.live(c.ID, PermTerminal), "desktop", r)
		if err != nil {
			ta.failed(err.Error())
			fail("Route "+route+": "+err.Error(), 519)
			return
		}
		defer tunnelMgr.stop(tunnelKey, 0, "desktop session ended")
		lh, lp, _ := net.SplitHostPort(t.view().Listen)
		if lh == "0.0.0.0" || lh == "::" || lh == "" {
			lh = "127.0.0.1"
		}
		host = lh
		port, _ = strconv.Atoi(lp)
	}

	opts, err := loadConnectionOptions(c.ID)
	if err != nil {
		ta.failed(err.Error())
		fail(err.Error()+".", 519)
		return
	}
	target, err := desktopTarget(r.Context(), c, opts, host, port, tunnelKey != "")
	if err != nil {
		ta.failed(err.Error())
		fail("Connection refused: "+err.Error()+".", 519)
		return
	}
	cert, err := desktopCertParams(c, opts, target, port)
	if err != nil {
		ta.failed(err.Error())
		if hk := asHostKeyError(err); hk != nil { // WRM's own instruction: the page offers to trust it
			send(guacEncode("", "wrm"))
			send(guacEncode("wrm-hostkey", hk.Kind, hk.Host, hk.KeyType, hk.Expected, hk.Got, strconv.FormatBool(acc.Share == nil)))
		}
		fail(err.Error(), 519)
		return
	}

	gconn, err := net.DialTimeout("tcp", getSetting("guacd_address"), 5*time.Second)
	if err != nil {
		// On Windows and macOS WRM can start the official guacd container itself.
		// Give a stopped container a few seconds, then let the first click work.
		if ok, perr := guacdPrepare(12 * time.Second); ok {
			gconn, err = net.DialTimeout("tcp", getSetting("guacd_address"), 5*time.Second)
		} else {
			guacdStartAsync()
			ta.failed("guacd not reachable: " + err.Error())
			fail(guacdFailureMessage(perr), 512)
			return
		}
	}
	if err != nil {
		ta.failed("guacd not reachable: " + err.Error())
		fail(guacdFailureMessage(err), 512)
		return
	}
	guacdSessions.Add(1)
	defer guacdSessions.Add(-1)
	defer guacdHangUp(gconn)
	gr := newGuacReader(gconn)
	params := guacParams(c, opts, target, port, tz)
	maps.Copy(params, cert)
	if drive := params["drive-path"]; drive != "" {
		desktopDrives.Store(drive, true)
		defer func() {
			guacdHangUp(gconn)
			removeDesktopDrive(drive)
		}()
	}
	sandbox := newDesktopSandbox(c.Protocol, opts)
	sandbox.maxUpload = int64(settingInt("max_upload_mb")) << 20
	sandbox.onFile = func(f *desktopFile) { logDesktopFile(r, acc, c, f) }
	defer sandbox.closeAll()
	if _, _, err := guacHandshake(gconn, gr, c.Protocol, params, width, height, dpi, tz); err != nil {
		ta.failed(err.Error())
		fail(err.Error(), 512)
		return
	}

	// Register like a terminal: administrators see it and can end it; revocation applies.
	ts := newTermSession(r, acc, c)
	ts.Desktop = true
	var endStatus atomic.Value
	endStatus.Store("closed")
	var once sync.Once
	ts.kill = func(reason string) {
		once.Do(func() {
			endStatus.Store("killed")
			send(guacEncode("error", reason, "523"))
			guacdHangUp(gconn)
			time.AfterFunc(wsCloseWait, func() { ws.Close() })
		})
	}
	registerTerminal(ts)
	// Leaving the registry is the last step: a shutdown waits for it before the database closes.
	defer unregisterTerminal(ts.ID)
	if tunnelKey != "" {
		defer tunnelMgr.stop(tunnelKey, 0, "desktop session ended")
	}
	ta.recStopped = func() { send(guacEncode("wrm-recording", "false")) }
	recorded := ta.desktopConnected(c.Protocol, route)
	defer func() { ta.desktopEnd(endStatus.Load().(string)) }()
	// The handshake can take long: the access may be gone by now.
	if !liveAdmit(ts.access, ts.kill) {
		return
	}

	// The first message tells guacamole-common-js the tunnel is open (internal opcode + id).
	if send(guacEncode("", ta.UID)) != nil {
		return
	}
	// WRM's own instruction (ignored by guacamole-common-js, read by the WRM page): session
	// info and what the sandbox allows in this session.
	send(guacEncode("wrm-session", strconv.FormatInt(ta.ID, 10), strconv.FormatBool(recorded), route,
		sandbox.state("clipboard"), sandbox.state("file_transfer")))

	done := make(chan struct{})
	var doneOnce sync.Once
	finish := func() { doneOnce.Do(func() { close(done) }) }
	// pumps are the goroutines below. The handler waits for them before it closes the recording
	// and writes the end of the session: they use both.
	var pumps sync.WaitGroup

	// guacd answers "ready" before it reaches the remote desktop. If the target never
	// answers (firewall drops the packets, NLA or the security mode hangs), guacd sends
	// nothing but keep-alives and the browser would show "Connecting" for ever. Without
	// a first frame in time WRM ends the session with a message that says where it hangs.
	var firstFrame atomic.Bool
	pumps.Go(func() {
		defer recoverGo("desktop session")
		wait := time.Duration(desktopFirstFrameTimeout.Load())
		tm := time.NewTimer(wait)
		defer tm.Stop()
		select {
		case <-done:
			return
		case <-tm.C:
		}
		if firstFrame.Load() {
			return
		}
		msg := desktopNoFrameMessage(c.Protocol, host, port, route, wait)
		auditLogRef(r, actorID, actorName, "desktop.error", c.Name, map[string]interface{}{"error": truncateStr(msg, 300)}, ta.ref())
		endStatus.Store("failed")
		send(guacEncode("error", msg, "516"))
		time.Sleep(200 * time.Millisecond)
		finish()
	})

	// guacd → browser: complete instructions, batched into WebSocket messages.
	pumps.Go(func() {
		defer recoverGo("desktop session")
		defer finish()
		var batch bytes.Buffer
		for {
			raw, el, err := gr.next()
			if err != nil {
				if batch.Len() > 0 {
					send(batch.Bytes())
				}
				return
			}
			if el[0] == "error" && len(el) >= 3 {
				// guacd names no address ("server unreachable?"): add the target the
				// connection points at, so a wrong host is visible at once.
				el = []string{"error", el[1] + " (target " + addr + desktopRouteNote(route) + ")", el[2]}
				raw = guacEncode(el[0], el[1:]...)
			}
			v := sandbox.check(fromGuacd, el)
			if v.reply != nil {
				gconn.Write(v.reply)
			}
			if !v.pass {
				raw = nil
			} else if v.data {
				ta.BytesOu.Add(int64(len(raw)))
			} else {
				ta.desktopOutput(raw)
			}
			if el[0] == "sync" {
				firstFrame.Store(true)
			}
			if el[0] == "error" {
				msg := guacErrorText(el)
				auditLogRef(r, actorID, actorName, "desktop.error", c.Name, map[string]interface{}{"error": truncateStr(msg, 300)}, ta.ref())
				endStatus.Store("failed")
			}
			batch.Write(raw)
			if batch.Len() > 0 && (batch.Len() >= 16*1024 || gr.r.Buffered() == 0) {
				if send(batch.Bytes()) != nil {
					return
				}
				batch.Reset()
			}
			if el[0] == "disconnect" {
				return
			}
		}
	})

	// browser → guacd: allowed instructions only; internal pings are answered here.
	pumps.Go(func() {
		defer recoverGo("desktop session")
		defer finish()
		for {
			// The browser pings every few hundred milliseconds: a client that vanished without
			// closing (sleep, NAT drop) ends the session after a few minutes instead of holding
			// guacd, the jump tunnel and the SSH connection until TCP gives up.
			_ = ws.SetReadDeadline(time.Now().Add(guacReadIdle))
			_, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			ins, raws, err := parseGuacMessage(msg)
			if err != nil {
				continue
			}
			for i, el := range ins {
				switch {
				case el[0] == "": // internal: ping → pong
					if len(el) > 1 && el[1] == "ping" {
						send(raws[i])
					}
				case guacClientOps[el[0]]:
					v := sandbox.check(fromBrowser, el)
					if v.reply != nil {
						send(v.reply)
					}
					if !v.pass {
						continue
					}
					if guacInputOps[el[0]] {
						ta.BytesIn.Add(int64(len(raws[i])))
					}
					if _, err := gconn.Write(raws[i]); err != nil {
						return
					}
				}
			}
		}
	})
	<-done
	guacdHangUp(gconn)
	closeWS()
	defer time.AfterFunc(wsCloseWait, func() { ws.Close() }).Stop() // a browser that does not answer
	pumps.Wait()
}

// guacdHangUp ends the desktop in guacd. Closing the connection is not enough: guacd notices
// that when it next draws something, or after 15 seconds, and stays logged in until then.
func guacdHangUp(conn net.Conn) {
	conn.SetWriteDeadline(time.Now().Add(time.Second))
	conn.Write(guacEncode("disconnect"))
	conn.Close()
}

func desktopRouteNote(route string) string {
	if route == "" {
		return ""
	}
	return " via " + route
}

// guacdAnswerTimeout is how long WRM waits for guacd's answer to "select" (nanoseconds;
// atomic because tests shorten it while earlier sessions still run).
var guacdAnswerTimeout atomic.Int64

// desktopFirstFrameTimeout is how long WRM waits after guacd's "ready" for the first
// frame of the remote desktop (a variable so tests can shorten it).
var desktopFirstFrameTimeout atomic.Int64

func init() {
	guacdAnswerTimeout.Store(int64(8 * time.Second))
	desktopFirstFrameTimeout.Store(int64(45 * time.Second))
}

// desktopNoFrameMessage explains a desktop session that never showed a frame.
func desktopNoFrameMessage(protocol, host string, port int, route string, wait time.Duration) string {
	target := net.JoinHostPort(host, strconv.Itoa(port))
	msg := fmt.Sprintf("guacd accepted the session but %s at %s did not answer within %d s.", strings.ToUpper(protocol), target, int(wait.Seconds()))
	if route != "" {
		msg += " Route: " + route + "."
	}
	msg += " Check that guacd can reach this address (firewall, Docker network)"
	if strings.EqualFold(protocol, "RDP") {
		msg += ", and try another Security mode in the connection's remote desktop options (NLA, TLS or RDP)"
	}
	return msg + "; guacd's log shows the cause."
}

// ─── session audit ───────────────────────────────────

var desktopRecs sync.Map // session uid → *guacRecorder

func startDesktopSession(r *http.Request, acc *connAccess, c Connection) (*termAudit, error) {
	t, err := startTerminalSession(r, acc, c)
	if err == nil {
		t.setState(`protocol=?`, strings.ToLower(c.Protocol))
	}
	return t, err
}

func (t *termAudit) desktopConnected(protocol, route string) bool {
	t.setState(`status='active', jump_path=?`, route)
	d := map[string]interface{}{"host": t.conn.Host, "user": t.conn.Username, "protocol": strings.ToLower(protocol)}
	if route != "" {
		d["route"] = route
	}
	if t.shareID > 0 {
		d["share_id"] = t.shareID
	}
	if level := t.level; level != "" && t.file != nil {
		desktopRecs.Store(t.UID, t.file.guacRecorder(int64(settingInt("recording_max_mb"))<<20, t.recWatch()))
		t.file = nil
		d["recorded"] = true
		d["recording_level"] = level
	} else if level != "" {
		d["recorded"] = false // session.recording_failed says why
	}
	auditLogRef(t.r, t.userID, t.user, "desktop.open", t.conn.Name, d, t.ref())
	_, ok := desktopRecs.Load(t.UID)
	return ok
}

func (t *termAudit) desktopOutput(raw []byte) {
	t.BytesOu.Add(int64(len(raw)))
	if v, ok := desktopRecs.Load(t.UID); ok {
		v.(*guacRecorder).write(raw)
	}
}

func (t *termAudit) desktopEnd(status string) {
	if !t.ended.CompareAndSwap(false, true) {
		return
	}
	d := map[string]interface{}{"host": t.conn.Host, "status": status, "seconds": int(time.Since(t.start).Seconds()),
		"bytes_out": t.BytesOu.Load(), "bytes_in": t.BytesIn.Load()}
	if v, ok := desktopRecs.LoadAndDelete(t.UID); ok {
		rec := v.(*guacRecorder)
		info := rec.close()
		if rec.err != nil {
			d["recording_error"] = rec.err.Error()
		}
		keepRecordingRow(t.ID, guacRecordingFormat, info)
		d["recording_sha256"] = info.SHA256
		d["recording_bytes"] = info.Size
		if info.Truncated {
			d["recording_truncated"] = true
		}
	}
	t.setState(`status=?, ended_at=?, bytes_in=?, bytes_out=?`, status, nowRFC(), t.BytesIn.Load(), t.BytesOu.Load())
	auditLogRef(t.r, t.userID, t.user, "desktop.close", t.conn.Name, d, t.ref())
}
