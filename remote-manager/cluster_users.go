package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// ─── WHAT ELSE A NODE HAS OF ITS USERS (see cluster.go) ──
//
// Besides the live things (live_access.go) a node has work and secrets of a user in its memory, and
// files on its disk: the Medium configuration with its SSH keys, and the Bitwarden profile. The
// files are not copied. So a user with files keeps the home, and gets it back after an outage of
// the node.
//
// cluster_files names the nodes that have the files: node for Medium, vault for the Bitwarden
// profile. It is written together with the files, and it alone decides. A deploy-config that is on
// this disk from an earlier time, while the table names another node, is an old version: it is not
// used, and the page says where the newest one is.

func initClusterFilesSchema() {
	ensureTable("cluster_files", `CREATE TABLE IF NOT EXISTS cluster_files (
		user_id INTEGER PRIMARY KEY,
		node TEXT NOT NULL DEFAULT '',
		since TEXT NOT NULL DEFAULT '',
		previous TEXT NOT NULL DEFAULT '',
		vault TEXT NOT NULL DEFAULT ''
	)`, "user_id", "node", "since")
	db.Exec(`ALTER TABLE cluster_files ADD COLUMN previous TEXT NOT NULL DEFAULT ''`) // node before, until the new deploy-config is accepted
	db.Exec(`ALTER TABLE cluster_files ADD COLUMN vault TEXT NOT NULL DEFAULT ''`)
	ensureTable("cluster_drafts", `CREATE TABLE IF NOT EXISTS cluster_drafts (
		id TEXT PRIMARY KEY,
		node TEXT NOT NULL DEFAULT '',
		content TEXT NOT NULL DEFAULT '',
		since TEXT NOT NULL DEFAULT ''
	)`, "id", "node", "content", "since") // addons_nodes.go
}

func init() {
	things := clusterBusyUsers
	clusterBusyUsers = func() map[int]bool {
		busy := things()
		for id := range usersWithWork() {
			busy[id] = true
		}
		for id := range usersWithFiles() {
			busy[id] = true
		}
		if c := cluster; c != nil { // giveBackHomes asks every five minutes
			c.returnToFiles(busy)
		}
		return busy
	}
	clusterLeftUsers = func(users map[int]bool) {
		go func() { // the heartbeat does not wait for programs that end
			defer recoverGo("users with another home")
			leaveUsers(users)
		}()
	}
}

// usersWithWork are the users for whom this node does or keeps something that a new home would not
// have.
func usersWithWork() map[int]bool {
	busy := map[int]bool{}
	mcpConns.Lock()
	for _, c := range mcpConns.m {
		busy[c.userID] = true
	}
	mcpConns.Unlock()
	aiLaterStore.Lock()
	for _, o := range aiLaterStore.open {
		busy[o.s.UserID] = true
	}
	aiLaterStore.Unlock()
	rotationJobs.Lock()
	jobs := map[int]*rotationJob{}
	for id, j := range rotationJobs.m {
		jobs[id] = j
	}
	rotationJobs.Unlock()
	for id, j := range jobs {
		if j.snapshot()["running"] == true { // it is at the home of the credential's owner
			var owner int
			db.QueryRow(`SELECT owner_id FROM credentials WHERE id=?`, id).Scan(&owner)
			busy[owner] = true
		}
	}
	gitLive.Lock()
	for id := range gitLive.busy {
		busy[id] = true
	}
	gitLive.Unlock()
	gitRunning.Lock()
	for id := range gitRunning.m {
		busy[id] = true
	}
	gitRunning.Unlock()
	gitRelayJobs.Lock()
	for _, j := range gitRelayJobs.m {
		if j.ctx.Err() == nil {
			busy[j.UserID] = true
		}
	}
	gitRelayJobs.Unlock()
	mdJobs.Lock()
	for id := range mdJobs.active {
		busy[id] = true
	}
	mdJobs.Unlock()
	mdRuns.Lock()
	for id := range mdRuns.active {
		busy[id] = true
	}
	mdRuns.Unlock()
	return busy
}

// leaveUsers ends and forgets what this node still has of users whose home is another node now.
func leaveUsers(users map[int]bool) {
	mine := func(id int) bool { return users[id] }
	aiLaterForget(mine)
	mcpDropConns(func(c *mcpConn) bool { return mine(c.userID) })
	tunnelMgr.forget(users)
	const why = "the WRM node lost its connection for a while"
	for id := range users {
		gitLive.Lock()
		run := gitLive.runs[gitLive.busy[id]]
		gitLive.Unlock()
		if run != nil {
			run.set(func() { run.cancel = true })
		}
		if j := currentGitJob(id); j != nil {
			j.cancel()
		}
		mdCancelUserJobsHere(id, why)
		mediumStop(id)
		forgetBitwardenKey(id)
	}
	gitRelayJobs.Lock()
	for id, j := range gitRelayJobs.m {
		if mine(j.UserID) {
			j.cancel()
			delete(gitRelayJobs.m, id)
		}
	}
	gitRelayJobs.Unlock()
	addonApps.Lock()
	for k, t := range addonApps.tickets {
		if mine(t.uid) {
			delete(addonApps.tickets, k)
		}
	}
	addonApps.Unlock()
}

