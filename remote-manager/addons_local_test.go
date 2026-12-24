//go:build linux

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Local app addons: the "This computer" target with its owner check, and addon offers that
// installed programs publish (here: a fake /opt under a temporary folder owned by the test user).

func localOfferSetup(t *testing.T) (base string) {
	t.Helper()
	base = t.TempDir()
	os.Chmod(base, 0o755)
	addonOfferBasesOverride = []string{base}
	addonOfferRootUID = os.Getuid()
	old := addonOfferDir
	addonOfferDir = filepath.Join(base, "offers.d")
	os.Mkdir(addonOfferDir, 0o755)
	t.Cleanup(func() {
		addonOfferBasesOverride, addonOfferRootUID, addonOfferDir = nil, 0, old
		addonOffers.Lock()
		addonOffers.list, addonOffers.at = nil, time.Time{}
		addonOffers.Unlock()
	})
	return base
}

// writeOffer creates <base>/<id>/wrm-addon/addon.json, <base>/<id>/bin/app and the offer file.
func writeOffer(t *testing.T, base, id, version, offerVersion string, port int) (dir, exe string) {
	t.Helper()
	dir = filepath.Join(base, id, "wrm-addon")
	exe = filepath.Join(base, id, "bin", "app")
	os.MkdirAll(dir, 0o755)
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.Chmod(filepath.Join(base, id), 0o755)
	manifest := fmt.Sprintf(`{"apiVersion":2,"id":%q,"name":"Demo local app","version":%q,"capabilities":["app.proxy"],"distribution":"private",
		"app":{"port":%d,"path":"/","identity":true,"healthPath":"/health"},"ui":{"title":"Demo local app"}}`, id, version, port)
	if err := os.WriteFile(filepath.Join(dir, "addon.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	offer := fmt.Sprintf(`{"Path":%q,"Version":%q,"Name":"Demo local app","Exe":%q,"Target":"local","Instance":"shared"}`, dir+"/", offerVersion, exe)
	if err := os.WriteFile(filepath.Join(addonOfferDir, id+".json"), []byte(offer), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, exe
}

func offerByID(t *testing.T, id string) addonOffer {
	t.Helper()
	for _, o := range addonOffersRefresh() {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("offer %s not found", id)
	return addonOffer{}
}

func TestAddonLocalPortDenylist(t *testing.T) {
	t.Cleanup(func() { setSetting("addon_app_ports", "18780-18879") })
	setSetting("addon_app_ports", "18780-18879")
	for _, p := range []int{22, 1023, wrmOwnPort(), 18800, settingInt("turn_port"), 4822} {
		if addonLocalPortRefused(p) == nil {
			t.Errorf("port %d was allowed", p)
		}
	}
	if err := addonLocalPortRefused(28760); err != nil {
		t.Errorf("port 28760 refused: %v", err)
	}
}

func TestAddonOfferChecks(t *testing.T) {
	base := localOfferSetup(t)
	dir, exe := writeOffer(t, base, "demo.local", "1.0.0", "1.0.0", 28761)
	if o := offerByID(t, "demo.local"); o.Code != "" || o.Port != 28761 || o.Exe != exe || !strings.HasPrefix(o.Hash, "sha256:") {
		t.Fatalf("valid offer refused: %+v", o)
	}
	h1 := offerByID(t, "demo.local").Hash
	if h2 := offerByID(t, "demo.local").Hash; h1 != h2 {
		t.Fatalf("the files hash is not stable: %s %s", h1, h2)
	}
	cases := []struct {
		name, code string
		bad, undo  func()
	}{
		{"folder writable", "writable", func() { os.Chmod(dir, 0o777) }, func() { os.Chmod(dir, 0o755) }},
		{"file writable", "files", func() { os.Chmod(filepath.Join(dir, "addon.json"), 0o666) }, func() { os.Chmod(filepath.Join(dir, "addon.json"), 0o644) }},
		{"ancestor writable", "writable", func() { os.Chmod(filepath.Dir(dir), 0o777) }, func() { os.Chmod(filepath.Dir(dir), 0o755) }},
		{"exe writable", "writable", func() { os.Chmod(exe, 0o777) }, func() { os.Chmod(exe, 0o755) }},
		{"link inside", "files", func() { os.Symlink("/etc/passwd", filepath.Join(dir, "x.txt")) }, func() { os.Remove(filepath.Join(dir, "x.txt")) }},
		{"offer file writable", "store", func() { os.Chmod(filepath.Join(addonOfferDir, "demo.local.json"), 0o666) },
			func() { os.Chmod(filepath.Join(addonOfferDir, "demo.local.json"), 0o644) }},
		{"local target off", "local_off", func() { setSetting("addon_app_local", "off") }, func() { setSetting("addon_app_local", "admins") }},
	}
	for _, c := range cases {
		c.bad()
		o := offerByID(t, "demo.local")
		c.undo()
		if o.Code != c.code {
			t.Errorf("%s: code %q (%s), want %q", c.name, o.Code, o.Error, c.code)
		}
	}
	writeOffer(t, base, "demo.local", "1.0.0", "1.0.1", 28761)
	if o := offerByID(t, "demo.local"); o.Code != "version" {
		t.Errorf("version mismatch: %q %s", o.Code, o.Error)
	}
	os.WriteFile(filepath.Join(addonOfferDir, "demo.out.json"), []byte(`{"Path":"/etc","Version":"1","Exe":"/bin/sh","Target":"local"}`), 0o644)
	if o := offerByID(t, "demo.out"); o.Code != "outside" {
		t.Errorf("outside the base: %q %s", o.Code, o.Error)
	}
	// A link on the way to the folder.
	os.Symlink(filepath.Join(base, "demo.local"), filepath.Join(base, "demo.link"))
	os.WriteFile(filepath.Join(addonOfferDir, "demo.link.json"), []byte(fmt.Sprintf(`{"Path":%q,"Version":"1.0.0","Exe":%q,"Target":"local"}`,
		filepath.Join(base, "demo.link", "wrm-addon"), exe)), 0o644)
	if o := offerByID(t, "demo.link"); o.Code != "writable" && o.Code != "link" {
		t.Errorf("link on the path: %q %s", o.Code, o.Error)
	}
}

func TestAddonLocalDialOwnerCheck(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "local-dial-admin", true)
	localOfferSetup(t)
	var hits atomic.Int32
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var e error
		c.Control(func(fd uintptr) { e = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, 0xf /* SO_REUSEPORT */, 1) })
		return e
	}}
	ln, err := lc.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write([]byte("ok")) })}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })

	if r := addonPost(admin, "/api/addons/install", addonAppZip(t, "demo.localdial", port, "")); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/demo.localdial/enable", "")
	in := addonReq(admin, "POST", "/api/addons/demo.localdial/instances", `{"name":"Local","shared":true}`)
	iid := int(in.Body["id"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	self, _ := os.Readlink("/proc/self/exe")
	addonOffers.Lock()
	addonOffers.list, addonOffers.at = []addonOffer{{ID: "demo.localdial", Exe: self, Port: port}}, time.Now()
	addonOffers.Unlock()
	conf := addonAppLoadConf(iid)
	conf.Local, conf.Exe, conf.Offer, conf.LocalPort = true, self, "demo.localdial", port
	addonAppSaveConf(iid, conf)
	rt := addonAppRT(iid)
	dial := func(c addonAppConf) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn, err := rt.dial(ctx, c, port)
		if err == nil {
			conn.Close()
		}
		return err
	}
	if err := dial(conf); err != nil {
		t.Fatalf("dial to the offered program: %v", err)
	}
	got := addonAppLoadConf(iid)
	if got.Owner != strconv.Itoa(os.Getuid()) || got.OwnerName == "" {
		t.Fatalf("owner not recorded: %+v", got)
	}
	if !rt.transportUp(got) {
		t.Fatal("a local instance with its offer present is not up")
	}
	bad := got
	bad.Exe = "/bin/sh"
	addonAppSaveConf(iid, bad)
	if err := dial(bad); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Fatalf("another program accepted: %v", err)
	}
	addonAppSaveConf(iid, got)
	other := got
	other.Owner = "99999"
	addonAppSaveConf(iid, other)
	if err := dial(other); err == nil || !strings.Contains(err.Error(), "another user") {
		t.Fatalf("another user's program accepted: %v", err)
	}
	addonAppSaveConf(iid, got)
	moved := got
	moved.LocalPort = port + 1
	if err := dial(moved); err == nil || !strings.Contains(err.Error(), "app.port") {
		t.Fatalf("a changed app.port was dialed: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("the app received %d requests from dials that only connect", hits.Load())
	}
	// A second listener of another program on the same port (SO_REUSEPORT).
	if py, err := exec.LookPath("python3"); err == nil {
		cmd := exec.Command(py, "-c", fmt.Sprintf(`import socket,time
s=socket.socket(); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1); s.bind(("127.0.0.1",%d)); s.listen(5); print("up", flush=True); time.sleep(30)`, port))
		out, _ := cmd.StdoutPipe()
		if cmd.Start() == nil {
			buf := make([]byte, 3)
			out.Read(buf)
			err := dial(got)
			cmd.Process.Kill()
			cmd.Wait()
			if err == nil || !strings.Contains(err.Error(), "another program") {
				t.Fatalf("a second listener of another program was accepted: %v", err)
			}
		}
	}
	// The offer disappears: the instance is offline and nothing is dialed.
	addonOffers.Lock()
	addonOffers.list = nil
	addonOffers.Unlock()
	if rt.transportUp(got) {
		t.Fatal("a local instance without its offer is up")
	}
	if err := dial(got); err == nil {
		t.Fatal("dialed without the offer")
	}
}

