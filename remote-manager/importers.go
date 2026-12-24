package main

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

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

// importer collects folders and connections and writes them in one transaction.
type importer struct {
	userID  int
	res     importResult
	items   []*importItem
	folders map[string]int
	update  bool // update connections with the same ext_id
	proxies map[string]int
	dry     bool            // preview: check everything, write nothing
	dryNew  map[string]bool // preview: folder paths that would be created
	base    string          // folder every imported connection goes under ("" = as in the source)

	confirmed bool // the person confirmed with their password (secret_moves.go)
}

func newImporter(userID int) *importer {
	return &importer{userID: userID, folders: map[string]int{}, res: importResult{Skipped: []importIssue{}, Notes: []importIssue{}, ByProto: map[string]int{}}}
}

func dupKey(name, host, proto, folder string) string {
	return strings.ToLower(strings.TrimSpace(name) + "\x00" + strings.TrimSpace(host) + "\x00" + proto + "\x00" + folder)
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

func (im *importer) folderID(name string) (*int, error) {
	name = im.folderPath(name)
	if name == "" {
		return nil, nil
	}
	if id, ok := im.folders[name]; ok {
		return &id, nil
	}
	parts := strings.Split(name, " / ")
	if len(parts) > folderMaxDepth {
		// Deeper trees are flattened into the last allowed level instead of failing the import.
		parts = append(parts[:folderMaxDepth-1], strings.Join(parts[folderMaxDepth-1:], " · "))
	}
	if im.dry {
		return nil, im.dryFolder(parts)
	}
	folderHierarchyMu.Lock()
	defer folderHierarchyMu.Unlock()
	var parent *int
	for _, part := range parts {
		part = truncateStr(strings.TrimSpace(part), 120)
		if part == "" {
			continue
		}
		var id int
		if err := db.QueryRow(`SELECT id FROM folders WHERE name=? AND user_id=? AND parent_id IS ? ORDER BY id LIMIT 1`, part, im.userID, parent).Scan(&id); err != nil {
			res, err := db.Exec(`INSERT INTO folders(name,user_id,parent_id) VALUES(?,?,?)`, part, im.userID, parent)
			if err != nil {
				return nil, err
			}
			n, _ := res.LastInsertId()
			id = int(n)
			im.res.Folders++
		}
		parent = &id
	}
	if parent != nil {
		im.folders[name] = *parent
	}
	return parent, nil
}

// folderPath is the folder an item lands in: the chosen base folder, then the source path.
func (im *importer) folderPath(name string) string {
	var parts []string
	for _, p := range strings.Split(strings.TrimSpace(im.base)+" / "+strings.TrimSpace(name), " / ") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " / ")
}

