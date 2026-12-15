package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// jobs: background checks of an app instance, history, state changes, back-off and pause,
// wrm:instances and wrm:app.http.

func TestAddonJobsHistoryAndReadPaths(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "jobs-admin", true)
	viewer := newTestUser(t, srv, "jobs-viewer", false)
	sshAddr := startTestSSHServer(t)
	connID := admin.addConnection("demo-api", sshAddr)

	var health atomic.Value
	health.Store("ok")
	var fail atomic.Bool
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/api/v1/status":
			fmt.Fprintf(w, `{"items":[{"id":"a1","name":"Item one","health":%q},{"id":"a2","name":"Item two","health":"ok"}]}`, health.Load())
		case "/api/v1/info":
			fmt.Fprintf(w, `{"user":%q,"role":%q}`, r.Header.Get("X-WRM-User"), r.Header.Get("X-WRM-Role"))
		default:
			w.Write([]byte(`{"secret":"no"}`))
		}
	})}
	go app.Serve(ln)
	t.Cleanup(func() { app.Close() })
	port := ln.Addr().(*net.TCPAddr).Port

	bad := `{"apiVersion":2,"id":"jobs.bad","name":"x","version":"1","capabilities":["app.proxy","jobs"],"app":{"port":8080},"jobs":[{"id":"s","path":"/x","intervalSec":2}]}`
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": bad})); r.Code != 400 || r.Body["code"] != "E_JOB_LIMIT" {
		t.Fatalf("short interval accepted: %d %s", r.Code, r.Raw)
	}
	manifest := fmt.Sprintf(`{"apiVersion":2,"id":"demo.jobs","name":"Demo jobs","version":"1.0.0","capabilities":["app.proxy","jobs"],
		"app":{"port":%d,"identity":true,"readPaths":["/api/v1/status","/api/v1/info"]},
		"jobs":[{"id":"status","path":"/api/v1/status","intervalSec":15,"state":{"list":"items","key":"id","label":"name","field":"health"}}]}`, port)
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest})); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/demo.jobs/enable", "")
	in := addonReq(admin, "POST", "/api/addons/demo.jobs/instances", `{"name":"Server A","shared":true}`)
	iid := int(in.Body["id"].(float64))
	t.Cleanup(func() { addonAppStop(iid, "") })
	base := fmt.Sprintf("/api/addons/demo.jobs/instances/%d", iid)
	if r := addonReq(admin, "PUT", base+"/app", fmt.Sprintf(`{"conn_id":%d}`, connID)); r.Code != 200 {
		t.Fatalf("configure: %d %s", r.Code, r.Raw)
	}
	key := addonJobKey(iid, "status")
	runNow := func() {
		addonJobRuns.Lock()
		if run := addonJobRuns.m[key]; run != nil {
			run.NextAt = time.Time{}
		}
		addonJobRuns.Unlock()
		addonJobsTick()
	}

	runNow()
	health.Store("down")
	runNow()
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM addon_job_history WHERE instance_id=? AND ok=1`, iid).Scan(&n)
	if n != 2 {
		t.Fatalf("history points: %d", n)
	}
	ev := addonReq(viewer, "GET", base+"/events", "")
	if ev.Code != 200 || !strings.Contains(ev.Raw, `"new":"down"`) || !strings.Contains(ev.Raw, "Item one") {
		t.Fatalf("events: %d %s", ev.Code, ev.Raw)
	}
	// Dedupe: flapping back to down within 5 minutes is not a new event.
	health.Store("ok")
	runNow()
	health.Store("down")
	runNow()
	db.QueryRow(`SELECT COUNT(*) FROM addon_job_events WHERE instance_id=? AND new_state='down'`, iid).Scan(&n)
	if n != 1 {
		t.Fatalf("down events after a flap: %d", n)
	}
	if h := addonReq(viewer, "GET", base+"/history?job=status", ""); h.Code != 200 || strings.Count(h.Raw, `"job":"status"`) != 4 {
		t.Fatalf("history: %d %s", h.Code, h.Raw)
	}

	// wrm:instances and wrm:app.http.
	if r := addonReq(viewer, "GET", "/api/addons/demo.jobs/app-instances", ""); r.Code != 200 || !strings.Contains(r.Raw, `"connection":"demo-api"`) || !strings.Contains(r.Raw, `"online":true`) {
		t.Fatalf("app instances: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(viewer, "POST", base+"/app/http", `{"path":"/api/v1/info"}`); r.Code != 200 || !strings.Contains(r.Raw, `"user":"jobs-viewer"`) || !strings.Contains(r.Raw, `"role":"viewer"`) {
		t.Fatalf("app.http: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(viewer, "POST", base+"/app/http", `{"path":"/api/v1/other"}`); r.Code != 403 {
		t.Fatalf("undeclared path read: %d", r.Code)
	}
	if r := addonReq(viewer, "POST", base+"/app/http", `{"method":"POST","path":"/api/v1/info"}`); r.Code != 403 {
		t.Fatalf("POST through app.http: %d", r.Code)
	}

	// Failures back off and pause the check after 10 in a row.
	fail.Store(true)
	runNow()
	addonJobRuns.Lock()
	run := addonJobRuns.m[key]
	if run.Failures != 1 || time.Until(run.NextAt) < 25*time.Second {
		addonJobRuns.Unlock()
		t.Fatalf("no back-off: failures %d next in %s", run.Failures, time.Until(run.NextAt))
	}
	run.Failures = 9
	addonJobRuns.Unlock()
	runNow()
	if j := addonReq(admin, "GET", base+"/jobs", ""); !strings.Contains(j.Raw, `"paused":true`) {
		t.Fatalf("not paused: %s", j.Raw)
	}
	if c := addonAppLoadConf(iid); !addonJobPaused(c, "status") {
		t.Fatal("pause not saved")
	}
	if r := addonReq(viewer, "POST", base+"/jobs/status/resume", "{}"); r.Code != 403 {
		t.Fatalf("viewer resumed: %d", r.Code)
	}
	fail.Store(false)
	if r := addonReq(admin, "POST", base+"/jobs/status/resume", "{}"); r.Code != 200 {
		t.Fatalf("resume: %d %s", r.Code, r.Raw)
	}
	runNow()
	if j := addonReq(admin, "GET", base+"/jobs", ""); !strings.Contains(j.Raw, `"paused":false`) || !strings.Contains(j.Raw, `"last_ok":true`) {
		t.Fatalf("after resume: %s", j.Raw)
	}
}
