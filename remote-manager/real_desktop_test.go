package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// Tests against real servers. tools/real-systems/desktop.sh starts them and prints the variables
// that turn the tests on; without the variables they are skipped.

func realURL(t *testing.T, name string) *url.URL {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Skip(name + " is not set (tools/real-systems/desktop.sh)")
	}
	u, err := url.Parse(v)
	if err != nil || u.User == nil {
		t.Fatalf("%s is not a URL with an account", name)
	}
	return u
}

// addReal stores a connection to a real server.
func (c *testClient) addReal(name, protocol string, u *url.URL, options map[string]string) int {
	c.t.Helper()
	pass, _ := u.User.Password()
	var v Connection
	if code := c.jsonDo("POST", "/api/connections", map[string]interface{}{"name": name, "protocol": protocol, "host": u.Host,
		"username": u.User.Username(), "auth_method": "PASSWORD", "password": pass, "options": options}, &v); code != 201 {
		c.t.Fatalf("connection %s: %d", name, code)
	}
	return v.ID
}

// ─── Git deployment over a real sshd (WRM_REAL_SSH) ───

// realHost runs commands on the server of WRM_REAL_SSH, next to what WRM does there.
type realHost struct {
	t   *testing.T
	cl  *ssh.Client
	dir string // a new directory on the server
}

func newRealHost(t *testing.T, u *url.URL) *realHost {
	t.Helper()
	pass, _ := u.User.Password()
	cl, err := ssh.Dial("tcp", u.Host, &ssh.ClientConfig{User: u.User.Username(), Auth: []ssh.AuthMethod{ssh.Password(pass)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	h := &realHost{t: t, cl: cl}
	h.dir = strings.TrimSpace(h.sh("cd && mktemp -d \"$PWD/wrm-real-XXXXXX\"", ""))
	t.Cleanup(func() { h.sh("rm -rf "+shellQuote(h.dir), ""); cl.Close() })
	return h
}

func (h *realHost) sh(script, stdin string) string {
	h.t.Helper()
	s, err := h.cl.NewSession()
	if err != nil {
		h.t.Fatal(err)
	}
	defer s.Close()
	if h.dir != "" {
		script = "cd " + shellQuote(h.dir) + " && { " + script + "\n}"
	}
	s.Stdin = strings.NewReader(stdin)
	out, err := s.CombinedOutput(script)
	if err != nil {
		h.t.Fatalf("%s: %v\n%s", truncateStr(script, 200), err, out)
	}
	return string(out)
}

func (h *realHost) write(p, content, mode string) {
	h.t.Helper()
	h.sh("mkdir -p "+shellQuote(filepath.Dir(p))+" && cat > "+shellQuote(p)+" && chmod "+mode+" "+shellQuote(p), content)
}

func (h *realHost) read(p string) string { h.t.Helper(); return h.sh("cat "+shellQuote(p), "") }

// realRepo is a bare Git repository whose commits a fakeGit serves through the GitLab API.
func realRepo(t *testing.T, versions ...map[string]string) *fakeGit {
	t.Helper()
	bare, work := filepath.Join(t.TempDir(), "demo-api.git"), t.TempDir()
	git := func(dir string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "core.quotePath=false", "-c", "core.autocrlf=false", "-c", "user.name=Demo", "-c", "user.email=demo@example.com"}, args...)...)
		cmd.Dir = dir
		var errb bytes.Buffer
		cmd.Stderr = &errb
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, errb.String())
		}
		return string(out)
	}
	git(work, "init", "-q", "--bare", "-b", "main", bare)
	git(work, "init", "-q", "-b", "main")
	for i, files := range versions {
		for p, content := range files {
			writeFile(t, filepath.Join(work, "linux", p), content)
		}
		git(work, "add", "-A")
		git(work, "commit", "-q", "-m", fmt.Sprintf("version %d", i+1), "--date", fmt.Sprintf("2026-09-%02dT10:00:00Z", i+1))
		git(work, "tag", fmt.Sprintf("v1.%d", i+1))
	}
	git(work, "push", "-q", "--tags", bare, "main")
	g := newFakeGit(t, "gitlab")
	g.mu.Lock()
	defer g.mu.Unlock()
	g.branches, g.tags = map[string][]*fakeCommit{}, map[string]*fakeCommit{}
	for _, line := range strings.Split(strings.TrimSpace(git(bare, "log", "--format=%H %as %D", "main")), "\n") {
		parts := strings.SplitN(line, " ", 3)
		c := &fakeCommit{sha: parts[0], date: parts[1], files: map[string]string{}}
		for _, p := range strings.Split(strings.TrimSuffix(git(bare, "ls-tree", "-r", "-z", "--name-only", c.sha), "\x00"), "\x00") {
			v := git(bare, "cat-file", "blob", c.sha+":"+p)
			c.files[p], g.blobs[blobSHA(v)] = v, v
		}
		g.branches["main"] = append(g.branches["main"], c)
		for _, ref := range strings.Split(parts[2], ", ") {
			if tag, ok := strings.CutPrefix(ref, "tag: "); ok {
				g.tags[tag] = c
			}
		}
	}
	return g
}

