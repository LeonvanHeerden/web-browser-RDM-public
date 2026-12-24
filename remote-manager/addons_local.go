package main

// Local app addons: an app.proxy instance whose app runs on the WRM host itself
// ("This computer"), and addon offers that software installed on the WRM host
// publishes in a place only the computer's administrators can write
// (Windows: HKLM\SOFTWARE\WRM PRO\AddonOffers\<id>; Linux: /etc/wrm/addon-offers.d/<id>.json).
//
// A local instance never dials anything but 127.0.0.1:<pinned app.port>, and only after the
// process on the other end of that exact connection is the program the offer named, run by
// the user recorded at the first connection, and every listener on the port belongs to it.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	addonOfferSourcePrefix = "local-offer:"
	addonOfferPollEvery    = 60 * time.Second
)

// addonOfferRaw is one offer as the platform reader found it, before any check.
type addonOfferRaw struct {
	ID       string `json:"-"`
	Path     string `json:"path"`
	Version  string `json:"version"`
	Name     string `json:"name"`
	Exe      string `json:"exe"`
	Target   string `json:"target"`
	Instance string `json:"instance"`
	Err      error  `json:"-"` // the place the offer is stored is not trustworthy
}

// addonOffer is a checked offer.
type addonOffer struct {
	ID          string
	Name        string
	Version     string
	Path        string
	Exe         string
	Port        int
	Hash        string
	Permissions []string
	Code        string // refusal code, "" when the offer is valid
	Error       string // refusal reason
	zip         []byte
	manifest    *addonManifest
}

var addonOffers = struct {
	sync.Mutex
	list []addonOffer
	at   time.Time
}{}

// Overridden by tests: the folders an offer may live under.
var addonOfferBasesOverride []string

// ── instance configuration helpers ───────────────

// Configured tells whether the instance has a transport target.
func (c addonAppConf) Configured() bool {
	return c.ConnID > 0 || (c.Local && c.Exe != "")
}

