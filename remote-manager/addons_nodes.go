package main

import (
	"context"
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

const (
	orderAppStop    = "app_stop"    // the instance IDs[0] was removed or changed; Reason says why
	orderAppListen  = "app_listen"  // open the port IDs[1] of the instance IDs[0]
	orderJobResume  = "job_resume"  // the check Key of the instance IDs[0] goes on
	orderAddonFiles = "addon_files" // the addon Key was removed
	orderAppServers = "app_servers" // Reason changed: apps that are connected get their list of servers

	viewAddonJobs = "addon_jobs" // []addonJobThere: the checks this node does

	streamAddonLocal = "addon_local" // addonLocalAsk: a connection to a program on this computer
	streamAddonFiles = "addon_files" // addonFilesAsk → ZIP of the installed files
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
	rt := addonAppRT(iid) // the port stays open while it is in use
	rt.active.Add(1)
	rt.lastUse.Store(time.Now().Unix())
	defer rt.active.Add(-1)
	if !c.handOver(w, r, nodeRequest{User: uid, App: iid}) {
		addonAppServe(w, r, iid)
	}
}

// addonAppUserOf is the user the request says it is from: in the signed cookie of the app, or in
// the ticket (<user>-<random>). 0 = none.
func addonAppUserOf(r *http.Request, iid int) int {
	if r.URL.Path == "/__wrm/enter" {
		id, _, _ := strings.Cut(r.URL.Query().Get("t"), "-")
		uid, _ := clusterUserID(id)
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
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// addonFromNode replaces a folder with the installed version of another node. false: no node that
// runs has it.
func addonFromNode(ctx context.Context, ref addonRef, want, dir string) bool {
	c := cluster
	if c == nil {
		return false
	}
	for _, n := range c.others() {
		body, err := func() ([]byte, error) {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			resp, err := c.nodeOpen(ctx, n.Name, streamAddonFiles, addonFilesAsk{addonFileRef(ref), want}, false)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			return io.ReadAll(io.LimitReader(resp.Body, 2*int64(addonMaxTotal))) // #nosec G115 -- a limit of some megabytes
		}()
		if err == nil {
			err = unpackAddon(body, want, dir)
		}
		if no := (*nodeAnswer)(nil); errors.As(err, &no) && no.status == http.StatusNotFound {
			continue
		} else if err != nil {
			logLine("fetch the addon %s from node %s: %v", ref.Key(), n.Name, err)
			continue
		}
		log.Printf("Fetched the addon %s from node %s", logSafe(ref.Key()), n.Name) // #nosec G706 -- logSafe removes line breaks
		return true
	}
	return false
}

// addonFilesGone removes the files of an addon that is not installed any more from every node.
func addonFilesGone(ref addonRef) {
	everyNode(nodeOrder{Do: orderAddonFiles, Key: addonFileRef(ref)})
}

// addonLocalAdopt names this node in a local instance from the time before there were nodes, if the
// program it was made for is on this computer. Until then no node reaches the program.
func addonLocalAdopt(o addonOffer) {
	if !clusterOn() {
		return
	}
	iid := addonLocalInstance(o.ID)
	if conf := addonAppLoadConf(iid); iid > 0 && conf.Node == "" && conf.Exe == o.Exe {
		conf.Node = clusterNodeName()
		if err := addonAppSaveConf(iid, conf); err == nil {
			log.Printf("Addon app instance %d: its program is on the computer of node %s", iid, conf.Node)
		}
	}
}
