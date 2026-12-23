package main

import (
	"bytes"
	"mime/multipart"
	"os"
	"path/filepath"
	"runtime"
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