// transportUp: SSH instances are up while their SSH client is; a local instance while the
// offer it came from is still installed and valid.
func (rt *addonAppRuntime) transportUp(c addonAppConf) bool {
	if node := addonLocalAway(c); node != "" {
		return cluster.usable(node) && getSetting("addon_app_local") != "off"
	}
	if c.Local {
		if c.Exe == "" || getSetting("addon_app_local") == "off" {
			return false
		}
		_, ok := addonOfferValid(c.Offer)
		return ok
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.client != nil
}

// addonAppTargetKey keys the proxy cache by transport target.
func addonAppTargetKey(c addonAppConf) string {
	if c.Local {
		return "local:" + strconv.Itoa(c.LocalPort)
	}
	return "ssh:" + strconv.Itoa(c.ConnID)
}

func addonOriginConfigured() bool {
	return strings.TrimSpace(getSetting("addon_app_ports")) != "" || addonAppDomain() != ""
}

// ── port denylist ───────────────

// wrmOwnPort is the port of WRM's own listener.
func wrmOwnPort() int {
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		p := os.Getenv("PORT")
		if p == "" {
			p = "8080"
		}
		addr = ":" + p
	}
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// addonLocalPortRefused tells why a local instance may not use port (nil = allowed).
// It is checked when the instance is configured and on every dial.
func addonLocalPortRefused(port int) error {
	if port < 1024 || port > 65535 {
		return addonErrf("E_APP_TUNNEL", "port %d is below 1024: a local app must use a port above 1023", port)
	}
	if port == wrmOwnPort() {
		return addonErrf("E_APP_TUNNEL", "port %d is WRM's own port", port)
	}
	if v := strings.TrimSpace(getSetting("addon_app_ports")); v != "" {
		if lo, hi, err := parseAddonAppPorts(v); err == nil && port >= int(lo) && port <= int(hi) {
			return addonErrf("E_APP_TUNNEL", "port %d is in App ports (%s)", port, v)
		}
	}
	if tunnelMgr.localListenerOwner(port) != 0 {
		return addonErrf("E_APP_TUNNEL", "port %d is held by a WRM tunnel", port)
	}
	if settingInt("turn_port") == port {
		return addonErrf("E_APP_TUNNEL", "port %d is WRM's TURN port", port)
	}
	if _, p, err := net.SplitHostPort(getSetting("guacd_address")); err == nil && p == strconv.Itoa(port) {
		return addonErrf("E_APP_TUNNEL", "port %d is the remote desktop helper's (guacd) port", port)
	}
	return nil
}

// ── local dial with the owner check ───────────────

// addonLocalDial connects to the local app and checks, before a byte is sent, that the
// process on the other end is the offered program of the recorded user. It fails closed.
func (rt *addonAppRuntime) addonLocalDial(ctx context.Context, c addonAppConf, port int) (net.Conn, error) {
	if c.Exe == "" {
		return nil, addonErrf("E_APP_TUNNEL", "This local instance has no program to check; accept the offer again")
	}
	if getSetting("addon_app_local") == "off" {
		return nil, addonErrf("E_APP_TUNNEL", "The local target is turned off (addon_app_local)")
	}
	if _, ok := addonOfferValid(c.Offer); !ok {
		return nil, addonErrf("E_APP_TUNNEL", "The program is no longer installed on this computer")
	}
	if c.LocalPort != port {
		return nil, addonErrf("E_APP_TUNNEL", "An update changed app.port from %d to %d: an administrator opens and saves the instance configuration again", c.LocalPort, port)
	}
	if err := addonLocalPortRefused(port); err != nil {
		return nil, err
	}
	var d net.Dialer
	d.Timeout = 5 * time.Second
	conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("the app does not answer on 127.0.0.1:%d of this computer: %v", port, err)
	}
	if err := rt.addonLocalCheckPeer(conn, c, port); err != nil {
		conn.Close()
		log.Printf("Addon app instance %d: %s", rt.iid, logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
		return nil, err
	}
	return conn, nil
}

func (rt *addonAppRuntime) addonLocalCheckPeer(conn net.Conn, c addonAppConf, port int) error {
	ra, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || !ra.IP.Equal(net.IPv4(127, 0, 0, 1)) || ra.Port != port {
		return addonErrf("E_APP_TUNNEL", "port %d: the connection did not reach 127.0.0.1", port)
	}
	if err := guardLocalTunnelConn(conn, 0); err != nil {
		return addonErrf("E_APP_TUNNEL", "%v", err)
	}
	// Every listener first: with a second listener on the port (SO_REUSEPORT) the connection
	// may sit in its queue, where its process cannot be told yet.
	exes, err := localListenerExes(port)
	if err != nil {
		return addonErrf("E_APP_TUNNEL", "port %d: its listeners cannot be checked (%v)", port, err)
	}
	if len(exes) == 0 {
		return addonErrf("E_APP_TUNNEL", "port %d: no listener found", port)
	}
	for _, e := range exes {
		if !localSameExe(e, c.Exe) {
			return addonErrf("E_APP_TUNNEL", "port %d is held by another program", port)
		}
	}
	peer, err := localConnPeer(conn)
	if err != nil {
		return addonErrf("E_APP_TUNNEL", "port %d: the program on it cannot be checked (%v)", port, err)
	}
	if !localSameExe(peer.Exe, c.Exe) {
		return addonErrf("E_APP_TUNNEL", "port %d is held by another program", port)
	}
	if peer.Owner == "" {
		return addonErrf("E_APP_TUNNEL", "port %d: the user of the program cannot be read", port)
	}
	// The owner is read again from the database, so two first connections record one owner.
	rt.ownerMu.Lock()
	defer rt.ownerMu.Unlock()
	cur := addonAppLoadConf(rt.iid)
	if !cur.Local || cur.Exe != c.Exe {
		return addonErrf("E_APP_TUNNEL", "The instance configuration changed; try again")
	}
	if cur.Owner == "" {
		now, err := addonAppChangeConf(rt.iid, func(n *addonAppConf) {
			if n.Local && n.Exe == c.Exe && n.Owner == "" {
				n.Owner, n.OwnerName = peer.Owner, peer.OwnerName
			}
		})
		if err != nil || now.Owner != peer.Owner {
			return addonErrf("E_APP_TUNNEL", "The owner of the program cannot be recorded")
		}
		auditLog(nil, 0, "addon.app_local_owner", strconv.Itoa(rt.iid), map[string]interface{}{"instance": rt.iid, "owner": peer.OwnerName})
		return nil
	}
	if cur.Owner != peer.Owner {
		return addonErrf("E_APP_TUNNEL", "port %d is held by the program of another user", port)
	}
	return nil
}

// localPeer is the process at the other end of a loopback connection.
type localPeer struct {
	Exe       string
	Owner     string // Windows SID, Linux uid
	OwnerName string
}

// ── offers: reading and checking ───────────────

// addonOfferUnder tells whether p is inside one of the allowed bases and returns that base.
func addonOfferUnder(p string) (string, bool) {
	for _, b := range addonOfferBases() {
		if b == "" {
			continue
		}
		if runtime.GOOS == "windows" {
			if len(p) > len(b) && strings.EqualFold(p[:len(b)], b) && (p[len(b)] == '\\' || strings.HasSuffix(b, `\`)) {
				return b, true
			}
			continue
		}
		if strings.HasPrefix(p, strings.TrimRight(b, "/")+"/") {
			return b, true
		}
	}
	return "", false
}

// addonOfferChain returns base, every folder below it down to p, and p.
func addonOfferChain(base, p string) []string {
	out := []string{p}
	for d := filepath.Dir(p); len(d) >= len(base) && d != filepath.Dir(d); d = filepath.Dir(d) {
		out = append(out, d)
		if len(d) == len(base) {
			break
		}
	}
	return out
}

func addonOfferRefuse(o *addonOffer, code, format string, args ...interface{}) addonOffer {
	o.Code, o.Error = code, fmt.Sprintf(format, args...)
	o.zip = nil
	return *o
}

// addonCheckOffer validates one offer and packs its folder in memory.
func addonCheckOffer(raw addonOfferRaw) addonOffer {
	o := addonOffer{ID: raw.ID, Name: raw.Name, Version: raw.Version, Path: raw.Path, Exe: raw.Exe}
	if o.Name == "" {
		o.Name = o.ID
	}
	if len(o.Name) > 80 {
		o.Name = o.Name[:80]
	}
	if raw.Err != nil {
		return addonOfferRefuse(&o, "store", "the offer is stored where others than administrators can write: %v", raw.Err)
	}
	if !addonIDPattern.MatchString(o.ID) || strings.Contains(o.ID, "..") || addonReservedIDs[o.ID] {
		return addonOfferRefuse(&o, "id", "the offer name is not a valid addon id")
	}
	if t := strings.ToLower(raw.Target); t != "local" {
		return addonOfferRefuse(&o, "target", "only the target local is supported")
	}
	if i := strings.ToLower(raw.Instance); i != "" && i != "shared" {
		return addonOfferRefuse(&o, "instance", "only one shared instance is supported")
	}
	o.Path = strings.TrimRight(o.Path, `\/`)
	for _, p := range []string{o.Path, o.Exe} {
		if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return addonOfferRefuse(&o, "path", "Path and Exe must be absolute paths without . or .. parts")
		}
	}
	for _, p := range []string{o.Path, o.Exe} {
		base, ok := addonOfferUnder(p)
		if !ok {
			return addonOfferRefuse(&o, "outside", "%s is outside %s", p, strings.Join(addonOfferBases(), " / "))
		}
		for _, q := range addonOfferChain(base, p) {
			if err := localCheckSecure(q); err != nil {
				return addonOfferRefuse(&o, "writable", "%v", err)
			}
		}
		if fp, err := localFinalPath(p); err != nil || !localPathEqual(fp, p) {
			return addonOfferRefuse(&o, "link", "%s resolves to another place (a link or junction is on the way)", p)
		}
	}
	if st, err := os.Stat(o.Exe); err != nil || !st.Mode().IsRegular() {
		return addonOfferRefuse(&o, "exe", "Exe is not a file")
	}
	body, err := addonOfferPack(o.Path)
	if err != nil {
		return addonOfferRefuse(&o, "files", "%v", err)
	}
	m, _, err := addonReadArchive(body)
	if err != nil {
		return addonOfferRefuse(&o, "manifest", "addon.json: %v", err)
	}
	if m.ID != o.ID {
		return addonOfferRefuse(&o, "id", "the offer %s carries the addon %s", o.ID, m.ID)
	}
	if raw.Version == "" || m.Version != raw.Version {
		return addonOfferRefuse(&o, "version", "Version %s does not equal the addon version %s", raw.Version, m.Version)
	}
	if m.App == nil {
		return addonOfferRefuse(&o, "app", "the addon has no app block (app.proxy)")
	}
	if err := addonLocalPortRefused(m.App.Port); err != nil {
		return addonOfferRefuse(&o, "port", "%v", err)
	}
	if getSetting("addon_app_local") == "off" {
		return addonOfferRefuse(&o, "local_off", "the local target is turned off (addon_app_local)")
	}
	sum := sha256.Sum256(body)
	o.Hash = "sha256:" + hex.EncodeToString(sum[:])
	o.Port = m.App.Port
	o.Permissions = addonPermissions(m)
	o.manifest = m
	o.zip = body
	if m.Name != "" && raw.Name == "" {
		o.Name = m.Name
	}
	return o
}

// addonOfferPack packs the offer folder into a ZIP in memory with the rules of an upload.
// The files are read through os.Root, so no link can lead out of the checked folder.
func addonOfferPack(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("the folder cannot be opened")
	}
	defer root.Close()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	n, total := 0, int64(0)
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return fmt.Errorf("%s is a link", rel)
		}
		if err := localCheckSecure(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", rel)
		}
		if n++; n > addonMaxFiles {
			return fmt.Errorf("more than %d files", addonMaxFiles)
		}
		f, err := root.Open(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, addonMaxFile+1))
		if err != nil {
			return err
		}
		if len(b) > addonMaxFile {
			return fmt.Errorf("%s is larger than 8 MB", rel)
		}
		if total += int64(len(b)); total > addonMaxArchive {
			return fmt.Errorf("the files are larger than 20 MB")
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: path.Clean(rel), Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// addonOffersRefresh reads and checks every offer.
func addonOffersRefresh() []addonOffer {
	raws := localReadOffers()
	out := make([]addonOffer, 0, len(raws))
	for _, r := range raws {
		out = append(out, addonCheckOffer(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	addonOffers.Lock()
	addonOffers.list, addonOffers.at = out, time.Now()
	addonOffers.Unlock()
	return out
}

func addonOffersCached() []addonOffer {
	addonOffers.Lock()
	list, at := addonOffers.list, addonOffers.at
	addonOffers.Unlock()
	if at.IsZero() {
		return addonOffersRefresh()
	}
	return list
}

func addonOfferFind(id string) (addonOffer, bool) {
	for _, o := range addonOffersCached() {
		if o.ID == id {
			return o, true
		}
	}
	return addonOffer{}, false
}

// addonOfferValid: the offer is present and passed every check.
func addonOfferValid(id string) (addonOffer, bool) {
	o, ok := addonOfferFind(id)
	return o, ok && o.Code == ""
}

// ── offer state for the Addons page ───────────────

type addonOfferView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Path        string   `json:"path,omitempty"`
	State       string   `json:"state"` // new, update, installed, refused, removed
	Code        string   `json:"code,omitempty"`
	Error       string   `json:"error,omitempty"`
	Hash        string   `json:"hash,omitempty"`
	Port        int      `json:"port,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Added       []string `json:"permissions_added,omitempty"`
	Installed   string   `json:"installed_version,omitempty"`
	Instance    int      `json:"instance,omitempty"`
	Click       bool     `json:"needs_click"`
}

func addonFromOffer(rec addonRecord) bool {
	return strings.HasPrefix(rec.Source, addonOfferSourcePrefix)
}

func addonApprovedBase(rec addonRecord) []string {
	if len(rec.approved) > 0 {
		return rec.approved
	}
	return rec.Permissions
}

// addonOfferViewOf classifies one offer against what is installed.
func addonOfferViewOf(o addonOffer) addonOfferView {
	v := addonOfferView{ID: o.ID, Name: o.Name, Version: o.Version, Path: o.Path, Code: o.Code, Error: o.Error, Hash: o.Hash,
		Port: o.Port, Permissions: o.Permissions}
	rec, installed := addonGetRef(addonRef{ID: o.ID})
	if installed {
		v.Installed = rec.Version
		v.Instance = addonLocalInstance(o.ID)
	}
	switch {
	case o.Code != "":
		v.State = "refused"
	case !installed:
		v.State, v.Click = "new", true
	case !addonFromOffer(rec) || addonVersionLess(rec.Version, o.Version) || !rec.Enabled || v.Instance == 0:
		v.State, v.Click = "update", true
		if addonFromOffer(rec) && rec.Enabled {
			v.Added = addonPermsAdded(o.Permissions, addonApprovedBase(rec))
			if rec.App != nil && rec.App.Port != o.Port && len(v.Added) == 0 {
				v.Added = []string{"app:" + strconv.Itoa(o.Port)}
			}
		}
	default:
		v.State = "installed"
	}
	return v
}

// addonOfferViews lists the offers and the addons whose offer disappeared.
func addonOfferViews() []addonOfferView {
	out := []addonOfferView{}
	seen := map[string]bool{}
	for _, o := range addonOffersCached() {
		seen[o.ID] = true
		out = append(out, addonOfferViewOf(o))
	}
	for _, rec := range addonRecords(false) {
		if addonFromOffer(rec) && !seen[rec.ID] {
			iid := addonLocalInstance(rec.ID)
			if iid > 0 && addonLocalAway(addonAppLoadConf(iid)) != "" { // offered by the computer of another node
				continue
			}
			out = append(out, addonOfferView{ID: rec.ID, Name: rec.Name, Version: rec.Version, Installed: rec.Version,
				State: "removed", Instance: iid, Click: true})
		}
	}
	return out
}

// addonLocalInstance returns the shared local instance of an addon (0 = none).
func addonLocalInstance(id string) int {
	rows, err := db.Query(`SELECT id FROM addon_instances WHERE addon_owner=0 AND addon_id=? AND owner_id=0 ORDER BY id`, id)
	if err != nil {
		return 0
	}
	ids := []int{}
	for rows.Next() {
		var n int
		if rows.Scan(&n) == nil {
			ids = append(ids, n)
		}
	}
	rows.Close()
	for _, n := range ids {
		if addonAppLoadConf(n).Local {
			return n
		}
	}
	return 0
}

// ── accepting an offer ───────────────

type addonOfferAcceptError struct {
	status int
	err    error
	fresh  *addonOfferView
}

// addonOfferAccept installs or updates the offered addon, enables it with the sheet the
// administrator saw, and creates or updates the shared local instance.
func addonOfferAccept(r *http.Request, adminID int, id, version, hash, instName string) (int, *addonOfferAcceptError) {
	fail := func(status int, err error) (int, *addonOfferAcceptError) {
		return 0, &addonOfferAcceptError{status: status, err: err}
	}
	if getSetting("addon_app_local") == "off" {
		return fail(409, addonErrf("E_APP_TUNNEL", "The local target is turned off (addon_app_local)"))
	}
	if !addonOriginConfigured() {
		return fail(409, addonErrf("E_APP_TUNNEL", "Addons with an app need their own origin: set App ports or App domain in Settings → Addons"))
	}
	// Read the offer afresh: what is installed is what is on disk now.
	var o addonOffer
	found := false
	for _, x := range addonOffersRefresh() {
		if x.ID == id {
			o, found = x, true
		}
	}
	if !found {
		return fail(404, fmt.Errorf("no such offer"))
	}
	if o.Code != "" {
		return fail(409, addonErrf("E_APP_TUNNEL", "The offer is refused: %s", o.Error))
	}
	if o.Version != version || o.Hash != hash {
		v := addonOfferViewOf(o)
		return 0, &addonOfferAcceptError{status: 409, err: fmt.Errorf("the offer changed since the sheet was shown; review it again"), fresh: &v}
	}
	src := addonOfferSourcePrefix + o.Path
	out, status, err := addonInstallArchive(context.Background(), r, adminID, o.zip, src)
	if err != nil {
		return fail(status, err)
	}
	if _, st, err := addonSetEnabledRef(adminID, addonRef{ID: o.ID}, true, ""); err != nil {
		return fail(st, err)
	}
	iid := addonLocalInstance(o.ID)
	created := false
	if iid == 0 {
		name := strings.TrimSpace(instName)
		if name == "" || len(name) > 40 {
			name = "This computer"
		}
		res, err := db.Exec(`INSERT INTO addon_instances (addon_owner, addon_id, owner_id, name, created_at, created_by) VALUES (0,?,0,?,?,?)`,
			o.ID, name, nowRFC(), usernameOf(adminID))
		if err != nil {
			return fail(500, fmt.Errorf("the instance cannot be created"))
		}
		n, _ := res.LastInsertId()
		iid, created = int(n), true
	}
	conf, err := addonAppChangeConf(iid, func(conf *addonAppConf) {
		if conf.Node != "" && conf.Node != clusterNodeName() { // the program of another computer has an owner of its own
			conf.Owner, conf.OwnerName = "", ""
		}
		conf.ConnID, conf.Local, conf.Exe, conf.Offer, conf.LocalPort, conf.Node = 0, true, o.Exe, o.ID, o.Port, clusterNodeName()
		if conf.ServersOwner == 0 || created {
			conf.ServersOwner = adminID
		}
	})
	if err != nil {
		return fail(500, fmt.Errorf("the instance cannot be saved"))
	}
	if err := addonAppEnsureKey(iid, usernameOf(adminID)); err != nil {
		return fail(500, fmt.Errorf("the key of the instance cannot be saved"))
	}
	addonAppStop(iid, "local offer accepted")
	addonAppForgetAccess()
	sum := sha256.Sum256([]byte(o.Path))
	auditLog(r, adminID, "addon.offer_accepted", o.ID, map[string]interface{}{"version": o.Version, "files": o.Hash,
		"path_hash": hex.EncodeToString(sum[:8]), "instance": iid, "created": created, "update": out.Version != "" && !created})
	// Pair at once: the app trusts the first key it receives.
	if o.manifest != nil && o.manifest.App != nil && o.manifest.App.HealthPath != "" {
		addonAppHealth(addonAppRT(iid), conf, o.manifest.App, iid)
	}
	if err := addonServersPush(iid, true); err != nil {
		log.Printf("Addon app instance %d: first server list not delivered: %s", iid, strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()))
	}
	return iid, nil
}

// addonOfferApplyUpdate updates an addon from its offer in place, without a click: only on
// the Home level, for an addon installed from that offer, with no new permissions and the
// same app.port.
func addonOfferApplyUpdate(o addonOffer, adminID int) {
	rec, ok := addonGetRef(addonRef{ID: o.ID})
	if !ok || !addonFromOffer(rec) || !rec.Enabled || !addonVersionLess(rec.Version, o.Version) {
		return
	}
	if len(addonPermsAdded(o.Permissions, addonApprovedBase(rec))) > 0 || rec.App == nil || rec.App.Port != o.Port {
		return
	}
	iid := addonLocalInstance(o.ID)
	if iid == 0 || addonLocalAway(addonAppLoadConf(iid)) != "" {
		return
	}
	out, _, err := addonInstallArchive(context.Background(), nil, adminID, o.zip, addonOfferSourcePrefix+o.Path)
	if err != nil {
		log.Printf("Addon offer %s: update to %s failed: %s", o.ID, logSafe(o.Version), logSafe(err.Error()))
		return
	}
	if addonAppLoadConf(iid).Exe != o.Exe {
		if _, err := addonAppChangeConf(iid, func(c *addonAppConf) { c.Exe = o.Exe }); err != nil {
			logLine("Addon offer %s: store the new program path: %v", o.ID, err)
		}
		addonAppStop(iid, "program path changed")
	}
	addonAppForgetAccess()
	auditLog(nil, adminID, "addon.offer_updated", o.ID, map[string]interface{}{"version": o.Version, "previous_version": rec.Version,
		"files": o.Hash, "previous_files": rec.Checksum, "enabled": out.Enabled, "instance": iid})
}

// addonFirstAdmin is the WRM administrator automatic actions run as.
func addonFirstAdmin() int {
	var id int
	db.QueryRow(`SELECT id FROM users WHERE is_admin=1 AND disabled=0 ORDER BY id LIMIT 1`).Scan(&id)
	return id
}

// addonOffersTick reads the offers and applies what the settings allow without a click.
func addonOffersTick() {
	mode := getSetting("addon_local_offers")
	if mode == "off" || !localOffersSupported() {
		addonOffers.Lock()
		addonOffers.list, addonOffers.at = nil, time.Now()
		addonOffers.Unlock()
		return
	}
	list := addonOffersRefresh()
	for _, o := range list {
		if o.Code == "" {
			addonLocalAdopt(o)
		}
	}
	if getSetting("addon_app_local") == "off" || securityLevel() != "home" {
		return
	}
	admin := addonFirstAdmin()
	if admin == 0 {
		return
	}
	for _, o := range list {
		if o.Code != "" {
			continue
		}
		if _, _, err := loadAddonRef(addonRef{ID: o.ID}); err != nil { // not a new one: what an administrator disabled would come back
			logLine("Addon offer %s: %v", o.ID, err)
			continue
		}
		v := addonOfferViewOf(o)
		switch {
		case v.State == "update":
			addonOfferApplyUpdate(o, admin)
		case v.State == "new" && mode == "auto" && addonOriginConfigured() && !addonBlocked(addonRef{ID: o.ID}):
			if _, e := addonOfferAccept(nil, admin, o.ID, o.Version, o.Hash, ""); e != nil {
				log.Printf("Addon offer %s: automatic install failed: %s", o.ID, logSafe(e.err.Error()))
			}
		}
	}
}

func addonOffersLoop() {
	for {
		addonOffersTick()
		time.Sleep(addonOfferPollEvery)
	}
}

// ── API: /api/addons/offers[/<id>/accept] (administrators) ───────────────

func addonOffersHandler(w http.ResponseWriter, r *http.Request, userID int, admin bool, parts []string) {
	if !admin {
		jsonError(w, "Admin access required", 403)
		return
	}
	mode := getSetting("addon_local_offers")
	switch {
	case len(parts) == 0 && r.Method == http.MethodGet:
		out := map[string]interface{}{"mode": mode, "local": getSetting("addon_app_local"), "supported": localOffersSupported(),
			"origin": addonOriginConfigured(), "offers": []addonOfferView{}}
		if mode != "off" && localOffersSupported() {
			if r.URL.Query().Get("refresh") == "1" {
				addonOffersRefresh()
			}
			out["offers"] = addonOfferViews()
		}
		jsonOK(w, onThisNode(out))
	case len(parts) == 2 && parts[1] == "accept" && r.Method == http.MethodPost:
		if mode == "off" || !localOffersSupported() {
			addonFail(w, addonErrf("E_APP_TUNNEL", "Local addon offers are turned off (addon_local_offers)"), 409)
			return
		}
		var req struct {
			Version  string `json:"version"`
			Hash     string `json:"hash"`
			Instance string `json:"instance_name"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
			jsonError(w, "Invalid request", 400)
			return
		}
		if !requireStepUp(w, r, "addon.offer_accept") {
			return
		}
		iid, e := addonOfferAccept(r, userID, parts[0], req.Version, req.Hash, req.Instance)
		if e != nil {
			if e.fresh != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(409)
				json.NewEncoder(w).Encode(map[string]interface{}{"error": e.err.Error(), "code": "E_OFFER_CHANGED", "offer": e.fresh})
				return
			}
			addonFail(w, e.err, e.status)
			return
		}
		jsonOK(w, map[string]interface{}{"ok": true, "instance": iid, "key": parts[0]})
	default:
		jsonError(w, "Not found", 404)
	}
}

// ── Change 3: where local installers find WRM ───────────────

// wrmLocalURL is WRM's browser address on this computer, "" when it listens on one
// non-loopback address only.
func wrmLocalURL(addr string, tlsOn bool) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(host)
	if !(host == "" || strings.EqualFold(host, "localhost") || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified()))) {
		return ""
	}
	scheme := "http"
	if tlsOn {
		scheme = "https"
	}
	return scheme + "://localhost:" + port + "/"
}

// publishLocalURL records (or removes) WRM's address for installers on this computer.
func publishLocalURL(addr string, tlsOn bool) {
	service := serviceSupervised(serviceMode)
	u := wrmLocalURL(addr, tlsOn)
	var err error
	if u == "" {
		err = localURLDelete(service)
	} else {
		err = localURLWrite(u, service)
	}
	if err != nil {
		log.Printf("NOTE: the WRM address for local installers was not recorded: %v", err)
	}
}

// unpublishLocalURL removes the service's address on a clean stop.
func unpublishLocalURL() {
	if serviceSupervised(serviceMode) {
		localURLDelete(true)
	}
}

// addonLocalAllowed: may this user pick "This computer" for this instance?
func addonLocalAllowed(rec addonRecord, in addonInstance, admin bool) bool {
	if !admin || getSetting("addon_app_local") != "admins" || rec.Personal || in.OwnerID != 0 || !addonFromOffer(rec) || !localOffersSupported() {
		return false
	}
	_, ok := addonOfferValid(rec.ID)
	return ok
}

func logSafe(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "\r", " ") }

// logLine writes to the program log. An error can quote what somebody sent (a file name, a value
// that the database refused), so line breaks are removed: one call is one line.
func logLine(format string, args ...interface{}) {
	log.Print(logSafe(fmt.Sprintf(format, args...))) // #nosec G706 -- logSafe removes line breaks
}
