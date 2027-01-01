package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A source somebody shares is used only after the member accepted it and chose it.
func TestV14637GitSharedSourceNeedsConsent(t *testing.T) {
	e := newEnvTest(t, "git-member", map[string]interface{}{"destinations": "single"})
	// another user's GitLab: same project path, other content
	const other = "print('from the other user')\n"
	g2 := newFakeGit(t, "gitlab")
	owner := newTestUser(t, e.u.srv, "git-sharer", false)
	if code := owner.jsonDo("PUT", "/api/git/catalog", demoCatalog(g2.srv.URL), nil); code != 200 {
		t.Fatalf("catalog %d", code)
	}
	if code := owner.jsonDo("POST", "/api/git/sources", map[string]interface{}{"kind": "gitlab", "name": "theirs", "url": g2.srv.URL, "token": g2.token}, nil); code != 200 {
		t.Fatalf("source %d", code)
	}
	var shared, old, own int
	db.QueryRow(`SELECT id FROM git_sources WHERE user_id=?`, owner.userID).Scan(&shared)
	// the member's own source is newer than the shared one
	db.QueryRow(`SELECT id FROM git_sources WHERE user_id=?`, e.u.userID).Scan(&old)
	e.u.jsonDo("DELETE", fmt.Sprintf("/api/git/sources/%d", old), nil, nil)
	if code := e.u.jsonDo("POST", "/api/git/sources", map[string]interface{}{"kind": "gitlab", "name": "demo", "url": e.g.srv.URL, "token": e.g.token}, nil); code != 200 {
		t.Fatalf("source: %d", code)
	}
	db.QueryRow(`SELECT id FROM git_sources WHERE user_id=?`, e.u.userID).Scan(&own)
	share := func(members ...string) {
		t.Helper()
		if code := owner.jsonDo("PUT", fmt.Sprintf("/api/git/client/%d", shared), map[string]interface{}{"enabled": true, "members": members}, nil); code != 200 {
			t.Fatalf("sharing %d", code)
		}
	}
	answer := func(u *testClient, what string, want int) {
		t.Helper()
		if code := u.jsonDo("POST", fmt.Sprintf("/api/git/client/%d/%s", shared, what), nil, nil); code != want {
			t.Fatalf("%s: %d, want %d", what, code, want)
		}
	}
	choose := func(id int) {
		t.Helper()
		_, st := loadGitWorkspace(e.u.userID)
		st.SourceID = id
		if code := e.u.jsonDo("PUT", "/api/git/settings", st, nil); code != 200 {
			t.Fatalf("settings %d", code)
		}
	}
	picked := func() int {
		_, st := loadGitWorkspace(e.u.userID)
		if src, _ := pickSources(e.u.userID, st); src != nil {
			return src.ID
		}
		return 0
	}
	medium := func() int {
		m, _ := mdFindSource(e.u.userID, "git@127.0.0.1:demo/demo-api.git")
		return m.src.ID
	}
	type view struct {
		Sources []gitSource      `json:"sources"`
		Offers  []gitSourceOffer `json:"source_offers"`
	}
	state := func() view {
		var v view
		e.u.jsonDo("GET", "/api/git", nil, &v)
		return v
	}
	csp := func() bool {
		req, _ := http.NewRequest("GET", e.u.srv.URL+"/", nil)
		req.AddCookie(e.u.cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return strings.Contains(resp.Header.Get("Content-Security-Policy"), strings.TrimPrefix(g2.srv.URL, "http://"))
	}
	me := usernameOf(e.u.userID)

	share(me)
	v := state()
	if picked() != own || medium() != own || len(v.Sources) != 1 || csp() {
		t.Fatalf("an offer already counts: picked %d, medium %d, sources %+v, csp %v", picked(), medium(), v.Sources, csp())
	}
	if len(v.Offers) != 1 || v.Offers[0].ID != shared || v.Offers[0].Owner != usernameOf(owner.userID) {
		t.Fatalf("offers %+v", v.Offers)
	}
	if relaySourceAllowed(e.u.userID, shared) {
		t.Fatal("an offer gives access to the cache")
	}
	var ov struct {
		Members, Pending []string
	}
	if owner.jsonDo("GET", fmt.Sprintf("/api/git/client/%d", shared), nil, &ov); len(ov.Members) != 1 || len(ov.Pending) != 1 {
		t.Fatalf("the owner sees %+v", ov)
	}
	answer(newTestUser(t, e.u.srv, "git-stranger", false), "accept", 404)

	// settings that name the shared source (saved by an older version): no other source takes its place
	choose(shared)
	if picked() != 0 {
		t.Fatalf("source #%d is used instead of the one the settings name", picked())
	}
	tg := refreshDemo(t, e.u)
	if !strings.Contains(tg.Error+strings.Join(tg.Warnings, " "), "waits for your answer") {
		t.Fatalf("target %+v", tg)
	}
	choose(0)

	// accepted: listed and in the network policy, but still not the automatic choice
	answer(e.u, "accept", 200)
	if v = state(); picked() != own || medium() != own || len(v.Sources) != 2 || len(v.Offers) != 0 || !csp() {
		t.Fatalf("accepted: picked %d, medium %d, %+v, csp %v", picked(), medium(), v, csp())
	}
	share(me) // the owner saves again: no new question
	if len(state().Offers) != 0 {
		t.Fatal("asked again")
	}
	choose(shared)
	if picked() != shared || medium() != own {
		t.Fatalf("chosen: picked %d, medium %d", picked(), medium())
	}
	// a real snapshot of the chosen shared source deploys
	blob := fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(other), other))))
	git := relayTestGit(t, blob, strings.Repeat("a", 40), other)
	db.Exec(`UPDATE git_sources SET url=? WHERE id=?`, git.URL, shared)
	src, _ := loadGitSource(owner.userID, shared)
	job, key, err := newGitRelayJob(src, owner.userID)
	if err != nil {
		t.Fatal(err)
	}
	defer job.cancel()
	dir := t.TempDir()
	os.WriteFile(dir+"/key", []byte(key), 0o600)
	os.WriteFile(dir+"/token", []byte("client-private-token"), 0o600)
	var out bytes.Buffer
	if exit := runGitLabRelayClient(e.u.srv.URL+"/gitlab-relay?job="+url.QueryEscape(job.ID), git.URL, dir+"/key", dir+"/token", "", &out); exit != 0 {
		t.Fatalf("relay client %d %s", exit, out.String())
	}
	if tg = refreshDemo(t, e.u); tg.SourceID != shared {
		t.Fatalf("target %+v", tg)
	}
	if rv, code := e.deploy(t, e.plan(t, ""), map[string]interface{}{}); code != 200 || rv.State != "done" || readFile(t, e.dirs[0]+"/run.py") != other {
		t.Fatalf("deploy from the accepted source: %d", code)
	}
	// Medium uses a chosen shared source when none of the user's own serves the repository
	db.Exec(`UPDATE git_sources SET url='https://elsewhere.example.com' WHERE id=?`, own)
	if medium() != shared {
		t.Fatalf("medium %d", medium())
	}
	choose(0)
	if medium() != 0 || picked() != own {
		t.Fatalf("not chosen: medium %d, picked %d", medium(), picked())
	}
	db.Exec(`UPDATE git_sources SET url=? WHERE id=?`, e.g.srv.URL, own)

	// the member leaves: the settings forget the source, and a target taken from it deploys nothing
	choose(shared)
	answer(e.u, "decline", 200)
	if _, st := loadGitWorkspace(e.u.userID); st.SourceID != 0 || picked() != own || len(state().Sources) != 1 {
		t.Fatalf("left: %+v", st)
	}
	if _, err := gitFileContent(e.u.userID, tg, "run.py", map[int]*gitProvider{}); err == nil {
		t.Fatal("the content of a source the member left is still used")
	}
	share(me)
	if len(state().Offers) != 1 || len(state().Sources) != 1 {
		t.Fatal("a new offer must ask again")
	}
	if refreshDemo(t, e.u).SourceID != own {
		t.Fatal("the own source is used again")
	}
}

