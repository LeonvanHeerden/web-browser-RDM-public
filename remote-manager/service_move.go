package main

// Moving an installation into the folders where it is safe (v14.59.0).
//
// People unpack WRM into Downloads and stay there: every program of that user can then read the
// database with its key, or replace the program that Windows starts as SYSTEM. On Windows WRM
// therefore offers, after an update or together with one, to install itself:
//
//   program  %ProgramFiles%\WRM\wrm-pro.exe   only administrators may change it
//   data     %ProgramData%\WRM                only SYSTEM and administrators may read it
//
// An administrator confirms it on the page, which names both folders. The server then stops,
// and the last thing its process does is the move (moveNow): as a service by itself, as a
// program in a window through the installer, for which Windows asks for administrator rights.
// If anything fails, the new folder is cleaned up and WRM goes on in the old place, which stays
// as it was. The old files are deleted only when an administrator asks for it afterwards.
//
// This file has what does not depend on Windows and is also used by -install-service on the
// other systems: copying everything that belongs to the database, and undoing it.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	moveMarker       = ".wrm-move-unfinished"
	movedDataSetting = "moved_data" // movedData in the database at the new place
	moveErrorSetting = "move_error" // why the last move did not work, in the old database
	moveNeverSetting = "move_never" // an administrator does not want to be asked again
)

// movePlan is what the page shows before anything happens.
type movePlan struct {
	Mode     string `json:"mode"` // service, program (started by hand)
	ExeFrom  string `json:"exe_from"`
	ExeTo    string `json:"exe_to"`
	DataFrom string `json:"data_from"`
	DataTo   string `json:"data_to"`
	Blocked  string `json:"blocked,omitempty"` // local_only, data_exists, path
}

// movedData remembers where the data came from, for deleting the old copies.
type movedData struct {
	At    string   `json:"at"`
	From  string   `json:"from"`
	To    string   `json:"to"`
	Files []string `json:"files"` // names in From
	Told  bool     `json:"told"`  // the move is in the audit log
}

// ─── COPYING WHAT BELONGS TO THE DATABASE ────────────

// siblingSuffixes are the folders WRM keeps next to its database: addons, Medium, OpenCode,
// Bitwarden and the copies from before an upgrade.
var siblingSuffixes = []string{".addons", ".medium", ".opencode", ".bitwarden", ".copies"}

// dataSiblings are the names in the folder of db that belong to it, without the database, its
// key and the environment file.
func dataSiblings(db string, env map[string]string) []string {
	var names []string
	for _, s := range siblingSuffixes {
		names = append(names, filepath.Base(db)+s)
	}
	if strings.TrimSpace(env["WRM_RECORDINGS_DIR"]) == "" {
		names = append(names, "recordings")
	}
	return append(names, "wrm-selfsigned.crt", "wrm-selfsigned.key")
}

// copyServiceSiblings copies them into the data directory. What is already there stays: it is
// from an earlier installation.
func copyServiceSiblings(s serviceSpec, env map[string]string) error {
	from := filepath.Dir(s.SourceDBPath)
	for _, name := range dataSiblings(s.SourceDBPath, env) {
		src, dst := filepath.Join(from, name), filepath.Join(s.DataDir, name)
		fi, err := os.Lstat(src) // #nosec G703 -- known names in the old data directory
		if err != nil {
			continue
		}
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			fmt.Fprintf(os.Stderr, "WARNING: %s is a link and was not copied; make the same link in %s if WRM still needs it\n", src, s.DataDir)
			continue
		}
		if _, err := os.Lstat(dst); err == nil { // #nosec G703 -- known names in the service data directory
			fmt.Fprintf(os.Stderr, "NOTE: %s is already there and was not replaced\n", dst)
			continue
		}
		if err := copyTree(src, dst, s.User); err != nil {
			return fmt.Errorf("copy %s: %w", src, err)
		}
	}
	// Keys that a rotation kept: older backups need them.
	key := serviceEncryptionKeyPath(s.DBPath)
	for _, old := range []string{s.SourceDBPath + ".key", filepath.Join(from, "keys", "wrm.key")} {
		for _, src := range filesStartingWith(old + keyFileOldInfix) {
			if err := secureServiceDir(filepath.Dir(key), s.User); err != nil {
				return err
			}
			dst := key + strings.TrimPrefix(src, old)
			if _, err := os.Lstat(dst); err == nil { // #nosec G703 -- key folder in the service data directory
				continue
			}
			if err := copyServiceFile(src, dst, s.User); err != nil {
				return fmt.Errorf("copy %s: %w", src, err)
			}
		}
	}
	return nil
}