type realDeploy struct {
	*deployEnv
	h *realHost
}

func newRealDeploy(t *testing.T, name string, fingerprint []string, versions ...map[string]string) *realDeploy {
	u := realURL(t, "WRM_REAL_SSH")
	g := realRepo(t, versions...)
	e := &realDeploy{&deployEnv{u: newTestUser(t, newTestServer(t), name, true), g: g}, newRealHost(t, u)}
	e.conn = e.u.addReal("app-01", "SSH", u, nil)
	e.dir = e.h.dir + "/opt/demo-api"
	cat := demoCatalog(g.srv.URL)
	cat["server_roots"] = []string{e.h.dir + "/opt"}
	cat["apps"].([]map[string]interface{})[0]["fingerprint"] = fingerprint
	if code := e.u.jsonDo("PUT", "/api/git/catalog", cat, nil); code != 200 {
		t.Fatalf("catalog: %d", code)
	}
	if code := e.u.jsonDo("POST", "/api/git/sources", map[string]interface{}{"kind": "gitlab", "name": "demo", "url": g.srv.URL, "token": g.token}, nil); code != 200 {
		t.Fatalf("source: %d", code)
	}
	return e
}

func (e *realDeploy) states(t *testing.T, in gitInstall) map[string]string {
	t.Helper()
	var plan struct {
		Items []gitPlanItem `json:"items"`
	}
	if code := e.u.jsonDo("POST", "/api/git/plan", map[string]interface{}{"kind": "update", "install_ids": []int{in.ID}}, &plan); code != 200 || len(plan.Items) != 1 {
		t.Fatalf("plan: %d %+v", code, plan)
	}
	out := map[string]string{}
	for _, f := range plan.Items[0].Files {
		out[f.Path] = f.State
	}
	return out
}

