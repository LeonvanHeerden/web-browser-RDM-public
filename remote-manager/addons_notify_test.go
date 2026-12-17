package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Addon notifications: admin routes, minimum level, dedupe, rate limit and check state changes.
func TestAddonNotifyRoutes(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "addon-notify-admin", true)
	user := newTestUser(t, srv, "addon-notify-user", false)
	setSetting("notifications_enabled", "1")
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO notify_channels (name, kind, config, enabled, user_address, created_at, updated_at) VALUES ('hook','webhook','{}',1,0,?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	chID, _ := res.LastInsertId()

	manifest := `{"apiVersion":2,"id":"demo.notify","name":"Demo notify","version":"1.0.0","capabilities":["ui.panel","notify"],"ui":{"panel":"p.html"}}`
	if r := addonPost(admin, "/api/addons/install", addonZip(t, map[string]string{"addon.json": manifest, "p.html": "<p>x</p>"})); r.Code != 200 {
		t.Fatalf("install: %d %s", r.Code, r.Raw)
	}
	addonReq(admin, "POST", "/api/addons/demo.notify/enable", "")
	in := addonReq(admin, "POST", "/api/addons/demo.notify/instances", `{"name":"Main","shared":true}`)
	iid := int(in.Body["id"].(float64))
	base := fmt.Sprintf("/api/addons/demo.notify/instances/%d/notify", iid)

	if r := addonReq(user, "POST", base, `{"level":"error","text":"before routes"}`); r.Code != 403 {
		t.Fatalf("a viewer sent an addon notification: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(admin, "POST", base, `{"level":"error","text":"before routes"}`); r.Code != 200 || r.Body["queued"].(float64) != 0 {
		t.Fatalf("queued without routes: %d %s", r.Code, r.Raw)
	}
	routes := fmt.Sprintf(`{"routes":[{"channel":%d}],"min_level":"warn","jobs":true}`, chID)
	if r := addonReq(user, "PUT", base+"/routes", routes); r.Code != 403 {
		t.Fatalf("non-admin set routes: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", base+"/routes", `{"routes":[{"channel":999999}],"min_level":"warn"}`); r.Code != 400 {
		t.Fatalf("unknown channel accepted: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", base+"/routes", fmt.Sprintf(`{"routes":[{"channel":%d,"address":"x@example.com"}],"min_level":"warn"}`, chID)); r.Code != 400 {
		t.Fatalf("address on a fixed channel accepted: %d", r.Code)
	}
	if r := addonReq(admin, "PUT", base+"/routes", routes); r.Code != 200 {
		t.Fatalf("routes: %d %s", r.Code, r.Raw)
	}
	if r := addonReq(user, "GET", base+"/routes", ""); r.Code != 200 || r.Body["can_edit"] != false || r.Body["min_level"] != "warn" {
		t.Fatalf("get routes: %d %s", r.Code, r.Raw)
	}
	q := func(level, text string) float64 {
		r := addonReq(admin, "POST", base, fmt.Sprintf(`{"level":%q,"text":%q}`, level, text))
		if r.Code != 200 {
			t.Fatalf("notify: %d %s", r.Code, r.Raw)
		}
		return r.Body["queued"].(float64)
	}
	if q("info", "just info") != 0 {
		t.Fatal("info below the minimum level was queued")
	}
	if q("error", "item one is down") != 1 || q("error", "item one is down") != 0 {
		t.Fatal("first error not queued once, or the repeat was not dropped")
	}
	var title string
	db.QueryRow(`SELECT title FROM notify_pending WHERE channel_id=? ORDER BY id DESC LIMIT 1`, chID).Scan(&title)
	if !strings.Contains(title, "addon: Demo notify") || !strings.Contains(title, "item one is down") {
		t.Fatalf("title: %q", title)
	}

	// state changes of checks
	tg := addonJobTarget{iid: iid, rec: addonRecord{ID: "demo.notify", Name: "Demo notify"}, conf: addonAppLoadConf(iid)}
	var before, after int
	db.QueryRow(`SELECT COUNT(*) FROM notify_pending WHERE channel_id=?`, chID).Scan(&before)
	addonJobChanged(tg, "status", "a1", "Item one", "ok", "down")
	db.QueryRow(`SELECT COUNT(*) FROM notify_pending WHERE channel_id=?`, chID).Scan(&after)
	if after != before+1 {
		t.Fatalf("job change not queued: %d -> %d", before, after)
	}

	// rate limit: at most addonNotifyPerMin a minute per addon
	ok := 0
	for i := 0; i < addonNotifyPerMin+5; i++ {
		if addonNotifyAllow(0, "rate.test", 1, "warn", fmt.Sprintf("m%d", i), time.Now()) {
			ok++
		}
	}
	if ok != addonNotifyPerMin {
		t.Fatalf("rate limit let %d through", ok)
	}
}
