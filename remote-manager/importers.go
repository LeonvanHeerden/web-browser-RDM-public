package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/pbkdf2"
	//lint:ignore SA1019 only to read old mRemoteNG files that were encrypted with Twofish; WRM never encrypts with it
	"golang.org/x/crypto/twofish"
)

// ─── IMPORT FROM mRemoteNG AND OpenSSH ───────────────
//
// mRemoteNG (confCons.xml): containers become nested folders ("Parent / Child"), SSH and HTTP(S)
// connections are imported with their passwords, the "SSH tunnel" setting becomes the
// jump host. Other protocols (RDP, VNC, Telnet…) are listed as skipped. Passwords are
// decrypted with the mRemoteNG master password (default "mR3m"): AES-256-GCM with a
// PBKDF2-HMAC-SHA1 key (current versions) or AES-CBC (old versions).
//
// OpenSSH (~/.ssh/config): Host blocks become connections; HostName, User, Port,
// ProxyJump / ProxyCommand "ssh -W", LocalForward, RemoteForward, DynamicForward and
// IdentityFile are understood.
//
// PuTTY (.reg export of the saved sessions): see putty.go.

type importResult struct {
	Imported int            `json:"imported"`
	Updated  int            `json:"updated"`
	Folders  int            `json:"folders"`
	Tunnels  int            `json:"tunnels"`
	Jumps    int            `json:"jump_hosts"`
	Proxies  int            `json:"proxies"`     // saved proxies created (PuTTY)
	Linked   int            `json:"proxy_links"` // connections that got the proxy of their PuTTY session
	Skipped  []importIssue  `json:"skipped"`
	Notes    []importIssue  `json:"notes"`
	ByProto  map[string]int `json:"by_protocol"`
	// Format is the detected source format (auto import); Preview lists what a dry run would
	// create, without secrets.
	Format  string          `json:"format,omitempty"`
	Dry     bool            `json:"preview,omitempty"`
	Preview []importPreview `json:"items,omitempty"`
}

// importPreview is one connection of a dry run, as shown before the import.
type importPreview struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Username string `json:"username,omitempty"`
	Folder   string `json:"folder,omitempty"`
	Jump     string `json:"jump,omitempty"`
	Secret   bool   `json:"has_secret,omitempty"`
	Tunnels  int    `json:"tunnels,omitempty"`
}

type importIssue struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// importItem is one connection to create.
type importItem struct {
	c        Connection
	folder   string
	jumpName string // resolved after all items exist
	tunnels  []tunnelDef
	extID    string      // id in the source inventory (NetBox): updated instead of duplicated
	extTags  []string    // tags that come from the source (replaced on update)
	proxy    *proxyInput // PuTTY: a proxy to create (or reuse) and link
	proxyOut *int        // PuTTY: the saved proxy, once resolved (0: could not be saved)
	puttyRef string      // mRemoteNG: the PuTTY session it names (PuttySession)
	puttyOwn string      // PuTTY: the name of the imported session
}

// importer collects folders and connections and writes them in one transaction (import_store.go).
type importer struct {
	userID     int
	res        importResult
	items      []*importItem
	update     bool // update connections with the same ext_id
	proxies    map[string]int
	newProxies []int  // saved by this import
	dry        bool   // preview: check everything, write nothing
	base       string // folder every imported connection goes under ("" = as in the source)

	confirmed bool // the person confirmed with their password (secret_moves.go)

	ctx   context.Context // ends with the request
	err   error           // a limit was reached, or the request ended: nothing is imported
	size  int             // bytes of names and folders so far
	kdf   int             // iterations of the key derivation so far
	plain map[string]mrPlain
}

type mrPlain struct {
	text string
	err  error
}

func newImporter(userID int) *importer {
	return &importer{userID: userID, ctx: context.Background(), plain: map[string]mrPlain{}, res: importResult{Skipped: []importIssue{}, Notes: []importIssue{}, ByProto: map[string]int{}}}
}

func (im *importer) skip(name, reason string) {
	if len(im.res.Skipped) < 500 {
		im.res.Skipped = append(im.res.Skipped, importIssue{name, reason})
	}
}

