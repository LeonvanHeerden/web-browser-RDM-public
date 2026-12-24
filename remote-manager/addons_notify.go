package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Addon notifications into WRM's notification channels.
//
// An administrator routes an addon instance to one or more notification channels (e-mail,
// webhook, chat, …) with a minimum level. Two sources feed it:
//   - wrm:notify from the addon's panel (the notify capability), besides the in-app toast;
//   - state changes of the instance's background checks (the jobs capability).
//
// Messages go through the normal notification queue (digests, retries, the channel's
// minimum interval), attributed "addon: <name>". Per addon at most addonNotifyPerMin
// messages a minute are queued, and the same level and text within addonNotifyDedupe is
// queued once. The queue rows belong to the administrator who set the routes, so that
// administrator's language and quiet hours apply.

const (
	addonNotifyPerMin    = 30
	addonNotifyPerUser   = 5 // per user and instance, so one caller cannot starve others
	addonNotifyDedupe    = 5 * time.Minute
	addonNotifyMaxRoutes = 10
	addonNotifyEvent     = "addon.notice"
)

type addonNotifyRoute struct {
	Channel int    `json:"channel"`
	Address string `json:"address,omitempty"`
}

type addonNotifyConf struct {
	Routes   []addonNotifyRoute `json:"routes"`
	MinLevel string             `json:"min_level"` // info | warn | error
	Jobs     bool               `json:"jobs"`      // send check state changes
	Owner    int                `json:"owner"`     // the administrator who set the routes
}

var addonNotifyLevels = map[string]int{"info": 0, "success": 0, "warn": 1, "warning": 1, "error": 2}

func addonNotifyLevel(s string) (string, int) {
	s = strings.ToLower(strings.TrimSpace(s))
	n, ok := addonNotifyLevels[s]
	if !ok {
		return "info", 0
	}
	switch n {
	case 1:
		return "warn", 1
	case 2:
		return "error", 2
	}
	return "info", 0
}

var addonNotifyState = struct {
	sync.Mutex
	sent     map[string][]time.Time // addon id -> recent queue times
	sentUser map[string][]time.Time // user|instance -> recent queue times
	seen     map[string]time.Time   // instance|level|text -> last queued
}{sent: map[string][]time.Time{}, sentUser: map[string][]time.Time{}, seen: map[string]time.Time{}}

// addonNotifyAllow applies the per-addon and per-user+instance rate limits and the
// dedupe window. userID 0 is the background job source and uses only the addon cap.
func addonNotifyAllow(userID int, addonID string, iid int, level, text string, now time.Time) bool {
	addonNotifyState.Lock()
	defer addonNotifyState.Unlock()
	key := fmt.Sprintf("%d|%s|%s", iid, level, text)
	if t, ok := addonNotifyState.seen[key]; ok && now.Sub(t) < addonNotifyDedupe {
		return false
	}
	recent := addonNotifyState.sent[addonID][:0]
	for _, t := range addonNotifyState.sent[addonID] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= addonNotifyPerMin {
		addonNotifyState.sent[addonID] = recent
		return false
	}
	if userID > 0 {
		userKey := fmt.Sprintf("%d|%d", userID, iid)
		own := addonNotifyState.sentUser[userKey][:0]
		for _, t := range addonNotifyState.sentUser[userKey] {
			if now.Sub(t) < time.Minute {
				own = append(own, t)
			}
		}
		if len(own) >= addonNotifyPerUser {
			addonNotifyState.sentUser[userKey] = own
			return false
		}
		addonNotifyState.sentUser[userKey] = append(own, now)
	}
	addonNotifyState.sent[addonID] = append(recent, now)
	addonNotifyState.seen[key] = now
	if len(addonNotifyState.seen) > 5000 {
		for k, t := range addonNotifyState.seen {
			if now.Sub(t) >= addonNotifyDedupe {
				delete(addonNotifyState.seen, k)
			}
		}
	}
	return true
}

