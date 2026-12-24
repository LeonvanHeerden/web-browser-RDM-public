package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// ─── ADDONS WITH SEVERAL NODES ───────────────────────────
//
//   - An app request belongs to the user who is signed in to the app, whatever node it arrives at:
//     sockets, the wish for a confirmation and the check of the sign-in are at that user's home.
//     Each node has its own SSH connection to the server of the instance.
//   - A port of an app is open at every node, because a load balancer can send the browser to any.
//   - A program on "this computer" is on one node (addonAppConf.Node). The others reach it through
//     that node, which checks the program for every connection.
//   - Checks (jobs) of an instance are done by the leader.
//   - The files of an addon are installed at one node. Without a file storage the others fetch them
//     from there when they need them.
//   - A draft is written at one node. cluster_drafts names it and the checksum of the version it
//     wrote; the others fetch that version before they show, change or install the draft.

const (
	orderAppStop    = "app_stop"    // the instance IDs[0] was removed or changed; Reason says why
	orderAppListen  = "app_listen"  // open the port IDs[1] of the instance IDs[0]
	orderJobResume  = "job_resume"  // the check Key of the instance IDs[0] goes on
	orderAddonFiles = "addon_files" // the addon Key was removed
	orderAppServers = "app_servers" // Reason changed: apps that are connected get their list of servers

	viewAddonJobs = "addon_jobs" // []addonJobThere: the checks this node does

	streamAddonLocal = "addon_local" // addonLocalAsk: a connection to a program on this computer
	streamAddonFiles = "addon_files" // addonFilesAsk → ZIP of the installed files
	streamAddonDraft = "addon_draft" // addonFilesAsk → ZIP of a draft
)

func init() {
	nodeWork[orderAppStop] = func(o nodeOrder) map[string]int {
		addonAppStopHere(o.IDs[0], o.Reason)
		addonAppForgetAccess()
		return nil
	}
	nodeWork[orderAppListen] = func(o nodeOrder) map[string]int {
		addonAppOpenPort(o.IDs[0], addonAppConf{Port: o.IDs[1]})
		return nil
	}
	nodeWork[orderJobResume] = func(o nodeOrder) map[string]int { addonJobResumeHere(o.IDs[0], o.Key); return nil }
	nodeWork[orderAppServers] = func(o nodeOrder) map[string]int { go addonServersPushAll(o.Reason); return nil }
	nodeWork[orderAddonFiles] = func(o nodeOrder) map[string]int {
		if ref, ok := parseAddonFileRef(o.Key); ok {
			defer lockAddonFiles(fileKindAddon, o.Key)()
			addonReady.Delete(ref)
			if _, installed, err := loadAddonRef(ref); err == nil && !installed {
				os.RemoveAll(addonRefDir(ref)) // #nosec G703 -- addonRefDir checks the id
			}
		}
		return nil
	}
	nodeViews[viewAddonJobs] = func(o nodeOrder) interface{} { return addonJobsHere(o.IDs) }
	nodeStreams[streamAddonLocal] = answerAddonLocal
	nodeStreams[streamAddonFiles] = answerAddonFiles
	nodeStreams[streamAddonDraft] = answerAddonDraft
}

// ── requests of the app origin ──

// addonAppEntry gives a request on the origin of an app to the home of its user.
func addonAppEntry(w http.ResponseWriter, r *http.Request, iid int) {
	r.Header.Del(nodeForHeader)
	r.Header.Del(nodeCallHeader)
	c := cluster
	if c == nil || handedOn(r) {
		addonAppServe(w, r, iid)
		return
	}
	uid := addonAppUserOf(r, iid)
	if uid <= 0 {
		addonAppServe(w, r, iid) // answers that the app is to be opened in WRM
		return
	}
	addonApps.Lock()
	rt := addonApps.m[iid] // none is made for a request that nobody has checked yet
	addonApps.Unlock()
	if rt != nil { // the port stays open while it is in use
		rt.active.Add(1)
		rt.lastUse.Store(time.Now().Unix())
		defer rt.active.Add(-1)
	}
	if !c.handOver(w, r, nodeRequest{User: uid, App: iid}) {
		addonAppServe(w, r, iid)
	}
}

// addonAppNewTicket makes a one-time ticket: <user>-<random>. With several nodes it is signed,
// because the user in it names the node that has the ticket.
func addonAppNewTicket(user int) string {
	b := make([]byte, 24)
	rand.Read(b)
	tk := strconv.Itoa(user) + "-" + hex.EncodeToString(b)
	if clusterOn() {
		tk += "-" + signValue("addon-app-ticket-v1", tk)
	}
	return tk
}