func TestRealGitDeploy(t *testing.T) {
	odd := []string{"podaci/izvještaj čćšđž.txt", "s razmakom/a b  c.txt", "it's $HOME `x`.txt", "-dash.txt", "#hash;x&y.txt", "[a]*?.txt"}
	bin := string([]byte{0, 1, 2, 255, 254, '\r', '\n', 0})
	v1, v2 := map[string]string{"run.py": "print('v1')\n", "lib/util.py": utilV1, "start.sh": "#!/bin/sh\necho 1\n", "empty.txt": "", "logo.bin": bin}, map[string]string{
		"run.py": "print('v2 čćšđž')\n", "start.sh": "#!/bin/sh\necho 2\n", "new.sh": "#!/bin/sh\necho new\n", "novo čž/prazno.txt": "", "logo.bin": bin + strings.Repeat("x\x00", 300000)}
	for i, p := range odd {
		v1[p], v2[p] = fmt.Sprintf("jedan %d\n", i), fmt.Sprintf("dva čćšđž %d", i) // no newline at the end
	}
	e := newRealDeploy(t, "real-git", []string{"run.py", "lib/util.py"}, v1, v2)
	for p, content := range v1 {
		e.h.write(e.dir+"/"+p, content, "640")
	}
	e.h.sh("chmod 750 "+shellQuote(e.dir+"/start.sh"), "")
	in := e.check(t)
	if in.State != "update" || in.VersionMD.Version != "" {
		t.Fatalf("install: %+v", in)
	}
	st := e.states(t, in)
	for p := range v2 {
		if want := map[bool]string{true: "old", false: "missing"}[v1[p] != "" || p == "empty.txt"]; st[p] != want {
			t.Errorf("%q: %s, want %s", p, st[p], want)
		}
	}
	v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
	if code != 200 || v.State != "done" {
		t.Fatalf("update: %d %+v", code, v.Items[0])
	}
	for p, want := range v2 {
		if got := e.h.read(e.dir + "/" + p); got != want {
			t.Errorf("%q after the update: %q", p, truncateStr(got, 80))
		}
	}
	if got := e.h.sh("cd "+shellQuote(e.dir)+" && stat -c %a start.sh run.py new.sh", ""); got != "750\n640\n755\n" {
		t.Errorf("modes: %q", got)
	}
	if left := e.h.sh("find "+shellQuote(e.dir)+" -name '*.wrm-*'", ""); left != "" {
		t.Errorf("left behind: %s", left)
	}
	if in = e.check(t); in.State != "ok" || in.VersionMD.Version != "v1.2" {
		t.Fatalf("after the update: %s %+v", in.State, in.VersionMD)
	}
	bk := strings.Fields(e.h.sh("ls -d "+shellQuote(e.dir)+"/.deploy-bak/wrm-*/ | xargs -n1 basename", ""))
	if len(bk) != 1 {
		t.Fatalf("backups: %v", bk)
	}
	v, _ = e.run(t, map[string]interface{}{"kind": "rollback", "items": []map[string]interface{}{{"install_id": in.ID, "backup": bk[0]}}})
	if v.State != "done" {
		t.Fatalf("rollback: %+v", v.Items[0])
	}
	for p, want := range v1 {
		if got := e.h.read(e.dir + "/" + p); got != want {
			t.Errorf("%q after the rollback: %q", p, truncateStr(got, 80))
		}
	}
	if got := e.h.sh("cd "+shellQuote(e.dir)+" && ls -d new.sh 'novo čž' VERSION.md 2>/dev/null || true; stat -c %a start.sh", ""); got != "750\n" {
		t.Errorf("new files after the rollback: %q", got)
	}
}

// Long names in many files: every step has to fit into what the server's shell takes.
func TestRealGitDeployManyFiles(t *testing.T) {
	v1, v2 := map[string]string{"run.py": runV19, "lib/util.py": utilV1}, map[string]string{"run.py": runV110}
	const n = 200
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("static/%s/component-%04d.txt", strings.Repeat("dashboard-widgets/", 8), i)
		v1[p], v2[p] = "one\n", fmt.Sprintf("two %d\n", i)
	}
	e := newRealDeploy(t, "real-git-many", []string{"run.py", "lib/util.py"}, v1, v2)
	for p, content := range v1 {
		e.h.write(e.dir+"/"+p, content, "644")
	}
	updated := func() string {
		return strings.TrimSpace(e.h.sh("grep -rl '^two' "+shellQuote(e.dir)+"/static | wc -l", ""))
	}
	in := e.check(t)
	v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
	if code != 200 || v.State != "done" || updated() != fmt.Sprint(n) {
		t.Fatalf("update: %d, %s written, %+v", code, updated(), v.Items[0])
	}
	bk := strings.TrimSpace(e.h.sh("ls -d "+shellQuote(e.dir)+"/.deploy-bak/wrm-*/ | xargs -n1 basename", ""))
	if v, _ = e.run(t, map[string]interface{}{"kind": "rollback", "items": []map[string]interface{}{{"install_id": in.ID, "backup": bk}}}); v.State != "done" || updated() != "0" {
		t.Fatalf("rollback: %s left, %+v", updated(), v.Items[0])
	}
}

