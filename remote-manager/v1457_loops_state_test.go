package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// v14.57.0: state of the whole installation with several nodes: alarms, lockdown, keys, the setup
// code, updates and the security page.

func TestV1457LoopsFailedSignIns(t *testing.T) {
	newV1454DB(t)
	alertFailures.Lock()
	hits, fired := alertFailures.hits, alertFailures.fired
	alertFailures.hits, alertFailures.fired = map[string][]time.Time{}, map[string]time.Time{}
	alertFailures.Unlock()
	t.Cleanup(func() {
		alertFailures.Lock()
		alertFailures.hits, alertFailures.fired = hits, fired
		alertFailures.Unlock()
	})
	limit := settingInt("alert_failed_signins")
	in := alertInput{Action: "auth.login_failed", Username: "loops-alarm", IP: "203.0.113.57"}
	alarms := func() string {
		return loopText(t, `SELECT COUNT(*) FROM audit_log WHERE action='security.alert' AND details LIKE '%203.0.113.57%'`)
	}
	c := loopNode(t, "node-1", false, "node-2")
	for i := 0; i < limit; i++ {
		alertCheck(in)
	}
	alertFailures.Lock()
	n := len(alertFailures.hits)
	alertFailures.Unlock()
	if n != 0 || alarms() != "0" {
		t.Errorf("a node that is not the leader counted by itself (%d)", n)
	}
	// The leader counts its own and those of the others.
	c.setLeader(true)
	for i := 0; i < limit-1; i++ {
		nodeMessages[msgFailedSignIn](nodeMessage{Kind: msgFailedSignIn, Data: jsonMarshal(in)})
	}
	if got := alarms(); got != "0" {
		t.Errorf("%s alarms below the limit", got)
	}
	alertCheck(in)
	if got := alarms(); got != "2" { // one for the address, one for the account
		t.Errorf("%s alarms at the limit, want 2", got)
	}
}

func TestV1457LoopsLockdownOfOneNode(t *testing.T) {
	newV1454DB(t)
	c := loopNode(t, "node-1", true, "node-2")
	info := func(on string, age int64) {
		n := c.nodes["node-2"]
		n.Info, n.Age = `{"host":"b","lockdown":`+on+`}`, age
		loopStart(c, "node-2", &n)
	}
	info("false", 0)
	if st, err := effectiveLockdown(); err != nil || st.On {
		t.Fatalf("%+v %v", st, err)
	}
	info("true", 0)
	st, err := effectiveLockdown()
	if err != nil || !st.On || st.Source != "env" || !strings.Contains(st.Reason, "node-2") {
		t.Errorf("the lockdown of another node does not count here: %+v %v", st, err)
	}
	info("true", 3600)
	if st, _ := effectiveLockdown(); st.On {
		t.Error("the lockdown of a node that is gone still counts")
	}
}

func TestV1457LoopsWrongKey(t *testing.T) {
	newV1454DB(t)
	key, source, current := encryptionKey, encryptionKeySource, currentDataKey
	t.Cleanup(func() { encryptionKey, encryptionKeySource, currentDataKey = key, source, current })
	for _, v := range []string{"WRM_KEYSTORE", "ENCRYPTION_KEY_FILE"} {
		t.Setenv(v, "")
	}
	start := func(k string) error {
		t.Setenv("ENCRYPTION_KEY", k)
		return startEncryptionKey()
	}
	first, other := strings.Repeat("a1", 32), strings.Repeat("b2", 32)
	if err := start(first); err != nil {
		t.Fatal(err)
	}
	if getInternal(keyCheckSetting) != keyCheckValue(encryptionKey) {
		t.Error("the check value is missing")
	}
	if err := start(other); err == nil {
		t.Error("a single server started with another key than before")
	}
	setInternal(keyCheckSetting, "") // a database of an older version
	polExec(t, `UPDATE users SET totp_secret=? WHERE id=?`, encryptValue("JBSWY3DPEHPK3PXP"), polUser(t, "loops-key", false))
	loopNode(t, "node-1", true, "node-2")
	if err := start(other); err == nil {
		t.Fatal("a node with a key that does not open the database started")
	}
	if err := start(first); err != nil {
		t.Fatal(err)
	}
	if getInternal(keyCheckSetting) != keyCheckValue(encryptionKey) {
		t.Error("the check value is missing")
	}
	// Also when nothing is encrypted that could tell.
	polExec(t, `UPDATE users SET totp_secret=''`)
	if err := start(other); err == nil {
		t.Error("a node with another key than the first one started")
	}
}

