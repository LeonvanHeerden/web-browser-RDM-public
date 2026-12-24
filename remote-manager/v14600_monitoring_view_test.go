package main

import (
	"testing"
)

// v14.60.0 (#292): the panel lists only monitored servers, and a server may be polled once a day.
func TestMonitoringPanelListAndInterval(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "monview", false)
	on := u.addConnection("demo-api", "192.0.2.10:22")
	u.addConnection("demo-web", "192.0.2.11:22")
	bulk := func(interval int) int {
		return u.jsonDo("POST", "/api/monitoring/bulk", map[string]interface{}{"ids": []int{on}, "enabled": true, "interval": interval}, nil)
	}
	if code := bulk(86401); code != 400 {
		t.Fatalf("interval over a day accepted: %d", code)
	}
	if code := bulk(86400); code != 200 {
		t.Fatalf("daily interval refused: %d", code)
	}
	var all, monitored []struct {
		Connection connView      `json:"connection"`
		Config     monitorConfig `json:"config"`
	}
	u.jsonDo("GET", "/api/monitoring", nil, &all)
	u.jsonDo("GET", "/api/monitoring?enabled=1", nil, &monitored)
	if len(all) != 2 || len(monitored) != 1 || monitored[0].Connection.ID != on || monitored[0].Config.Interval != 86400 {
		t.Fatalf("all %d, monitored %+v", len(all), monitored)
	}
}

// v14.60.0 (#209): the shared tree carries the owner's icons, and the number of tunnels only
// for members who may use the tunnels.
func TestSharedTreeLabelsAndTunnelCount(t *testing.T) {
	srv := newTestServer(t)
	owner := newTestUser(t, srv, "tree-owner", false)
	op := newTestUser(t, srv, "tree-operator", false)
	var folder Folder
	owner.jsonDo("POST", "/api/folders", map[string]interface{}{"name": "demo-team"}, &folder)
	conn := owner.addConnection("demo-api", "192.0.2.10:22")
	db.Exec(`UPDATE connections SET folder_id=? WHERE id=?`, folder.ID, conn)
	if err := saveVisualLabel(db, "folder", folder.ID, owner.userID, &visualLabel{Color: "#112233", Icon: "rack"}); err != nil {
		t.Fatal(err)
	}
	if err := saveVisualLabel(db, "connection", conn, owner.userID, &visualLabel{Icon: "linux"}); err != nil {
		t.Fatal(err)
	}
	if code := owner.jsonDo("PUT", "/api/connections/"+itoa(conn)+"/tunnels", []map[string]interface{}{
		{"name": "demo", "kind": "local", "target_host": "127.0.0.1", "target_port": 8080}}, nil); code != 200 {
		t.Fatalf("tunnel: %d", code)
	}
	share := mustShare(t, owner.userID, "members", RoleViewer, "")
	db.Exec(`INSERT INTO share_items (share_id, folder_id) VALUES (?,?)`, share.ID, folder.ID)
	db.Exec(`INSERT INTO share_members (share_id, user_id, role) VALUES (?,?,?)`, share.ID, op.userID, RoleOperator)
	type tree struct {
		Connections []SharedConn   `json:"connections"`
		Folders     []SharedFolder `json:"folders"`
	}
	look := func(step string, tunnels int) {
		t.Helper()
		var room tree
		var list []tree
		op.jsonDo("GET", "/api/share/"+share.Token, nil, &room)
		op.jsonDo("GET", "/api/shared", nil, &list)
		if len(list) != 1 {
			t.Fatalf("%s: %d shares", step, len(list))
		}
		for _, x := range []tree{room, list[0]} {
			if len(x.Connections) != 1 || len(x.Folders) != 1 {
				t.Fatalf("%s: %+v", step, x)
			}
			c, f := x.Connections[0], x.Folders[0]
			if c.Label == nil || c.Label.Icon != "linux" || f.Label == nil || f.Label.Icon != "rack" || f.Label.Color != "#112233" {
				t.Fatalf("%s: labels missing: %+v %+v", step, c.Label, f.Label)
			}
			if c.Tunnels != tunnels {
				t.Fatalf("%s: %d tunnels shown, want %d", step, c.Tunnels, tunnels)
			}
		}
	}
	look("no tunnel rights", 0)
	db.Exec(`UPDATE share_links SET allow_tunnels=1 WHERE id=?`, share.ID)
	look("may start and stop", 1)
}