// copyTree copies files and folders. Links, sockets and the like are left out: a link could
// point anywhere, and the installer runs with administrator rights.
func copyTree(src, dst, user string) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case e.IsDir():
			if err := os.Mkdir(to, 0o700); err != nil { // #nosec G703 -- below the service data directory
				return err
			}
		case e.Type().IsRegular():
			fi, err := e.Info()
			if err != nil {
				return err
			}
			if err := copyDataFile(p, to); err != nil {
				return err
			}
			if err := os.Chmod(to, 0o600|fi.Mode().Perm()&0o100); err != nil { // #nosec G302 G703 -- the owner's own execute bit, for programs such as OpenCode
				return err
			}
			_ = os.Chtimes(to, fi.ModTime(), fi.ModTime()) // #nosec G703 -- the file made above
		default:
			return nil
		}
		giveToServiceUser(to, user)
		return nil
	})
}

// absoluteEnvPaths: the service starts in another folder, so relative paths in its environment
// would point somewhere else.
func absoluteEnvPaths(env map[string]string) {
	for _, n := range append([]string{"HTTPS_CERT_FILE", "HTTPS_KEY_FILE", "DB_PASSWORD_FILE", "WRM_RECORDINGS_DIR"}, keystoreServiceEnvNames()...) {
		if v := strings.TrimSpace(env[n]); v != "" && (strings.HasSuffix(n, "_FILE") || strings.HasSuffix(n, "_DIR")) {
			if abs, err := filepath.Abs(v); err == nil {
				env[n] = abs
			}
		}
	}
}

// ─── UNDOING AN UNFINISHED COPY ──────────────────────

// moveNames are all names that a move may create in the data directory.
func moveNames(s serviceSpec, env map[string]string) []string {
	base := filepath.Base(s.DBPath)
	names := []string{base, base + "-wal", base + "-shm", base + "-journal", "keys", filepath.Base(defaultWrappedKeyPath(s.DBPath)), filepath.Base(s.EnvFile)}
	for _, n := range []string{"ENCRYPTION_KEY_FILE", "WRM_KEYSTORE_WRAPPED_FILE"} {
		if p := strings.TrimSpace(env[n]); p != "" {
			names = append(names, filepath.Base(p))
		}
	}
	return append(names, dataSiblings(s.DBPath, nil)...)
}

// beginMove notes which names are not in the data directory yet, so that an interrupted move
// can be told from data that was there before. undo removes what this move made.
func beginMove(s serviceSpec, env map[string]string) (undo func(), err error) {
	if err := secureServiceDir(s.DataDir, s.User); err != nil {
		return nil, fmt.Errorf("create the service data directory %s: %v", s.DataDir, err)
	}
	marker := filepath.Join(s.DataDir, moveMarker)
	if raw, err := os.ReadFile(marker); err == nil { // #nosec G304 G703 -- fixed name in the service data directory
		// The last move ended in the middle, for example with a power cut. The old place is
		// complete, but what lies here is set aside and not deleted.
		aside := filepath.Join(s.DataDir, "unfinished-move-"+time.Now().UTC().Format("20060102T150405Z"))
		if err := secureServiceDir(aside, s.User); err != nil {
			return nil, err
		}
		for _, name := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if name = strings.TrimSpace(name); name == "" || name != filepath.Base(name) || name == ".." || name == "." {
				continue
			}
			if err := os.Rename(filepath.Join(s.DataDir, name), filepath.Join(aside, name)); err != nil && !os.IsNotExist(err) { // #nosec G703 -- plain names in the service data directory
				return nil, fmt.Errorf("set aside what an interrupted move left: %w", err)
			}
		}
		if err := os.Remove(marker); err != nil { // #nosec G703 -- the marker read above
			return nil, err
		}
	}
	var made []string
	for _, name := range moveNames(s, env) {
		if _, err := os.Lstat(filepath.Join(s.DataDir, name)); os.IsNotExist(err) && !slices.Contains(made, name) { // #nosec G703 -- known names in the service data directory
			made = append(made, name)
		}
	}
	if err := os.WriteFile(marker, []byte(strings.Join(made, "\n")+"\n"), 0o600); err != nil { // #nosec G703 -- fixed name in the service data directory
		return nil, err
	}
	return func() {
		for _, name := range made {
			if err := os.RemoveAll(filepath.Join(s.DataDir, name)); err != nil { // #nosec G703 -- known names in the service data directory that this move made
				fmt.Fprintf(os.Stderr, "WARNING: %s could not be removed: %v\n", filepath.Join(s.DataDir, name), err)
				return // the marker stays for the next attempt
			}
		}
		os.Remove(marker)    // #nosec G703 -- the marker written above
		os.Remove(s.DataDir) // #nosec G703 -- only when it is empty
	}, nil
}