// addonAppUserOf is the user the request is from: in the signed cookie of the app, or in the
// signed ticket. 0 = none.
func addonAppUserOf(r *http.Request, iid int) int {
	if r.URL.Path == "/__wrm/enter" {
		p := strings.SplitN(r.URL.Query().Get("t"), "-", 3)
		if len(p) < 3 || !verifySigned(p[2], "addon-app-ticket-v1", p[0]+"-"+p[1]) {
			return 0
		}
		uid, _ := clusterUserID(p[0])
		return uid
	}
	ck, err := r.Cookie(addonAppCookieName + strconv.Itoa(iid))
	if err != nil {
		return 0
	}
	uid, _, _, ok := addonAppParseCookie(ck.Value, iid)
	if !ok {
		return 0
	}
	return uid
}

// addonAppStop ends the connections and the port of an instance at every node: it was removed, or
// its target changed.
func addonAppStop(iid int, why string) {
	everyNode(nodeOrder{Do: orderAppStop, IDs: []int{iid}, Reason: why})
}

// addonAppFollowPorts opens the ports of the instances at this node too.
func addonAppFollowPorts() {
	if !clusterOn() || addonAppDomain() != "" || strings.TrimSpace(getSetting("addon_app_ports")) == "" {
		return
	}
	ids, err := readIDs(db, `SELECT id FROM addon_instances WHERE app_conf LIKE '%"port":%'`)
	if err != nil {
		logLine("addon apps: %v", err)
		return
	}
	for _, iid := range ids {
		if conf := addonAppLoadConf(iid); conf.Port > 0 && conf.Configured() {
			addonAppOpenPort(iid, conf)
		}
	}
}

// addonAppOpenPort opens the port another node chose for the instance.
func addonAppOpenPort(iid int, conf addonAppConf) {
	_, err := addonAppListen(iid, &conf, true)
	why := ""
	if err != nil {
		why = err.Error()
	}
	rt := addonAppRT(iid)
	rt.mu.Lock()
	news := why != "" && why != rt.portErr
	rt.portErr = why
	rt.mu.Unlock()
	if news {
		logLine("Addon app instance %d at node %s: %s", iid, clusterNodeName(), why)
	}
}

func (rt *addonAppRuntime) listening() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.listener != nil
}

// rest closes the unused connection to the server, but keeps the port: requests for it can still
// arrive here.
func (rt *addonAppRuntime) rest() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.client != nil {
		rt.client.Close()
		rt.client = nil
	}
}

// ── programs on the computer of another node ──

type addonLocalAsk struct {
	Instance int `json:"instance"`
	Port     int `json:"port"`
}

// addonLocalAway names the node where the program of a local instance is, when it is another one.
func addonLocalAway(c addonAppConf) string {
	if cl := cluster; cl != nil && c.Local && c.Node != cl.name {
		return c.Node
	}
	return ""
}

func addonLocalDialAway(ctx context.Context, iid int, node string, port int) (net.Conn, error) {
	c := cluster
	if !c.usable(node) {
		return nil, addonErrf("E_APP_TUNNEL", "The program of this instance is on the computer of the WRM node %s, which does not run now", node)
	}
	conn, err := c.nodeDial(ctx, node, streamAddonLocal, addonLocalAsk{iid, port})
	if no := (*nodeAnswer)(nil); errors.As(err, &no) {
		return nil, addonErrf("E_APP_TUNNEL", "%s (WRM node %s)", no.Error(), node)
	}
	return conn, err
}

func answerAddonLocal(w http.ResponseWriter, r *http.Request, in []byte) {
	var ask addonLocalAsk
	if err := json.Unmarshal(in, &ask); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	conf := addonAppLoadConf(ask.Instance)
	if !conf.Local || addonLocalAway(conf) != "" {
		http.Error(w, "The program of this instance is not on this computer", http.StatusConflict)
		return
	}
	conn, err := addonAppRT(ask.Instance).addonLocalDial(r.Context(), conf, ask.Port)
	if err != nil {
		http.Error(w, truncateStr(err.Error(), 500), http.StatusBadGateway)
		return
	}
	nodePipe(w, r, conn)
}

// ── checks ──

type addonJobThere struct {
	Key string      `json:"key"`
	Run addonJobRun `json:"run"`
}

// addonJobsHere copies the state of the checks of some instances.
func addonJobsHere(iids []int) []addonJobThere {
	want := idSet(iids)
	out := []addonJobThere{}
	addonJobRuns.Lock()
	defer addonJobRuns.Unlock()
	for k, run := range addonJobRuns.m {
		id, _, _ := strings.Cut(k, "/")
		if n, err := strconv.Atoi(id); err == nil && want[n] {
			out = append(out, addonJobThere{k, addonJobRun{NextAt: run.NextAt, LastAt: run.LastAt, LastOK: run.LastOK, LastErr: run.LastErr,
				Failures: run.Failures, Paused: run.Paused, Counts: run.Counts}})
		}
	}
	return out
}