func TestAddonOfferAccept(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "offer-admin", true)
	viewer := newTestUser(t, srv, "offer-viewer", false)
	base := localOfferSetup(t)
	t.Cleanup(func() {
		setSetting("addon_app_ports", "18780-18879")
		setSetting("addon_app_domain", "")
		setSetting("addon_local_offers", "ask")
		setSetting("addon_app_local", "admins")
	})
	writeOffer(t, base, "demo.offer", "1.0.0", "1.0.0", 28762)

	if r := addonReq(viewer, "GET", "/api/addons/offers", ""); r.Code != 403 {
		t.Fatalf("a non-admin listed offers: %d", r.Code)
	}
	if r := addonReq(viewer, "POST", "/api/addons/offers/demo.offer/accept", `{}`); r.Code != 403 {
		t.Fatalf("a non-admin accepted an offer: %d", r.Code)
	}
	l := addonReq(admin, "GET", "/api/addons/offers?refresh=1", "")
	offers, _ := l.Body["offers"].([]interface{})
	if l.Code != 200 || len(offers) != 1 {
		t.Fatalf("offers: %d %s", l.Code, l.Raw)
	}
	o := offers[0].(map[string]interface{})
	if o["state"] != "new" || o["needs_click"] != true {
		t.Fatalf("offer state: %v", o)
	}
	accept := func(version, hash string) addonResp {
		return addonReq(admin, "POST", "/api/addons/offers/demo.offer/accept", fmt.Sprintf(`{"version":%q,"hash":%q,"instance_name":"Ovo računalo"}`, version, hash))
	}
	// No app origin: refused, nothing installed.
	setSetting("addon_app_ports", "")
	setSetting("addon_app_domain", "")
	if r := accept("1.0.0", o["hash"].(string)); r.Code != 409 || !strings.Contains(r.Raw, "App ports") {
		t.Fatalf("accepted without an app origin: %d %s", r.Code, r.Raw)
	}
	if _, ok := addonGetRef(addonRef{ID: "demo.offer"}); ok {
		t.Fatal("installed without an app origin")
	}
	setSetting("addon_app_ports", "41700-41720")
	if r := accept("1.0.0", "sha256:00"); r.Code != 409 || r.Body["code"] != "E_OFFER_CHANGED" || r.Body["offer"] == nil {
		t.Fatalf("a stale sheet was accepted: %d %s", r.Code, r.Raw)
	}
	if _, ok := addonGetRef(addonRef{ID: "demo.offer"}); ok {
		t.Fatal("installed from a stale sheet")
	}
	setSetting("addon_app_local", "off")
	if r := accept("1.0.0", o["hash"].(string)); r.Code != 409 {
		t.Fatalf("accepted with addon_app_local=off: %d %s", r.Code, r.Raw)
	}
	setSetting("addon_app_local", "admins")
	r := accept("1.0.0", o["hash"].(string))
	if r.Code != 200 {
		t.Fatalf("accept: %d %s", r.Code, r.Raw)
	}
	iid := int(r.Body["instance"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	rec, ok := addonGetRef(addonRef{ID: "demo.offer"})
	if !ok || !rec.Enabled || !addonFromOffer(rec) {
		t.Fatalf("addon after accept: %+v", rec)
	}
	conf := addonAppLoadConf(iid)
	if !conf.Local || conf.LocalPort != 28762 || conf.Offer != "demo.offer" || conf.ServersOwner == 0 || !conf.Configured() {
		t.Fatalf("instance after accept: %+v", conf)
	}
	key := addonAppKey(iid)
	if key == "" {
		t.Fatal("no instance key")
	}
	if a := addonReq(admin, "GET", fmt.Sprintf("/api/addons/demo.offer/instances/%d/app", iid), ""); a.Body["local"] != true || a.Body["local_allowed"] != true {
		t.Fatalf("instance view: %s", a.Raw)
	}
	if a := addonReq(viewer, "GET", fmt.Sprintf("/api/addons/demo.offer/instances/%d/app", iid), ""); a.Body["local_allowed"] == true {
		t.Fatalf("a viewer may pick the local target: %s", a.Raw)
	}

	// Home level: an update with the same permissions is applied without a click and keeps
	// the instance and its key.
	writeOffer(t, base, "demo.offer", "1.0.1", "1.0.1", 28762)
	addonOffersTick()
	rec, _ = addonGetRef(addonRef{ID: "demo.offer"})
	if rec.Version != "1.0.1" || !rec.Enabled || addonAppKey(iid) != key || addonLocalInstance("demo.offer") != iid {
		t.Fatalf("update from the offer: version %s enabled %v", rec.Version, rec.Enabled)
	}
	// An update that changes app.port waits for a click.
	writeOffer(t, base, "demo.offer", "1.0.2", "1.0.2", 28763)
	addonOffersTick()
	if rec, _ = addonGetRef(addonRef{ID: "demo.offer"}); rec.Version != "1.0.1" {
		t.Fatalf("a port change was applied without a click: %s", rec.Version)
	}
	// Uninstalled: the addon stays, shown as removed, and the instance is offline.
	os.Remove(filepath.Join(addonOfferDir, "demo.offer.json"))
	addonOffersRefresh()
	found := false
	for _, v := range addonOfferViews() {
		if v.ID == "demo.offer" && v.State == "removed" {
			found = true
		}
	}
	if !found {
		t.Fatal("removed offer not listed")
	}
	if _, ok := addonGetRef(addonRef{ID: "demo.offer"}); !ok {
		t.Fatal("the addon was deleted with its offer")
	}
	if addonAppRT(iid).transportUp(addonAppLoadConf(iid)) {
		t.Fatal("the instance is up without its offer")
	}

	// auto: a new offer is added without a click.
	setSetting("addon_local_offers", "auto")
	writeOffer(t, base, "demo.auto", "2.0.0", "2.0.0", 28764)
	addonOffersTick()
	if rec, ok := addonGetRef(addonRef{ID: "demo.auto"}); !ok || !rec.Enabled || addonLocalInstance("demo.auto") == 0 {
		t.Fatalf("auto did not add the offer: %v %+v", ok, rec)
	}
	addonAppStop(addonLocalInstance("demo.auto"), "")
	// One that was removed stays away until somebody accepts it.
	if _, _, err := addonRemoveCore(1, "demo.auto"); err != nil {
		t.Fatal(err)
	}
	addonOffersTick()
	if _, ok := addonGetRef(addonRef{ID: "demo.auto"}); ok {
		t.Error("a removed addon came back by itself")
	}
	for _, o := range addonOffersCached() {
		if o.ID == "demo.auto" {
			if _, e := addonOfferAccept(nil, addonFirstAdmin(), o.ID, o.Version, o.Hash, ""); e != nil {
				t.Error(e.err)
			}
		}
	}
	if _, ok := addonGetRef(addonRef{ID: "demo.auto"}); !ok || addonBlocked(addonRef{ID: "demo.auto"}) {
		t.Error("the removed addon cannot be accepted again")
	}
	addonAppStop(addonLocalInstance("demo.auto"), "")
}

func TestWRMLocalURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:8080":   "http://localhost:8080/",
		":8443":            "http://localhost:8443/",
		"0.0.0.0:9000":     "http://localhost:9000/",
		"[::1]:8080":       "http://localhost:8080/",
		"192.168.1.5:8080": "",
	}
	for addr, want := range cases {
		if got := wrmLocalURL(addr, false); got != want {
			t.Errorf("%s: %q want %q", addr, got, want)
		}
	}
	if got := wrmLocalURL("127.0.0.1:8443", true); got != "https://localhost:8443/" {
		t.Errorf("tls: %q", got)
	}
}
