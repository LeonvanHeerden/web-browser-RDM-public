package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func f632HTTPAddon(t *testing.T, version, origin, paths, methods string) []byte {
	return addonZip(t, map[string]string{"panel.html": addonV2Panel, "addon.json": fmt.Sprintf(
		`{"apiVersion":2,"id":"demo.grant","name":"G","version":%q,"capabilities":["ui.panel","http"],"ui":{"panel":"panel.html"},"http":{"origins":[%q],"paths":[%s],"methods":[%s]}}`,
		version, origin, paths, methods)})
}

// The owner of a personal addon enables an update alone. What an administrator approved for the
// private network must not grow that way.
func TestV14632NetworkApprovalCoversWhatWasSeen(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-g-admin", true)
	alice := newTestUser(t, srv, "f632-g-alice", false)
	var got []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		w.Write([]byte("done"))
	}))
	defer up.Close()
	install := func(version, paths, methods string) {
		t.Helper()
		if r := addonPost(alice, "/api/addons/install", f632HTTPAddon(t, version, up.URL, paths, methods)); r.Code != 200 {
			t.Fatalf("install %s: %d %s", version, r.Code, r.Raw)
		}
		if r := addonReq(alice, "POST", "/api/addons/~demo.grant/enable", `{}`); r.Code != 200 {
			t.Fatalf("enable %s: %d %s", version, r.Code, r.Raw)
		}
	}
	theirs := fmt.Sprintf("/api/addons/users/%d/demo.grant", alice.userID)
	approve := func(checksum string) addonResp {
		return addonReq(admin, "POST", theirs+"/http", fmt.Sprintf(`{"private":[%q],"checksum":%q}`, up.URL, checksum))
	}
	ask := func(iid int, method, path string) addonResp {
		return addonProxy(alice, "~demo.grant", iid, map[string]interface{}{"method": method, "url": up.URL + path})
	}
	installed := func() addonRecord {
		rec, _ := addonGetRef(addonRef{Owner: alice.userID, ID: "demo.grant"})
		return rec
	}

	install("1.0.0", `"/api/status"`, `"GET"`)
	seen := installed().Checksum
	iid := int(addonReq(alice, "POST", "/api/addons/~demo.grant/instances", `{"name":"m"}`).Body["id"].(float64))
	if r := approve(seen); r.Code != 200 {
		t.Fatalf("approve: %d %s", r.Code, r.Raw)
	}
	if r := ask(iid, "GET", "/api/status"); r.Code != 200 {
		t.Fatalf("approved request: %d %s", r.Code, r.Raw)
	}
	// An update that asks for nothing more keeps the approval.
	install("1.0.1", `"/api/status"`, `"GET"`)
	if r := ask(iid, "GET", "/api/status"); r.Code != 200 || installed().HTTPWaiting {
		t.Fatalf("after a plain update: %d %s", r.Code, r.Raw)
	}
	got = nil
	install("1.1.0", `"/*"`, `"GET","DELETE"`)
	for _, x := range [][2]string{{"DELETE", "/admin/users/1"}, {"GET", "/admin"}, {"GET", "/api/status"}} {
		if r := ask(iid, x[0], x[1]); r.Body["code"] != "E_HTTP_UNAPPROVED" {
			t.Errorf("%s %s with the wider version: %d %s", x[0], x[1], r.Code, r.Raw)
		}
	}
	if len(got) > 0 || !installed().HTTPWaiting || len(installed().HTTPGrants) > 0 {
		t.Errorf("the owner widened the approval: %q, waiting %v, grants %+v", got, installed().HTTPWaiting, installed().HTTPGrants)
	}
	// The administrator still looks at the sheet of 1.0.0.
	if r := approve(seen); r.Code != 409 || r.Body["code"] != "E_CHANGED" {
		t.Errorf("approval of a version that is not installed: %d %s", r.Code, r.Raw)
	}
	if r := approve(installed().Checksum); r.Code != 200 {
		t.Fatalf("approve 1.1.0: %d %s", r.Code, r.Raw)
	}
	if r := ask(iid, "DELETE", "/admin/users/1"); r.Code != 200 {
		t.Errorf("after the approval: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(alice, "POST", "/api/addons/~demo.grant/enable", fmt.Sprintf(`{"checksum":%q}`, seen)); r.Code != 409 {
		t.Errorf("enabled a sheet that is not the installed one: %d %s", r.Code, r.Raw)
	}
}