func endMove(s serviceSpec) error {
	return os.Remove(filepath.Join(s.DataDir, moveMarker)) // #nosec G703 -- fixed name in the service data directory
}

// noteMovedData writes into the copied database which old files can be deleted.
func noteMovedData(s serviceSpec, env map[string]string) error {
	if _, err := os.Stat(s.DBPath); err != nil || strings.TrimSpace(env["DB_URL"]) != "" { // #nosec G703 -- database in the service data directory
		return nil // nothing was copied, or the settings are in PostgreSQL
	}
	from := filepath.Dir(s.SourceDBPath)
	m := movedData{At: nowRFC(), From: from, To: s.DataDir, Files: oldDataNames(s, env)}
	if len(m.Files) == 0 {
		return nil
	}
	d, err := sql.Open("sqlite", migrationDSN(s.DBPath))
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	ctx := context.Background()
	if ok, err := hasTable(ctx, d, "app_settings"); err != nil || !ok {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeInternalSetting(ctx, d, movedDataSetting, string(b))
}

// oldDataNames are the files and folders of the old place that the new one replaces.
func oldDataNames(s serviceSpec, env map[string]string) []string {
	from, base := filepath.Dir(s.SourceDBPath), filepath.Base(s.SourceDBPath)
	names := []string{base, base + "-wal", base + "-shm", base + "-journal", base + ".lock", base + ".key", base + ".diag", base + ".service.json",
		filepath.Join("keys", "wrm.key"), s.Name + ".env"}
	names = append(names, dataSiblings(s.SourceDBPath, env)...)
	for _, old := range []string{base + ".key", filepath.Join("keys", "wrm.key")} {
		for _, p := range filesStartingWith(filepath.Join(from, old) + keyFileOldInfix) {
			names = append(names, filepath.Join(filepath.Dir(old), filepath.Base(p)))
		}
	}
	var have []string
	for _, n := range names {
		if fi, err := os.Lstat(filepath.Join(from, n)); err == nil && (fi.IsDir() || fi.Mode().IsRegular()) { // #nosec G703 -- known names in the old data directory; links were not copied
			have = append(have, n)
		}
	}
	return have
}

// ─── THE REQUEST AND ITS RESULT ──────────────────────

var moveRequested atomic.Bool

// movePlanFor is what the page offers this request, nil when nothing needs to move.
func movePlanFor(r *http.Request) *movePlan {
	if clusterOn() || inContainer() || getSetting("self_update") != "admins" {
		return nil
	}
	p := platformMovePlan()
	if p == nil {
		return nil
	}
	switch {
	case strings.ContainsAny(resolveDBPath(), "?#"):
		p.Blocked = "path"
	case !sameCleanPath(p.DataFrom, p.DataTo) && moveTargetTaken(p.DataTo):
		p.Blocked = "data_exists"
	case p.Mode == "program" && !requestFromThisComputer(r):
		p.Blocked = "local_only" // Windows asks on that screen
	}
	return p
}

// moveTargetTaken: another installation has its data there. An interrupted move does not count.
func moveTargetTaken(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, moveMarker)); err == nil { // #nosec G703 -- fixed name in the service data directory
		return false
	}
	_, err := os.Stat(filepath.Join(dir, filepath.Base(backupDBFile()))) // #nosec G703 -- only looked at
	return err == nil
}

