package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Several nodes: files and memory of one node that people meet at another one (review of v14.57.0).

// reviewNodes is one process that plays several nodes: one database, a disk of its own for each.
type reviewNodes struct {
	t    *testing.T
	c    *clusterState
	root string
}

func newReviewNodes(t *testing.T) *reviewNodes {
	n := &reviewNodes{t: t, root: t.TempDir(), c: loopNode(t, "node-1", true, "node-2")}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM cluster_homes`)
		db.Exec(`DELETE FROM cluster_files`)
		db.Exec(`DELETE FROM cluster_drafts`)
	})
	n.at("node-1")
	return n
}

// at makes this process the given node. node-1 is the leader.
func (n *reviewNodes) at(name string, users ...*testClient) {
	n.t.Helper()
	n.t.Setenv("DB_PATH", filepath.Join(n.root, name, "wrm.db"))
	if err := os.MkdirAll(filepath.Join(n.root, name), 0o700); err != nil {
		n.t.Fatal(err)
	}
	n.c.name, n.c.homes.self, n.c.boot = name, name, "boot-of-"+name
	n.c.setLeader(name == "node-1")
	for _, u := range users {
		loopHome(n.t, u.userID, name)
	}
	n.c.homes.forgetAll()
	addonReady.Clear()
}

func (n *reviewNodes) runs(name string, up bool) {
	if !up {
		loopStart(n.c, name, nil)
		return
	}
	loopStart(n.c, name, &clusterNode{Name: name, Boot: "boot-of-" + name, Version: AppVersion, Address: "127.0.0.1:1"})
}

// mediumImport sends a ZIP the way the Medium page does.
func (c *testClient) mediumImport(kind string, files map[string]string) (code int, answer string) {
	c.t.Helper()
	var body bytes.Buffer
	mp := multipart.NewWriter(&body)
	part, err := mp.CreateFormFile("file", kind+".zip")
	if err != nil {
		c.t.Fatal(err)
	}
	part.Write(mediumTestZip(c.t, files))
	mp.Close()
	resp := c.do("POST", "/api/git/medium/"+kind+"?confirm=1", &body, mp.FormDataContentType())
	defer resp.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(resp.Body)
	return resp.StatusCode, b.String()
}

func reviewDeployConfig(path string) map[string]string {
	return map[string]string{"servers.yaml": mdServersYAML, "environments.yaml": mdEnvsYAML,
		"projects/demo-api.yaml": "name: demo-api\nrepo: git@git.example.com:team/demo-api.git\ntargets:\n  dev: app-01:" + path + "\n"}
}

// projectPath reads the deploy-config in use: the path of its only destination, or the error.
func (c *testClient) projectPath() string {
	c.t.Helper()
	var out struct {
		OK     bool   `json:"ok"`
		Error  string `json:"error"`
		Config struct {
			Projects []struct {
				Targets []struct {
					Destinations []struct {
						Path string `json:"path"`
					} `json:"destinations"`
				} `json:"targets"`
			} `json:"projects"`
		} `json:"config"`
	}
	if code := c.jsonDo("GET", "/api/git/medium/native/config", nil, &out); code != 200 {
		c.t.Fatalf("read the deploy-config: %d", code)
	}
	if !out.OK {
		return "error: " + out.Error
	}
	return out.Config.Projects[0].Targets[0].Destinations[0].Path
}

// A user imports deploy-config at one node, then a newer one at another. The old copy on the disk
// of the first node must not come back.
func TestV1457ReviewMediumKeepsTheNewestConfig(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "review-medium", true)
	n := newReviewNodes(t)
	status := func() (s mediumStatus) {
		t.Helper()
		if code := u.jsonDo("GET", "/api/git/medium", nil, &s); code != 200 {
			t.Fatalf("status: %d", code)
		}
		return s
	}
	n.at("node-1", u)
	if code, answer := u.mediumImport("ssh", map[string]string{"config": "Host old\n", "id_demo": "old key"}); code != 202 {
		t.Fatalf("import the SSH profile: %d %s", code, answer)
	}
	if code, answer := u.mediumImport("config", reviewDeployConfig("/srv/www/v1")); code != 202 {
		t.Fatalf("import v1: %d %s", code, answer)
	}
	if got := u.projectPath(); got != "/srv/www/v1" {
		t.Fatalf("v1 at node-1: %q", got)
	}

	// node-1 stops a moment later. Nothing but the import itself has written down where the files are.
	n.runs("node-1", false)
	n.at("node-2", u)
	if s := status(); s.Config || s.PendingConfig || s.FilesNode != "node-1" || s.FilesNodeRuns || s.FilesMinutes != 30 {
		t.Errorf("node-2 does not say where the files are: %+v", s)
	}
	if got := u.projectPath(); !strings.Contains(got, "node-1, which does not run now") {
		t.Errorf("the preview at node-2: %q", got)
	}

	// One setting, or an SSH profile, does not replace a whole configuration.
	if code := u.jsonDo("POST", "/api/git/medium/settings", map[string]string{"DEPLOY_TIMEOUT": "120"}, nil); code != 409 {
		t.Errorf("save a setting while the files are at node-1: %d", code)
	}
	if code, answer := u.mediumImport("ssh", map[string]string{"config": "Host new\n"}); code != 409 || !strings.Contains(answer, "node-1") {
		t.Errorf("import an SSH profile while the files are at node-1: %d %s", code, answer)
	}
	if code := u.jsonDo("POST", "/api/git/medium/start", nil, nil); code != 409 {
		t.Errorf("start while the files are at node-1: %d", code)
	}
	noteVault(u.userID) // the vault is unlocked here: that says nothing about Medium
	usersWithFiles()
	if s := status(); s.FilesNode != "node-1" {
		t.Errorf("the hint is gone although node-2 has no deploy-config: %+v", s)
	}

	// "What you import here meanwhile replaces them."
	if code, answer := u.mediumImport("config", reviewDeployConfig("/srv/www/v2")); code != 202 {
		t.Fatalf("import v2: %d %s", code, answer)
	}
	if got := u.projectPath(); got != "/srv/www/v2" || status().FilesNode != "" {
		t.Fatalf("v2 at node-2: %q", got)
	}

	// The other way round: node-2 stops, node-1 still has v1 on its disk.
	n.runs("node-1", true)
	n.runs("node-2", false)
	n.at("node-1", u)
	usersWithFiles() // what the five-minute round does
	n.c.claimUserFiles()
	if got := u.projectPath(); !strings.Contains(got, "node-2") {
		t.Errorf("node-1 goes back to its old deploy-config: %q", got)
	}
	if s := status(); s.Config || s.PendingConfig || s.PendingSSH || s.FilesNode != "node-2" {
		t.Errorf("the status at node-1: %+v", s)
	}
	for _, path := range []string{"/native/config/file?name=servers.yaml", "/native/refs?project=demo-api"} {
		if code := u.jsonDo("GET", "/api/git/medium"+path, nil, nil); code == 200 {
			t.Errorf("%s is served from the old copy", path)
		}
	}
	if env := mediumPreferenceEnv(u.userID); strings.Contains(strings.Join(env, " "), "DEPLOY_TIMEOUT") {
		t.Errorf("old settings are used: %v", env)
	}

	// A new import replaces the old copy as a whole: the old SSH key does not come back with it.
	if code, answer := u.mediumImport("config", reviewDeployConfig("/srv/www/v3")); code != 202 {
		t.Fatalf("import v3: %d %s", code, answer)
	}
	if got := u.projectPath(); got != "/srv/www/v3" || status().PendingSSH {
		t.Errorf("v3 at node-1: %q, old SSH profile %v", got, status().PendingSSH)
	}
	if node, err := userFilesNode(u.userID); err != nil || node != "node-1" {
		t.Errorf("the files are at %q %v", node, err)
	}
}

// The original tool refuses the ZIP that was imported at another node: the one before stays in use,
// where it is.
func TestV1457ReviewMediumRefusedImport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script in place of Python")
	}
	srv := newTestServer(t)
	u := newTestUser(t, srv, "review-refused", true)
	n := newReviewNodes(t)
	t.Setenv("WRM_MEDIUM_RUNTIME", "native")
	n.at("node-1", u)
	if code, answer := u.mediumImport("config", reviewDeployConfig("/srv/www/v1")); code != 202 {
		t.Fatalf("import v1: %d %s", code, answer)
	}
	n.runs("node-1", false)
	n.at("node-2", u)
	tool := func(exit string) { // the runtime of the original tool at node-2; its check of a deploy-config ends like this
		t.Helper()
		for p, text := range map[string]string{mediumVenvPython(): "#!/bin/sh\nexit " + exit + "\n", filepath.Join(mediumToolDir(), "app", "main.py"): "# demo"} {
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	tool("1")
	if code, answer := u.mediumImport("config", reviewDeployConfig("/srv/www/v2")); code != 400 || !strings.Contains(answer, "rejected") {
		t.Fatalf("a refused import: %d %s", code, answer)
	}
	if node, _ := userFilesNode(u.userID); node != "node-1" {
		t.Errorf("after the refused import the files are at %q, want node-1", node)
	}
	tool("0")
	if code, answer := u.mediumImport("config", reviewDeployConfig("/srv/www/v3")); code != 200 {
		t.Fatalf("an accepted import: %d %s", code, answer)
	}
	tool("1") // from now on v3 is the one before
	if code, _ := u.mediumImport("config", reviewDeployConfig("/srv/www/v4")); code != 400 {
		t.Fatalf("a refused import: %d", code)
	}
	if got := u.projectPath(); got != "/srv/www/v3" {
		t.Errorf("after v4 was refused: %q, want v3", got)
	}
}

// "Your work returns to it when you have had nothing open in WRM for 30 minutes", also when work in
// the background asks for the home of the user all the time.
func TestV1457ReviewUserReturnsToTheMediumFiles(t *testing.T) {
	newTestServer(t)
	n := newReviewNodes(t)
	uid := 0
	for id := 57001; uid == 0; id++ { // a user whom the leader would leave at node-2
		if n.c.choose(id) == "node-2" {
			uid = id
		}
	}
	polExec(t, `INSERT INTO cluster_files (user_id, node, since) VALUES (?,'node-1',?)`, uid, nowRFC())
	n.at("node-2")
	loopHome(t, uid, "node-2")
	home := func() string { return loopText(t, `SELECT node FROM cluster_homes WHERE user_id=?`, uid) }
	round := func() { // the home was just asked for, and the last request was long ago or not
		n.c.homes.set(uid, "node-2")
		n.c.giveBackHomes()
	}
	n.c.homes.touch(uid)
	if round(); home() != "node-2" {
		t.Error("a user who works here was moved")
	}
	n.c.homes.Lock()
	n.c.homes.seen[uid] = time.Now().Add(-clusterHomeIdle - time.Minute)
	n.c.homes.Unlock()
	n.runs("node-1", false)
	if round(); home() != "node-2" {
		t.Error("the user was moved to a node that does not run")
	}
	n.runs("node-1", true)
	if round(); home() != "node-1" {
		t.Errorf("the user did not return to the files: home %q", home())
	}
	// The vault alone does not hold the user when Medium is elsewhere; without Medium it does.
	n.at("node-2")
	if err := os.MkdirAll(bitwardenDir(uid), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bitwardenDir(uid), "data.json.enc"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	noteVault(uid)
	if usersWithFiles()[uid] || n.c.preferred(uid, "") != "node-1" {
		t.Error("the vault keeps the user away from the Medium files")
	}
	polExec(t, `UPDATE cluster_files SET node='' WHERE user_id=?`, uid)
	if !usersWithFiles()[uid] || n.c.preferred(uid, "") != "node-2" {
		t.Error("the vault does not keep the home")
	}
}

// reviewLive are two nodes with a connection from "here" to "there", each with a disk of its own.
type reviewLive struct {
	*liveNodes
	root string
}

func newReviewLive(t *testing.T) *reviewLive {
	n := &reviewLive{newLiveNodes(t, true), t.TempDir()}
	t.Cleanup(func() { db.Exec(`DELETE FROM cluster_drafts`) })
	n.at("there")
	n.at("here")
	return n
}

// at makes this process the given node.
func (n *reviewLive) at(name string) {
	n.t.Helper()
	if cluster = n.here; name == "there" {
		cluster = n.there
	}
	n.t.Setenv("DB_PATH", filepath.Join(n.root, name, "wrm.db"))
	if err := os.MkdirAll(filepath.Join(n.root, name), 0o700); err != nil {
		n.t.Fatal(err)
	}
	addonReady.Clear()
}

// diskOfThere answers a call with what is on the disk of "there", while this process is "here".
func (n *reviewLive) diskOfThere(call string, answer func(http.ResponseWriter, *http.Request, []byte)) {
	n.on(call, func(w http.ResponseWriter, r *http.Request, in []byte) {
		rec := httptest.NewRecorder()
		was := os.Getenv("DB_PATH")
		os.Setenv("DB_PATH", filepath.Join(n.root, "there", "wrm.db"))
		answer(rec, r, in)
		os.Setenv("DB_PATH", was)
		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
	})
}

func reviewDraft(id, text string) map[string]string {
	return map[string]string{"addon.json": addonDemoManifest(id), "panel.html": text, "theme.css": ":root{}"}
}

// Every node shows, changes and installs the newest version of a draft, whoever wrote it.
func TestV1457ReviewDraftsOfAnotherNode(t *testing.T) {
	admin := newTestUser(t, newTestServer(t), "review-drafts", true)
	n := newReviewLive(t)
	n.diskOfThere(streamAddonDraft, answerAddonDraft)
	n.home(admin.userID, "here")
	const id = "review.draft"
	save := func(files map[string]string, merge bool) error {
		_, err := addonDraftSave(context.Background(), id, files, merge)
		return err
	}
	draft := func() (v addonDraftView, shown bool) {
		t.Helper()
		var out struct {
			Drafts []addonDraftView `json:"drafts"`
		}
		if code := admin.jsonDo("GET", "/api/addons/drafts", nil, &out); code != 200 {
			t.Fatalf("drafts: %d", code)
		}
		for _, d := range out.Drafts {
			if d.ID == id {
				return d, true
			}
		}
		return v, false
	}
	s := &aiSession{UserID: admin.userID}
	read := func() string {
		in := aiToolInput{ID: id, Draft: true, Path: "panel.html"}
		if _, err := s.planHostTool("addon_files", in); err != nil {
			return "error: " + err.Error()
		}
		out, _, err := s.runHostTool(context.Background(), "addon_files", in)
		if err != nil {
			return "error: " + err.Error()
		}
		return out
	}

	n.at("there")
	if err := save(reviewDraft(id, "text one"), false); err != nil {
		t.Fatal(err)
	}
	n.at("here")
	if d, ok := draft(); !ok || !d.Valid || len(d.Files) != 3 {
		t.Errorf("the draft of the other node: %v %+v", ok, d)
	}
	if got := read(); !strings.Contains(got, "text one") {
		t.Errorf("the assistant reads %s", got)
	}

	// The next version is written here and there, so each disk gets old copies.
	if err := save(map[string]string{"panel.html": "text two"}, true); err != nil {
		t.Fatal(err)
	}
	n.at("there")
	delete(n.there.nodes, "here") // it does not run for a moment
	if err := save(map[string]string{"extra.css": "a{}"}, true); err == nil || !strings.Contains(err.Error(), "on the node here, which does not run now") {
		t.Errorf("a change based on the old copy: %v", err)
	}
	if got := read(); !strings.Contains(got, "on the node here") {
		t.Errorf("the assistant at the other node reads %s", got)
	}
	if list := addonDraftList(); len(list) != 1 || list[0].Node != "here" || list[0].NodeRuns || list[0].Valid {
		t.Errorf("the list at the other node: %+v", list)
	}
	n.at("here")
	if r := addonReq(admin, "GET", "/api/addons/drafts/"+id+"/diff", ""); r.Code != 200 || !strings.Contains(r.Raw, "text two") {
		t.Errorf("diff: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", "/api/addons/drafts/"+id+"/install", ""); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM addons WHERE id=?`, id) })
	if text, _ := addonDraftRead(addonDir(id), "panel.html"); text != "text two" {
		t.Errorf("installed: %q", text)
	}

	// Discarded at the node that has only an old copy: it is gone everywhere, and can start anew.
	n.at("there")
	if err := addonDraftRemove(id); err != nil {
		t.Fatal(err)
	}
	n.at("here")
	if _, ok := draft(); ok || exists(addonDraftDir(id)) {
		t.Error("a draft that was discarded at the other node is still here")
	}
	if got := read(); !strings.Contains(got, "does not exist") {
		t.Errorf("the assistant reads a discarded draft: %s", got)
	}
	if err := save(reviewDraft(id, "text three"), false); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "text three") {
		t.Errorf("the new draft: %s", got)
	}
	// Somebody at the other node was faster.
	if err := noteDraft(id, "the version before", localTree(addonDraftDir(id))); err == nil || !strings.Contains(err.Error(), "try again") {
		t.Errorf("a change based on an old version: %v", err)
	}
	if err := addonDraftRemove(id); err != nil {
		t.Fatal(err)
	}

	// A draft from the time before there were nodes: the node that has it writes it down when it starts.
	n.at("there")
	if err := save(reviewDraft(id, "text four"), false); err != nil {
		t.Fatal(err)
	}
	db.Exec(`DELETE FROM cluster_drafts`)
	n.there.claimUserFiles()
	n.at("here")
	if d, ok := draft(); !ok || !d.Valid {
		t.Errorf("an old draft of the other node: %v %+v", ok, d)
	}

	// One server again: its own disk counts, and what was written down goes with the next change.
	cluster = nil
	if err := save(map[string]string{"panel.html": "text five"}, true); err != nil {
		t.Fatal(err)
	}
	if n := loopText(t, `SELECT COUNT(*) FROM cluster_drafts`); n != "0" {
		t.Errorf("%s rows are left", n)
	}
	cluster = n.here
}