// Approvals of an older WRM do not say what they cover.
func TestV14632OldNetworkApprovals(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-o-admin", true)
	alice := newTestUser(t, srv, "f632-o-alice", false)
	addon := f632HTTPAddon(t, "1.0.0", "https://example.com", `"/a"`, `"GET"`)
	old := func(owner int, approvedAt string) {
		t.Helper()
		for _, q := range []string{`DELETE FROM addon_http_grants WHERE addon_id='demo.grant' AND addon_owner=?`,
			`INSERT INTO addon_http_grants (addon_owner, addon_id, origin, private, approved_by, approved_at) VALUES (?, 'demo.grant', 'https://example.com', 1, 'x', '` + approvedAt + `')`} {
			if _, err := db.Exec(q, owner); err != nil {
				t.Fatal(err)
			}
		}
		addonHTTPFillScopes()
	}
	granted := func(owner int) bool {
		rec, ok := addonGetRef(addonRef{Owner: owner, ID: "demo.grant"})
		if !ok {
			t.Fatal("not installed")
		}
		return len(rec.HTTPGrants) == 1 && !rec.HTTPWaiting
	}
	if r := addonPost(alice, "/api/addons/install", addon); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	if old(alice.userID, "2099-01-01T00:00:00Z"); !granted(alice.userID) {
		t.Error("the approval of the installed version was lost")
	}
	if old(alice.userID, "2001-01-01T00:00:00Z"); granted(alice.userID) {
		t.Error("the approval of an earlier version of a personal addon still counts")
	}
	if r := addonPost(admin, "/api/addons/install", addon); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	defer addonRemoveCore(admin.userID, "demo.grant")
	addonReq(admin, "POST", "/api/addons/demo.grant/enable", `{}`)
	if old(0, "2001-01-01T00:00:00Z"); !granted(0) {
		t.Error("an organisation addon that an administrator enabled lost its approval")
	}
}

func TestV14632AdministratorDisablesAPersonalAddon(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-b-admin", true)
	alice := newTestUser(t, srv, "f632-b-alice", false)
	theirs := fmt.Sprintf("/api/addons/users/%d/demo.block", alice.userID)
	zipped := addonV2Zip(t, "demo.block", "1.0.0", "")
	step := func(u *testClient, method, path, body string, want int) addonResp {
		t.Helper()
		r := addonReq(u, method, path, body)
		if r.Code != want {
			t.Fatalf("%s %s: %d %s, expected %d", method, path, r.Code, r.Raw, want)
		}
		return r
	}
	addonPost(alice, "/api/addons/install", zipped)
	step(alice, "POST", "/api/addons/~demo.block/enable", "", 200)
	step(alice, "POST", "/api/addons/~demo.block/disable", "", 200)
	step(alice, "POST", "/api/addons/~demo.block/enable", "", 200) // their own switch
	step(admin, "POST", theirs+"/disable", "", 200)
	if r := step(alice, "POST", "/api/addons/~demo.block/enable", "", 403); r.Body["code"] != "E_BLOCKED" {
		t.Errorf("answer: %s", r.Raw)
	}
	step(alice, "DELETE", "/api/addons/~demo.block", "", 200)
	addonPost(alice, "/api/addons/install", zipped)
	step(alice, "POST", "/api/addons/~demo.block/enable", "", 403)
	if rec, _ := addonGetRef(addonRef{Owner: alice.userID, ID: "demo.block"}); !rec.Blocked || rec.Enabled {
		t.Errorf("record: blocked %v, enabled %v", rec.Blocked, rec.Enabled)
	}
	step(alice, "POST", theirs+"/allow", "", 403)
	step(admin, "POST", theirs+"/allow", "", 200)
	step(alice, "POST", "/api/addons/~demo.block/enable", "", 200)
}