// addonJobsOf is the state of the checks of some instances, by key; the leader does them.
func addonJobsOf(iids ...int) map[string]addonJobRun {
	o := nodeOrder{Do: viewAddonJobs, IDs: iids}
	var list []addonJobThere
	if isLeader() {
		list = addonJobsHere(iids)
	} else {
		list = fromEveryNode[addonJobThere](o)
	}
	out := map[string]addonJobRun{}
	for _, j := range list {
		if have, twice := out[j.Key]; !twice || j.Run.LastAt.After(have.LastAt) {
			out[j.Key] = j.Run
		}
	}
	return out
}

func addonJobResumeHere(iid int, job string) {
	addonJobRuns.Lock()
	defer addonJobRuns.Unlock()
	if run := addonJobRuns.m[addonJobKey(iid, job)]; run != nil {
		run.Paused, run.Failures, run.NextAt = false, 0, time.Time{}
	}
}

// ── files ──

type addonFilesAsk struct {
	Ref  string `json:"ref"`
	Want string `json:"want"` // addonTreeHash of the installed version
}

func answerAddonFiles(w http.ResponseWriter, _ *http.Request, in []byte) {
	var ask addonFilesAsk
	if err := json.Unmarshal(in, &ask); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ref, ok := parseAddonFileRef(ask.Ref)
	if !ok || ask.Want == "" || localTree(addonRefDir(ref)) != ask.Want { // without waiting for a node that asks this one
		http.Error(w, "this version is not here", http.StatusNotFound)
		return
	}
	body, content, err := packInstalled(ask.Ref)
	if err != nil || content != ask.Want {
		http.Error(w, "this version is not here", http.StatusNotFound)
		return
	}
	sendAddonZIP(w, body)
}

