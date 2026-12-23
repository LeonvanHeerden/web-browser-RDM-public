package main

// Admin → Backups: the target and schedule of the protected backups (backup.go), the check of
// the target, a manual run, and the token with which an isolated host reports restore tests.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	backupReportPath      = "/api/admin/backups/restore-report"
	backupReportKeyPrefix = "wrmbr_"
	backupReportMaxBody   = 64 << 10
)

// GET    /api/admin/backups                → settings, state, runs, restore tests, posture
// PUT    /api/admin/backups                → change settings, then check the target
// POST   /api/admin/backups/check          → check the target again
// POST   /api/admin/backups/run            → start one backup now
// POST   /api/admin/backups/recovery       → the recovery file as a download (recovery_file.go)
// POST   /api/admin/backups/report-token   → create (replace) the report token, shown once
// DELETE /api/admin/backups/report-token   → revoke it
func apiAdminBackupsHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	switch rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/backups"), "/"); {
	case rest == "" && r.Method == http.MethodGet:
		writeBackupView(w)
	case rest == "" && r.Method == http.MethodPut:
		saveBackupSettings(w, r, adminID)
	case rest == "check" && r.Method == http.MethodPost:
		s, err := confirmedBackupStorage()
		if err == nil {
			err = checkBackupTarget(r, adminID, s)
		}
		if err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		writeBackupView(w)
	case rest == "run" && r.Method == http.MethodPost:
		if !settingBool("backup_enabled") {
			jsonError(w, "Turn the backups on first", 400)
			return
		}
		if !startBackup("manual", adminID) {
			jsonError(w, "A backup is already running", 409)
			return
		}
		jsonStatus(w, http.StatusAccepted, map[string]bool{"started": true})
	case rest == "recovery" && r.Method == http.MethodPost:
		apiRecoveryFile(w, r, adminID)
	case rest == "report-token" && r.Method == http.MethodPost:
		if !requireStepUpAlways(w, r, "backup.report_key") {
			return
		}
		tok := backupReportKeyPrefix + randomToken(32)
		by := usernameOf(adminID)
		if _, err := updateBackupState(func(b *backupState) {
			b.ReportHash, b.ReportAt, b.ReportBy = sha256Hex(tok), nowRFC(), by
		}); err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		auditLog(r, adminID, "backup.report_key_created", "", nil)
		jsonOK(w, map[string]string{"token": tok, "url": mcpBaseURL(r) + backupReportPath})
	case rest == "report-token" && r.Method == http.MethodDelete:
		if !requireStepUp(w, r, "backup.report_key") {
			return
		}
		if _, err := updateBackupState(func(b *backupState) { b.ReportHash, b.ReportAt, b.ReportBy = "", "", "" }); err != nil {
			jsonError(w, "Server error", 500)
			return
		}
		auditLog(r, adminID, "backup.report_key_revoked", "", nil)
		jsonOK(w, map[string]bool{"ok": true})
	default:
		jsonError(w, "Not found", 404)
	}
}