func TestV14632PersonalAddonLimits(t *testing.T) {
	srv := newTestServer(t)
	alice := newTestUser(t, srv, "f632-l-alice", false)
	defer setSetting("addon_personal_max", getSetting("addon_personal_max"))
	defer setSetting("addon_personal_mb", getSetting("addon_personal_mb"))
	setSetting("addon_personal_max", "3")
	setSetting("addon_personal_mb", "10")
	addon := func(id string, mb int) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("addon.json")
		fmt.Fprintf(w, `{"apiVersion":2,"id":%q,"name":"F","version":"1","capabilities":["ui.panel"],"ui":{"panel":"p.html"}}`, id)
		w, _ = zw.Create("p.html")
		w.Write([]byte("<p>x</p>"))
		for i := range mb {
			w, _ = zw.Create(fmt.Sprintf("f%d.bin", i))
			w.Write(make([]byte, 1<<20))
		}
		zw.Close()
		return buf.Bytes()
	}
	for _, x := range []struct {
		id   string
		mb   int
		code int
	}{
		{"demo.one", 6, 200},
		{"demo.two", 5, 409}, // more space than allowed
		{"demo.two", 2, 200},
		{"demo.one", 7, 200}, // an update counts instead of the version before it
		{"demo.one", 9, 409},
		{"demo.three", 0, 200},
		{"demo.four", 0, 409}, // more addons than allowed
		{"demo.three", 0, 200},
	} {
		if r := addonPost(alice, "/api/addons/install", addon(x.id, x.mb)); r.Code != x.code || x.code == 409 && r.Body["code"] != "E_LIMIT_PERSONAL" {
			t.Errorf("%s with %d MB: %d %s, expected %d", x.id, x.mb, r.Code, r.Raw, x.code)
		}
	}
}

func TestV14632DeletedAccountTakesItsAddonsAlong(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-d-admin", true)
	alice := newTestUser(t, srv, "f632-d-alice", false)
	addonPost(alice, "/api/addons/install", addonHTTPZip(t, "demo.gone", "1.0.0", `"https://example.com"`))
	addonReq(alice, "POST", "/api/addons/~demo.gone/enable", `{}`)
	iid := int(addonReq(alice, "POST", "/api/addons/~demo.gone/instances", `{"name":"m"}`).Body["id"].(float64))
	if r := addonReq(alice, "PUT", fmt.Sprintf("/api/addons/~demo.gone/instances/%d/secrets/token", iid), `{"value":"hunter2x"}`); r.Code != 200 {
		t.Fatalf("secret: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", fmt.Sprintf("/api/addons/users/%d/demo.gone/http", alice.userID), `{}`)
	addonReq(admin, "POST", fmt.Sprintf("/api/addons/users/%d/demo.gone/disable", alice.userID), ``)
	dir := addonRefDir(addonRef{Owner: alice.userID, ID: "demo.gone"})
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if err := deleteUserCompletely(alice.userID); err != nil {
		t.Fatal(err)
	}
	for q, arg := range map[string]int{
		`SELECT COUNT(*) FROM addons_personal WHERE owner_id=?`:      alice.userID,
		`SELECT COUNT(*) FROM addon_instances WHERE owner_id=?`:      alice.userID,
		`SELECT COUNT(*) FROM addon_http_grants WHERE addon_owner=?`: alice.userID,
		`SELECT COUNT(*) FROM addon_blocks WHERE addon_owner=?`:      alice.userID,
		`SELECT COUNT(*) FROM addon_secrets WHERE instance_id=?`:     iid,
	} {
		var n int
		if err := db.QueryRow(q, arg).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d left (%v)", q, n, err)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the files are still there: %v", err)
	}
}

