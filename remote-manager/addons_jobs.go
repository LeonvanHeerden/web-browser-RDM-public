package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── ADDON JOBS: declared checks with history (capability jobs) ───
//
// An app.proxy addon declares read-only checks: a GET path of the app and how to read
// item states from its JSON answer. WRM runs them against every configured instance
// through the instance's transport, also with no window open, keeps one point per run for
// 24 hours, notices state changes (deduplicated for 5 minutes), backs off after failures
// and pauses a check after 10 failures in a row. Panels read the history (wrm:history),
// the instances (wrm:instances) and declared GET paths of any instance they can see
// (wrm:app.http).

const (
	addonJobsMax        = 4
	addonJobMinInterval = 10
	addonJobMaxInterval = 3600
	addonJobHistory     = 24 * time.Hour
	addonJobDedupe      = 5 * time.Minute
	addonJobPauseAfter  = 10
	addonJobBodyMax     = 2 << 20
	addonJobItemsMax    = 200
	addonReadPathsMax   = 16
)

var addonJobIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// addonJob is one entry of the jobs block of addon.json.
type addonJob struct {
	ID          string         `json:"id"`
	Path        string         `json:"path"`
	IntervalSec int            `json:"intervalSec"`
	State       *addonJobState `json:"state,omitempty"`
}

// addonJobState says where the item states are in the answer: an array under List
// (a top-level key), each item named by Key (and Label), its state in Field (ok, warn, down).
type addonJobState struct {
	List  string `json:"list"`
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Field string `json:"field"`
}

var addonJSONKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,39}$`)

func addonValidateJobs(m *addonManifest, seen map[string]bool) error {
	if len(m.Jobs) > 0 && !seen["jobs"] {
		return addonErrf("E_JOB_LIMIT", "a jobs block requires the jobs capability")
	}
	if !seen["jobs"] {
		return nil
	}
	if !seen["app.proxy"] {
		return addonErrf("E_JOB_LIMIT", "jobs check an app: they need the app.proxy capability")
	}
	if len(m.Jobs) == 0 || len(m.Jobs) > addonJobsMax {
		return addonErrf("E_JOB_LIMIT", "declare 1-%d jobs", addonJobsMax)
	}
	ids := map[string]bool{}
	for i, j := range m.Jobs {
		where := fmt.Sprintf("jobs[%d]", i)
		if !addonJobIDPattern.MatchString(j.ID) || ids[j.ID] {
			return addonErrf("E_JOB_LIMIT", "%s.id must be unique: lowercase letters, digits, dash, underscore", where)
		}
		ids[j.ID] = true
		if !addonAppSafePath(j.Path) {
			return addonErrf("E_JOB_LIMIT", "%s.path must be an absolute path of the app", where)
		}
		if j.IntervalSec < addonJobMinInterval || j.IntervalSec > addonJobMaxInterval {
			return addonErrf("E_JOB_LIMIT", "%s.intervalSec must be %d-%d", where, addonJobMinInterval, addonJobMaxInterval)
		}
		if s := j.State; s != nil {
			for _, k := range []string{s.List, s.Key, s.Field} {
				if !addonJSONKey.MatchString(k) {
					return addonErrf("E_JOB_LIMIT", "%s.state needs list, key and field: JSON key names", where)
				}
			}
			if s.Label != "" && !addonJSONKey.MatchString(s.Label) {
				return addonErrf("E_JOB_LIMIT", "%s.state.label must be a JSON key name", where)
			}
		}
	}
	return nil
}

func addonJobsPermissions(m *addonManifest) []string {
	if len(m.Jobs) == 0 {
		return nil
	}
	ids := []string{}
	out := []string{}
	for _, j := range m.Jobs {
		ids = append(ids, j.ID)
		out = append(out, "jobs.path:"+j.ID+":"+j.Path, "jobs.interval:"+j.ID+":"+strconv.Itoa(j.IntervalSec))
		state := ""
		if j.State != nil {
			b, _ := json.Marshal(j.State)
			state = string(b)
		}
		out = append(out, "jobs.state:"+j.ID+":"+addonHashParts(state))
	}
	return append([]string{"jobs:" + strings.Join(ids, ",")}, out...)
}

func initAddonJobsSchema() {
	ensureTable("addon_job_history", `CREATE TABLE IF NOT EXISTS addon_job_history (
		instance_id INTEGER NOT NULL,
		job_id TEXT NOT NULL,
		at TEXT NOT NULL,
		ok INTEGER NOT NULL DEFAULT 0,
		status INTEGER NOT NULL DEFAULT 0,
		ms INTEGER NOT NULL DEFAULT 0,
		summary TEXT NOT NULL DEFAULT ''
	)`)
	mustExec(`CREATE INDEX IF NOT EXISTS idx_addon_job_history ON addon_job_history(instance_id, job_id, at)`)
	ensureTable("addon_job_events", `CREATE TABLE IF NOT EXISTS addon_job_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		instance_id INTEGER NOT NULL,
		job_id TEXT NOT NULL,
		item TEXT NOT NULL DEFAULT '',
		label TEXT NOT NULL DEFAULT '',
		old_state TEXT NOT NULL DEFAULT '',
		new_state TEXT NOT NULL DEFAULT '',
		at TEXT NOT NULL
	)`)
	mustExec(`CREATE INDEX IF NOT EXISTS idx_addon_job_events ON addon_job_events(instance_id, at)`)
}

// addonJobRun is the runtime state of one (instance, job).
type addonJobRun struct {
	NextAt   time.Time          `json:"next_at"`
	LastAt   time.Time          `json:"last_at"`
	LastOK   bool               `json:"last_ok"`
	LastErr  string             `json:"last_error,omitempty"`
	Failures int                `json:"failures"`
	Paused   bool               `json:"paused"`
	Items    map[string]string  `json:"items"` // item -> state
	Labels   map[string]string  `json:"labels"`
	Counts   map[string]int     `json:"counts"`
	lastSeen map[string]itemAge // item+state -> last event time (dedupe)
	body     []byte             // the last answer, for wrm:app.http-free overviews
}

type itemAge struct{ at time.Time }

var addonJobRuns = struct {
	sync.Mutex
	m map[string]*addonJobRun // "<iid>/<job>"
}{m: map[string]*addonJobRun{}}

func addonJobKey(iid int, job string) string { return strconv.Itoa(iid) + "/" + job }

// addonJobsLoop runs due jobs every 5 seconds and prunes history once an hour.
func addonJobsLoop() {
	var lastPrune time.Time
	for {
		time.Sleep(5 * time.Second)
		if time.Since(lastPrune) > time.Hour {
			cut := time.Now().Add(-addonJobHistory).UTC().Format(time.RFC3339)
			db.Exec(`DELETE FROM addon_job_history WHERE at < ?`, cut)
			db.Exec(`DELETE FROM addon_job_events WHERE at < ?`, time.Now().Add(-7*24*time.Hour).UTC().Format(time.RFC3339))
			lastPrune = time.Now()
		}
		addonJobsTick()
	}
}

type addonJobTarget struct {
	iid  int
	rec  addonRecord
	conf addonAppConf
}

func addonJobTargets() []addonJobTarget {
	out := []addonJobTarget{}
	for _, rec := range addonRecords(true) {
		if !addonHasCap(rec, "jobs") || len(rec.Jobs) == 0 || rec.App == nil {
			continue
		}
		rows, err := db.Query(`SELECT id FROM addon_instances WHERE addon_owner=0 AND addon_id=?`, rec.ID)
		if err != nil {
			continue
		}
		ids := []int{}
		for rows.Next() {
			var id int
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if c := addonAppLoadConf(id); c.Configured() {
				out = append(out, addonJobTarget{iid: id, rec: rec, conf: c})
			}
		}
	}
	return out
}

// addonJobsTick runs the due checks in parallel (one slow app does not hold up the others)
// and returns when they are done.
func addonJobsTick() {
	if !isLeader() { // the leader does the checks, and keeps their state (addons_nodes.go)
		addonJobRuns.Lock()
		clear(addonJobRuns.m)
		addonJobRuns.Unlock()
		return
	}
	now := time.Now()
	var wg sync.WaitGroup
	defer wg.Wait()
	for _, tg := range addonJobTargets() {
		for _, j := range tg.rec.Jobs {
			k := addonJobKey(tg.iid, j.ID)
			addonJobRuns.Lock()
			run := addonJobRuns.m[k]
			if run == nil {
				run = &addonJobRun{Paused: addonJobPaused(tg.conf, j.ID), Items: map[string]string{}, Labels: map[string]string{}, Counts: map[string]int{}, lastSeen: map[string]itemAge{}}
				addonJobRuns.m[k] = run
			}
			due := !run.Paused && !now.Before(run.NextAt)
			if due {
				run.NextAt = now.Add(time.Duration(j.IntervalSec) * time.Second) // claimed; corrected after the run
			}
			addonJobRuns.Unlock()
			if due {
				wg.Add(1)
				go func(tg addonJobTarget, j addonJob) {
					defer wg.Done()
					defer recoverGo("addon job")
					addonJobExecute(tg, j)
				}(tg, j)
			}
		}
	}
}

func addonJobPaused(c addonAppConf, job string) bool {
	for _, p := range c.PausedJobs {
		if p == job {
			return true
		}
	}
	return false
}

// addonJobGet sends a GET to the app of an instance through its transport (with the
// instance key and WRM as the user) and returns status, body and duration.
func addonJobGet(iid int, conf addonAppConf, app *addonApp, path string, ident map[string]string, max int64) (int, []byte, time.Duration, error) {
	return addonAppDo(iid, conf, app, http.MethodGet, path, nil, ident, max)
}

// addonAppDo sends one request to an instance's app through its tunnel.
func addonAppDo(iid int, conf addonAppConf, app *addonApp, method, path string, body []byte, ident map[string]string, max int64) (int, []byte, time.Duration, error) {
	rt := addonAppRT(iid)
	rt.active.Add(1)
	defer func() {
		rt.active.Add(-1)
		rt.lastUse.Store(time.Now().Unix())
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return rt.dial(ctx, conf, app.Port)
	}, DisableKeepAlives: true}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+net.JoinHostPort("127.0.0.1", strconv.Itoa(app.Port))+path, rd)
	if err != nil {
		return 0, nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if app.Identity {
		if k := addonAppKey(iid); k != "" {
			req.Header.Set("Authorization", "Bearer "+k)
		}
		req.Header.Set("X-WRM-Instance", strconv.Itoa(iid))
		for k, v := range ident {
			req.Header.Set(k, v)
		}
	}
	start := time.Now()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return 0, nil, time.Since(start), err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return resp.StatusCode, nil, time.Since(start), err
	}
	if int64(len(out)) > max {
		return resp.StatusCode, nil, time.Since(start), fmt.Errorf("the answer is larger than %d bytes", max)
	}
	return resp.StatusCode, out, time.Since(start), nil
}

func addonJobExecute(tg addonJobTarget, j addonJob) {
	status, body, took, err := addonJobGet(tg.iid, tg.conf, tg.rec.App, j.Path, map[string]string{"X-WRM-User": "wrm", "X-WRM-Role": "viewer"}, addonJobBodyMax)
	if err == nil && (status < 200 || status >= 300) {
		err = fmt.Errorf("HTTP %d", status)
	}
	items, labels := map[string]string{}, map[string]string{}
	if err == nil && j.State != nil {
		items, labels, err = addonJobItems(body, j.State)
	}
	k := addonJobKey(tg.iid, j.ID)
	now := time.Now()
	type change struct{ item, label, old, new string }
	var changes []change
	addonJobRuns.Lock()
	run := addonJobRuns.m[k]
	if run == nil {
		addonJobRuns.Unlock()
		return
	}
	run.LastAt, run.LastOK = now, err == nil
	pausedNow := false
	if err != nil {
		run.Failures++
		run.LastErr = truncateStr(err.Error(), 300)
		back := time.Duration(j.IntervalSec) * time.Second << uint(min(run.Failures, 5))
		if back > time.Hour {
			back = time.Hour
		}
		run.NextAt = now.Add(back)
		if run.Failures >= addonJobPauseAfter && !run.Paused {
			run.Paused, pausedNow = true, true
		}
	} else {
		run.Failures, run.LastErr = 0, ""
		run.NextAt = now.Add(time.Duration(j.IntervalSec) * time.Second)
		run.body = body
		counts := map[string]int{}
		for it, st := range items {
			counts[st]++
			old, had := run.Items[it]
			if had && old != st {
				key := it + "\x00" + st
				if a, seen := run.lastSeen[key]; !seen || now.Sub(a.at) > addonJobDedupe {
					changes = append(changes, change{it, labels[it], old, st})
					run.lastSeen[key] = itemAge{now}
				}
			}
		}
		run.Items, run.Labels, run.Counts = items, labels, counts
	}
	summary, _ := json.Marshal(map[string]interface{}{"counts": run.Counts, "items": run.Items, "error": run.LastErr})
	addonJobRuns.Unlock()
	if len(summary) > 16<<10 {
		summary, _ = json.Marshal(map[string]interface{}{"counts": run.Counts, "error": run.LastErr})
	}
	db.Exec(`INSERT INTO addon_job_history (instance_id, job_id, at, ok, status, ms, summary) VALUES (?,?,?,?,?,?,?)`,
		tg.iid, j.ID, now.UTC().Format(time.RFC3339), boolToInt(err == nil), status, took.Milliseconds(), string(summary))
	for _, c := range changes {
		db.Exec(`INSERT INTO addon_job_events (instance_id, job_id, item, label, old_state, new_state, at) VALUES (?,?,?,?,?,?,?)`,
			tg.iid, j.ID, truncateStr(c.item, 120), truncateStr(c.label, 120), c.old, c.new, now.UTC().Format(time.RFC3339))
		addonJobChanged(tg, j.ID, c.item, c.label, c.old, c.new)
	}
	if pausedNow {
		if _, err := addonAppChangeConf(tg.iid, func(conf *addonAppConf) {
			if !addonJobPaused(*conf, j.ID) {
				conf.PausedJobs = append(conf.PausedJobs, j.ID)
			}
		}); err != nil {
			logLine("Addon %s instance %d: pause check %s: %v", tg.rec.ID, tg.iid, j.ID, err)
		}
		log.Printf("Addon %s instance %d: check %s paused after %d failures", tg.rec.ID, tg.iid, j.ID, addonJobPauseAfter)
		addonJobChanged(tg, j.ID, "", "check "+j.ID, "running", "paused")
	}
}

// addonJobChanged is the hook for state changes (notifications, see addons_notify.go).
var addonJobChanged = func(tg addonJobTarget, job, item, label, old, new string) {}

// addonJobItems reads item states from a JSON answer: body[list][*][key] and [field].
func addonJobItems(body []byte, s *addonJobState) (map[string]string, map[string]string, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, nil, fmt.Errorf("the answer is not a JSON object")
	}
	var list []map[string]interface{}
	if raw, ok := top[s.List]; ok {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber() // an id of 1234567 is not 1.234567e+06
		if err := dec.Decode(&list); err != nil {
			return nil, nil, fmt.Errorf("%s is not a list of objects", s.List)
		}
	}
	items, labels := map[string]string{}, map[string]string{}
	for _, it := range list {
		id := fmt.Sprint(it[s.Key])
		st := strings.ToLower(fmt.Sprint(it[s.Field]))
		if id == "" || id == "<nil>" {
			continue
		}
		switch st {
		case "ok", "warn", "down":
		default:
			st = "unknown"
		}
		items[truncateStr(id, 120)] = st
		if s.Label != "" {
			if l, ok := it[s.Label].(string); ok {
				labels[truncateStr(id, 120)] = truncateStr(l, 120)
			}
		}
		if len(items) >= addonJobItemsMax {
			break
		}
	}
	return items, labels, nil
}

// ── API: jobs, history, events, instances, app.http ──

// addonJobsHandler serves …/instances/{iid}/jobs[/{job}/resume], …/history and …/events.
func addonJobsHandler(w http.ResponseWriter, r *http.Request, userID int, manage bool, rec addonRecord, in addonInstance, what string, rest []string) {
	if !addonHasCap(rec, "jobs") {
		addonFail(w, addonErrf("E_CAPABILITY", "The addon does not declare the jobs capability"), 403)
		return
	}
	switch {
	case what == "jobs" && len(rest) == 0 && r.Method == http.MethodGet:
		jsonOK(w, map[string]interface{}{"jobs": addonJobStates(in.ID, rec)})
	case what == "jobs" && len(rest) == 2 && rest[1] == "resume" && r.Method == http.MethodPost:
		if !manage {
			jsonError(w, "Only the owner or an administrator resumes a check", 403)
			return
		}
		if _, err := addonAppChangeConf(in.ID, func(conf *addonAppConf) {
			keep := []string{}
			for _, p := range conf.PausedJobs {
				if p != rest[0] {
					keep = append(keep, p)
				}
			}
			conf.PausedJobs = keep
		}); err != nil {
			unchanged(w, "resume a check", err)
			return
		}
		everyNode(nodeOrder{Do: orderJobResume, IDs: []int{in.ID}, Key: rest[0]})
		auditLog(r, userID, "addon.job_resumed", rec.ID, map[string]interface{}{"instance": in.ID, "job": truncateStr(rest[0], 40)})
		jsonOK(w, map[string]bool{"ok": true})
	case what == "history" && r.Method == http.MethodGet:
		job := r.URL.Query().Get("job")
		since := time.Now().Add(-addonJobHistory)
		if s, err := time.Parse(time.RFC3339, r.URL.Query().Get("since")); err == nil && s.After(since) {
			since = s
		}
		// When there are more than fit, the newest ones; several checks every 10 seconds are.
		rows, err := db.Query(`SELECT job_id, at, ok, status, ms, summary FROM addon_job_history WHERE instance_id=? AND (job_id=? OR ?='') AND at>=? ORDER BY at DESC, job_id DESC LIMIT 20000`,
			in.ID, job, job, since.UTC().Format(time.RFC3339))
		if err != nil {
			jsonError(w, "Cannot read the history", 500)
			return
		}
		type point struct {
			Job     string          `json:"job"`
			At      string          `json:"at"`
			OK      bool            `json:"ok"`
			Status  int             `json:"status"`
			MS      int             `json:"ms"`
			Summary json.RawMessage `json:"summary,omitempty"`
		}
		out := []point{}
		for rows.Next() {
			var p point
			var ok int
			var sum string
			if rows.Scan(&p.Job, &p.At, &ok, &p.Status, &p.MS, &sum) == nil {
				p.OK = ok == 1
				if sum != "" {
					p.Summary = json.RawMessage(sum)
				}
				out = append(out, p)
			}
		}
		rows.Close()
		slices.Reverse(out)
		jsonOK(w, map[string]interface{}{"points": out})
	case what == "events" && r.Method == http.MethodGet:
		rows, err := db.Query(`SELECT job_id, item, label, old_state, new_state, at FROM addon_job_events WHERE instance_id=? ORDER BY id DESC LIMIT 200`, in.ID)
		if err != nil {
			jsonError(w, "Cannot read the events", 500)
			return
		}
		out := []map[string]string{}
		for rows.Next() {
			var job, item, label, o, n, at string
			if rows.Scan(&job, &item, &label, &o, &n, &at) == nil {
				out = append(out, map[string]string{"job": job, "item": item, "label": label, "old": o, "new": n, "at": at})
			}
		}
		rows.Close()
		jsonOK(w, map[string]interface{}{"events": out})
	default:
		jsonError(w, "Not found", 404)
	}
}

func addonJobStates(iid int, rec addonRecord) []map[string]interface{} {
	out := []map[string]interface{}{}
	runs := addonJobsOf(iid)
	for _, j := range rec.Jobs {
		st := map[string]interface{}{"id": j.ID, "path": j.Path, "interval_sec": j.IntervalSec}
		if run, ok := runs[addonJobKey(iid, j.ID)]; ok {
			st["last_at"], st["last_ok"], st["failures"], st["paused"], st["counts"] = run.LastAt, run.LastOK, run.Failures, run.Paused, run.Counts
			if run.LastAt.IsZero() {
				st["last_at"] = nil
			}
			if run.LastErr != "" {
				st["last_error"] = run.LastErr
			}
		}
		out = append(out, st)
	}
	return out
}

// addonAppInstancesHandler serves GET /api/addons/{key}/app-instances: the instances of an
// app addon the viewer can open, with their server, health and last check (wrm:instances).
func addonAppInstancesHandler(w http.ResponseWriter, r *http.Request, userID int, rec addonRecord, ref addonRef) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	if !addonHasCap(rec, "app.proxy") || rec.Personal {
		addonFail(w, addonErrf("E_CAPABILITY", "The addon does not declare the app.proxy capability"), 403)
		return
	}
	out := []map[string]interface{}{}
	list := addonInstanceList(ref, userID, false)
	iids := make([]int, len(list))
	for i, in := range list {
		iids[i] = in.ID
	}
	runs := addonJobsOf(iids...)
	for _, in := range list {
		conf := addonAppLoadConf(in.ID)
		item := map[string]interface{}{"id": in.ID, "name": in.Name, "configured": conf.Configured(), "local": conf.Local}
		if conf.ConnID > 0 {
			if c, err := loadConnectionRaw(conf.ConnID); err == nil {
				item["connection"] = c.Name
			}
		}
		var last time.Time
		online := true
		for _, j := range rec.Jobs {
			if run, ok := runs[addonJobKey(in.ID, j.ID)]; ok {
				if run.LastAt.After(last) {
					last = run.LastAt
				}
				online = online && run.LastOK && !run.Paused
			}
		}
		if !last.IsZero() {
			item["last_check"] = last.UTC().Format(time.RFC3339)
			item["online"] = online
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"]) })
	jsonOK(w, map[string]interface{}{"instances": out})
}

// addonAppHTTPHandler serves POST …/instances/{iid}/app/http {path}: a GET of a declared
// read path (app.readPaths) through the proxy, as the viewer, for panels (wrm:app.http).
func addonAppHTTPHandler(w http.ResponseWriter, r *http.Request, userID int, rec addonRecord, in addonInstance) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var req struct {
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
		jsonError(w, "Invalid request", 400)
		return
	}
	if req.Method != "" && req.Method != http.MethodGet {
		addonFail(w, addonErrf("E_HTTP_METHOD", "Panels only read: GET"), 403)
		return
	}
	rawP, q, _ := strings.Cut(req.Path, "?")
	p, ok := addonAppDecodeRequestPath(rawP)
	if !ok {
		addonFail(w, addonErrf("E_HTTP_PATH", "The path is not in app.readPaths"), 403)
		return
	}
	allowed := false
	for _, rp := range rec.App.ReadPaths {
		if p == rp || (strings.HasSuffix(rp, "*") && strings.HasPrefix(p, strings.TrimSuffix(rp, "*"))) {
			allowed = true
		}
	}
	if !allowed || !addonAppSafePath(rawP) || strings.ContainsAny(q, " #\r\n") {
		addonFail(w, addonErrf("E_HTTP_PATH", "The path is not in app.readPaths"), 403)
		return
	}
	conf := addonAppLoadConf(in.ID)
	if !conf.Configured() {
		addonFail(w, addonErrf("E_APP_TUNNEL", "An administrator has not picked the server of this instance yet"), 409)
		return
	}
	if _, err := addonAppMayReach(r, userID, conf); err != nil {
		jitWriteError(w, err)
		return
	}
	rt, role := addonAppRT(in.ID), addonAppRole(conf, userID)
	if conf.StepUpHours > 0 && role != "viewer" && addonAppNeedsStepUp(rec.App, p, true) { // as through the app's own address
		s, err := lookupSession(r)
		if err != nil {
			notSignedIn(w, err)
			return
		}
		if !addonAppStepUpFresh(s.ID, conf.StepUpHours) {
			rt.mu.Lock()
			rt.stepUpAsk[userID] = time.Now()
			rt.mu.Unlock()
			jsonError(w, "Confirm in WRM (password and 2FA code) to continue", 403)
			return
		}
	}
	if !rt.allow(conf.RatePerMin) {
		addonFail(w, addonErrf("E_LIMIT_RATE", "Too many requests for this app instance"), 429)
		return
	}
	target := rawP
	if q != "" {
		target += "?" + q
	}
	ident := map[string]string{"X-WRM-User": usernameOf(userID), "X-WRM-User-Id": strconv.Itoa(userID), "X-WRM-Role": role}
	status, body, _, err := addonJobGet(in.ID, conf, rec.App, target, ident, addonJobBodyMax)
	if err != nil {
		addonFail(w, rt.unreachable(userID, conf, err), 502)
		return
	}
	out := map[string]interface{}{"status": status}
	if json.Valid(body) {
		out["json"] = json.RawMessage(body)
	} else {
		out["text"] = string(body)
	}
	jsonOK(w, out)
}