func relayTestGit(t *testing.T, blob, commit, content string) *httptest.Server {
	var calls atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/demo/demo-api")
		switch {
		case p == "":
			fmt.Fprint(w, `{"default_branch":"main","path_with_namespace":"demo/demo-api"}`)
		case p == "/repository/branches":
			fmt.Fprint(w, `[{"name":"main"}]`)
		case p == "/repository/tags":
			fmt.Fprintf(w, `[{"name":"v9.9","commit":{"id":%q,"committed_date":"2026-10-14T12:00:00Z"}}]`, commit)
		case p == "/repository/commits":
			fmt.Fprintf(w, `[{"id":%q,"committed_date":"2026-10-14T12:00:00Z"}]`, commit)
		case strings.HasPrefix(p, "/repository/commits/"):
			fmt.Fprintf(w, `{"id":%q,"committed_date":"2026-10-14T12:00:00Z"}`, commit)
		case p == "/repository/tree":
			fmt.Fprintf(w, `[{"type":"blob","path":"linux/run.py","id":%q}]`, blob)
		case p == "/repository/blobs/"+blob+"/raw":
			fmt.Fprint(w, content)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// An environment deploy, upgrade or rollback on a server tagged env:prod needs the typed name.
func TestV14637GitEnvProductionServerConfirmation(t *testing.T) {
	e := newEnvTest(t, "git-prod", map[string]interface{}{"destinations": "single"})
	writeFile(t, e.dir+"/run.py", runV19)
	if p := e.plan(t, ""); p.Confirm || len(p.Prod) != 0 {
		t.Fatalf("plan without a tag: %v %v", p.Confirm, p.Prod)
	}
	db.Exec(`UPDATE connections SET tags='env:prod' WHERE id=?`, e.conn)
	p := e.plan(t, "")
	if !p.Confirm || len(p.Prod) != 1 || p.Prod[0] != "app-01" {
		t.Fatalf("the plan does not ask: %v %v", p.Confirm, p.Prod)
	}
	var list struct {
		Services []struct {
			Envs []struct {
				Confirm bool `json:"confirm"`
			} `json:"envs"`
		} `json:"services"`
	}
	if e.u.jsonDo("GET", "/api/git/env/overview", nil, &list); len(list.Services) != 1 || !list.Services[0].Envs[0].Confirm {
		t.Fatalf("the rollback dialog does not ask: %+v", list)
	}
	up := e.plan(t, "v1.9")
	for _, body := range []map[string]interface{}{
		{"kind": "update", "env": map[string]interface{}{"app": "demo-api", "env": "test", "plan_id": p.ID}},
		{"kind": "update", "env": map[string]interface{}{"app": "demo-api", "env": "test", "plan_id": up.ID, "confirm": "app"}},
		{"kind": "rollback", "env": map[string]interface{}{"app": "demo-api", "env": "test", "deploy_id": "x-1"}},
	} {
		if _, code := e.run(t, body); code != 400 {
			t.Fatalf("%v: %d without the typed name", body, code)
		}
	}
	if readFile(t, e.dir+"/run.py") != runV19 {
		t.Fatal("deployed")
	}
	if v, code := e.deploy(t, p, map[string]interface{}{"dry_run": true}); code != 200 || v.State != "done" {
		t.Fatalf("dry run %d", code)
	}
	v, code := e.deploy(t, p, map[string]interface{}{"confirm": "Test"})
	if code != 200 || v.State != "done" {
		t.Fatalf("confirmed deploy %d %+v", code, v)
	}
	if r, code := e.rollback(t, v.Env.DeployID, map[string]interface{}{"confirm": "test"}); code != 200 || r.State != "done" || readFile(t, e.dir+"/run.py") != runV19 {
		t.Fatalf("confirmed rollback %d", code)
	}
}

// The same for the native Medium engine: a server linked to a connection tagged env:prod.
func TestV14637GitMediumProductionServerConfirmation(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "md-prod-tag", true)
	newMdDeployEnv(t, u.userID, mdDeployProject)
	conn := u.addConnection("linked", "app-01.example.com:22")
	db.Exec(`UPDATE connections SET username='deploy' WHERE id=?`, conn)
	confirm := func() bool {
		var v struct {
			Confirm bool `json:"confirm"`
		}
		if code := u.jsonDo("GET", "/api/git/medium/native/history?project=demo-api&environment=dev", nil, &v); code != 200 {
			t.Fatalf("history %d", code)
		}
		return v.Confirm
	}
	if confirm() {
		t.Fatal("asks without the tag")
	}
	db.Exec(`UPDATE connections SET tags='env:prod' WHERE id=?`, conn)
	if !confirm() {
		t.Fatal("does not ask for a production server")
	}
	if code := u.jsonDo("POST", "/api/git/medium/native/engine", map[string]interface{}{"project": "demo-api", "engine": "native"}, nil); code != 200 {
		t.Fatalf("engine %d", code)
	}
	rollback := func(confirm string) int {
		return u.jsonDo("POST", "/api/git/medium/native/rollback", map[string]interface{}{"project": "demo-api", "environment": "dev", "deploy_id": "20261001-120000-0000001", "servers": []string{"app-01"}, "confirm": confirm}, nil)
	}
	if code := rollback(""); code != 400 {
		t.Fatalf("rollback without the name: %d", code)
	}
	if code := rollback("dev"); code != 200 {
		t.Fatalf("rollback with the name: %d", code)
	}
}

// Links planted under the names older versions used are not followed, and nothing stays behind.
func TestV14637GitUpdateIgnoresPlantedLinks(t *testing.T) {
	e := newDeployEnv(t, "git-tmplink")
	writeFile(t, e.dir+"/run.py", runV19)
	os.Chmod(e.dir+"/run.py", 0o750)
	writeFile(t, e.dir+"/lib/util.py", utilV1)
	outside := filepath.Join(e.h.home, "etc", "outside.conf")
	writeFile(t, outside, "untouched\n")
	e.u.jsonDo("POST", "/api/git/installs", map[string]interface{}{"conn_id": e.conn, "path": e.dir, "app": "demo-api"}, nil)
	in := e.check(t)
	os.Symlink(outside, e.dir+"/.run.py.wrm-tmp")
	os.Symlink(outside, e.dir+"/.run.py.wrm-back")
	update := map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}}
	tmpLeft := func() {
		t.Helper()
		left, _ := filepath.Glob(e.dir + "/.wrm-*")
		if more, _ := filepath.Glob(e.dir + "/*/.wrm-*"); len(left)+len(more) != 0 {
			t.Fatalf("left behind: %v %v", left, more)
		}
	}
	// a failed check first: the backup goes back
	if v, code := e.run(t, map[string]interface{}{"kind": "update", "items": update["items"], "checks": map[string]string{"demo-api": "false"}}); code != 200 || v.Items[0].State != "rolled_back" {
		t.Fatalf("failing check: %d %+v", code, v)
	}
	if fi, _ := os.Lstat(e.dir + "/run.py"); !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o750 || readFile(t, e.dir+"/run.py") != runV19 {
		t.Fatalf("not restored: %v", fi.Mode())
	}
	tmpLeft()
	v, code := e.run(t, update)
	if code != 200 || v.State != "done" {
		t.Fatalf("update %d %+v", code, v)
	}
	if fi, _ := os.Lstat(e.dir + "/run.py"); !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o750 || readFile(t, e.dir+"/run.py") != runV110 {
		t.Fatalf("run.py: %v", fi.Mode())
	}
	if fi, _ := os.Lstat(e.dir + "/VERSION.md"); fi == nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("VERSION.md: %v", fi)
	}
	tmpLeft()
	if readFile(t, outside) != "untouched\n" {
		t.Fatal("a planted link was followed")
	}
}