// onThisNode adds the name of this node to the state of something that is installed on one machine.
// The page shows it next to the button. Without nodes nothing is added.
func onThisNode(state map[string]interface{}) map[string]interface{} {
	if clusterOn() {
		state["node"] = clusterNodeName()
	}
	return state
}

// notOnThisNode completes "is not installed", for people whose administrator sees it installed on
// another node.
func notOnThisNode() string {
	if !clusterOn() {
		return ""
	}
	return " on the node " + clusterNodeName()
}

// ── files on the disk of a node ──

// usersWithFiles are the users whose files are at this node.
func usersWithFiles() map[int]bool {
	out := map[int]bool{}
	c := cluster
	if c == nil {
		return out
	}
	c.claimFiles(c.homes.isMine)
	here := usersWithFolder(mediumUserDir)
	for id := range usersWithFolder(bitwardenDir) {
		here[id] = true
	}
	elsewhere := map[int]bool{}
	if err := eachRow(`SELECT user_id, node, vault FROM cluster_files`, func(row rowScanner) error {
		var id int
		var medium, vault string
		err := row.Scan(&id, &medium, &vault)
		elsewhere[id] = nonEmpty(medium, vault) != c.name // the way back to Medium goes before the one to the vault
		return err
	}); err != nil { // unknown: the homes stay
		return here
	}
	for id := range here {
		if there, known := elsewhere[id]; known && !there {
			out[id] = true
		}
	}
	return out
}

// usersWithFolder are the users who have something in their folder on this disk.
func usersWithFolder(dirOf func(uid int) string) map[int]bool {
	out := map[int]bool{}
	root := filepath.Dir(dirOf(1))
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, e := range entries {
		id, err := strconv.Atoi(e.Name())
		if err != nil || id <= 0 || !e.IsDir() {
			continue
		}
		if files, err := os.ReadDir(filepath.Join(root, e.Name())); err == nil && len(files) > 0 {
			out[id] = true
		}
	}
	return out
}

// claimUserFiles is done at the start: the files from the time before there were nodes are at the
// first node that has them.
func (c *clusterState) claimUserFiles() {
	c.claimFiles(func(int) bool { return true })
	claimDrafts()
}

// claimFiles writes down files on this disk that are at no node yet.
func (c *clusterState) claimFiles(of func(user int) bool) {
	note := func(dirOf func(int) string, q string) {
		for id := range usersWithFolder(dirOf) {
			if !of(id) {
				continue
			}
			if _, err := db.Exec(q, id, c.name, nowRFC()); err != nil {
				logLine("node %s: note where the files of user %d are: %v", c.name, id, err)
			}
		}
	}
	note(mediumUserDir, `INSERT INTO cluster_files (user_id, node, since) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET node=excluded.node, since=excluded.since WHERE cluster_files.node=''`)
	note(bitwardenDir, `INSERT INTO cluster_files (user_id, vault, since) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET vault=excluded.vault WHERE cluster_files.vault=''`)
}

// noteMediumFiles is called right after files of Medium were written here: from now on these are
// the ones that count, for all nodes.
func noteMediumFiles(user int) error {
	c := cluster
	if c == nil {
		db.Exec(`DELETE FROM cluster_files WHERE user_id=?`, user) // from the time when WRM had nodes; out of date now
		return nil
	}
	_, err := db.Exec(`INSERT INTO cluster_files (user_id, node, since) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET previous=cluster_files.node, node=excluded.node, since=excluded.since WHERE cluster_files.node<>excluded.node`, user, c.name, nowRFC())
	return err
}

// acceptMediumFiles: the deploy-config that was imported here is in use now.
func acceptMediumFiles(user int) {
	if clusterOn() {
		db.Exec(`UPDATE cluster_files SET previous='' WHERE user_id=? AND previous<>''`, user)
	}
}

// refuseMediumFiles: the deploy-config that was imported here was refused, and there is no other one
// here. The one at the node before stays in use.
func refuseMediumFiles(user int) error {
	c := cluster
	if c == nil {
		return nil
	}
	_, err := db.Exec(`UPDATE cluster_files SET node=previous, previous='' WHERE user_id=? AND node=? AND previous<>''`, user, c.name)
	return err
}

// noteVault is called after the Bitwarden vault was unlocked here.
func noteVault(user int) {
	c := cluster
	if c == nil {
		return
	}
	if _, err := db.Exec(`INSERT INTO cluster_files (user_id, vault, since) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET vault=excluded.vault WHERE cluster_files.vault<>excluded.vault`, user, c.name, nowRFC()); err != nil {
		logLine("node %s: note where the vault of user %d is: %v", c.name, user, err)
	}
}