func (im *importer) note(name, reason string) {
	if len(im.res.Notes) < 500 {
		im.res.Notes = append(im.res.Notes, importIssue{name, reason})
	}
}

// movesPasswords reports whether refreshing imported connections gives one with a saved
// password another address (see secret_moves.go).
func (im *importer) movesPasswords() bool {
	if !im.update || im.dry {
		return false
	}
	hosts := map[string]string{}
	for _, it := range im.items {
		if it.extID != "" {
			hosts[it.extID] = it.c.Host
		}
	}
	refreshed := map[int]string{}
	err := eachRow(`SELECT id, ext_id FROM connections WHERE user_id=? AND ext_id<>''`, func(sc rowScanner) error {
		var id int
		var ext string
		err := sc.Scan(&id, &ext)
		if host, ok := hosts[ext]; ok {
			refreshed[id] = host
		}
		return err
	}, im.userID)
	for id, host := range refreshed {
		was, rerr := loadConnectionRaw(id)
		is := was
		is.Host = host
		if rerr != nil || passwordMoves(was, is, false) {
			return true
		}
	}
	return err != nil // not known: then it needs the confirmation
}

// confirmVaultLogins is confirmVaultUse for the vault credential the imported connections get.
func (im *importer) confirmVaultLogins(w http.ResponseWriter, r *http.Request) bool {
	for _, it := range im.items {
		c := it.c
		c.UserID = im.userID
		if _, ok := vaultPassword(c); ok && (it.jumpName != "" || it.proxy != nil || looseVaultPassword(Connection{}, c)) {
			return im.dry || confirmLooseVault(w, r, im.userID, *c.CredentialID)
		}
	}
	return true
}

// reroutesPasswords reports whether the proxies of imported PuTTY sessions would lead saved
// passwords of connections that are already there another way (see secret_moves.go).
func (im *importer) reroutesPasswords() bool {
	moves := false
	for _, it := range im.items {
		if im.dry || it.puttyOwn == "" || it.proxy == nil {
			continue
		}
		ids, err := readIDs(db, `SELECT id FROM connections WHERE user_id=? AND `+puttyLinkWhere, im.userID, it.puttyOwn)
		for _, id := range ids {
			c, rerr := loadConnectionRaw(id)
			moves = moves || rerr != nil || sendsPassword(c) && !hostKeyKnown(c, c) || passwordsBehind(im.userID, id)
		}
		moves = moves || err != nil // not known: then it needs the confirmation
	}
	return moves
}

// ── mRemoteNG ──

type mrNode struct {
	Attrs []xml.Attr `xml:",any,attr"`
	Nodes []mrNode   `xml:"Node"`
}

type mrRoot struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Nodes   []mrNode   `xml:"Node"`
	Text    string     `xml:",chardata"`
}

// xmlAttrs maps attribute names to values; names are matched without regard to case
// (mRemoteNG versions differ, e.g. SSHTunnelConnectionName / SshTunnelConnectionName).
type attrMap map[string]string

func xmlAttrs(list []xml.Attr) attrMap {
	m := attrMap{}
	for _, a := range list {
		m[strings.ToLower(a.Name.Local)] = a.Value
	}
	return m
}

func (m attrMap) get(name string) string { return m[strings.ToLower(name)] }

// mrCrypto decrypts mRemoteNG secrets.
type mrCrypto struct {
	password   string
	iterations int
	gcm        bool
	twofish    bool // EncryptionEngine="Twofish" (AES is the default)
}

// newBlock returns the block cipher of the file's encryption engine.
func (mc mrCrypto) newBlock(key []byte) (cipher.Block, error) {
	if mc.twofish {
		return twofish.NewCipher(key)
	}
	return aes.NewCipher(key)
}