// The temporary file is created exclusively: a name that is taken, also by a dangling link, fails.
func TestV14637GitTemporaryFilesAreExclusive(t *testing.T) {
	dir := t.TempDir()
	target := dir + "/target"
	os.Symlink(target, dir+"/taken")
	for _, sh := range []string{"sh", "bash", "dash", "busybox"} {
		bin, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		args := []string{"-c"}
		if sh == "busybox" {
			args = []string{"sh", "-c"}
		}
		run := func(script, stdin string) error {
			cmd := exec.Command(bin, append(args, script)...)
			cmd.Stdin = strings.NewReader(stdin)
			return cmd.Run()
		}
		if run(gitTmpPrelude+"mk "+dir+"/taken", "") == nil || run("(set -C; cat > "+dir+"/taken)", "x") == nil {
			t.Fatalf("%s: wrote through a link", sh)
		}
		if _, err := os.Lstat(target); err == nil {
			t.Fatalf("%s: created the target of the link", sh)
		}
		if err := run(gitTmpPrelude+"mk "+dir+"/new-"+sh, ""); err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		if fi, err := os.Stat(dir + "/new-" + sh); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", sh, fi, err)
		}
		f := dir + "/state-" + sh + "/a.json"
		if err := run("umask 022\n"+stateWriteScript(f), "{}"); err != nil || readFile(t, f) != "{}" {
			t.Fatalf("%s: %v", sh, err)
		}
		if fi, _ := os.Stat(f); fi.Mode().Perm() != 0o644 { // other logins read the state
			t.Fatalf("%s: state file %v", sh, fi.Mode())
		}
		// cp -p that fails falls back to the plain mode
		writeFile(t, dir+"/src", "s")
		os.Chmod(dir+"/src", 0o754)
		if err := run("cp() { [ \"$1\" != -p ] && command cp \"$@\"; }\n"+gitTmpPrelude+"mk "+dir+"/c-"+sh+" && into "+dir+"/src "+dir+"/c-"+sh, ""); err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		if fi, _ := os.Stat(dir + "/c-" + sh); fi.Mode().Perm() != 0o754 {
			t.Fatalf("%s: copied mode %v", sh, fi.Mode())
		}
	}
}