const viewVaults = "vaults" // []string: this node, if the vault of the user is unlocked here

func init() {
	nodeViews[viewVaults] = func(o nodeOrder) interface{} {
		s := bitwardenState(o.User)
		if s.mu.TryLock() { // otherwise a command of the user is running, for which the vault is unlocked
			defer s.mu.Unlock()
			if bitwardenExpire(o.User, s); s.key == "" {
				return []string{}
			}
		}
		return []string{clusterNodeName()}
	}
}

// vaultElsewhere explains why a key from the Bitwarden vault of owner cannot be used here, when
// the owner works at another node: the assistant of somebody the connection is shared with, or a
// check of the leader, asked for it. The vault stays where it was unlocked, and no key of it goes
// to another node. locked is returned when the owner's home is here.
func vaultElsewhere(owner int, locked error) error {
	c := cluster
	if c == nil {
		return locked
	}
	home, err := c.homeOr(owner, "")
	if err != nil || home == "" || home == c.name {
		return locked
	}
	name := usernameOf(owner)
	for _, node := range fromEveryNode[string](nodeOrder{Do: viewVaults, User: owner}) {
		if node != c.name {
			return fmt.Errorf("This connection signs in with a key from the Bitwarden vault of %s. The vault is unlocked on the node %s and its keys do not leave that node, so they cannot be used here, on the node %s. "+
				"Terminals and files of the connection work, also for people it is shared with. For an assistant that works on another node than %s, the connection needs a key that is stored in WRM", name, node, c.name, name)
		}
	}
	return fmt.Errorf("This connection signs in with a key from the Bitwarden vault of %s, which is locked. Only %s can unlock it, in WRM. "+
		"Terminals and files of the connection work then; an assistant that works on another node (this one is %s) cannot use the vault", name, name, c.name)
}

// userFilesNode is the node with the Medium files of a user, "" = none.
func userFilesNode(user int) (string, error) {
	var node string
	err := db.QueryRow(`SELECT node FROM cluster_files WHERE user_id=?`, user).Scan(&node)
	return node, noRow(err)
}

// mediumFilesAt names the other node that has the Medium files of a user, "" = none.
func mediumFilesAt(user int) (string, error) {
	c := cluster
	if c == nil {
		return "", nil
	}
	node, err := userFilesNode(user)
	if err != nil || node == c.name {
		return "", err
	}
	return node, nil
}

// preferred is the node that a user without a home should get: the one with the user's files if it
// runs, else want.
func (c *clusterState) preferred(user int, want string) string {
	var medium, vault string
	if err := db.QueryRow(`SELECT node, vault FROM cluster_files WHERE user_id=?`, user).Scan(&medium, &vault); err != nil {
		return want
	}
	for _, node := range []string{medium, vault} {
		if node != "" && c.usable(node) {
			return node
		}
	}
	return want
}

// returnToFiles moves the home of users who have nothing open here back to the node with their
// Medium files, when it runs again. Background work asks for the home all the time and does not
// count: with it alone a home could stay here for ever.
func (c *clusterState) returnToFiles(busy map[int]bool) {
	var idle []int
	c.homes.Lock()
	for id := range c.homes.mine {
		if !busy[id] && time.Since(c.homes.seen[id]) > clusterHomeIdle {
			idle = append(idle, id)
		}
	}
	c.homes.Unlock()
	for _, id := range idle {
		node, err := mediumFilesAt(id)
		if err != nil || node == "" || !c.usable(node) {
			continue
		}
		if _, err := c.takeHome(id, c.name, node); err != nil {
			logLine("node %s: bring user %d back to node %s: %v", c.name, id, node, err)
			continue
		}
		c.homes.Lock()
		delete(c.homes.known, id)
		delete(c.homes.mine, id)
		delete(c.homes.seen, id)
		c.homes.Unlock()
	}
}

// userFilesAway explains why the Medium files of a user are not used here: they are on the disk of
// another node. "" = they are here, or there are none.
func userFilesAway(user int) string {
	node, err := mediumFilesAt(user)
	switch {
	case err != nil:
		return databaseDownMessage
	case node == "":
		return ""
	case cluster.usable(node):
		return fmt.Sprintf("Your files of Medium (deploy-config, SSH profile and settings) are on the disk of the WRM node %s, which was away for a while. Your work returns to it when you have had nothing open in WRM for %d minutes. A deploy-config that you import here replaces them. Then import the SSH profile again too.", node, int(clusterHomeIdle/time.Minute))
	}
	return fmt.Sprintf("Your files of Medium (deploy-config, SSH profile and settings) are on the disk of the WRM node %s, which does not run now. They are there again when it is back; a deploy-config that you import here meanwhile replaces them. Then import the SSH profile again too.", node)
}