func TestV1457LoopsPreviousKeys(t *testing.T) {
	newV1454DB(t)
	node := func(name string) {
		t.Helper()
		polExec(t, `INSERT INTO cluster_nodes (name, stopped) VALUES (?,1) ON CONFLICT(name) DO NOTHING`, name)
	}
	node("node-1")
	node("node-2")
	rotated := func(old string) {
		t.Helper()
		if err := setInternal(previousKeysSetting, encryptValue(string(jsonMarshal([]string{strings.Repeat(old, 32)})))); err != nil {
			t.Fatal(err)
		}
	}
	rotated("01")
	previous := func() bool { return getInternal(previousKeysSetting) != "" }
	c := loopNode(t, "node-1", true)
	finishEncryptedFiles()
	finishEncryptedFiles() // it started twice
	if !previous() {
		t.Fatal("the first node forgot the key that the files of the other one need")
	}
	c.name = "node-2"
	finishEncryptedFiles()
	if previous() || getInternal(previousDoneSetting) != "" {
		t.Error("the previous key stays although every node converted its files")
	}
	// The next rotation asks every node again.
	rotated("02")
	finishEncryptedFiles()
	rotated("03")
	c.name = "node-1"
	finishEncryptedFiles()
	if !previous() {
		t.Error("node-2 has not started since the last rotation")
	}
	cluster = nil // one server: at once
	finishEncryptedFiles()
	if previous() {
		t.Error("a single server keeps the previous key")
	}
}

func TestV1457LoopsHeartbeatRow(t *testing.T) {
	newV1454DB(t)
	stop := make(chan struct{})
	close(stop)
	rows := func() string { return loopText(t, `SELECT COUNT(*) FROM server_heartbeat`) }
	loopNode(t, "node-1", true, "node-2", "node-3")
	polExec(t, `INSERT INTO cluster_nodes (name, stopped) VALUES ('node-1',1), ('node-2',0), ('node-3',1), ('crashed',0)`)
	runServerHeartbeat(stop)
	endNodesHeartbeat()
	if rows() != "1" {
		t.Error("the row went although another node runs: command line tools would think that WRM is stopped")
	}
	// Both nodes stop at the same moment: this one still has the other in its list.
	polExec(t, `UPDATE cluster_nodes SET stopped=1 WHERE name='node-2'`)
	endNodesHeartbeat()
	if rows() != "0" {
		t.Error("the row stays after the last node")
	}
	cluster = nil
	runServerHeartbeat(stop)
	endNodesHeartbeat()
	if rows() != "0" {
		t.Error("the row of a single server stays")
	}
}

func TestV1457LoopsSetupCode(t *testing.T) {
	newV1454DB(t)
	setupCode.Lock()
	code, path := setupCode.code, setupCode.path
	setupCode.Unlock()
	t.Cleanup(func() { setupCode.Lock(); setupCode.code, setupCode.path = code, path; setupCode.Unlock() })
	if sharedSetupCode("ONE") != "ONE" || getInternal(setupCodeSetting) != "" {
		t.Error("a single server keeps its code for itself")
	}
	loopNode(t, "node-1", true, "node-2")
	if a, b := sharedSetupCode("AAAA"), sharedSetupCode("BBBB"); a != "AAAA" || b != "AAAA" {
		t.Errorf("two nodes print %s and %s", a, b)
	}
	if strings.Contains(getInternal(setupCodeSetting), "AAAA") {
		t.Error("the code is stored in the clear")
	}
	file := filepath.Join(t.TempDir(), "setup-code.txt")
	os.WriteFile(file, []byte("AAAA"), 0o600)
	setupCode.Lock()
	setupCode.code, setupCode.path = "AAAA", file
	setupCode.Unlock()
	active := func() bool { setupCode.Lock(); defer setupCode.Unlock(); return setupCode.code != "" }
	followSetupCode()
	if !active() {
		t.Error("the code went without an account")
	}
	polUser(t, "loops-setup", true) // made at another node
	followSetupCode()
	if _, err := os.Stat(file); active() || err == nil || getInternal(setupCodeSetting) != "" {
		t.Error("the code still works after the first account")
	}
}