// Nothing is appended through a linked history, in environments and in Medium.
func TestV14637GitHistoryLinkRefused(t *testing.T) {
	e := newEnvTest(t, "git-histlink", map[string]interface{}{"destinations": "single"})
	writeFile(t, e.dirs[0]+"/run.py", runV19)
	outside := filepath.Join(e.h.home, "etc", "outside")
	writeFile(t, outside, "untouched\n")
	sd := e.dirs[0] + "/.deploy-bak"
	os.MkdirAll(sd, 0o755)
	os.Symlink(outside, sd+"/history.jsonl")
	os.Symlink(outside, sd+"/state.json.wrm-tmp")
	v, code := e.deploy(t, e.plan(t, ""), map[string]interface{}{})
	if code != 200 || v.State != "done" || !strings.Contains(fmt.Sprint(v.Items[0].Log), "symbolic link") {
		t.Fatalf("deploy %d %+v", code, v)
	}
	if fi, err := os.Lstat(sd + "/state.json"); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("state.json %v", err)
	}
	m := newMdDeployEnv(t, e.u.userID, mdDeployProject)
	state := filepath.Join(m.root, "srv", "a", ".deploy", "demo-api")
	os.MkdirAll(state, 0o755)
	os.Symlink(outside, state+"/current.json.tmp")
	m.setSource(map[string]string{"index.php": "1"})
	res, tree := m.plan("dev", nil)
	mdWantStatus(t, m.deploy(res, tree, false), "ok")
	if fi, err := os.Lstat(state + "/current.json"); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("current.json %v", err)
	}
	os.Remove(state + "/history.jsonl")
	os.Symlink(outside, state+"/history.jsonl")
	d := m.mustDest(t)
	if err := mdWriteState(mdLocal{}, d, &mdHistoryEntry{Action: "DEPLOY"}, false); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("history through a link: %v", err)
	}
	if readFile(t, outside) != "untouched\n" {
		t.Fatal("a planted link was followed")
	}
}

