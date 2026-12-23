package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// ─── CHECKS ABOUT SEVERAL NODES (see cluster.go) ─

// clusterDifferences names the nodes that run with another configuration than this one, with the
// variables that differ: "node-2: WRM_PROXIES, WRM_REQUIRE_2FA".
func clusterDifferences(own map[string]string, others []clusterNode) []string {
	var out []string
	for _, n := range others {
		var in struct {
			Env map[string]string `json:"env"`
		}
		json.Unmarshal([]byte(n.Info), &in)
		var names []string
		for name, v := range own {
			if in.Env[name] != v {
				names = append(names, name)
			}
		}
		for name := range in.Env {
			if _, ok := own[name]; !ok {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			sort.Strings(names)
			out = append(out, n.Name+": "+strings.Join(names, ", "))
		}
	}
	sort.Strings(out)
	return out
}

// nodesPosture reports what works on one server but not on several.
func nodesPosture(strict bool) []postureCheck {
	c := cluster
	if c == nil {
		return nil
	}
	bad := map[bool]string{true: "bad", false: "warn"}[strict]
	config := postureCheck{ID: "node_config", Kind: "check", Status: "ok"}
	if d := clusterDifferences(clusterConfigEnv(), c.others()); len(d) > 0 {
		config.Status, config.Value, config.Count = bad, strings.Join(d, "; "), len(d)
	}
	checks := []postureCheck{config}
	// A recording that lies on one machine can be played only while that node runs, and is lost
	// with its disk.
	if settingBool("session_recording") {
		rec := postureCheck{ID: "node_recordings", Kind: "check", Status: "ok"}
		if !fileStorageOn() {
			rec.Status, rec.Value = bad, "local"
		}
		checks = append(checks, rec)
	}
	var files int
	if db.QueryRow(`SELECT COUNT(*) FROM siem_destinations WHERE kind='jsonl' AND enabled=1`).Scan(&files); files > 0 {
		checks = append(checks, postureCheck{ID: "node_siem_file", Kind: "check", Status: "warn", Count: files})
	}
	return checks
}

// ─── wrm doctor ──────────────────────────────────────

// doctorNodes tells about the nodes on this database; nil when there are none.
func doctorNodes(d *sql.DB) *doctorCheck {
	made := func(status, detail, fix string) *doctorCheck { c := check("nodes", status, detail, fix); return &c }
	name := strings.TrimSpace(os.Getenv(clusterNodeEnv))
	if _, err := clusterFromEnv(); err != nil {
		return made("fail", err.Error(), "WRM does not start like this: correct the variable, or remove "+clusterNodeEnv+" to run a single server")
	}
	if d == nil || databaseURL() == "" {
		return nil
	}
	var list, late []string
	running, leader := 0, ""
	rows, err := d.Query(`SELECT name, version, leader, stopped, ` + clusterNow + ` - beat_at FROM cluster_nodes ORDER BY name`)
	if err != nil {
		return nil // a database from before there were nodes
	}
	defer rows.Close()
	for rows.Next() {
		n := clusterNode{session: true}
		var leads, stopped int
		if rows.Scan(&n.Name, &n.Version, &leads, &stopped, &n.Age) != nil {
			continue
		}
		n.Stopped = stopped != 0
		switch {
		case n.Stopped:
			list = append(list, n.Name+" is stopped")
		case !n.alive():
			late = append(late, n.Name)
			list = append(list, fmt.Sprintf("%s does not answer since %v", n.Name, time.Duration(n.Age)*time.Second))
		default:
			running++
			list = append(list, n.Name+" runs "+n.Version)
			if leads != 0 {
				leader = n.Name
			}
		}
	}
	if len(list) == 0 && name == "" {
		return nil
	}
	detail := strings.Join(append(list, map[bool]string{true: "the leader is " + leader, false: "no node leads"}[leader != ""]), "; ")
	switch {
	case name == "" && running > 0:
		return made("warn", detail, clusterNodeEnv+" is not set here: a server without it does not start while nodes run")
	case len(late) > 0:
		return made("warn", detail, "Start "+strings.Join(late, ", ")+" again, or remove a node you no longer need under Admin → Nodes")
	case running > 0 && leader == "":
		return made("warn", detail, "Another node takes the lead within a minute; if not, read the log of the nodes")
	}
	return made("ok", detail, "")
}