// An installation in a linked directory is found and updated in place; a file behind a linked
// directory inside it is told apart and never replaced.
func TestRealGitDeployLinks(t *testing.T) {
	v1, v2 := map[string]string{"run.py": runV19, "lib/util.py": utilV1}, map[string]string{"run.py": runV110, "lib/util.py": utilV1 + "# 2\n"}
	e := newRealDeploy(t, "real-git-links", []string{"run.py"}, v1, v2)
	real, shared := e.h.dir+"/data/demo-api-1", e.h.dir+"/shared/lib"
	e.h.write(real+"/run.py", runV19, "644")
	e.h.write(shared+"/util.py", utilV1, "644")
	e.h.sh("mkdir -p opt && ln -s ../data/demo-api-1 opt/demo-api && ln -s ../../shared/lib data/demo-api-1/lib", "")
	if code := e.u.jsonDo("POST", "/api/git/installs", map[string]interface{}{"conn_id": e.conn, "path": e.dir, "app": "demo-api"}, nil); code != 200 {
		t.Fatalf("add the installation: %d", code)
	}
	in := e.check(t)
	if st := e.states(t, in); st["run.py"] != "old" || st["lib/util.py"] != "linked" || in.Counts["linked"] != 1 {
		t.Fatalf("states: %v %v", st, in.Counts)
	}
	v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
	if code != 200 || v.State != "done" || e.h.read(real+"/run.py") != runV110 || e.h.read(shared+"/util.py") != utilV1 {
		t.Fatalf("update: %d %+v", code, v.Items[0])
	}
	if got := e.h.sh("readlink opt/demo-api data/demo-api-1/lib", ""); got != "../data/demo-api-1\n../../shared/lib\n" {
		t.Fatalf("the links were changed: %q", got)
	}
}

// A connection cut while the files are sent, and one cut while the checks run: WRM signs in
// again and puts the installation back, and the next update works.
func TestRealGitDeployConnectionCut(t *testing.T) {
	v1, v2 := map[string]string{"run.py": runV19, "lib/util.py": utilV1}, map[string]string{"run.py": runV110}
	const n = 60
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("static/file-%02d.txt", i)
		v1[p], v2[p] = "one\n", fmt.Sprintf("two %d\n", i)
	}
	e := newRealDeploy(t, "real-git-cut", []string{"run.py", "lib/util.py"}, v1, v2)
	p := newCutProxy(t, realURL(t, "WRM_REAL_SSH").Host)
	if _, err := db.Exec(`UPDATE connections SET host=? WHERE id=?`, p.addr, e.conn); err != nil {
		t.Fatal(err)
	}
	for q, content := range v1 {
		e.h.write(e.dir+"/"+q, content, "644")
	}
	in := e.check(t)
	left := func() string {
		return strings.TrimSpace(e.h.sh("cd "+shellQuote(e.dir)+"; grep -rl '^two' static | wc -l; find . -name '*.wrm-*' -o -path './.deploy-bak/wrm-*' -o -name VERSION.md", ""))
	}
	checking := e.h.dir + "/checking"
	for _, when := range []string{"[ $(ls -A " + shellQuote(e.dir) + "/static | grep -c wrm-tmp) -gt 20 ]", "[ -f " + shellQuote(checking) + " ]"} {
		cut := make(chan bool)
		go func() {
			e.h.sh("i=0; while [ $i -lt 1000 ]; do "+when+" && exit 0; i=$((i+1)); sleep 0.02; done", "")
			p.cut()
			close(cut)
		}()
		v, code := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}, "checks": map[string]string{"demo-api": "touch " + shellQuote(checking) + "; sleep 3"}})
		<-cut
		if it := v.Items[0]; code != 200 || (it.State != "failed" && it.State != "rolled_back") || strings.Contains(it.Error, "FAILED") || it.MadeBackup != "" {
			t.Errorf("cut when %s: %d %s %s %+v", when, code, it.State, it.Error, it.Log)
		}
		if got := left(); got != "0" {
			t.Errorf("cut when %s, left on the server: %s", when, got)
		}
	}
	v, _ := e.run(t, map[string]interface{}{"kind": "update", "items": []map[string]interface{}{{"install_id": in.ID}}})
	if got := left(); v.State != "done" || !strings.HasPrefix(got, fmt.Sprint(n)) {
		t.Fatalf("the next update: %+v, %s", v.Items[0], got)
	}
}