// With a file storage every node uploads what is on its disk, but not an old copy of a draft.
func TestV1457ReviewOldDraftIsNotUploaded(t *testing.T) {
	f := newLoopFiles(t, "v1457draft")
	t.Cleanup(func() { db.Exec(`DELETE FROM cluster_drafts`) })
	const id = "review.stored"
	save := func(text string) {
		t.Helper()
		if _, err := addonDraftSave(context.Background(), id, reviewDraft(id, text), false); err != nil {
			t.Fatal(err)
		}
		f.tick()
	}
	text := func() string {
		if err := draftReady(context.Background(), id); err != nil {
			return err.Error()
		}
		s, _ := addonDraftRead(addonDraftDir(id), "panel.html")
		return s
	}
	save("one")
	f.at("node-b")
	if got := text(); got != "one" {
		t.Fatalf("node-b: %q", got)
	}
	save("two")
	stored := objectOf(t, fileKindDraft, id).Content
	f.at("node-a")
	f.tick()
	if got := objectOf(t, fileKindDraft, id).Content; got != stored {
		t.Error("node-a replaced the draft in the storage with its old copy")
	}
	f.at("node-b")
	if got := text(); got != "two" {
		t.Errorf("node-b lost its change: %q", got)
	}
	f.at("node-a")
	if got := text(); got != "two" {
		t.Errorf("node-a: %q", got)
	}
	if err := addonDraftRemove(id); err != nil {
		t.Fatal(err)
	}
}