func (e *mdDeployEnv) mustDest(t *testing.T) *mdDestination {
	cfg, err := mdLoadConfig(e.cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.project("demo-api").target("dev").Destinations[0]
}

// A rollback of an environment puts files back with their mode and follows no planted link.
func TestV14637GitEnvRollbackIgnoresPlantedLink(t *testing.T) {
	e := newEnvTest(t, "git-backlink", map[string]interface{}{"destinations": "single"})
	d0 := e.dirs[0]
	writeFile(t, d0+"/run.py", runV19)
	writeFile(t, d0+"/lib/util.py", utilV1+"# old\n")
	os.Chmod(d0+"/run.py", 0o750)
	outside := filepath.Join(e.h.home, "etc", "cron-outside")
	writeFile(t, outside, "untouched\n")
	plant := func() {
		os.Symlink(outside, d0+"/run.py.wrm-back")
		os.Symlink(outside, d0+"/lib/util.py.wrm-back")
	}
	restored := func(what string) {
		t.Helper()
		fi, _ := os.Lstat(d0 + "/run.py")
		if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o750 || readFile(t, d0+"/run.py") != runV19 || readFile(t, d0+"/lib/util.py") != utilV1+"# old\n" {
			t.Fatalf("%s: not restored (%v)", what, fi.Mode())
		}
		left, _ := filepath.Glob(d0 + "/.wrm-back*")
		if more, _ := filepath.Glob(d0 + "/lib/.wrm-back*"); len(left)+len(more) != 0 {
			t.Fatalf("%s: left behind %v %v", what, left, more)
		}
		if readFile(t, outside) != "untouched\n" {
			t.Fatalf("%s: a planted link was followed", what)
		}
	}
	plant()
	plan := e.plan(t, "")
	// a failed check: the deploy is undone
	v, code := e.run(t, map[string]interface{}{"kind": "update", "checks": map[string]string{"demo-api": "false"}, "env": map[string]interface{}{"app": "demo-api", "env": "test", "plan_id": plan.ID}})
	if code != 200 || v.Items[0].State != "rolled_back" {
		t.Fatalf("failing check: %d %+v", code, v)
	}
	restored("failed deploy")
	os.Remove(d0 + "/run.py.wrm-back")
	os.Remove(d0 + "/lib/util.py.wrm-back")
	v, code = e.deploy(t, e.plan(t, ""), map[string]interface{}{})
	if code != 200 || v.State != "done" {
		t.Fatalf("deploy %d %+v", code, v)
	}
	plant()
	if r, code := e.rollback(t, v.Env.DeployID, map[string]interface{}{}); code != 200 || r.State != "done" {
		t.Fatalf("rollback %d %+v", code, r)
	}
	restored("rollback")
}

// Feeds run only for accounts that are active and allowed Git checks.
func TestV14637GitFeedsOnlyForAllowedAccounts(t *testing.T) {
	srv := newTestServer(t)
	var hits atomic.Int64
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(404)
	}))
	defer feed.Close()
	u := newTestUser(t, srv, "feed-gone", false)
	if code := u.jsonDo("POST", "/api/git/feeds", map[string]interface{}{"name": "x", "url": feed.URL + "/b.tar.gz", "header_name": "PRIVATE-TOKEN", "header_value": "art-token", "interval_minutes": 15}, nil); code != 200 {
		t.Fatal(code)
	}
	id := loadGitFeeds(u.userID)[0].ID
	tick := func(want bool, what string) {
		t.Helper()
		hits.Store(0)
		db.Exec(`UPDATE git_feeds SET last_at='' WHERE id=?`, id)
		gitFeedsTick(time.Now())
		for i := 0; i < 20 && hits.Load() == 0; i++ {
			time.Sleep(25 * time.Millisecond)
		}
		if (hits.Load() > 0) != want {
			t.Fatalf("%s: fetched %v", what, !want)
		}
	}
	tick(true, "an active account")
	db.Exec(`UPDATE users SET disabled=1 WHERE id=?`, u.userID)
	tick(false, "a disabled account")
	db.Exec(`UPDATE users SET disabled=0 WHERE id=?`, u.userID)
	old := getSetting("git_checks")
	setSetting("git_checks", "admins")
	defer setSetting("git_checks", old)
	tick(false, "an account that may not check")
	if code := u.jsonDo("POST", fmt.Sprintf("/api/git/feeds/%d/fetch", id), nil, nil); code != 403 || hits.Load() != 0 {
		t.Fatalf("fetch by hand: %d", code)
	}
}