// ─── Server management (WRM_REAL_BMC, WRM_REAL_IPMI) ───

type realBMC struct {
	*testClient
	conn, jump int
}

func newRealBMC(t *testing.T, name string) *realBMC {
	b := &realBMC{testClient: newTestUser(t, newTestServer(t), name, true)}
	b.conn = b.addConnection("demo-server", "192.0.2.10")
	if os.Getenv("WRM_REAL_SSH") != "" {
		b.jump = b.addReal("demo-jump", "SSH", realURL(t, "WRM_REAL_SSH"), nil)
	}
	return b
}

func (b *realBMC) set(kind, host, pass string, viaJump bool) {
	b.t.Helper()
	body := map[string]interface{}{"name": "demo-server", "host": "192.0.2.10",
		"bmc": map[string]interface{}{"type": kind, "host": host, "username": "wrm", "password": pass, "via_jump": viaJump}}
	if viaJump {
		body["jump_id"] = b.jump
	}
	if code := b.jsonDo("PUT", fmt.Sprintf("/api/connections/%d", b.conn), body, nil); code != 200 {
		b.t.Fatalf("set the BMC: %d", code)
	}
}

func (b *realBMC) status() (st bmcStatus, errText string) {
	var out struct {
		bmcStatus
		Error string `json:"error"`
	}
	b.jsonDo("GET", fmt.Sprintf("/api/connections/%d/bmc", b.conn), nil, &out)
	return out.bmcStatus, out.Error
}

func (b *realBMC) do(action string) string {
	var out struct {
		Error string `json:"error"`
	}
	b.jsonDo("POST", fmt.Sprintf("/api/connections/%d/bmc", b.conn), map[string]string{"action": action}, &out)
	return out.Error
}

func (b *realBMC) want(power string) {
	b.t.Helper()
	var st bmcStatus
	var errText string
	waitUntil(b.t, "power "+power, func() bool { st, errText = b.status(); return errText != "" || st.Power == power })
	if errText != "" {
		b.t.Fatalf("waiting for power %s: %s", power, errText)
	}
}

func TestRealRedfish(t *testing.T) {
	u := realURL(t, "WRM_REAL_BMC")
	pass, _ := u.User.Password()
	b := newRealBMC(t, "real-redfish")
	for _, viaJump := range []bool{false, true} {
		if viaJump && b.jump == 0 {
			continue
		}
		b.set("redfish", u.Host, pass, viaJump)
		st, errText := b.status()
		if errText != "" || st.Power == "unknown" || len(st.Actions) == 0 || st.BMCFirmware == "" {
			t.Fatalf("status (jump host %v): %s %+v", viaJump, errText, st)
		}
		if e := b.do("on"); e != "" {
			t.Fatalf("on: %s", e)
		}
		b.want("on")
		for _, step := range [][2]string{{"shutdown", "off"}, {"on", "on"}, {"reset", "on"}, {"off", "off"}, {"on", "on"}} {
			if e := b.do(step[0]); e != "" {
				t.Fatalf("%s: %s", step[0], e)
			}
			b.want(step[1])
		}
		if e := b.do("nmi"); !strings.Contains(e, "not supported") { // offered by the emulator, but refused
			t.Errorf("nmi: %q", e)
		}
	}
	b.set("redfish", u.Host, "not-"+pass, false)
	if _, e := b.status(); !strings.Contains(e, "refused the login") {
		t.Errorf("wrong password: %s", e)
	}
	b.set("redfish", u.Host, pass, false)
	key := "bmc://" + normalizeHostKeyHost(u.Host)
	if r, _ := db.Exec(`UPDATE known_hosts SET fingerprint='SHA256:other' WHERE host=?`, key); r != nil {
		if n, _ := r.RowsAffected(); n != 1 {
			t.Errorf("the certificate was not pinned: %d", n)
		}
	}
	if _, e := b.status(); !strings.Contains(e, "HOST KEY VERIFICATION FAILED") {
		t.Errorf("changed certificate: %s", e)
	}
	b.set("redfish", "127.0.0.1:1", pass, false)
	if _, e := b.status(); !strings.Contains(e, "not reachable") {
		t.Errorf("closed port: %s", e)
	}
}