// The vault of a user stays at the node where it was unlocked. Work at another node, as the
// assistant of somebody the connection is shared with, is told so instead of "unlock your vault".
func TestV1457ReviewVaultOfAnotherNode(t *testing.T) {
	const item = "12345678-1234-1234-1234-123456789abc"
	dir := t.TempDir()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	writeFile(t, filepath.Join(dir, "item.json"), string(jsonMarshal(map[string]interface{}{"id": item, "type": 5, "sshKey": map[string]string{"privateKey": key}})))
	writeFile(t, filepath.Join(dir, "bw"), `#!/bin/sh
printf '{}' > "$BITWARDENCLI_APPDATA_DIR/data.json"
case "$1" in
 login|unlock) printf 'session-test-unlock-key-1234567890';;
 get) cat `+shellQuote(filepath.Join(dir, "item.json"))+`;;
esac
`)
	if err := os.Chmod(filepath.Join(dir, "bw"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRM_BITWARDEN_CLI", filepath.Join(dir, "bw"))
	owner := newTestUser(t, newTestServer(t), "review-vault", false)
	n := newReviewLive(t)
	var cv connView
	n.home(owner.userID, "here")
	if code := owner.jsonDo("POST", "/api/connections", Connection{Name: "Demo", Protocol: "SSH", Host: "app-01.example.com", Username: "demo", AuthMethod: "BITWARDEN",
		Options: map[string]string{"bitwarden_item": item}}, &cv); code != 201 {
		t.Fatal(code)
	}
	login := func() (key, problem string) {
		t.Helper()
		c, err := loadConnection(cv.ID)
		if err != nil {
			t.Fatal(err)
		}
		return c.PrivateKey, c.authErr
	}
	if _, why := login(); why != errBitwardenLocked.Error() {
		t.Errorf("locked, at the home: %q", why)
	}

	n.at("there")
	n.home(owner.userID, "there")
	if code := owner.jsonDo("POST", "/api/bitwarden/login", map[string]string{"email": "demo@example.com", "master_password": "test-master-password"}, nil); code != 200 {
		t.Fatalf("unlock: %d", code)
	}
	if node := loopText(t, `SELECT vault FROM cluster_files WHERE user_id=?`, owner.userID); node != "there" {
		t.Errorf("the vault is written down at %q", node)
	}
	if got, why := login(); got != key {
		t.Errorf("at the node with the vault: %s", why)
	}
	unlocked := nodeViews[viewVaults](nodeOrder{User: owner.userID})

	n.at("here")
	n.wasAsked("")
	n.says(map[string]interface{}{viewVaults: unlocked})
	if got, why := login(); got != "" || !strings.Contains(why, "vault of "+usernameOf(owner.userID)+". The vault is unlocked on the node there and its keys do not leave that node") {
		t.Errorf("at the other node: %q", why)
	}
	n.mu.Lock()
	for _, asked := range n.asked {
		if !strings.HasPrefix(asked, callView+` {"do":"vaults"`) {
			t.Errorf("the other node was asked for %s", asked)
		}
	}
	n.mu.Unlock()
	n.at("there")
	if code := owner.jsonDo("POST", "/api/bitwarden/lock", map[string]string{}, nil); code != 200 {
		t.Fatalf("lock: %d", code)
	}
	locked := nodeViews[viewVaults](nodeOrder{User: owner.userID})
	n.at("here")
	n.says(map[string]interface{}{viewVaults: locked})
	if _, why := login(); !strings.Contains(why, ", which is locked. Only "+usernameOf(owner.userID)+" can unlock it") {
		t.Errorf("a locked vault at the other node: %q", why)
	}
}

// What is installed on one machine names the node next to its button, and only with several nodes.
func TestV1457ReviewInstalledPerNode(t *testing.T) {
	admin := newTestUser(t, newTestServer(t), "review-installed", true)
	t.Setenv("PATH", t.TempDir()) // no Docker, no bw
	t.Setenv("WRM_MEDIUM_RUNTIME", "docker")
	nodeOf := func(path string, keys ...string) interface{} {
		t.Helper()
		var out interface{}
		if code := admin.jsonDo("GET", path, nil, &out); code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
		for _, k := range keys {
			m, _ := out.(map[string]interface{})
			if m[k] == nil {
				t.Fatalf("%s has no %s: %v", path, k, m)
			}
			out = m[k]
		}
		return out.(map[string]interface{})["node"]
	}
	check := func(want interface{}) {
		t.Helper()
		for _, tc := range [][]string{{"/api/admin/opencode"}, {"/api/admin/status", "guacd"}, {"/api/bitwarden", "runtime"}, {"/api/addons/offers"}, {"/api/git/medium", "docker"}} {
			if got := nodeOf(tc[0], tc[1:]...); got != want {
				t.Errorf("%s names the node %v, want %v", tc[0], got, want)
			}
		}
	}
	check(nil)
	n := newReviewNodes(t)
	n.at("node-2", admin)
	check("node-2")
	if _, _, err := opencodeBinary(); err == nil || !strings.Contains(err.Error(), "not installed yet on the node node-2") {
		t.Errorf("OpenCode: %v", err)
	}
}

// The requests to a storage and what they cost are those of all nodes.
func TestV1457ReviewStorageActivityOfAllNodes(t *testing.T) {
	u, stub, id := storageTestEnv(t, "review-activity", nil)
	stub.put("team-a/a.txt", []byte("abc"))
	n := newLiveNodes(t, true)
	n.home(u.userID, "here")
	forgetStorageActivity(id)
	base := "/api/storages/" + strconv.Itoa(id)
	if code := u.jsonDo("GET", base+"/objects?prefix=", nil, nil); code != http.StatusOK {
		t.Fatalf("list: %d", code)
	}
	type view struct {
		Since    string                    `json:"since"`
		Ops      []storageOp               `json:"ops"`
		Counts   map[string]storageOpCount `json:"counts"`
		Estimate map[string]interface{}    `json:"estimate"`
	}
	read := func() (v view) {
		t.Helper()
		if code := u.jsonDo("GET", base+"/activity", nil, &v); code != http.StatusOK {
			t.Fatalf("activity: %d", code)
		}
		return v
	}
	n.says(map[string]interface{}{viewStorageActivity: []storageActivityHere{}})
	if v := read(); len(v.Ops) != 1 || v.Counts["ListObjectsV2"].Total != 1 {
		t.Fatalf("only this node: %+v", v)
	}
	before, after := time.Now().Add(-time.Hour).UTC(), time.Now().Add(time.Hour).UTC()
	n.says(map[string]interface{}{viewStorageActivity: []storageActivityHere{{Since: before.Format(time.RFC3339),
		Ops:    []storageOp{{Op: "PutObject", Key: "backup", At: before.Format(time.RFC3339Nano)}, {Op: "PutObject", Key: "recording", At: after.Format(time.RFC3339Nano)}},
		Counts: map[string]storageOpCount{"PutObject": {Total: 40, Today: 2}, "ListObjectsV2": {Total: 5, Today: 1}}}}})
	v := read()
	if v.Since != before.Format(time.RFC3339) {
		t.Errorf("since %s", v.Since)
	}
	if len(v.Ops) != 3 || v.Ops[0].Key != "backup" || v.Ops[1].Op != "ListObjectsV2" || v.Ops[2].Key != "recording" {
		t.Errorf("the requests of both nodes by time: %+v", v.Ops)
	}
	if v.Counts["PutObject"] != (storageOpCount{40, 2}) || v.Counts["ListObjectsV2"] != (storageOpCount{6, 2}) {
		t.Errorf("counts: %+v", v.Counts)
	}
	n.wasAsked("")
	if code := u.jsonDo("DELETE", base, nil, nil); code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	if !n.wasAsked(callDo + ` {"do":"` + orderStorageForgotten + `"`) {
		t.Error("the other node keeps the activity of a deleted storage")
	}
}

// Requests nobody has checked leave nothing in the memory, and do not choose a node.
func TestV1457ReviewAppRequestsOfStrangers(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "review-stranger", false)
	n := newLiveNodes(t, true)
	n.home(u.userID, "there")
	liveSet(t, "addon_app_domain", "apps.example.com")
	entries := func() int {
		addonApps.Lock()
		defer addonApps.Unlock()
		return len(addonApps.m)
	}
	before := entries()
	n.wasAsked("")
	h := newRouter()
	for i := 0; i < 200; i++ {
		r := httptest.NewRequest("GET", fmt.Sprintf("https://app-%d.apps.example.com/__wrm/enter?t=%d-x", 570100+i, u.userID), nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("a made-up ticket: %d %s", w.Code, w.Body)
		}
	}
	if after := entries(); after != before {
		t.Errorf("%d entries were made for requests without a sign-in", after-before)
	}
	if n.wasAsked("request") {
		t.Error("a made-up ticket chose the node")
	}
	ticket := addonAppNewTicket(u.userID)
	if uid := addonAppUserOf(httptest.NewRequest("GET", "/__wrm/enter?t="+url.QueryEscape(ticket), nil), 1); uid != u.userID {
		t.Errorf("a ticket of WRM belongs to user %d", uid)
	}
	before = entries()
	for i := 0; i < 20; i++ { // a ticket does not say for which app it is
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("https://app-%d.apps.example.com/__wrm/enter?t=%s", 570400+i, url.QueryEscape(ticket)), nil))
	}
	if after := entries(); after != before {
		t.Errorf("%d entries were made for apps that do not exist", after-before)
	}

	// What is not used any more goes, but a port stays open: requests can still arrive at it.
	const idle, port, busy = 570001, 570002, 570003
	for _, id := range []int{idle, port, busy} {
		addonAppRT(id).lastUse.Store(1)
		t.Cleanup(func() { addonAppStopHere(id, "") })
	}
	addonAppRT(port).listener = &http.Server{ReadHeaderTimeout: time.Second}
	addonAppRT(busy).active.Add(1)
	addonAppsTidy()
	addonApps.Lock()
	defer addonApps.Unlock()
	if addonApps.m[idle] != nil || addonApps.m[port] == nil || addonApps.m[busy] == nil {
		t.Errorf("after the idle time: %v", addonApps.m)
	}
}