// A bundle has a limit for what it unpacks to, and stores only what its manifest names.
func TestV14637GitBundleLimits(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "bundle-limits", false)
	named, extra := []byte("print('named')\n"), []byte("print('extra')\n")
	manifest := []byte(fmt.Sprintf(`{"bundle_id":"small","apps":{"app":{"files":{"run.py":{"hash":%q}}}}}`, normHash(named)))
	type file struct {
		name string
		data []byte
	}
	bundle := func(files ...file) *bytes.Buffer {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		for _, f := range files {
			tw.WriteHeader(&tar.Header{Name: "b/" + f.name, Mode: 0o644, Size: int64(len(f.data)), Typeflag: tar.TypeReg})
			tw.Write(f.data)
		}
		tw.Close()
		gz.Close()
		return &b
	}
	m, run, more := file{"bundle.json", manifest}, file{"payload/app/run.py", named}, file{"payload/app/other.py", extra}
	for _, order := range [][]file{{m, run, more}, {more, run, m}} { // the manifest may come last
		res, err := importBundle(u.userID, bundle(order...))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := blobContent(res.Source.ID, bundleBlobID(normHash(named))); !ok || res.Payload != 1 || len(res.Warnings) != 0 {
			t.Fatalf("the named file is missing: %+v", res)
		}
		if _, ok := blobContent(res.Source.ID, bundleBlobID(normHash(extra))); ok {
			t.Fatal("a file the manifest does not name was stored")
		}
	}
	old := gitMaxUnpacked
	gitMaxUnpacked = 1 << 20
	defer func() { gitMaxUnpacked = old }()
	var before, after int
	db.QueryRow(`SELECT COUNT(*) FROM git_sources WHERE user_id=?`, u.userID).Scan(&before)
	for _, name := range []string{"payload/app/big.py", "README.txt"} { // also what is not stored
		if _, err := importBundle(u.userID, bundle(m, file{name, make([]byte, 2<<20)}, run)); err == nil || !strings.Contains(err.Error(), "larger than 1 MB unpacked") {
			t.Fatalf("%s: %v", name, err)
		}
	}
	db.QueryRow(`SELECT COUNT(*) FROM git_sources WHERE user_id=?`, u.userID).Scan(&after)
	if before != after {
		t.Fatal("a refused bundle stays as a source")
	}
}