// dryFolder counts the folders a preview would create, without writing.
func (im *importer) dryFolder(parts []string) error {
	if im.dryNew == nil {
		im.dryNew = map[string]bool{}
	}
	var parent *int
	missing := false
	for i, part := range parts {
		part = truncateStr(strings.TrimSpace(part), 120)
		if part == "" {
			continue
		}
		key := strings.ToLower(strings.Join(parts[:i+1], " / "))
		if !missing {
			var id int
			if err := db.QueryRow(`SELECT id FROM folders WHERE name=? AND user_id=? AND parent_id IS ? ORDER BY id LIMIT 1`, part, im.userID, parent).Scan(&id); err == nil {
				parent = &id
				continue
			}
			missing = true
		}
		if !im.dryNew[key] {
			im.dryNew[key] = true
			im.res.Folders++
		}
	}
	return nil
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

// commit creates the connections, links jump hosts by name and adds the tunnels.
func (im *importer) commit() error {
	conns, err := readUserConnections(im.userID)
	if err != nil {
		return err
	}
	existing := map[string]int{} // name → id of the user's connections
	for _, c := range conns {
		if _, ok := existing[strings.ToLower(c.Name)]; !ok {
			existing[strings.ToLower(c.Name)] = c.ID
		}
	}
	// A connection is a duplicate when name, host, protocol and folder are the same: the same
	// server listed in two folders of the source is imported twice, as the user had it.
	dup := map[string]bool{}
	allFolders := loadFolders(im.userID)
	for _, c := range conns {
		fp := ""
		if c.FolderID != nil {
			fp = folderPath(allFolders, *c.FolderID)
		}
		dup[dupKey(c.Name, c.Host, c.Protocol, fp)] = true
	}
	type extConn struct {
		id            int
		tags, extTags string
	}
	byExt := map[string]extConn{}
	if err := eachRow(`SELECT id, COALESCE(tags,''), COALESCE(ext_tags,''), ext_id FROM connections WHERE user_id=? AND ext_id<>''`, func(sc rowScanner) error {
		var e extConn
		var ext string
		err := sc.Scan(&e.id, &e.tags, &e.extTags, &ext)
		byExt[ext] = e
		return err
	}, im.userID); err != nil {
		return err // servers that were imported before would be added again
	}
	created := map[string]int{}
	guard := &jitBulkGuard{userID: im.userID}
	ids := make([]int, len(im.items))
	for i, it := range im.items {
		c := it.c
		if err := normalizeConnection(&c); err != nil {
			im.skip(c.Name, err.Error())
			continue
		}
		if e, ok := byExt[it.extID]; ok && it.extID != "" {
			if !im.update {
				im.skip(c.Name, "imported before (turn on \"update\" to refresh it)")
				continue
			}
			if im.dry {
				im.res.Updated++
				continue
			}
			// Address, tags and folder follow the source; name and login stay as the user set them.
			tags := tagsString(mergeTags(parseTags(e.tags), parseTags(e.extTags), c.Tags))
			fid, err := im.folderID(it.folder)
			if err != nil {
				return err
			}
			if err := guard.change(e.id, func(m *jitConnMeta) {
				m.Host, m.Tags = c.Host, parseTags(tags)
				if fid != nil {
					m.FolderID = fid
				}
			}); err != nil {
				im.skip(c.Name, err.Error())
				continue
			}
			db.Exec(`UPDATE connections SET host=?, tags=?, ext_tags=?, folder_id=COALESCE(?, folder_id) WHERE id=? AND user_id=?`,
				c.Host, tags, tagsString(it.extTags), fid, e.id, im.userID)
			im.res.Updated++
			statusMon.poke()
			continue
		}
		if err := checkAuthRefs(&c, im.userID); err != nil {
			im.note(c.Name, err.Error()+" — imported without a login")
			c.AuthMethod, c.KeyID, c.CredentialID = "PASSWORD", nil, nil
		}
		key := dupKey(c.Name, c.Host, c.Protocol, im.folderPath(it.folder))
		if dup[key] {
			im.skip(c.Name, "already exists (same name, host, protocol and folder)")
			continue
		}
		dup[key] = true
		if im.dry {
			if _, err := im.folderID(it.folder); err != nil {
				return err
			}
			if len(im.res.Preview) < 2000 {
				im.res.Preview = append(im.res.Preview, importPreview{Name: c.Name, Protocol: c.Protocol, Host: c.Host, Username: c.Username,
					Folder: im.folderPath(it.folder), Jump: it.jumpName, Secret: c.Password != "" || c.PrivateKey != "", Tunnels: len(it.tunnels)})
			}
			ids[i] = -1
			if _, ok := created[strings.ToLower(c.Name)]; !ok {
				created[strings.ToLower(c.Name)] = -1
			}
			im.res.Imported++
			im.res.ByProto[c.Protocol]++
			im.res.Tunnels += len(it.tunnels)
			if it.proxy != nil {
				im.res.Proxies++
			}
			continue
		}
		if it.proxy != nil {
			if pid := im.itemProxy(it); pid > 0 {
				c.ProxyID = &pid
			}
		} else if it.puttyRef != "" {
			if pid := puttyProxy(im.userID, it.puttyRef); pid > 0 {
				c.ProxyID = &pid
				im.res.Linked++
			}
		}
		fid, err := im.folderID(it.folder)
		if err != nil {
			return err
		}
		c.FolderID = fid
		newConnectionCertCheck(&c)
		encryptConnectionSecrets(&c)
		opts := ""
		if len(c.Options) > 0 {
			opts = string(jsonMarshal(c.Options))
		}
		res, err := db.Exec(`INSERT INTO connections (name,protocol,host,username,auth_method,password,private_key,key_path,folder_id,user_id,web_path,options,key_id,credential_id,tags,ext_id,ext_tags,proxy_id,putty_session)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			c.Name, c.Protocol, c.Host, c.Username, c.AuthMethod, c.Password, c.PrivateKey, c.KeyPath, c.FolderID, im.userID, c.WebPath, opts,
			c.KeyID, c.CredentialID, tagsString(c.Tags), it.extID, tagsString(it.extTags), c.ProxyID, it.puttyRef)
		if err != nil {
			im.skip(c.Name, err.Error())
			continue
		}
		id64, _ := res.LastInsertId()
		ids[i] = int(id64)
		if _, ok := created[strings.ToLower(c.Name)]; !ok {
			created[strings.ToLower(c.Name)] = ids[i]
		}
		im.res.Imported++
		im.res.ByProto[c.Protocol]++
	}
	// jump hosts by name: imported connections first, then existing ones
	for i, it := range im.items {
		if ids[i] == 0 || it.jumpName == "" {
			continue
		}
		jid, ok := created[strings.ToLower(it.jumpName)]
		if !ok {
			jid, ok = existing[strings.ToLower(it.jumpName)]
		}
		if !ok {
			im.note(it.c.Name, fmt.Sprintf("jump host %q not found — set it in the connection", it.jumpName))
			continue
		}
		if im.dry {
			im.res.Jumps++
			continue
		}
		j := jid
		if err := validateJump(im.userID, ids[i], &j); err != nil {
			im.note(it.c.Name, fmt.Sprintf("jump host %q: %v", it.jumpName, err))
			continue
		}
		db.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, jid, ids[i])
		im.res.Jumps++
	}
	if im.dry {
		return nil
	}
	// tunnels
	now := time.Now().UTC().Format(time.RFC3339)
	for i, it := range im.items {
		if ids[i] == 0 {
			continue
		}
		for n, d := range it.tunnels {
			if err := validateTunnelDef(&d, im.userID); err != nil {
				im.note(it.c.Name, fmt.Sprintf("tunnel %s: %v", d.describe(), err))
				continue
			}
			db.Exec(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode, sort, created_at)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, ids[i], im.userID, d.Name, d.Kind, d.BindHost, d.BindPort, d.TargetHost, d.TargetPort, d.OpenScheme, d.OpenPath, d.StartMode, n, now)
			im.res.Tunnels++
		}
	}
	return nil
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
	return string(pt[:len(pt)-pad]), nil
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

func importMRemoteNG(userID int, data []byte, password string) (*importResult, error) {
	return importMRemoteNGWith(newImporter(userID), data, password)
}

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
	var root mrRoot
	if err := mrUnmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("not a mRemoteNG connection file (confCons.xml): %v", err)
	}
	if root.XMLName.Local != "Connections" {
		return nil, fmt.Errorf("not a mRemoteNG connection file (root element %q)", root.XMLName.Local)
	}
	ra := xmlAttrs(root.Attrs)
	mc := mrCrypto{password: "mR3m", iterations: 1000, gcm: true}
	if n, err := strconv.Atoi(ra.get("KdfIterations")); err == nil && n > 0 && n <= 10000000 {
		mc.iterations = n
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
		if _, err := mc.decrypt(p); err != nil {
			// A password typed for a file that is not protected: the default one still works.
			dm := mc
			dm.password = "mR3m"
			if _, derr := dm.decrypt(p); password != "" && derr == nil {
				mc = dm
			} else if password == "" {
				return nil, errNeedPassword
			} else {
				return nil, fmt.Errorf("wrong master password")
			}
		}
	}
	nodes := root.Nodes
	if strings.EqualFold(ra.get("FullFileEncryption"), "true") {
		inner, err := mc.decrypt(root.Text)
		if err != nil {
			return nil, fmt.Errorf("cannot decrypt the file: %v", err)
		}
		var wrap struct {
			Nodes []mrNode `xml:"Node"`
		}
		if err := mrUnmarshal([]byte("<x>"+inner+"</x>"), &wrap); err != nil {
			return nil, fmt.Errorf("cannot read the decrypted file: %v", err)
		}
		nodes = wrap.Nodes
	}
	var walk func(list []mrNode, path []string, inherited map[string]string)
	walk = func(list []mrNode, path []string, inherited map[string]string) {
		for _, n := range list {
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
				walk(n.Nodes, append(append([]string{}, path...), name), eff)
				continue
			}
			im.mrConnection(mc, name, a, eff, strings.Join(path, " / "))
		}
	}
	walk(nodes, nil, map[string]string{})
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
	if port > 0 && !strings.Contains(strings.Trim(host, "[]"), ":") {
		def := map[string]int{"SSH": 22, "HTTP": 80, "HTTPS": 443, "RDP": 3389, "VNC": 5900, "TELNET": 23}[c.Protocol]
		if port != def {
			host = net.JoinHostPort(host, strconv.Itoa(port))
		}
	}
	c.Host = host
	if pw := eff["Password"]; pw != "" {
		plain, err := mc.decrypt(pw)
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
	im.items = append(im.items, item)
}

// ── OpenSSH config ──

type sshHostBlock struct {
	patterns []string
	opts     [][2]string
}

var proxyCmdJump = regexp.MustCompile(`^ssh\s+(?:.*\s)?-W\s+\S+\s+(\S+)\s*$|^ssh\s+(\S+)\s+(?:.*\s)?-W\s+\S+\s*$`)

func importSSHConfig(userID int, text, folder string) (*importResult, error) {
	return importSSHConfigWith(newImporter(userID), text, folder)
}

func importSSHConfigWith(im *importer, text, folder string) (*importResult, error) {
	userID := im.userID
	var blocks []*sshHostBlock
	var cur *sshHostBlock
	inMatch := false
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val := splitSSHOption(line)
		if key == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "host":
			cur = &sshHostBlock{patterns: strings.Fields(val)}
			blocks = append(blocks, cur)
			inMatch = false
			continue
		case "match":
			inMatch = true
			cur = nil
			continue
		}
		if inMatch {
			continue
		}
		if cur == nil { // options before the first Host apply to every host
			cur = &sshHostBlock{patterns: []string{"*"}}
			blocks = append(blocks, cur)
		}
		cur.opts = append(cur.opts, [2]string{strings.ToLower(key), val})
	}
	isPattern := func(p string) bool { return strings.ContainsAny(p, "*?!") }
	// first value wins (OpenSSH semantics); wildcard blocks "*" provide defaults
	lookup := func(alias string, b *sshHostBlock, key string) []string {
		var vals []string
		for i, bb := range append([]*sshHostBlock{b}, blocks...) {
			if i > 0 && bb == b {
				continue // own block was read first
			}
			if bb != b {
				match := false
				for _, p := range bb.patterns {
					if ok, _ := filepath.Match(p, alias); ok && isPattern(p) {
						match = true
					}
				}
				if !match {
					continue
				}
			}
			for _, o := range bb.opts {
				if o[0] == key {
					vals = append(vals, o[1])
				}
			}
			if len(vals) > 0 && key != "localforward" && key != "remoteforward" && key != "dynamicforward" {
				return vals[:1]
			}
		}
		return vals
	}
	if folder = strings.TrimSpace(folder); folder == "" {
		folder = "SSH config"
	}
	known := map[string]bool{}
	for _, b := range blocks {
		for _, p := range b.patterns {
			if !isPattern(p) {
				known[strings.ToLower(p)] = true
			}
		}
	}
	implicit := map[string]bool{}
	addImplicit := func(spec string) string { // "user@host:port" used in ProxyJump without a Host block
		if known[strings.ToLower(spec)] || implicit[strings.ToLower(spec)] {
			return spec
		}
		implicit[strings.ToLower(spec)] = true
		user, hostport := "", spec
		if i := strings.LastIndex(spec, "@"); i >= 0 {
			user, hostport = spec[:i], spec[i+1:]
		}
		c := Connection{Name: spec, Protocol: "SSH", Host: hostport, Username: user, AuthMethod: "PASSWORD", UserID: userID}
		im.items = append(im.items, &importItem{c: c, folder: folder})
		im.note(spec, "created for a ProxyJump — set its password or key")
		return spec
	}
	allowKeys := serverKeysAllowed(userID)
	for _, b := range blocks {
		alias := ""
		for _, p := range b.patterns {
			if !isPattern(p) {
				alias = p
				break
			}
		}
		if alias == "" {
			continue // only wildcard patterns: defaults, not a connection
		}
		get := func(k string) string {
			if v := lookup(alias, b, k); len(v) > 0 {
				return strings.Trim(v[0], `"`)
			}
			return ""
		}
		host := get("hostname")
		if host == "" {
			host = alias
		}
		host = strings.ReplaceAll(host, "%h", alias)
		if port := get("port"); port != "" && port != "22" {
			host = net.JoinHostPort(strings.Trim(host, "[]"), port)
		}
		c := Connection{Name: alias, Protocol: "SSH", Host: host, Username: get("user"), AuthMethod: "PASSWORD", UserID: userID}
		if id := get("identityfile"); id != "" && !strings.EqualFold(id, "none") {
			if allowKeys {
				c.AuthMethod, c.KeyPath = "KEY_FILE", expandHome(id)
			} else {
				im.note(alias, "IdentityFile "+id+" not used (key files on the WRM server are for administrators) — add the key or a password")
			}
		}
		item := &importItem{c: c, folder: folder}
		if pj := get("proxyjump"); pj != "" && !strings.EqualFold(pj, "none") {
			hops := strings.Split(pj, ",")
			for i := range hops {
				hops[i] = strings.TrimSpace(hops[i])
			}
			item.jumpName = addImplicit(hops[len(hops)-1])
			if len(hops) > 1 {
				im.note(alias, "ProxyJump chain "+pj+": the hops are linked if they are separate Host entries; check the jump host of each")
			}
		} else if pc := get("proxycommand"); pc != "" && !strings.EqualFold(pc, "none") {
			if m := proxyCmdJump.FindStringSubmatch(pc); m != nil {
				j := m[1]
				if j == "" {
					j = m[2]
				}
				item.jumpName = addImplicit(j)
			} else {
				im.note(alias, "ProxyCommand not imported: "+pc)
			}
		}
		for _, v := range lookup(alias, b, "localforward") {
			if d, ok := parseForward("local", v); ok {
				item.tunnels = append(item.tunnels, d)
			} else {
				im.note(alias, "LocalForward not understood: "+v)
			}
		}
		for _, v := range lookup(alias, b, "remoteforward") {
			if d, ok := parseForward("remote", v); ok {
				item.tunnels = append(item.tunnels, d)
			} else {
				im.note(alias, "RemoteForward not understood: "+v)
			}
		}
		for _, v := range lookup(alias, b, "dynamicforward") {
			if d, ok := parseForward("dynamic", v); ok {
				item.tunnels = append(item.tunnels, d)
			} else {
				im.note(alias, "DynamicForward not understood: "+v)
			}
		}
		im.items = append(im.items, item)
	}
	if len(im.items) == 0 {
		return nil, fmt.Errorf("no Host entries found")
	}
	if err := im.commit(); err != nil {
		return nil, err
	}
	return &im.res, nil
}