func TestV1457LoopsSettingsWake(t *testing.T) {
	newV1454DB(t)
	for len(settingsWake) > 0 {
		<-settingsWake
	}
	for i := 0; i < 5; i++ {
		nodeMessages[msgSettings](nodeMessage{Kind: msgSettings})
	}
	if len(settingsWake) != 1 {
		t.Errorf("%d rounds wait for five changes", len(settingsWake))
	}
	<-settingsWake
}

func TestV1457LoopsHomesGivenBack(t *testing.T) {
	newV1454DB(t)
	c := loopNode(t, "node-1", true, "node-2")
	var here, there int // users the leader would keep, and those it would give to the other node
	for i := 0; here == 0 || there == 0; i++ {
		id := polUser(t, "loops-home-"+string(rune('a'+i)), false)
		if c.choose(id) == "node-1" {
			here = id
		} else {
			there = id
		}
	}
	homes := func() string { return loopList(t, `SELECT user_id FROM cluster_homes ORDER BY user_id`) }
	loopHome(t, here, "node-1")
	loopHome(t, there, "node-1")
	runsHere(here) // background work asks all the time
	runsHere(there)
	c.homes.touch(there)
	before := homes()
	c.giveBackHomes()
	if homes() != before {
		t.Error("the home of somebody who works here went")
	}
	c.homes.Lock()
	c.homes.seen[there] = time.Now().Add(-2 * clusterHomeIdle)
	c.homes.Unlock()
	c.giveBackHomes()
	if got := homes(); got != itoa(here) {
		t.Errorf("homes at node-1: %s, want only %d: background work alone does not hold a home at the wrong node", got, here)
	}
	if runsHere(there) || !runsHere(here) {
		t.Error("the leader did not put the user where it wants them")
	}
}

func TestV1457LoopsSelfUpdateRefused(t *testing.T) {
	e := newUpdateEnv(t)
	id, _ := strconv.Atoi(loopText(t, `SELECT id FROM users WHERE is_admin=1 AND disabled=0 ORDER BY id DESC LIMIT 1`))
	before := updateBlocked()
	node := loopNode(t, "node-1", true, "node-2")
	loopHome(t, id, "node-1")
	t.Cleanup(func() { db.Exec(`DELETE FROM cluster_homes`) })
	if st := updateStatus(nil, id); st["blocked"] != "nodes" || st["nodes"] != true || st["can_update"] != false || st["rollback"] != nil {
		t.Errorf("%v", st)
	}
	for _, path := range []string{"apply", "rollback", "restart"} {
		var out struct{ Error string }
		if code := e.admin.jsonDo("POST", "/api/update/"+path, map[string]string{"version": "v11.8.0"}, &out); code != 409 || !strings.Contains(out.Error, "stop all") {
			t.Errorf("%s: %d %s", path, code, out.Error)
		}
	}
	if code := e.admin.jsonDo("POST", "/api/admin/security/https-self-signed", map[string]string{}, nil); code != 409 {
		t.Errorf("a certificate for one of several nodes: %d", code)
	}
	loopStart(node, "node-2", nil)
	if otherNodesRun() || updateBlocked() != before {
		t.Error("the last running node may update itself")
	}
}