// The share-only listener does not reach the origin of an app, also when another node answers.
func TestV1457ReviewShareListenerHasNoApps(t *testing.T) {
	u := newTestUser(t, newTestServer(t), "review-share-listener", false)
	share := mustShare(t, u.userID, "link", RoleViewer, "")
	n := newLiveNodes(t, true)
	n.home(u.userID, "there")
	liveSet(t, "addon_app_domain", "apps.example.com")
	h := shareListenerRouter()
	get := func(host string) (int, string) {
		r := httptest.NewRequest("GET", "https://"+host+"/api/share/"+share.Token, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	n.wasAsked("")
	if code, body := get("share.example.com"); strings.Contains(body, "Open this app") || !n.wasAsked("request") {
		t.Fatalf("the share at the home of its owner: %d %s", code, body)
	}
	if code, body := get("app-5.apps.example.com"); code != http.StatusNotFound || n.wasAsked("request") {
		t.Errorf("the origin of an app through the share listener: %d %s", code, body)
	}
}

// The leader dies during a move from one storage to another: the next one finishes it.
func TestV1457ReviewMoveGoesOnWithTheNextLeader(t *testing.T) {
	f := newLoopFiles(t, "v1457mover")
	left, err := filesNotIn(settingInt("file_storage_id")) // of other tests: their files are gone
	if err != nil {
		t.Fatal(err)
	}
	var recs []testRecording
	for i := 0; i < 3; i++ {
		recs = append(recs, f.recordAt("node-a", fmt.Sprintf("recording %d", i)))
	}
	f.at("node-a")
	f.tick()
	for _, r := range recs {
		if exists(r.local()) || objectOf(t, fileKindRecording, r.rel).State != fileStored {
			t.Fatal("the recordings are not in the first storage")
		}
	}
	second := f.addStorage(f.admin.userID, "second", f.stub.url, "files-bucket", "second")
	if code, body := f.put(map[string]interface{}{"file_storage_id": second}); code != 200 {
		t.Fatalf("choose the second storage: %d %s", code, body)
	}
	if err := startFileMove(httptest.NewRequest("POST", "/api/admin/file-storage/move", strings.NewReader(`{"direction":"up"}`)), f.admin.userID); err != nil {
		t.Fatal(err)
	}
	moved := func() (n int) {
		for _, r := range recs {
			if objectOf(t, fileKindRecording, r.rel).StorageID == second {
				n++
			}
		}
		return n
	}
	f.at("node-b") // it leads not: files in the first storage are not its work
	f.tick()
	if m := f.state().Move; m.Status != "running" || moved() != 0 {
		t.Fatalf("after the pass of node-b: %+v, %d moved", m, moved())
	}
	loopStart(f.c, "node-a", nil)
	f.c.setLeader(true)
	f.tick()
	if m := f.state().Move; m.Status != "done" || m.Done != 3 || m.Failed != 0 || m.Missing != left || moved() != 3 {
		t.Errorf("after node-b became the leader: %+v (%d were lost before), %d moved", m, left, moved())
	}
}