func splitSSHOption(line string) (string, string) {
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return line, ""
	}
	key := line[:i]
	val := strings.TrimLeft(line[i:], " \t")
	val = strings.TrimSpace(strings.TrimPrefix(val, "="))
	return key, val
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
	var in struct {
		XML      string `json:"xml"`
		Text     string `json:"text"`
		Password string `json:"password"`
		Folder   string `json:"folder"`
		Data     string `json:"data"`    // PuTTY and auto: the file, base64 (UTF-16 or UTF-8)
		Name     string `json:"name"`    // auto: the file name (helps to detect the format)
		Format   string `json:"format"`  // auto: force a format instead of detecting it
		Preview  bool   `json:"preview"` // auto: dry run, nothing is written
	}
	if !decodeImportJSON(w, r, &in) {
		return
	}
	if n := int64(len(in.XML) + len(in.Text) + base64.StdEncoding.DecodedLen(len(in.Data))); n > maxImportFile {
		importTooLarge(w, n)
		return
	}
	var res *importResult
	var err error
	session, serr := lookupSession(r)
	confirmed := serr == nil && stepUpFresh(session.ID)
	switch source {
	case "auto":
		raw, derr := base64.StdEncoding.DecodeString(in.Data)
		if derr != nil {
			jsonError(w, "data must be the file in base64", 400)
			return
		}
		format := strings.TrimSpace(in.Format)
		if format == "" {
			format = detectImportFormat(in.Name, importText(raw))
		}
		im := newImporter(userID)
		im.dry = in.Preview
		im.base, im.confirmed = truncateStr(strings.TrimSpace(in.Folder), 200), confirmed
		res, err = importAuto(im, format, raw, in.Password, in.Name)
		if err == errNeedPassword {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error(), "need_password": true, "format": format})
			return
		}
		if err == nil && in.Preview {
			jsonOK(w, res)
			return
		}
		source = "auto:" + format
	case "mremoteng":
		res, err = importMRemoteNG(userID, []byte(in.XML), in.Password)
		if err == errNeedPassword {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error(), "need_password": true})
			return
		}
	case "sshconfig":
		res, err = importSSHConfig(userID, in.Text, in.Folder)
	case "putty":
		raw, derr := base64.StdEncoding.DecodeString(in.Data)
		if derr != nil {
			raw = []byte(in.Text)
		}
		im := newImporter(userID)
		im.confirmed = confirmed
		res, err = importPuTTYWith(im, raw, in.Folder)
	default:
		jsonError(w, "Not found", 404)
		return
	}
	if err == errSavedSecretMove && !confirmSavedSecretMove(w, r) {
		return
	}
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	auditLog(r, userID, "config.imported", source, map[string]interface{}{"connections": res.Imported, "folders": res.Folders,
		"tunnels": res.Tunnels, "jump_hosts": res.Jumps, "proxies": res.Proxies, "proxy_links": res.Linked, "skipped": len(res.Skipped)})
	broadcastSessionUpdate(userID)
	jsonOK(w, res)
}