// "Copy from another installation" reads files of that installation only, not through links.
func TestV14637GitCopyFillRefusesLinks(t *testing.T) {
	e := newDeployEnv(t, "git-copylink")
	writeFile(t, e.dir+"/run.py", runV110)
	writeFile(t, e.dir+"/conf/app.ini", "[app]\r\nname = a\n")
	outside := filepath.Join(e.h.home, "etc", "shadow")
	writeFile(t, outside, "root:secret-hash\n")
	os.Symlink(outside, e.dir+"/config.ini")
	os.Symlink(filepath.Dir(outside), e.dir+"/etc")
	e.u.jsonDo("POST", "/api/git/installs", map[string]interface{}{"conn_id": e.conn, "path": e.dir, "app": "demo-api"}, nil)
	in := e.check(t)
	clients := map[int]*ssh.Client{}
	defer func() {
		for _, c := range clients {
			c.Close()
		}
	}()
	for _, rel := range []string{"config.ini", "etc/shadow", "missing.ini"} {
		if got, err := readInstallFile(e.u.userID, in.ID, rel, clients); err == nil {
			t.Fatalf("%s: read %q", rel, got)
		}
	}
	if got, err := readInstallFile(e.u.userID, in.ID, "conf/app.ini", clients); err != nil || string(got) != "[app]\r\nname = a\n" {
		t.Fatalf("a normal file: %q %v", got, err)
	}
}

// Members an older version stored are asked too.
func TestV14637GitOldMembersAreAsked(t *testing.T) {
	srv := newTestServer(t)
	owner, member := newTestUser(t, srv, "old-sharer", false), newTestUser(t, srv, "old-member", false)
	id := polExec(t, `INSERT INTO git_sources (user_id, kind, name, url) VALUES (?,'gitlab','old','https://gitlab.example.com')`, owner.userID)
	polExec(t, `INSERT INTO git_relay_meta (source_id, enabled) VALUES (?,1)`, id)
	mustExec(`DROP TABLE git_relay_members`)
	mustExec(`CREATE TABLE git_relay_members(source_id INTEGER NOT NULL,user_id INTEGER NOT NULL,PRIMARY KEY(source_id,user_id))`)
	polExec(t, `INSERT INTO git_relay_members (source_id, user_id) VALUES (?,?)`, id, member.userID)
	for i := 0; i < 2; i++ { // every start
		initGitRelay()
		if len(loadGitSources(member.userID)) != 0 || len(loadGitSourceOffers(member.userID)) != 1 {
			t.Fatalf("start %d: %+v %+v", i, loadGitSources(member.userID), loadGitSourceOffers(member.userID))
		}
	}
}