// requestFromThisComputer: the browser runs where WRM runs. A proxy on this computer also
// connects from there, so its headers count against it.
func requestFromThisComputer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("X-Real-IP") == "" && r.Header.Get("Forwarded") == ""
}

// moveNow runs when the server has stopped and the database is closed. done: this process may
// end with code, the installed WRM takes over.
func moveNow() (code int, done bool) {
	log.Printf("Moving WRM into its own folders…")
	code, err := platformMove()
	if err == nil {
		return code, true
	}
	log.Printf("WRM could not be moved and goes on in the old place: %v", err)
	d, derr := sql.Open("sqlite", backupDBFile()+"?_pragma=busy_timeout(5000)")
	if derr == nil {
		defer d.Close()
		derr = writeInternalSetting(context.Background(), d, moveErrorSetting, truncateStr(err.Error(), 500))
	}
	if derr != nil {
		log.Printf("The reason could not be stored: %v", derr)
	}
	return 0, false
}

func lastMovedData() (*movedData, error) {
	v, err := readInternalSetting(context.Background(), db, movedDataSetting)
	if err != nil || v == "" {
		return nil, err
	}
	var m movedData
	if err := json.Unmarshal([]byte(v), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func storeMovedData(m *movedData) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeInternalSetting(context.Background(), db, movedDataSetting, string(b))
}

// auditMove writes the move, or why it failed, into the audit log at the next start.
func auditMove() {
	if m, err := lastMovedData(); err == nil && m != nil && !m.Told && sameCleanPath(m.To, filepath.Dir(backupDBFile())) {
		m.Told = true
		if err := storeMovedData(m); err == nil {
			auditLogAs(nil, 0, "system", "system.moved", m.To, map[string]interface{}{"from": m.From, "to": m.To})
		}
	}
	if v, err := readInternalSetting(context.Background(), db, moveErrorSetting); err == nil && v != "" {
		if told, err := readInternalSetting(context.Background(), db, moveErrorSetting+"_told"); err == nil && told != v {
			writeInternalSetting(context.Background(), db, moveErrorSetting+"_told", v)
			auditLogAs(nil, 0, "system", "system.move_failed", "", map[string]interface{}{"error": v})
		}
	}
}

// oldDataLeft lists the full paths of the old copies that are still there.
func oldDataLeft(m *movedData) []string {
	if m == nil || sameCleanPath(m.From, filepath.Dir(backupDBFile())) {
		return nil
	}
	var left []string
	for _, n := range m.Files {
		if !filepath.IsLocal(n) {
			continue
		}
		p := filepath.Join(m.From, n)
		if _, err := os.Lstat(p); err == nil { // #nosec G703 -- known names in the old data directory, noted by the move
			left = append(left, p)
		}
	}
	return left
}

func deleteOldData(m *movedData) error {
	if fi, err := os.Lstat(m.From); err != nil { // #nosec G703 -- the old data directory, noted by the move
		return err
	} else if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder any more", m.From)
	}
	now := filepath.Dir(backupDBFile())
	var errs []error
	for _, p := range oldDataLeft(m) {
		if sameCleanPath(p, now) || pathWithinDir(now, p) {
			continue // never the folder that is in use
		}
		if sameFolder(filepath.Dir(p), now) || sameFolder(filepath.Dir(p), filepath.Join(now, "keys")) {
			errs = append(errs, fmt.Errorf("%s is a link to the data in use", filepath.Dir(p)))
			continue
		}
		if err := os.RemoveAll(p); err != nil { // #nosec G703 -- known names in the old data directory, noted by the move; a link is removed, not followed
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// sameFolder follows links: others may be able to change the old folder, and a link there must
// not lead to the data in use.
func sameFolder(a, b string) bool {
	x, err := os.Stat(a) // #nosec G703 -- only compared
	if err != nil {
		return false
	}
	y, err := os.Stat(b) // #nosec G703 -- only compared
	return err == nil && os.SameFile(x, y)
}

// ─── ADMIN → BACKUPS, AND THE NOTICE AFTER AN UPDATE ──

// GET  /api/admin/safety             → the copy before the upgrade, the recovery file, the move
// POST /api/admin/safety/move        → stop, move into the safe folders, start again
// POST /api/admin/safety/never       → do not offer the move again
// POST /api/admin/safety/delete-old  → delete the copies in the old folder
func apiAdminSafetyHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/safety"), "/")
	if want := map[bool]string{true: http.MethodGet, false: http.MethodPost}[rest == ""]; r.Method != want {
		jsonError(w, "Method not allowed", 405)
		return
	}
	switch rest {
	case "":
	case "move":
		p := movePlanFor(r)
		if p == nil {
			jsonError(w, "There is nothing to move here", 409)
			return
		}
		if p.Blocked != "" {
			jsonError(w, "WRM cannot be moved from here", 409)
			return
		}
		if !requireStepUpAlways(w, r, "system.move") {
			return
		}
		auditLog(r, adminID, "system.move_started", p.DataTo, map[string]interface{}{"mode": p.Mode, "program": p.ExeTo, "data": p.DataTo, "from": p.DataFrom})
		moveRequested.Store(true)
		go func() {
			time.Sleep(time.Second)
			requestRestart("")
		}()
		jsonStatus(w, http.StatusAccepted, map[string]bool{"started": true})
		return
	case "never":
		if err := writeInternalSetting(r.Context(), db, moveNeverSetting, "1"); err != nil {
			databaseDown(w, "store the answer", err)
			return
		}
		auditLog(r, adminID, "system.move_declined", "", nil)
	case "delete-old":
		m, err := lastMovedData()
		if err != nil {
			databaseDown(w, "read where the data was", err)
			return
		}
		left := oldDataLeft(m)
		if len(left) == 0 {
			jsonError(w, "There are no old copies", 409)
			return
		}
		if !requireStepUpAlways(w, r, "system.delete_old_data") {
			return
		}
		err = deleteOldData(m)
		auditLog(r, adminID, "system.old_data_deleted", m.From, map[string]interface{}{"files": len(left), "left": len(oldDataLeft(m))})
		if err != nil {
			jsonError(w, "Not everything could be deleted: "+err.Error(), 500)
			return
		}
	default:
		jsonError(w, "Not found", 404)
		return
	}
	view, err := safetyView(r)
	if err != nil {
		databaseDown(w, "read the state of the copies", err)
		return
	}
	jsonOK(w, view)
}

func safetyView(r *http.Request) (map[string]interface{}, error) {
	upgrade, err := lastUpgradeCopy()
	if err != nil {
		return nil, err
	}
	recovery, err := lastRecoveryFile()
	if err != nil {
		return nil, err
	}
	moved, err := lastMovedData()
	if err != nil {
		return nil, err
	}
	never, err := readInternalSetting(r.Context(), db, moveNeverSetting)
	if err != nil {
		return nil, err
	}
	failed, err := readInternalSetting(r.Context(), db, moveErrorSetting)
	if err != nil {
		return nil, err
	}
	view := map[string]interface{}{
		"version":  AppVersion,
		"recovery": map[string]interface{}{"blocked": recoveryBlocked(), "at": recovery.At, "by": recovery.By, "current": recovery.KeyID == encryptionKeyID(encryptionKey)},
		"never":    never == "1",
	}
	if upgrade.At != "" {
		view["upgrade"] = upgrade
	}
	if p := movePlanFor(r); p != nil {
		view["move"], view["move_error"] = p, failed
	}
	if left := oldDataLeft(moved); len(left) > 0 {
		view["old"] = map[string]interface{}{"from": moved.From, "to": moved.To, "files": left}
	}
	return view, nil
}

// copiedDataFailure looks for the checks of wrm -doctor that a copied installation must pass.
func copiedDataFailure(checks []doctorCheck) error {
	seen := 0
	for _, c := range checks {
		if c.Name != "database" && c.Name != "encryption key" {
			continue
		}
		seen++
		if c.Status == "fail" {
			return fmt.Errorf("the copied data cannot be used: %s: %s", c.Name, c.Detail)
		}
	}
	if seen < 2 {
		return errors.New("the installed program did not check the copied data")
	}
	return nil
}