func jsonStatus(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// startBackup starts a run in the background; false when one is running.
func startBackup(kind string, userID int) bool {
	if !backupRunning.TryLock() {
		return false
	}
	backupActive.Store(true) // the page that asked sees it at once
	go func() {
		defer backupRunning.Unlock()
		defer recoverGo("backup")
		runBackupLocked(context.Background(), kind, userID)
	}()
	return true
}

func checkBackupTarget(r *http.Request, adminID int, s Storage) error {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	st, err := probeBackupTarget(ctx, s)
	if err != nil {
		return err
	}
	auditLog(r, adminID, "backup.target_checked", s.Name, map[string]interface{}{"storage_id": s.ID, "deletable": st.Deletable, "object_lock": st.Lock, "overwrite": st.Overwrite})
	return nil
}

func saveBackupSettings(w http.ResponseWriter, r *http.Request, adminID int) {
	var payload map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	values := map[string]string{}
	for k, raw := range payload {
		if !isBackupSetting(k) {
			jsonError(w, "unknown backup setting "+strconv.Quote(truncateStr(k, 60)), 400)
			return
		}
		var v string
		switch x := raw.(type) {
		case string:
			v = x
		case bool:
			v = map[bool]string{true: "1", false: "0"}[x]
		case float64:
			v = strconv.FormatFloat(x, 'f', -1, 64)
		default:
			jsonError(w, k+": expected text, a number or true/false", 400)
			return
		}
		spec, _ := settingSpecFor(k)
		nv, err := validateSetting(spec, v)
		if err != nil {
			jsonError(w, k+": "+err.Error(), 400)
			return
		}
		if nv == getSetting(k) {
			continue
		}
		if settingLocked(k) {
			jsonError(w, k+" is set by the environment variable "+settingEnvName(k), 400)
			return
		}
		values[k] = nv
	}
	effective := func(k string) string {
		if v, ok := values[k]; ok {
			return v
		}
		return getSetting(k)
	}
	// Where the copies go, who can open them and whether they run at all are security
	// changes and always need a fresh confirmation; the schedule follows the step-up policy.
	st, err := readBackupState()
	if err != nil {
		databaseDown(w, "read the backup settings", err)
		return
	}
	sensitive := false
	for _, k := range []string{"backup_enabled", "backup_storage_id", "backup_prefix", "backup_recipients", "backup_include_key"} {
		if _, ok := values[k]; ok {
			sensitive = true
		}
	}
	on := effective("backup_enabled") == "1"
	id, _ := strconv.Atoi(effective("backup_storage_id"))
	var target Storage
	if on || id > 0 {
		if target, err = backupStorage(id); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		if st.TargetID != target.ID || st.Target != backupTargetPrint(target) {
			sensitive = true // also saving again after the storage itself was edited
		}
	}
	if on && effective("backup_recipients") == "" {
		jsonError(w, "Enter at least one age public key (age1…); without it WRM cannot encrypt the backup", 400)
		return
	}
	if sensitive {
		if !requireStepUpAlways(w, r, "backup.config") {
			return
		}
	} else if !requireStepUp(w, r, "backup.config") {
		return
	}

	changed := map[string]string{}
	for _, k := range backupSettings { // a fixed order: backup_enabled takes effect with the rest in place
		v, ok := values[k]
		if !ok || k == "backup_enabled" {
			continue
		}
		if _, err := setSetting(k, v); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		changed[k] = v
		if k == "backup_recipients" {
			changed[k] = shortRecipients(v)
		}
	}
	st, err = updateBackupState(func(b *backupState) {
		if target.ID > 0 {
			fp := backupTargetPrint(target)
			if b.TargetID != target.ID || b.Target != fp {
				b.ProbeAt, b.Deletable, b.DeleteErr, b.Lock, b.LockMode, b.LockDays, b.LockErr = "", "", "", "", "", 0, ""
				b.Overwrite, b.NoCondition = "", false
			}
			b.TargetID, b.Target = target.ID, fp
		}
		if !on {
			b.EnabledAt, b.Failures, b.NotifiedAt = "", 0, ""
		} else if b.EnabledAt == "" {
			b.EnabledAt = nowRFC()
		}
	})
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	if v, ok := values["backup_enabled"]; ok {
		if _, err := setSetting("backup_enabled", v); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
		changed["backup_enabled"] = v
	}
	if len(changed) > 0 {
		auditLog(r, adminID, "backup.config", target.Name, changed)
	}
	if target.ID > 0 && (sensitive || st.ProbeAt == "") {
		if err := checkBackupTarget(r, adminID, target); err != nil {
			log.Printf("backup: target check: %s", logSafe(err.Error())) // #nosec G706 -- logSafe removes line breaks
		}
	}
	if on && changed["backup_enabled"] == "1" {
		startBackup("manual", adminID) // show at once whether it works
	}
	writeBackupView(w)
}

func writeBackupView(w http.ResponseWriter) {
	view, err := backupAdminView()
	if err != nil {
		databaseDown(w, "read the backup settings", err)
		return
	}
	jsonOK(w, view)
}

// shortRecipients keeps the audit entry readable: a post-quantum key has almost 2,000
// characters. Both ends still tell which key it was.
func shortRecipients(v string) string {
	names := strings.Split(v, ",")
	for i, n := range names {
		if len(n) > 80 {
			names[i] = n[:24] + "…" + n[len(n)-16:]
		}
	}
	return strings.Join(names, ", ")
}

func backupAdminView() (map[string]interface{}, error) {
	st, err := readBackupState()
	if err != nil {
		return nil, err
	}
	install, err := backupInstallID()
	if err != nil {
		return nil, err
	}
	folder, err := backupObjectBase()
	if err != nil {
		return nil, err
	}
	config := map[string]interface{}{}
	for _, k := range backupSettings {
		s, _ := settingSpecFor(k)
		item := map[string]interface{}{"value": getSetting(k), "locked": settingLocked(k), "env": settingEnvName(k)}
		if s.Kind == "int" {
			item["min"], item["max"] = s.Min, s.Max
		}
		config[k] = item
	}
	storages := []map[string]interface{}{}
	if rows, err := db.Query(`SELECT s.id, s.name, s.endpoint, s.bucket, s.prefix, u.username FROM storages s JOIN users u ON u.id=s.user_id
		WHERE u.is_admin=1 AND u.disabled=0 ORDER BY s.name COLLATE NOCASE`); err == nil {
		for rows.Next() {
			var id int
			var name, endpoint, bucket, prefix, owner string
			if rows.Scan(&id, &name, &endpoint, &bucket, &prefix, &owner) == nil {
				storages = append(storages, map[string]interface{}{"id": id, "name": name, "endpoint": endpoint, "bucket": bucket, "prefix": prefix, "owner": owner})
			}
		}
		rows.Close()
	}
	runs := []backupRun{}
	if rows, err := db.Query(`SELECT id, started_at, finished_at, kind, status, storage_id, object_key, size_bytes, db_bytes, manifest_sha256, retain_until, error
		FROM backup_runs ORDER BY id DESC LIMIT 30`); err == nil {
		for rows.Next() {
			var b backupRun
			if rows.Scan(&b.ID, &b.StartedAt, &b.FinishedAt, &b.Kind, &b.Status, &b.StorageID, &b.ObjectKey, &b.Size, &b.DBBytes, &b.ManifestSHA256, &b.RetainUntil, &b.Error) == nil {
				runs = append(runs, b)
			}
		}
		rows.Close()
	}
	tests := []map[string]interface{}{}
	if rows, err := db.Query(`SELECT received_at, tested_at, backup_at, ok, ip, report FROM backup_restore_tests ORDER BY id DESC LIMIT 10`); err == nil {
		for rows.Next() {
			var received, tested, backupAt, ip, raw string
			var ok int
			if rows.Scan(&received, &tested, &backupAt, &ok, &ip, &raw) == nil {
				var rep restoreReport
				json.Unmarshal([]byte(raw), &rep)
				tests = append(tests, map[string]interface{}{"received_at": received, "tested_at": tested, "backup_at": backupAt, "ok": ok == 1, "ip": ip,
					"checks": rep.Checks, "encryption_key": rep.EncryptionKey, "error": rep.Error})
			}
		}
		rows.Close()
	}
	var lastSize int64
	db.QueryRow(`SELECT size_bytes FROM backup_runs WHERE status='ok' ORDER BY id DESC LIMIT 1`).Scan(&lastSize)
	perDay := int64(24 * time.Hour / backupInterval())
	view := map[string]interface{}{
		"key_store": keystoreInUse(), "config": config, "storages": storages, "runs": runs, "tests": tests, "running": backupActive.Load(),
		"install_id": install, "folder": folder,
		"estimate_bytes": lastSize * perDay * int64(settingInt("backup_lock_days")),
		"checks":         backupPosture(levelIndex(securityLevel()) > 0, time.Now()),
		"target": map[string]interface{}{"checked_at": st.ProbeAt, "deletable": st.Deletable, "delete_error": st.DeleteErr,
			"lock": st.Lock, "lock_mode": st.LockMode, "lock_days": st.LockDays, "lock_error": st.LockErr, "overwrite": st.Overwrite},
		"report": map[string]interface{}{"set": st.ReportHash != "", "created_at": st.ReportAt, "created_by": st.ReportBy},
	}
	return view, nil
}

// ─── RESTORE TEST REPORTS ────────────────────────────

var sha256HexRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// POST /api/admin/backups/restore-report: an isolated host that holds the age identity posts
// the JSON of `wrm -restore-test`. The report token is good for nothing else.
func apiBackupRestoreReportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", 405)
		return
	}
	ip := clientIP(r)
	if !mcpRateOK("backup-report:"+ip, 20, time.Minute) {
		jsonError(w, "Too many requests", 429)
		return
	}
	st, err := readBackupState()
	if err != nil { // not 401: the test computer would take its token for revoked
		databaseDown(w, "read the backup settings", err)
		return
	}
	want := st.ReportHash
	h := r.Header.Get("Authorization")
	valid := false
	if want != "" && len(h) > 7 && len(h) < 300 && strings.EqualFold(h[:7], "bearer ") {
		valid = subtle.ConstantTimeCompare([]byte(sha256Hex(strings.TrimSpace(h[7:]))), []byte(want)) == 1
	}
	if !valid {
		if mcpRateOK("backup-report-refused:"+ip, 1, time.Minute) {
			auditLogAs(r, 0, "", "backup.restore_report_refused", "", nil)
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="WRM restore report"`)
		jsonError(w, "A valid report token is required (Admin → Backups)", 401)
		return
	}
	var rep restoreReport
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, backupReportMaxBody)).Decode(&rep); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			jsonError(w, "The report is too large", 413)
			return
		}
		jsonError(w, "Send the JSON report of wrm -restore-test", 400)
		return
	}
	tested, ok := parseTS(rep.TestedAt)
	now := time.Now()
	if !ok || tested.After(now.Add(time.Hour)) || now.Sub(tested) > 7*24*time.Hour {
		jsonError(w, "The report has no usable test time; it must be from the last 7 days", 400)
		return
	}
	// A failed test may not have come as far as the manifest. A successful one must name a
	// backup this WRM made, otherwise it proves nothing about these backups.
	backupAt := ""
	if sha256HexRE.MatchString(rep.ManifestSHA256) {
		db.QueryRow(`SELECT started_at FROM backup_runs WHERE manifest_sha256=? AND status='ok'`, rep.ManifestSHA256).Scan(&backupAt)
	}
	if rep.OK && backupAt == "" {
		jsonError(w, "This WRM does not know the tested backup (another installation, or older than 90 days)", 422)
		return
	}
	rep.trim()
	raw, err := json.Marshal(rep)
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	if _, err := db.Exec(`INSERT INTO backup_restore_tests (received_at, tested_at, backup_at, ok, manifest_sha256, ip, report) VALUES (?,?,?,?,?,?,?)`,
		nowRFC(), tested.UTC().Format(time.RFC3339), backupAt, boolInt(rep.OK), rep.ManifestSHA256, ip, string(raw)); err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	db.Exec(`DELETE FROM backup_restore_tests WHERE id NOT IN (SELECT id FROM backup_restore_tests ORDER BY id DESC LIMIT 500)`)
	action := "backup.restore_report"
	if !rep.OK {
		action = "backup.restore_report_failed"
	}
	auditLogAs(r, 0, "restore test", action, rep.ManifestSHA256, map[string]interface{}{"tested_at": rep.TestedAt, "backup_at": backupAt,
		"audit_entries": rep.Checks["audit_entries"], "error": rep.Error})
	if !rep.OK {
		reason := rep.Error
		for _, id := range activeAdminIDs() {
			notifyUser(id, "backup.failed", func(lang string) (string, string) {
				if lang == "hr" {
					return "Probno vraćanje WRM backupa nije uspjelo", "Izolirani poslužitelj nije uspio vratiti backup: " + reason + " Pogledaj Administracija → Backupovi."
				}
				return "WRM restore test failed", "The isolated host could not restore the backup: " + reason + " See Admin → Backups."
			})
		}
	}
	jsonOK(w, map[string]bool{"recorded": true})
}