func (mc mrCrypto) decrypt(b64 string) (string, error) {
	b64 = strings.TrimSpace(b64)
	if b64 == "" {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", fmt.Errorf("not base64")
	}
	if mc.gcm {
		if len(data) < 48 {
			return "", fmt.Errorf("too short")
		}
		salt, nonce, ct := data[:16], data[16:32], data[32:]
		key := pbkdf2.Key([]byte(mc.password), salt, mc.iterations, 32, sha1.New)
		block, err := mc.newBlock(key)
		if err != nil {
			return "", err
		}
		aead, err := cipher.NewGCMWithNonceSize(block, 16)
		if err != nil {
			return "", err
		}
		pt, err := aead.Open(nil, nonce, ct, salt)
		if err != nil {
			return "", fmt.Errorf("wrong master password or damaged value")
		}
		return string(pt), nil
	}
	// Old mRemote/mRemoteNG: AES-CBC, key = MD5(password), IV = first 16 bytes.
	if len(data) < 32 || len(data)%16 != 0 {
		return "", fmt.Errorf("damaged value")
	}
	key := md5.Sum([]byte(mc.password))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	iv, ct := data[:16], data[16:]
	pt := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(pt, ct)
	pad := int(pt[len(pt)-1])
	if pad < 1 || pad > 16 || pad > len(pt) {
		return "", fmt.Errorf("wrong master password or damaged value")
	}
	for _, b := range pt[len(pt)-pad:] {
		if int(b) != pad {
			return "", fmt.Errorf("wrong master password or damaged value")
		}
	}
	// The padding alone is right for one wrong password in 256.
	if pt = pt[:len(pt)-pad]; !utf8.Valid(pt) {
		return "", fmt.Errorf("wrong master password or damaged value")
	}
	return string(pt), nil
}

// mrDecrypt decrypts a value of an mRemoteNG file and counts what that costs.
func (im *importer) mrDecrypt(mc mrCrypto, value string) (string, error) {
	key := mc.password + "\x00" + value
	if p, ok := im.plain[key]; ok {
		return p.text, p.err
	}
	if im.stopped() {
		return "", im.err
	}
	if mc.gcm {
		if im.kdf += mc.iterations; im.kdf > importMaxKDF {
			im.err = fmt.Errorf("the passwords of this file take too long to decrypt (%d iterations each): in mRemoteNG set Options → Security → Key derivation function iterations to 10000 or less, save, and import again", mc.iterations)
			return "", im.err
		}
	}
	text, err := mc.decrypt(value)
	im.plain[key] = mrPlain{text, err}
	return text, err
}

var errNeedPassword = fmt.Errorf("this file is protected with a master password")

// mrUnmarshal parses mRemoteNG XML. The browser has already decoded the file to UTF-8, so an
// encoding declared in the XML header (utf-16 when saved by some tools) is ignored.
func mrUnmarshal(data []byte, v interface{}) error {
	d := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(string(data), "\uFEFF")))
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	return d.Decode(v)
}

// mrBase64Only reports a file that is one base64 blob: mRemoteNG before 2.6 encrypted the
// whole file this way when "full file encryption" was on.
var mrBase64Only = regexp.MustCompile(`^[A-Za-z0-9+/=\s]+$`)

