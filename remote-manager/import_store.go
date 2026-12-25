package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── WHAT AN IMPORT MAY TAKE, AND HOW IT IS STORED ───
//
// An import file comes from outside, so its size says little about the work it makes: one long
// folder name can be repeated for every connection, and each password can ask for millions of
// iterations. The limits here are far above real files. What is imported is worked out first and
// then written in one transaction: all of it is stored or nothing.

const (
	importMaxItems = 20000       // connections in one file, as in a table (maxInventoryRows)
	importMaxNames = 64 << 20    // bytes of names and folder paths together
	importMaxKDF   = 100_000_000 // iterations of the key derivation in one file, about 40 seconds
)

var importSlots = make(chan struct{}, 1)

// importSlot lets one import file be read at a time.
func importSlot(ctx context.Context) (done func(), err error) {
	wait := time.NewTimer(30 * time.Second)
	defer wait.Stop()
	select {
	case importSlots <- struct{}{}:
		return sync.OnceFunc(func() { <-importSlots }), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-wait.C:
		return nil, errImportBusy
	}
}

var errImportBusy = errors.New("another import is running; try again in a moment")

// importNotStored: the file was fine, the database did not take it.
type importNotStored struct{ error }

func (e importNotStored) Unwrap() error { return e.error }

func importFailed(w http.ResponseWriter, err error, status int) {
	if errors.As(err, new(importNotStored)) {
		unchanged(w, "import connections", err)
		return
	}
	if err == errImportBusy {
		status = 503
	}
	jsonError(w, err.Error(), status)
}

// stopped: a limit was reached or the request ended; what is left of the file is not read.
func (im *importer) stopped() bool {
	if im.err == nil && im.ctx.Err() != nil {
		im.err = errors.New("the import was cancelled")
	}
	return im.err != nil
}

// push adds one connection to what is imported.
func (im *importer) push(it *importItem) {
	if im.stopped() {
		return
	}
	im.size += len(it.c.Name) + len(it.c.Host) + len(it.c.Username) + len(it.folder)
	if len(im.items) >= importMaxItems || im.size > importMaxNames {
		im.err = fmt.Errorf("the file has more than %d connections, or extremely long names: split it into smaller files", importMaxItems)
		return
	}
	for _, s := range []*string{&it.c.Name, &it.c.Host, &it.c.Username, &it.c.Password, &it.c.WebPath, &it.folder} {
		*s = strings.ReplaceAll(*s, "\x00", "") // PostgreSQL does not store it
	}
	im.items = append(im.items, it)
}

// checkXML looks through a file before it is turned into objects, which take far more memory than
// their text. entries are the elements for folders and connections.
func (im *importer) checkXML(data []byte, entries ...string) error {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\uFEFF"))))
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	depth, all, listed := 0, 0, 0
	for !im.stopped() {
		tok, err := d.RawToken()
		if err != nil {
			return nil // the end, or a mistake that the importer reports
		}
		switch el := tok.(type) {
		case xml.EndElement:
			depth--
		case xml.StartElement:
			depth++
			all++
			for _, e := range entries {
				if el.Name.Local == e {
					listed++
				}
			}
			if depth > 200 || all > 4_000_000 || listed > 3*importMaxItems || len(el.Attr) > 1000 {
				im.err = fmt.Errorf("the file has more than %d connections and folders, or folders nested too deep: split it into smaller files", importMaxItems)
			}
		}
	}
	return im.err
}

func isIPv6(host string) bool {
	a, err := netip.ParseAddr(host)
	return err == nil && a.Is6()
}

// hostWithPort adds a port to host unless it is the protocol's default or already present.
func hostWithPort(host, proto string, port int) string {
	host = strings.TrimSpace(host)
	bare := strings.Trim(host, "[]")
	if port <= 0 || port > 65535 || strings.Contains(bare, ":") && !isIPv6(bare) {
		return host
	}
	def := map[string]int{"SSH": 22, "SFTP": 22, "FTP": 21, "FTPS": 21, "HTTP": 80, "HTTPS": 443, "RDP": 3389, "VNC": 5900, "TELNET": 23}[proto]
	if port == def {
		return host
	}
	return net.JoinHostPort(bare, strconv.Itoa(port))
}