func TestV1457LoopsPosture(t *testing.T) {
	newV1454DB(t)
	if nodesPosture(true) != nil {
		t.Error("one server has no checks about nodes")
	}
	polSettings(t, map[string]string{"session_recording": "1", "file_storage": "local"})
	c := loopNode(t, "node-1", true, "node-2", "node-3")
	info := func(node string, env map[string]string) {
		n := c.nodes[node]
		n.Info = string(jsonMarshal(map[string]interface{}{"env": env}))
		loopStart(c, node, &n)
	}
	t.Setenv("WRM_TURN_PUBLIC_IP", "192.0.2.10") // belongs to the machine
	t.Setenv("WRM_REQUIRE_2FA", "all")
	same := clusterConfigEnv()
	print := clusterConfigPrint()
	if same["WRM_REQUIRE_2FA"] == "" || same["WRM_TURN_PUBLIC_IP"] != "" || strings.Contains(string(jsonMarshal(same)), `"all"`) {
		t.Errorf("fingerprints: %v", same)
	}
	info("node-2", same)
	info("node-3", same)
	check := func(id string) postureCheck {
		for _, c := range nodesPosture(true) {
			if c.ID == id {
				return c
			}
		}
		return postureCheck{}
	}
	if got := check("node_config"); got.Status != "ok" {
		t.Errorf("%+v", got)
	}
	t.Setenv("WRM_REQUIRE_2FA", "off")
	t.Setenv("WRM_LOCKDOWN", "0")
	info("node-3", clusterConfigEnv())
	if got := check("node_config"); got.Status != "bad" || got.Value != "node-2: WRM_LOCKDOWN, WRM_REQUIRE_2FA" {
		t.Errorf("%+v", got)
	}
	if clusterConfigPrint() == print {
		t.Error("the fingerprint did not change")
	}
	if got := check("node_recordings"); got.Status != "bad" || got.Value != "local" {
		t.Errorf("recordings on local disks: %+v", got)
	}
	polSettings(t, map[string]string{"file_storage": "s3"})
	if got := check("node_recordings"); got.Status != "ok" {
		t.Errorf("recordings in the file storage: %+v", got)
	}
	if got := check("node_siem_file"); got.ID != "" {
		t.Errorf("no file, but %+v", got)
	}
	polExec(t, `INSERT INTO siem_destinations (name, kind, url, enabled) VALUES ('loops','jsonl','/var/log/wrm/audit.jsonl',1)`)
	if got := check("node_siem_file"); got.Status != "warn" || got.Count != 1 {
		t.Errorf("%+v", got)
	}
	post := securityPosture(httptest.NewRequest("GET", "/api/admin/security", nil))
	if post["node"] != "node-1" {
		t.Errorf("the answering node is %v", post["node"])
	}
}

func TestV1457LoopsDoctor(t *testing.T) {
	newV1454DB(t)
	for _, v := range []string{clusterNodeEnv, clusterListenEnv, clusterAddressEnv} {
		t.Setenv(v, "")
	}
	if c := doctorNodes(db); c != nil {
		t.Errorf("one server has no nodes: %+v", c)
	}
	t.Setenv(clusterListenEnv, "127.0.0.1:19511")
	if c := doctorNodes(db); c == nil || c.Status != "fail" || !strings.Contains(c.Detail, clusterNodeEnv) {
		t.Errorf("a port without a name: %+v", c)
	}
	t.Setenv(clusterListenEnv, "")
	if !dbPostgres {
		return
	}
	t.Setenv("DB_URL", "postgres://wrm@db.example.com/wrm")
	node := func(name string, leader, stopped, age int) {
		polExec(t, `INSERT INTO cluster_nodes (name, version, leader, stopped, beat_at) VALUES (?,'v14.57.0',?,?,`+clusterNow+`-?)`, name, leader, stopped, age)
	}
	node("node-1", 1, 0, 3)
	node("node-3", 0, 1, 9000)
	if c := doctorNodes(db); c == nil || c.Status != "warn" || !strings.Contains(c.Fix, clusterNodeEnv+" is not set") {
		t.Errorf("a server that is no node next to one: %+v", c)
	}
	t.Setenv(clusterNodeEnv, "node-1")
	t.Setenv(clusterListenEnv, "127.0.0.1:19511")
	t.Setenv("ENCRYPTION_KEY", strings.Repeat("ab", 32))
	if c := doctorNodes(db); c == nil || c.Status != "ok" || c.Detail != "node-1 runs v14.57.0; node-3 is stopped; the leader is node-1" {
		t.Errorf("%+v", c)
	}
	node("node-2", 0, 0, 300)
	if c := doctorNodes(db); c == nil || c.Status != "warn" || !strings.Contains(c.Detail, "node-2 does not answer since 5m0s") {
		t.Errorf("%+v", c)
	}
}