func TestV14632AddonWritesThatFail(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-w-admin", true)
	addonPost(admin, "/api/addons/install", addonHTTPZip(t, "demo.keeps", "1.0.0", `"https://example.com"`))
	defer addonRemoveCore(admin.userID, "demo.keeps")
	addonReq(admin, "POST", "/api/addons/demo.keeps/enable", `{}`)
	trigger := func(when string) func() {
		if _, err := db.Exec(`CREATE TRIGGER f632_no ` + when + ` BEGIN SELECT RAISE(ABORT,'disk full'); END`); err != nil {
			t.Skip("needs SQLite: ", err)
		}
		return func() { db.Exec(`DROP TRIGGER f632_no`) }
	}
	audited := func() int {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action IN ('addon.http_revoked','addon.http_approved')`).Scan(&n)
		return n
	}
	before := audited()
	drop := trigger(`BEFORE DELETE ON addon_http_grants`)
	if r := addonReq(admin, "DELETE", "/api/addons/demo.keeps/http", ""); r.Code != 503 {
		t.Errorf("withdrawn although it was not stored: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", "/api/addons/demo.keeps/http", `{}`); r.Code != 503 {
		t.Errorf("approved although it was not stored: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "DELETE", "/api/addons/demo.keeps", ""); r.Code != 503 {
		t.Errorf("removed although its approval stays: %d %s", r.Code, r.Raw)
	}
	drop()
	if n := audited(); n != before {
		t.Errorf("%d audit entries for changes that did not happen", n-before)
	}

	addonPost(admin, "/api/addons/install", addonV2Zip(t, "demo.values", "1.0.0", ""))
	defer addonRemoveCore(admin.userID, "demo.values")
	addonReq(admin, "POST", "/api/addons/demo.values/enable", ``)
	iid := int(addonReq(admin, "POST", "/api/addons/demo.values/instances", `{"name":"m"}`).Body["id"].(float64))
	base := fmt.Sprintf("/api/addons/demo.values/instances/%d", iid)
	addonReq(admin, "PUT", base+"/store/a", `"old"`)
	drop = trigger(`BEFORE INSERT ON addon_store WHEN NEW.key='b'`)
	r := addonReq(admin, "POST", base+"/import", `{"format":"wrm-addon-config","addon":"demo.values","values":{"b":"new"}}`)
	drop()
	if r.Code != 503 {
		t.Errorf("import that was not stored: %d %s", r.Code, r.Raw)
	}
	if g := addonReq(admin, "GET", base+"/store", ""); !strings.Contains(g.Raw, `"old"`) {
		t.Errorf("the values before the import are gone: %s", g.Raw)
	}
}

func TestV14632AddonArchivesAndVersions(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "f632-z-admin", true)
	defer addonRemoveCore(admin.userID, "demo.folder")
	r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{
		"Demo-Panel-1.0/addon.json": addonDemoManifest("demo.folder"), "Demo-Panel-1.0/panel.html": "<p>x</p>", "Demo-Panel-1.0/theme.css": ":root{}"}))
	if r.Code != 200 {
		t.Errorf("an archive with a folder in capitals: %d %s", r.Code, r.Raw)
	} else if _, err := os.Stat(addonDir("demo.folder") + "/panel.html"); err != nil {
		t.Error(err)
	}
	order := []string{"0.9", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-beta.2", "1.0.0-beta.10", "1.0.0-rc.1", "1.0.0", "1.9.3", "v1.10.0", "2.0.0-1", "2.0.0-x", "2.0.0"}
	for i, a := range order {
		for j, b := range order {
			if addonVersionLess(a, b) != (i < j) {
				t.Errorf("%s < %s: %v", a, b, i >= j)
			}
		}
	}
	if addonVersionLess("1.0.0+a", "1.0.0+b") || addonVersionLess("1.0.0+b", "1.0.0+a") {
		t.Error("build numbers count")
	}
}