func sendAddonZIP(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// addonFromNode replaces a folder with the installed version of another node. false: no node that
// runs has it.
func addonFromNode(ctx context.Context, ref addonRef, want, dir string) bool {
	return filesFromNode(ctx, streamAddonFiles, addonFilesAsk{addonFileRef(ref), want}, dir)
}

func filesFromNode(ctx context.Context, stream string, ask addonFilesAsk, dir string) bool {
	c := cluster
	if c == nil {
		return false
	}
	for _, n := range c.others() {
		body, err := func() ([]byte, error) {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			resp, err := c.nodeOpen(ctx, n.Name, stream, ask, false)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			return io.ReadAll(io.LimitReader(resp.Body, 2*int64(addonMaxTotal))) // #nosec G115 -- a limit of some megabytes
		}()
		if err == nil {
			err = unpackAddon(body, ask.Want, dir)
		}
		if no := (*nodeAnswer)(nil); errors.As(err, &no) && no.status == http.StatusNotFound {
			continue
		} else if err != nil {
			logLine("%s: fetch %s from node %s: %v", stream, ask.Ref, n.Name, err)
			continue
		}
		log.Printf("%s: fetched %s from node %s", stream, logSafe(ask.Ref), n.Name) // #nosec G706 -- logSafe removes line breaks
		return true
	}
	return false
}

// addonFilesGone removes the files of an addon that is not installed any more from every node.
func addonFilesGone(ref addonRef) {
	everyNode(nodeOrder{Do: orderAddonFiles, Key: addonFileRef(ref)})
}

// ── drafts ──

// draftVersion is a row of cluster_drafts: the newest version of a draft and the node that wrote
// it. Content is its addonTreeHash, "" = the draft was discarded.
type draftVersion struct{ Node, Content, Since string }

// draftVersions reads what is written down about all drafts.
func draftVersions() (map[string]draftVersion, error) {
	rows, err := db.Query(`SELECT id, node, content, since FROM cluster_drafts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := map[string]draftVersion{}
	for rows.Next() {
		var id string
		var v draftVersion
		if err := rows.Scan(&id, &v.Node, &v.Content, &v.Since); err != nil {
			return nil, err
		}
		if addonIDPattern.MatchString(id) {
			all[id] = v
		}
	}
	return all, rows.Err()
}

func draftVersionOf(id string) (v draftVersion, found bool, err error) {
	err = db.QueryRow(`SELECT node, content, since FROM cluster_drafts WHERE id=?`, id).Scan(&v.Node, &v.Content, &v.Since)
	return v, err == nil, noRow(err)
}

// noteDraft writes down that this node has the new version of a draft (content "" = it is
// discarded), which was made from the version base. An error: the draft must not be written.
// Without nodes the disk of the only server decides, and a row from an earlier time goes.
func noteDraft(id, base, content string) error {
	if !clusterOn() {
		db.Exec(`DELETE FROM cluster_drafts WHERE id=?`, id)
		return nil
	}
	res, err := db.Exec(`INSERT INTO cluster_drafts (id, node, content, since) VALUES (?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET node=excluded.node, content=excluded.content, since=excluded.since WHERE cluster_drafts.content=?`,
		id, clusterNodeName(), content, nowRFC(), base)
	if err != nil {
		logLine("addon: draft %s: %v", id, err)
		return errors.New(databaseDownMessage)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return errors.New("the draft was changed at another node at the same moment; try again")
	}
	return nil
}

// claimDrafts writes down the drafts on this disk that are from the time before there were nodes.
func claimDrafts() {
	known, err := draftVersions()
	if err != nil {
		logLine("addon drafts: %v", err)
		return
	}
	for _, id := range draftIDs(nil) {
		if _, ok := known[id]; !ok {
			claimDraft(id, localTree(addonDraftDir(id)))
		}
	}
}

func claimDraft(id, content string) {
	if content == "" {
		return
	}
	if _, err := db.Exec(`INSERT INTO cluster_drafts (id, node, content, since) VALUES (?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		id, clusterNodeName(), content, nowRFC()); err != nil {
		logLine("addon: draft %s: %v", id, err)
	}
}

// draftElsewhere says where the newest version of a draft is when it cannot be fetched.
type draftElsewhere struct {
	draftVersion
	Runs bool
}

func (e *draftElsewhere) Error() string {
	why := "which does not run now"
	if e.Runs {
		why = "which could not send it"
	}
	return "The newest version of this draft is on the node " + e.Node + ", " + why + ". Try again when the node runs, or discard the draft and start a new one"
}

// draftFromNodes brings the newest version of a draft to this disk, with the lock of the draft
// held. decided is false when nothing is written down about it: then only the file storage may
// have another version. An older version on this disk is never used.
func draftFromNodes(ctx context.Context, id string) (decided bool, err error) {
	newest, found, err := draftVersionOf(id)
	if err != nil {
		logLine("addon: draft %s: %v", id, err)
		return false, errors.New(databaseDownMessage)
	}
	dir := addonDraftDir(id)
	have := localTree(dir)
	switch {
	case !found:
		claimDraft(id, have)
		return false, nil
	case newest.Content == have:
		return true, nil
	case newest.Node == clusterNodeName() && have != "": // changed by hand
		dropDraftMarker(id)
		return true, noteDraft(id, newest.Content, have)
	case newest.Content == "":
		os.RemoveAll(dir) // #nosec G703 -- the id was checked against addonIDPattern
		dropDraftMarker(id)
		return true, nil
	}
	o, stored, err := fileObjectFor(fileKindDraft, id)
	if err == nil && stored && o.Content == newest.Content && fileStorageInUse() {
		if err = fetchAddon(ctx, o, dir); err == nil {
			writeDraftMarker(id, o.Content)
			return true, nil
		}
	}
	if err != nil {
		logLine("addon: draft %s: %v", id, err)
	}
	if filesFromNode(ctx, streamAddonDraft, addonFilesAsk{id, newest.Content}, dir) {
		dropDraftMarker(id)
		return true, nil
	}
	if newest.Node == clusterNodeName() { // somebody deleted the folder
		return false, nil
	}
	return true, &draftElsewhere{newest, cluster.usable(newest.Node)}
}

func answerAddonDraft(w http.ResponseWriter, _ *http.Request, in []byte) {
	var ask addonFilesAsk
	if err := json.Unmarshal(in, &ask); err != nil || !addonIDPattern.MatchString(ask.Ref) || ask.Want == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	dir := addonDraftDir(ask.Ref) // without its lock: the node that asks may hold one this node waits for
	files, err := addonHashTree(dir)
	if err != nil || addonTreeHash(files) != ask.Want {
		http.Error(w, "this version is not here", http.StatusNotFound)
		return
	}
	body, err := packAddon(dir, files) // compares each file
	if err != nil {
		http.Error(w, "this version is not here", http.StatusNotFound)
		return
	}
	sendAddonZIP(w, body)
}

// addonLocalAdopt names this node in a local instance from the time before there were nodes, if the
// program it was made for is on this computer. Until then no node reaches the program.
func addonLocalAdopt(o addonOffer) {
	if !clusterOn() {
		return
	}
	iid := addonLocalInstance(o.ID)
	if conf := addonAppLoadConf(iid); iid > 0 && conf.Node == "" && conf.Exe == o.Exe {
		if now, err := addonAppChangeConf(iid, func(c *addonAppConf) {
			if c.Node == "" && c.Exe == o.Exe {
				c.Node = clusterNodeName()
			}
		}); err == nil {
			log.Printf("Addon app instance %d: its program is on the computer of node %s", iid, now.Node)
		}
	}
}