func importMRemoteNGWith(im *importer, data []byte, password string) (*importResult, error) {
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	if text != "" && !strings.HasPrefix(text, "<") && mrBase64Only.MatchString(text) {
		// Old full-file encryption: AES-CBC with the MD5 of the master password.
		plain, err := mrCrypto{password: firstNonEmpty(password, "mR3m")}.decrypt(strings.Join(strings.Fields(text), ""))
		// CBC has no integrity check: about 1 in 256 wrong passwords still gives valid padding.
		if err != nil || !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(plain, "\uFEFF")), "<") {
			if password == "" {
				return nil, errNeedPassword
			}
			return nil, fmt.Errorf("wrong master password")
		}
		data = []byte(plain)
	}
	if err := im.checkXML(data, "Node"); err != nil {
		return nil, err
	}
	var root mrRoot
	if err := mrUnmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("not a mRemoteNG connection file (confCons.xml): %v", err)
	}
	if root.XMLName.Local != "Connections" {
		return nil, fmt.Errorf("not a mRemoteNG connection file (root element %q)", root.XMLName.Local)
	}
	ra := xmlAttrs(root.Attrs)
	mc := mrCrypto{password: "mR3m", iterations: 1000, gcm: true}
	if n, err := strconv.Atoi(ra.get("KdfIterations")); err == nil && n > 0 {
		mc.iterations = min(n, importMaxKDF+1) // mrDecrypt refuses more
	}
	// mRemoteNG itself decides by the file version: 2.6 and later use the AEAD settings of the
	// root element, older files AES-CBC.
	confVer, _ := strconv.ParseFloat(strings.ReplaceAll(ra.get("ConfVersion"), ",", "."), 64)
	if ra.get("EncryptionEngine") == "" && ra.get("BlockCipherMode") == "" && (confVer == 0 || confVer < 2.6) {
		mc.gcm = false
	}
	switch engine := strings.ToUpper(ra.get("EncryptionEngine")); engine {
	case "", "AES":
	case "TWOFISH":
		mc.twofish = true
	default:
		return nil, fmt.Errorf("mRemoteNG encryption engine %s is not supported: in mRemoteNG set Options → Security → Encryption engine to AES (or Twofish) with GCM, save, and import again", ra.get("EncryptionEngine"))
	}
	if mode := strings.ToUpper(ra.get("BlockCipherMode")); mode != "" && mode != "GCM" {
		return nil, fmt.Errorf("mRemoteNG block cipher mode %s is not supported: in mRemoteNG set Options → Security → Block cipher mode to GCM, save, and import again", ra.get("BlockCipherMode"))
	}
	if password != "" {
		mc.password = password
	}
	// The "Protected" attribute tells whether the master password is right.
	if p := ra.get("Protected"); p != "" {
		right := func(mc mrCrypto) bool {
			text, err := im.mrDecrypt(mc, p)
			// AES-CBC does not notice a wrong password, but these words do.
			return err == nil && (mc.gcm || text == "ThisIsProtected" || text == "ThisIsNotProtected")
		}
		if !right(mc) && im.err == nil {
			// A password typed for a file that is not protected: the default one still works.
			dm := mc
			dm.password = "mR3m"
			if password != "" && right(dm) {
				mc = dm
			} else if im.err != nil {
				return nil, im.err
			} else if password == "" {
				return nil, errNeedPassword
			} else {
				return nil, fmt.Errorf("wrong master password")
			}
		}
	}
	nodes := root.Nodes
	if strings.EqualFold(ra.get("FullFileEncryption"), "true") {
		inner, err := im.mrDecrypt(mc, root.Text)
		if im.err != nil {
			return nil, im.err
		}
		if err != nil {
			return nil, fmt.Errorf("cannot decrypt the file: %v", err)
		}
		if err := im.checkXML([]byte("<x>"+inner+"</x>"), "Node"); err != nil {
			return nil, err
		}
		var wrap struct {
			Nodes []mrNode `xml:"Node"`
		}
		if err := mrUnmarshal([]byte("<x>"+inner+"</x>"), &wrap); err != nil {
			return nil, fmt.Errorf("cannot read the decrypted file: %v", err)
		}
		nodes = wrap.Nodes
	}
	var walk func(list []mrNode, folder string, inherited map[string]string)
	walk = func(list []mrNode, folder string, inherited map[string]string) {
		for _, n := range list {
			if im.stopped() {
				return
			}
			a := xmlAttrs(n.Attrs)
			name := strings.TrimSpace(a.get("Name"))
			// effective values with mRemoteNG inheritance from the parent container
			eff := map[string]string{}
			for _, k := range []string{"Username", "Password", "Port", "SSHTunnelConnectionName", "Domain", "PuttySession"} {
				eff[k] = a.get(k)
				if strings.EqualFold(a.get("Inherit"+k), "true") {
					eff[k] = inherited[k]
				}
			}
			if strings.EqualFold(a.get("Type"), "Container") {
				walk(n.Nodes, subfolder(folder, name), eff)
				continue
			}
			im.mrConnection(mc, name, a, eff, folder)
		}
	}
	walk(nodes, "", map[string]string{})
	if err := im.commit(); err != nil {
		return nil, err
	}
	return &im.res, nil
}