// subfolder is the path of a folder called name in the folder path. Levels below the deepest one
// that WRM has share its name, so a path never grows without end.
func subfolder(path, name string) string {
	name = truncateStr(strings.TrimSpace(name), 120)
	switch {
	case name == "":
		return path
	case path == "":
		return name
	case strings.Count(path, " / ")+1 < folderMaxDepth:
		return path + " / " + name
	}
	i := strings.LastIndex(path, " / ")
	last := path[i+3:]
	if len(last) >= 120 {
		return path
	}
	return path[:i+3] + truncateStr(last+" · "+name, 120)
}

// importFolders finds the folders of the import among those of the user and lists the new ones.
type importFolders struct {
	ids   map[folderAt]int
	paths map[string]importFolder // by the path of the source
	add   []folderAt              // number i gets the id -(i+1) until it is stored
}

type folderAt struct {
	parent int
	name   string
}

type importFolder struct {
	parts []string
	path  string
	key   string // the path without regard to case, for duplicates
}

// at takes the path of a folder apart: the chosen base folder, then the source path.
func (fs *importFolders) at(base, path string) importFolder {
	f, ok := fs.paths[path]
	if ok {
		return f
	}
	for _, p := range strings.Split(strings.TrimSpace(base)+" / "+strings.TrimSpace(path), " / ") {
		if p = truncateStr(strings.TrimSpace(p), 120); p != "" {
			f.parts = append(f.parts, p)
		}
	}
	if len(f.parts) > folderMaxDepth {
		// Deeper trees are flattened into the last allowed level instead of failing the import.
		last := truncateStr(strings.Join(f.parts[folderMaxDepth-1:], " · "), 120)
		f.parts = append(f.parts[:folderMaxDepth-1:folderMaxDepth-1], last)
	}
	f.path = strings.Join(f.parts, " / ")
	f.key = strings.ToLower(f.path)
	fs.paths[path] = f
	return f
}

// id is the folder, 0 for none; one that does not exist yet is added to the new ones.
func (fs *importFolders) id(f importFolder) int {
	id := 0
	for _, name := range f.parts {
		at := folderAt{id, name}
		next, ok := fs.ids[at]
		if !ok {
			fs.add = append(fs.add, at)
			next = -len(fs.add)
			fs.ids[at] = next
		}
		id = next
	}
	return id
}

// importJumps are the connections and their jump hosts as they will be after the import. A new
// connection has the number -(i+1).
type importJumps map[int]struct {
	ssh  bool
	jump int
}

// check is validateJump for connections that are not stored yet.
func (js importJumps) check(id, jump int) error {
	if id == jump {
		return fmt.Errorf("a connection cannot be its own jump host")
	}
	for depth := 1; ; depth++ {
		if depth > maxJumpDepth {
			return fmt.Errorf("the jump host chain would have more than %d hops", maxJumpDepth)
		}
		j, ok := js[jump]
		switch {
		case !ok:
			return fmt.Errorf("jump host not found")
		case !j.ssh:
			return fmt.Errorf("the jump host must be an SSH connection")
		case j.jump == 0:
			return nil
		case j.jump == id:
			return fmt.Errorf("this jump host leads back to the connection itself (loop)")
		}
		jump = j.jump
	}
}

type importRow struct {
	it     *importItem
	c      Connection
	opts   string
	folder int
	jump   int
}

type importRefresh struct {
	id, folder    int
	host          string
	tags, extTags string
}