// addonNotifyClean keeps free caller text on one line and breaks link schemes so a
// notification card cannot render a clickable attacker link.
func addonNotifyClean(s string, max int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	s = strings.ReplaceAll(s, "://", "[:]//")
	return truncateStr(strings.TrimSpace(s), max)
}

// addonNotify queues one addon message on the instance's routes. It reports how many
// routes got it (0 when none are set, the level is below the minimum, or it was limited).
func addonNotify(rec addonRecord, iid, actorID int, level, text string) int {
	conf := addonAppLoadConf(iid)
	nc := conf.Notify
	if nc == nil || len(nc.Routes) == 0 || nc.Owner <= 0 || !settingBool("notifications_enabled") {
		return 0
	}
	level, n := addonNotifyLevel(level)
	if _, min := addonNotifyLevel(nc.MinLevel); n < min {
		return 0
	}
	text = addonNotifyClean(text, 500)
	if text == "" || !addonNotifyAllow(actorID, rec.ID, iid, level, text, time.Now()) {
		return 0
	}
	name := addonNotifyClean(rec.Name, 100)
	if rec.UI != nil && rec.UI.Title != "" {
		name = addonNotifyClean(rec.UI.Title, 100)
	}
	var inst string
	db.QueryRow(`SELECT name FROM addon_instances WHERE id=?`, iid).Scan(&inst)
	inst = addonNotifyClean(inst, 40)
	mark := map[string]string{"info": "ℹ️", "warn": "⚠️", "error": "🔴"}[level]
	// The caller usually owns the instance name: the title shows the instance id,
	// and the name appears only on its own plain-text line in the body.
	title := truncateStr(fmt.Sprintf("%s addon: %s (#%d): %s", mark, name, iid, text), 300)
	body := fmt.Sprintf("addon: %s\ninstance: %s (#%d)\nlevel: %s\n\n%s", name, inst, iid, level, text)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	queued := 0
	for _, rt := range nc.Routes {
		ch, err := loadNotifyChannel(rt.Channel)
		if err != nil || !ch.Enabled {
			continue
		}
		if _, err := db.Exec(`INSERT INTO notify_pending (user_id, channel_id, address, event, title, body, created_at) VALUES (?,?,?,?,?,?,?)`,
			nc.Owner, rt.Channel, rt.Address, addonNotifyEvent, title, body, now); err == nil {
			queued++
		}
	}
	if queued > 0 {
		// Only older addon rows are pruned; real alerts of the same administrator stay.
		db.Exec(`DELETE FROM notify_pending WHERE user_id=? AND event=? AND id NOT IN (SELECT id FROM notify_pending WHERE user_id=? AND event=? ORDER BY id DESC LIMIT ?)`,
			nc.Owner, addonNotifyEvent, nc.Owner, addonNotifyEvent, maxPendingPerUser)
		notifier.poke()
	}
	return queued
}

// addonNotifyJobChange sends check state changes when the routes ask for them.
func addonNotifyJobChange(tg addonJobTarget, job, item, label, old, new string) {
	if tg.conf.Notify == nil || !tg.conf.Notify.Jobs {
		return
	}
	level := map[string]string{"down": "error", "warn": "warn", "paused": "warn"}[new]
	if level == "" {
		level = "info"
	}
	what := label
	if what == "" {
		what = item
	}
	addonNotify(tg.rec, tg.iid, 0, level, fmt.Sprintf("%s: %s → %s", what, old, new))
}

func init() { addonJobChanged = addonNotifyJobChange }

