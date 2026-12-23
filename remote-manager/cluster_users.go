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
// the node; cluster_files names the node where the files were last used.

func initClusterFilesSchema() {
	ensureTable("cluster_files", `CREATE TABLE IF NOT EXISTS cluster_files (
		user_id INTEGER PRIMARY KEY,
		node TEXT NOT NULL DEFAULT '',
		since TEXT NOT NULL DEFAULT ''
	)`, "user_id", "node", "since")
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

// ── files on the disk of a node ──

// usersWithFiles are the users whose files were last used at this node.
func usersWithFiles() map[int]bool {
	out := map[int]bool{}
	c := cluster
	if c == nil {
		return out
	}
	for id := range userFilesHere() {
		if c.homes.isMine(id) {
			if err := c.noteUserFiles(id); err != nil {
				logLine("node %s: note where the files of user %d are: %v", c.name, id, err)
			}
		}
		if node, err := userFilesNode(id); err != nil || node == c.name {
			out[id] = true
		}
	}
	return out
}

// userFilesHere are the users who have files on this disk.
func userFilesHere() map[int]bool {
	out := map[int]bool{}
	for _, root := range []string{filepath.Dir(mediumUserDir(1)), filepath.Dir(bitwardenDir(1))} {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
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
	}
	return out
}

func (c *clusterState) noteUserFiles(user int) error {
	_, err := db.Exec(`INSERT INTO cluster_files (user_id, node, since) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET node=excluded.node, since=excluded.since WHERE cluster_files.node<>excluded.node`, user, c.name, nowRFC())
	return err
}

// userFilesNode is the node with the files of a user, "" = none.
func userFilesNode(user int) (string, error) {
	var node string
	err := db.QueryRow(`SELECT node FROM cluster_files WHERE user_id=?`, user).Scan(&node)
	return node, noRow(err)
}

// claimUserFiles is done at the start: the files from the time before there were nodes are at the
// first node that has them.
func (c *clusterState) claimUserFiles() {
	for id := range userFilesHere() {
		if _, err := db.Exec(`INSERT OR IGNORE INTO cluster_files (user_id, node, since) VALUES (?,?,?)`, id, c.name, nowRFC()); err != nil {
			logLine("node %s: note where the files of user %d are: %v", c.name, id, err)
		}
	}
}

// preferred is the node that a user without a home should get: the one with the user's files if it
// runs, else want.
func (c *clusterState) preferred(user int, want string) string {
	if node, err := userFilesNode(user); err == nil && node != "" && c.usable(node) {
		return node
	}
	return want
}

// userFilesAway explains missing files: they are on the disk of another node.
func userFilesAway(user int) string {
	c := cluster
	if c == nil || userFilesHere()[user] {
		return ""
	}
	node, err := userFilesNode(user)
	if err != nil || node == "" || node == c.name {
		return ""
	}
	if c.usable(node) {
		return fmt.Sprintf("Your files of Medium are on the disk of the WRM node %s, which was away for a while. Your work returns to it when you have had nothing open in WRM for %d minutes.", node, int(clusterHomeIdle/time.Minute))
	}
	return fmt.Sprintf("Your files of Medium are on the disk of the WRM node %s, which does not run now. They are there again when it is back; what you import here meanwhile replaces them.", node)
}