// commit works out what the items become and stores it: connections with their folders, jump hosts
// (linked by name) and tunnels. A preview only counts.
func (im *importer) commit() error {
	if im.stopped() {
		return im.err
	}
	fail := func(err error) error {
		for _, id := range im.newProxies {
			db.Exec(`DELETE FROM proxies WHERE id=? AND owner_id=?`, id, im.userID)
		}
		return importNotStored{err}
	}
	folderHierarchyMu.Lock()
	defer folderHierarchyMu.Unlock()
	conns, err := readUserConnections(im.userID)
	if err != nil {
		return fail(err)
	}
	stored, err := readFolders(im.userID)
	if err != nil {
		return fail(err)
	}
	folders := &importFolders{ids: map[folderAt]int{}, paths: map[string]importFolder{}}
	for _, f := range stored {
		at := folderAt{derefInt(f.ParentID), f.Name}
		if id, ok := folders.ids[at]; !ok || f.ID < id {
			folders.ids[at] = f.ID
		}
	}
	pathKey := map[int]string{}
	for _, f := range stored {
		pathKey[f.ID] = strings.ToLower(f.Path)
	}

	// A connection is a duplicate when name, host, protocol and folder are the same: the same
	// server listed in two folders of the source is imported twice, as the user had it.
	type dupKey struct{ name, host, proto, folder string }
	keyOf := func(c Connection, folder string) dupKey {
		return dupKey{strings.ToLower(strings.TrimSpace(c.Name)), strings.ToLower(strings.TrimSpace(c.Host)), strings.ToUpper(c.Protocol), folder}
	}
	dup := map[dupKey]bool{}
	named := map[string]int{} // name → a connection of the user
	jumps := importJumps{}
	for _, c := range conns {
		if _, ok := named[strings.ToLower(c.Name)]; !ok {
			named[strings.ToLower(c.Name)] = c.ID
		}
		dup[keyOf(c, pathKey[derefInt(c.FolderID)])] = true
		j := jumps[c.ID]
		if j.ssh = isSSHProtocol(c); c.JumpID != nil && *c.JumpID > 0 {
			j.jump = *c.JumpID
		}
		jumps[c.ID] = j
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
		return fail(err) // servers that were imported before would be added again
	}

	guard := &jitBulkGuard{userID: im.userID}
	created := map[string]int{} // name → a connection of this import
	var rows []importRow
	var refresh []importRefresh
	for _, it := range im.items {
		if im.stopped() {
			break
		}
		c := it.c
		if err := normalizeConnection(&c); err != nil {
			im.skip(c.Name, err.Error())
			continue
		}
		where := folders.at(im.base, it.folder)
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
			fid := folders.id(where)
			guard.newFolders = folders.add
			if err := guard.change(e.id, func(m *jitConnMeta) {
				m.Host, m.Tags = c.Host, parseTags(tags)
				if fid != 0 {
					m.FolderID = &fid
				}
			}); err != nil {
				im.skip(c.Name, err.Error())
				continue
			}
			refresh = append(refresh, importRefresh{e.id, fid, c.Host, tags, tagsString(it.extTags)})
			im.res.Updated++
			continue
		}
		if err := checkAuthRefs(&c, im.userID); err != nil {
			im.note(c.Name, err.Error()+" — imported without a login")
			c.AuthMethod, c.KeyID, c.CredentialID = "PASSWORD", nil, nil
		}
		key := keyOf(c, where.key)
		if dup[key] {
			im.skip(c.Name, "already exists (same name, host, protocol and folder)")
			continue
		}
		dup[key] = true
		row := importRow{it: it, folder: folders.id(where)}
		if im.dry {
			if len(im.res.Preview) < 2000 {
				im.res.Preview = append(im.res.Preview, importPreview{Name: c.Name, Protocol: c.Protocol, Host: c.Host, Username: c.Username,
					Folder: where.path, Jump: it.jumpName, Secret: c.Password != "" || c.PrivateKey != "", Tunnels: len(it.tunnels)})
			}
			if it.proxy != nil {
				im.res.Proxies++
			}
		} else {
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
			newConnectionCertCheck(&c)
			encryptConnectionSecrets(&c)
			if len(c.Options) > 0 {
				row.opts = string(jsonMarshal(c.Options))
			}
		}
		row.c = c
		rows = append(rows, row)
		id := -len(rows)
		j := jumps[id]
		j.ssh = isSSHProtocol(c)
		jumps[id] = j
		if _, ok := created[strings.ToLower(c.Name)]; !ok {
			created[strings.ToLower(c.Name)] = id
		}
		im.res.Imported++
		im.res.ByProto[c.Protocol]++
	}
	// jump hosts by name: imported connections first, then existing ones
	for i := range rows {
		row := &rows[i]
		name := row.it.jumpName
		if name == "" {
			continue
		}
		jump, ok := created[strings.ToLower(name)]
		if !ok {
			jump, ok = named[strings.ToLower(name)]
		}
		if !ok {
			im.note(row.c.Name, fmt.Sprintf("jump host %q not found — set it in the connection", name))
			continue
		}
		if err := jumps.check(-(i + 1), jump); err != nil {
			im.note(row.c.Name, fmt.Sprintf("jump host %q: %v", name, err))
			continue
		}
		row.jump = jump
		j := jumps[-(i + 1)]
		j.jump = jump
		jumps[-(i + 1)] = j
		im.res.Jumps++
	}
	for i := range rows {
		row := &rows[i]
		ready := row.it.tunnels[:0:0]
		for _, d := range row.it.tunnels {
			if err := validateTunnelDef(&d, im.userID); err != nil {
				im.note(row.c.Name, fmt.Sprintf("tunnel %s: %v", d.describe(), err))
				continue
			}
			ready = append(ready, d)
		}
		row.it.tunnels = ready
		im.res.Tunnels += len(ready)
	}
	im.res.Folders = len(folders.add)
	if im.dry {
		return im.err
	}
	if im.stopped() {
		fail(im.err)
		return im.err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := inTx(func(tx *allOrNothing) {
		folderIDs, connIDs := make([]int, len(folders.add)), make([]int, len(rows))
		real := func(id int, added []int) *int { // the stored id of a planned one
			if id < 0 {
				id = added[-id-1]
			}
			if id == 0 {
				return nil
			}
			return &id
		}
		for i, f := range folders.add {
			folderIDs[i] = tx.insert(`INSERT INTO folders(name,user_id,parent_id) VALUES(?,?,?)`, f.name, im.userID, real(f.parent, folderIDs))
		}
		for _, u := range refresh {
			tx.Exec(`UPDATE connections SET host=?, tags=?, ext_tags=?, folder_id=COALESCE(?, folder_id) WHERE id=? AND user_id=?`,
				u.host, u.tags, u.extTags, real(u.folder, folderIDs), u.id, im.userID)
		}
		for i, row := range rows {
			c, it := row.c, row.it
			connIDs[i] = tx.insert(`INSERT INTO connections (name,protocol,host,username,auth_method,password,private_key,key_path,folder_id,user_id,web_path,options,key_id,credential_id,tags,ext_id,ext_tags,proxy_id,putty_session)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				c.Name, c.Protocol, c.Host, c.Username, c.AuthMethod, c.Password, c.PrivateKey, c.KeyPath, real(row.folder, folderIDs), im.userID, c.WebPath, row.opts,
				c.KeyID, c.CredentialID, tagsString(c.Tags), it.extID, tagsString(it.extTags), c.ProxyID, it.puttyRef)
		}
		for i, row := range rows {
			if row.jump != 0 {
				tx.Exec(`UPDATE connections SET jump_conn_id=? WHERE id=?`, real(row.jump, connIDs), connIDs[i])
			}
			for n, d := range row.it.tunnels {
				tx.Exec(`INSERT INTO connection_tunnels (conn_id, user_id, name, kind, bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode, sort, created_at)
					VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, connIDs[i], im.userID, d.Name, d.Kind, d.BindHost, d.BindPort, d.TargetHost, d.TargetPort, d.OpenScheme, d.OpenPath, d.StartMode, n, now)
			}
		}
	}); err != nil {
		return fail(err)
	}
	if len(refresh) > 0 {
		statusMon.poke()
	}
	return nil
}