// addonNotifyHandler serves …/instances/{iid}/notify (POST: a message from the panel) and
// …/instances/{iid}/notify/routes (GET for everyone who sees the instance, PUT for admins).
func addonNotifyHandler(w http.ResponseWriter, r *http.Request, userID int, admin bool, rec addonRecord, in addonInstance, rest []string) {
	if !addonHasCap(rec, "notify") && !addonHasCap(rec, "jobs") {
		addonFail(w, addonErrf("E_CAPABILITY", "The addon declares neither the notify nor the jobs capability"), 403)
		return
	}
	switch {
	case len(rest) == 0 && r.Method == http.MethodPost:
		if !addonHasCap(rec, "notify") {
			addonFail(w, addonErrf("E_CAPABILITY", "The addon does not declare the notify capability"), 403)
			return
		}
		conf := addonAppLoadConf(in.ID)
		role := addonAppRole(conf, userID)
		if !(admin || (in.OwnerID > 0 && in.OwnerID == userID) || role == "operator" || role == "admin") {
			jsonError(w, "Your role in this app is viewer (read only)", 403)
			return
		}
		var req struct {
			Level string `json:"level"`
			Text  string `json:"text"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil || strings.TrimSpace(req.Text) == "" {
			jsonError(w, "Invalid request", 400)
			return
		}
		queued := addonNotify(rec, in.ID, userID, req.Level, req.Text)
		auditLog(r, userID, "addon.notify", rec.ID, map[string]interface{}{"instance": in.ID, "level": req.Level, "queued": queued})
		jsonOK(w, map[string]int{"queued": queued})
	case len(rest) == 1 && rest[0] == "routes" && r.Method == http.MethodGet:
		nc := addonAppLoadConf(in.ID).Notify
		if nc == nil {
			nc = &addonNotifyConf{MinLevel: "warn", Jobs: true, Routes: []addonNotifyRoute{}}
		}
		routes := append([]addonNotifyRoute(nil), nc.Routes...)
		manager := admin || (in.OwnerID > 0 && in.OwnerID == userID)
		if !manager {
			for i := range routes {
				routes[i].Address = ""
			}
		}
		jsonOK(w, map[string]interface{}{"routes": routes, "min_level": nc.MinLevel, "jobs": nc.Jobs, "can_edit": admin})
	case len(rest) == 1 && rest[0] == "routes" && r.Method == http.MethodPut:
		if !admin {
			jsonError(w, "Only an administrator routes addon notifications", 403)
			return
		}
		var req addonNotifyConf
		if json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&req) != nil {
			jsonError(w, "Invalid request", 400)
			return
		}
		if len(req.Routes) > addonNotifyMaxRoutes {
			jsonError(w, fmt.Sprintf("At most %d routes", addonNotifyMaxRoutes), 400)
			return
		}
		if _, ok := addonNotifyLevels[req.MinLevel]; !ok {
			jsonError(w, "min_level must be info, warn or error", 400)
			return
		}
		req.MinLevel, _ = addonNotifyLevel(req.MinLevel)
		seen := map[string]bool{}
		routes := []addonNotifyRoute{}
		for _, rt := range req.Routes {
			ch, err := loadNotifyChannel(rt.Channel)
			if err != nil {
				jsonError(w, "Unknown notification channel", 400)
				return
			}
			rt.Address = strings.TrimSpace(rt.Address)
			if err := validateNotifyAddress(ch, rt.Address); err != nil {
				jsonError(w, err.Error(), 400)
				return
			}
			k := fmt.Sprintf("%d|%s", rt.Channel, rt.Address)
			if !seen[k] {
				seen[k] = true
				routes = append(routes, rt)
			}
		}
		req.Routes, req.Owner = routes, userID
		if _, err := addonAppChangeConf(in.ID, func(conf *addonAppConf) {
			conf.Notify = &req
			if len(routes) == 0 {
				conf.Notify = nil
			}
		}); err != nil {
			unchanged(w, "route the notifications of an addon", err)
			return
		}
		chans := make([]int, 0, len(routes))
		for _, rt := range routes {
			chans = append(chans, rt.Channel)
		}
		auditLog(r, userID, "addon.notify_routes", rec.ID, map[string]interface{}{"instance": in.ID, "channels": chans, "min_level": req.MinLevel, "jobs": req.Jobs})
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Not found", 404)
	}
}