// ipmi_sim does not answer ipmitool's question about cipher suites, so each command takes 7 seconds.
func TestRealIPMI(t *testing.T) {
	u := realURL(t, "WRM_REAL_IPMI")
	pass, _ := u.User.Password()
	b := newRealBMC(t, "real-ipmi")
	for _, viaJump := range []bool{false, true} {
		if viaJump && b.jump == 0 {
			continue
		}
		b.set("ipmi", u.Host, pass, viaJump)
		for _, step := range [][2]string{{"off", "off"}, {"on", "on"}} {
			if e := b.do(step[0]); e != "" {
				t.Fatalf("%s (jump host %v): %s", step[0], viaJump, e)
			}
			if st, e := b.status(); e != "" || st.Power != step[1] || st.BMCFirmware != "9.08" {
				t.Fatalf("status (jump host %v): %s %+v", viaJump, e, st)
			}
		}
		b.set("ipmi", u.Host, "not-"+pass, viaJump)
		if _, e := b.status(); !strings.Contains(e, "Unable to establish IPMI v2 / RMCP+ session") {
			t.Errorf("wrong password (jump host %v): %s", viaJump, e)
		}
	}
	b.set("ipmi", "127.0.0.1:9", pass, false)
	if _, e := b.status(); !strings.Contains(e, "Unable to establish IPMI v2 / RMCP+ session") {
		t.Errorf("nobody answers: %s", e)
	}
}

// ─── Several nodes on one PostgreSQL database (WRM_REAL_NODES) ───