func (im *importer) mrConnection(mc mrCrypto, name string, a attrMap, eff map[string]string, folder string) {
	proto := strings.ToUpper(strings.TrimSpace(a.get("Protocol")))
	host := strings.TrimSpace(a.get("Hostname"))
	if name == "" {
		name = host
	}
	c := Connection{Name: name, Username: eff["Username"], AuthMethod: "PASSWORD", UserID: im.userID}
	port, _ := strconv.Atoi(eff["Port"])
	switch proto {
	case "SSH2", "SSH1", "SSH":
		c.Protocol = "SSH"
	case "HTTP", "HTTPS":
		c.Protocol = proto
		if strings.Contains(host, "://") {
			if u, err := url.Parse(host); err == nil && u.Host != "" {
				c.Protocol = strings.ToUpper(u.Scheme)
				host = u.Host
				c.WebPath = u.EscapedPath()
				if u.RawQuery != "" {
					c.WebPath += "?" + u.RawQuery
				}
			}
		}
	case "RDP":
		c.Protocol = "RDP"
		c.Options = map[string]string{}
		if d := strings.TrimSpace(eff["Domain"]); d != "" {
			c.Options["domain"] = d
		}
		if strings.EqualFold(a.get("UseConsoleSession"), "true") {
			c.Options["console"] = "true"
		}
		if cd := map[string]string{"Colors256": "8", "Colors15Bit": "16", "Colors16Bit": "16", "Colors24Bit": "24", "Colors32Bit": "32"}[a.get("Colors")]; cd != "" {
			c.Options["color_depth"] = cd
		}
		if gw := strings.TrimSpace(a.get("RDGatewayHostname")); gw != "" && !strings.EqualFold(a.get("RDGatewayUsageMethod"), "Never") {
			c.Options["gateway_host"] = gw
			if u := strings.TrimSpace(a.get("RDGatewayUsername")); u != "" {
				c.Options["gateway_user"] = u
			}
			if d := strings.TrimSpace(a.get("RDGatewayDomain")); d != "" {
				c.Options["gateway_domain"] = d
			}
		}
		if strings.EqualFold(a.get("RedirectSound"), "DoNotPlay") {
			c.Options["audio"] = "false"
		}
	case "VNC":
		c.Protocol = "VNC"
		c.Options = map[string]string{}
		if strings.EqualFold(a.get("VNCViewOnly"), "true") {
			c.Options["read_only"] = "true"
		}
	case "TELNET":
		c.Protocol = "TELNET"
	default:
		im.skip(name, fmt.Sprintf("protocol %s is not supported by WRM (SSH, SFTP, RDP, VNC, Telnet, HTTP/HTTPS)", a.get("Protocol")))
		return
	}
	if host == "" {
		im.skip(name, "no host name")
		return
	}
	c.Host = hostWithPort(host, c.Protocol, port)
	if pw := eff["Password"]; pw != "" {
		plain, err := im.mrDecrypt(mc, pw)
		if err != nil {
			im.note(name, "password not imported: "+err.Error())
		} else {
			c.Password = plain
		}
	}
	if c.Protocol == "SSH" && c.Username == "" {
		im.note(name, "no user name — set it before connecting")
	}
	item := &importItem{c: c, folder: folder, jumpName: strings.TrimSpace(eff["SSHTunnelConnectionName"])}
	if ps := strings.TrimSpace(eff["PuttySession"]); (c.Protocol == "SSH" || c.Protocol == "TELNET") && ps != "" && !strings.EqualFold(ps, "Default Settings") {
		item.puttyRef = truncateStr(ps, 200)
	}
	im.push(item)
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// parseForward reads "[bind:]port host:hostport" (local/remote) or "[bind:]port" (dynamic).
func parseForward(kind, v string) (tunnelDef, bool) {
	f := strings.Fields(v)
	if len(f) == 0 {
		return tunnelDef{}, false
	}
	d := tunnelDef{Kind: kind, BindHost: "127.0.0.1", StartMode: "connect"}
	bind := f[0]
	if strings.HasPrefix(bind, "[") || strings.Count(bind, ":") == 1 {
		h, p, err := net.SplitHostPort(bind)
		if err != nil {
			return d, false
		}
		if h == "*" || h == "" {
			h = "0.0.0.0"
		}
		d.BindHost, bind = h, p
	}
	port, err := strconv.Atoi(bind)
	if err != nil {
		return d, false
	}
	d.BindPort = port
	if kind == "dynamic" {
		return d, len(f) == 1
	}
	if len(f) != 2 {
		return d, false
	}
	h, p, err := net.SplitHostPort(f[1])
	if err != nil {
		return d, false
	}
	tp, err := strconv.Atoi(p)
	if err != nil {
		return d, false
	}
	d.TargetHost, d.TargetPort = h, tp
	if kind == "local" && (tp == 443 || tp == 8443) {
		d.OpenScheme = "https"
	} else if kind == "local" && (tp == 80 || tp == 8080 || tp == 3000 || tp == 9090) {
		d.OpenScheme = "http"
	}
	return d, true
}

// ── API ──

type importRequest struct {
	XML      string `json:"xml"`
	Text     string `json:"text"`
	Password string `json:"password"`
	Folder   string `json:"folder"`
	Data     string `json:"data"`    // PuTTY and auto: the file, base64 (UTF-16 or UTF-8)
	Name     string `json:"name"`    // auto: the file name (helps to detect the format)
	Format   string `json:"format"`  // auto: force a format instead of detecting it
	Preview  bool   `json:"preview"` // auto: dry run, nothing is written
}

// run reads the file and stores what is in it. Its turn ends here, not when a slow browser has
// the answer.
func (in *importRequest) run(im *importer, source string) (*importResult, error) {
	done, err := importSlot(im.ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	switch source {
	case "mremoteng":
		return importMRemoteNGWith(im, []byte(in.XML), in.Password)
	case "sshconfig":
		return importSSHConfigWith(im, in.Text, in.Folder)
	case "putty":
		raw, err := base64.StdEncoding.DecodeString(in.Data)
		if err != nil || in.Data == "" {
			raw = []byte(in.Text)
		}
		return importPuTTYWith(im, raw, in.Folder)
	}
	raw, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		return nil, errors.New("data must be the file in base64")
	}
	if in.Format = strings.TrimSpace(in.Format); in.Format == "" {
		in.Format = detectImportFormat(in.Name, importText(raw))
	}
	im.dry, im.base = in.Preview, truncateStr(strings.TrimSpace(in.Folder), 200)
	return importAuto(im, in.Format, raw, in.Password, in.Name)
}

// POST /api/config/import/mremoteng   {"xml": "...", "password": "optional master password"}
// POST /api/config/import/sshconfig   {"text": "...", "folder": "optional folder name"}
// POST /api/config/import/putty       {"data": "base64 of the .reg file", "folder": "optional folder name"}
func apiImportExternalHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireAuth(w, r)
	if !ok {
		return
	}
	source := strings.TrimPrefix(r.URL.Path, "/api/config/import/")
	if source == "formats" && r.Method == http.MethodGet {
		jsonOK(w, importFormats)
		return
	}
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if !slices.Contains([]string{"auto", "mremoteng", "sshconfig", "putty"}, source) {
		jsonError(w, "Not found", 404)
		return
	}
	var in importRequest
	if !decodeImportJSON(w, r, &in) {
		return
	}
	if n := int64(len(in.XML) + len(in.Text) + base64.StdEncoding.DecodedLen(len(in.Data))); n > maxImportFile {
		importTooLarge(w, n)
		return
	}
	session, serr := lookupSession(r)
	im := newImporter(userID)
	im.ctx, im.confirmed = r.Context(), serr == nil && stepUpFresh(session.ID)
	res, err := in.run(im, source)
	if err == errNeedPassword {
		out := map[string]interface{}{"error": err.Error(), "need_password": true}
		if source == "auto" {
			out["format"] = in.Format
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(out)
		return
	}
	if err == errSavedSecretMove && !confirmSavedSecretMove(w, r) {
		return
	}
	if err != nil {
		importFailed(w, err, 400)
		return
	}
	if im.dry {
		jsonOK(w, res)
		return
	}
	if source == "auto" {
		source = "auto:" + in.Format
	}
	auditLog(r, userID, "config.imported", source, map[string]interface{}{"connections": res.Imported, "folders": res.Folders,
		"tunnels": res.Tunnels, "jump_hosts": res.Jumps, "proxies": res.Proxies, "proxy_links": res.Linked, "skipped": len(res.Skipped)})
	broadcastSessionUpdate(userID)
	jsonOK(w, res)
}