type realNode struct {
	n    int
	addr string
	env  []string
	cmd  *exec.Cmd
	log  bytes.Buffer
	done chan bool
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func (n *realNode) start(t *testing.T, bin string, extra ...string) {
	t.Helper()
	n.log.Reset()
	n.cmd = exec.Command(bin)
	n.cmd.Env = append(append(os.Environ(), n.env...), extra...)
	n.cmd.Stdout, n.cmd.Stderr = &n.log, &n.log
	if err := n.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	n.done = make(chan bool)
	go func(cmd *exec.Cmd, done chan bool) { cmd.Wait(); close(done) }(n.cmd, n.done)
}

func (n *realNode) kill() { n.cmd.Process.Kill(); <-n.done }

// client is the browser of c at this node.
func (n *realNode) client(c *testClient) *testClient {
	v := *c
	v.srv = &httptest.Server{URL: "http://" + n.addr}
	return &v
}

// Three WRM processes: a session made at one works at all, terminals run at the user's home
// node, another node takes over when the leader is killed, and a node with another key stays out.
func TestRealNodes(t *testing.T) {
	u := realURL(t, "WRM_REAL_NODES")
	dir := t.TempDir()
	run := func(name string, args ...string) {
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
	}
	bin, dbName, key := filepath.Join(dir, "wrm"), fmt.Sprintf("wrm_real_%d", time.Now().UnixNano()), filepath.Join(dir, "key")
	run("go", "build", "-o", bin, ".")
	run("psql", "-q", u.String()+"/postgres", "-c", "CREATE DATABASE "+dbName)
	writeFile(t, key, randomToken(32))
	os.Chmod(key, 0o600)
	nodes := make([]*realNode, 3)
	for i := range nodes {
		n := &realNode{n: i + 1, addr: freeAddr(t)}
		_, port, _ := net.SplitHostPort(n.addr)
		n.env = []string{"PORT=" + port, "LISTEN_ADDR=" + n.addr, fmt.Sprintf("DB_PATH=%s/%d/wrm.db", dir, n.n), "DB_URL=" + u.String() + "/" + dbName + "?sslmode=disable",
			"WRM_DB_INSECURE=1", fmt.Sprintf("WRM_NODE=node-%d", n.n), "WRM_NODE_LISTEN=" + freeAddr(t), "ENCRYPTION_KEY_FILE=" + key, "WRM_INSTALL_PROFILE=server"}
		os.MkdirAll(fmt.Sprintf("%s/%d", dir, n.n), 0o700)
		nodes[i] = n
	}
	ok := func(c *testClient) bool {
		req, _ := http.NewRequest("GET", c.srv.URL+"/api/auth/me", nil)
		if c.cookie != nil {
			req.AddCookie(c.cookie)
		}
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200 || c.cookie == nil && resp.StatusCode == 401
	}
	t.Cleanup(func() {
		for _, n := range nodes {
			if n.cmd != nil {
				n.kill()
			}
			if t.Failed() {
				t.Logf("node-%d:\n%s", n.n, n.log.String())
			}
		}
	})
	guest := &testClient{t: t}
	for _, n := range nodes {
		n.start(t, bin)
		waitUntil(t, "start of a node", func() bool { return ok(n.client(guest)) })
	}
	body, _ := json.Marshal(map[string]string{"username": "demo", "password": randomToken(16) + "aA1!", "setup_code": strings.TrimSpace(readFile(t, dir+"/2/"+setupCodeFile))})
	demo := nodes[1].client(&testClient{t: t, cookie: &http.Cookie{Name: "none", Value: "x"}})
	resp := demo.do("POST", "/api/auth/register", bytes.NewReader(body), "application/json")
	defer resp.Body.Close()
	if answer, _ := io.ReadAll(resp.Body); resp.StatusCode >= 300 || len(resp.Cookies()) == 0 {
		t.Fatalf("the first administrator: %d %s", resp.StatusCode, answer)
	}
	demo.cookie = resp.Cookies()[0]
	for _, n := range nodes {
		waitUntil(t, "the session at another node", func() bool { return ok(n.client(demo)) })
	}
	ssh := nodes[0].client(demo).addReal("demo-ssh", "SSH", realURL(t, "WRM_REAL_SSH"), nil)
	for i, n := range nodes {
		tc := n.client(demo).openTerminal(ssh)
		tc.send(fmt.Sprintf("echo node-$((%d+0))-čćšđž\n", i))
		tc.waitFor(fmt.Sprintf("node-%d-čćšđž", i))
	}
	view := struct {
		Leader string `json:"leader"`
		Nodes  []struct {
			Name, State string
		} `json:"nodes"`
	}{}
	nodes[0].client(demo).jsonDo("GET", "/api/admin/nodes", nil, &view)
	if len(view.Nodes) != 3 || view.Leader != "node-1" {
		t.Fatalf("nodes: %+v", view)
	}
	nodes[0].kill()
	waitUntil(t, "a new leader", func() bool {
		if !ok(nodes[1].client(demo)) {
			return false
		}
		nodes[1].client(demo).jsonDo("GET", "/api/admin/nodes", nil, &view)
		return view.Leader == "node-2" || view.Leader == "node-3"
	})
	tc := nodes[2].client(demo).openTerminal(ssh)
	tc.send("echo after-$((40+2))\n")
	tc.waitFor("after-42")

	other := filepath.Join(dir, "other-key")
	writeFile(t, other, randomToken(32))
	os.Chmod(other, 0o600)
	nodes[0].start(t, bin, "ENCRYPTION_KEY_FILE="+other)
	select {
	case <-nodes[0].done:
		if !strings.Contains(nodes[0].log.String(), "not the key this database is encrypted with") {
			t.Errorf("refused, but why? %s", nodes[0].log.String())
		}
	case <-time.After(time.Minute):
		t.Fatal("a node with another key runs")
	}
	nodes[0].start(t, bin)
	waitUntil(t, "node-1 back", func() bool { return ok(nodes[0].client(demo)) })
}
