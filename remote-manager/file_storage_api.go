package main

// Admin → File storage: where WRM keeps recordings and addon files (file_storage.go), the check
// of the storage, moving files there and back, and what is waiting or damaged.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const fileLeftoverAge = 24 * time.Hour

// GET    /api/admin/file-storage               → settings, state, counts, problems, posture
// PUT    /api/admin/file-storage               → change where files go; checks the storage first
// POST   /api/admin/file-storage/check         → check the storage again
// POST   /api/admin/file-storage/confirm       → the changed address of a storage in use is right
// POST   /api/admin/file-storage/retry         → try again now instead of waiting
// POST   /api/admin/file-storage/move          → start a move: {"direction": "up" or "down"}
// DELETE /api/admin/file-storage/move          → stop it
// GET    /api/admin/file-storage/leftovers     → objects in WRM's folder the database does not know
// DELETE /api/admin/file-storage/leftovers     → delete them
// DELETE /api/admin/file-storage/failed-deletes → give up on objects that cannot be deleted
func apiAdminFileStorageHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/file-storage"), "/")
	switch r.Method + " " + rest {
	case "GET ":
		writeFileStorageView(w)
		return
	case "PUT ":
		saveFileStorage(w, r, adminID)
		return
	}
	if r.Method != http.MethodGet && fileStorageHandsOff() {
		jsonError(w, "WRM_FILE_STORAGE=local is set for this server: it reads files from the storage but changes nothing there", http.StatusConflict)
		return
	}
	var err error
	switch r.Method + " " + rest {
	case "POST check":
		err = checkFileStorage(r, adminID)
	case "POST confirm":
		if !requireStepUpAlways(w, r, "file_storage.config") {
			return
		}
		err = confirmFileStorages(r, adminID)
	case "POST retry":
		if _, err = updateFileState(func(st *fileStorageState) { st.everyWork(func(w *fileWork) { w.NextTry = "" }) }); err == nil {
			_, err = db.Exec(`UPDATE file_objects SET next_at='' WHERE state=?`, fileDeleting)
		}
		retryFileStorages()
	case "POST move":
		if !requireStepUp(w, r, "file_storage.move") {
			return
		}
		err = startFileMove(r, adminID)
	case "DELETE move":
		finishMove("stopped", "")
	case "GET leftovers", "DELETE leftovers":
		if r.Method == http.MethodDelete && !requireStepUpAlways(w, r, "file_storage.leftovers") {
			return
		}
		list, truncated, lerr := fileLeftovers(r.Context(), time.Now())
		if lerr != nil {
			jsonError(w, lerr.Error(), http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodGet {
			var bytes int64
			for _, o := range list {
				bytes += o.Size
			}
			jsonOK(w, map[string]interface{}{"count": len(list), "bytes": bytes, "truncated": truncated})
			return
		}
		deleted, derr := deleteFileLeftovers(r.Context(), list)
		det := map[string]interface{}{"objects": deleted}
		action := "file_storage.leftovers_deleted"
		if derr != nil {
			action, det["error"] = "file_storage.leftovers_failed", truncateStr(derr.Error(), 300)
		}
		auditLog(r, adminID, action, "", det)
		err = derr
	case "DELETE failed-deletes":
		if !requireStepUpAlways(w, r, "file_storage.leftovers") {
			return
		}
		res, derr := db.Exec(`DELETE FROM file_objects WHERE state=? AND attempts > 0`, fileDeleting)
		if err = derr; err == nil {
			n, _ := res.RowsAffected()
			auditLog(r, adminID, "file_storage.deletes_given_up", "", map[string]interface{}{"objects": n})
		}
	default:
		jsonError(w, "Not found", http.StatusNotFound)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeFileStorageView(w)
}

func checkFileStorage(r *http.Request, adminID int) error {
	s, err := pinnedFileStorage(settingInt("file_storage_id"))
	if err != nil {
		return err
	}
	st, err := probeFileStorage(r.Context(), s, time.Now())
	det := map[string]interface{}{"storage_id": s.ID, "deletable": st.Deletable}
	if err != nil {
		det["error"] = st.ProbeErr
		auditLog(r, adminID, "file_storage.check_failed", s.Name, det)
		return err
	}
	auditLog(r, adminID, "file_storage.checked", s.Name, det)
	_, err = updateFileState(func(st *fileStorageState) { st.everyWork(func(w *fileWork) { w.NextTry = "" }) })
	wakeFileStorages()
	return err
}

// saveFileStorage changes where files go. Any change, and confirming a storage whose address was
// edited, needs a fresh confirmation; the storage must prove that it can write and read before
// WRM relies on it.
func saveFileStorage(w http.ResponseWriter, r *http.Request, adminID int) {
	var payload map[string]interface{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	effective := map[string]string{}
	for _, k := range fileStorageSettings {
		effective[k] = getSetting(k)
	}
	changed := map[string]string{}
	for k, raw := range payload {
		if _, ok := effective[k]; !ok {
			jsonError(w, "unknown file storage setting "+strconv.Quote(truncateStr(k, 60)), 400)
			return
		}
		var v string
		switch x := raw.(type) {
		case string:
			v = x
		case float64:
			v = strconv.FormatFloat(x, 'f', -1, 64)
		default:
			jsonError(w, k+": expected text or a number", 400)
			return
		}
		spec, _ := settingSpecFor(k)
		nv, err := validateSetting(spec, v)
		if err != nil {
			jsonError(w, k+": "+err.Error(), 400)
			return
		}
		if nv == effective[k] {
			continue
		}
		if settingLocked(k) {
			jsonError(w, k+" is set by the environment variable "+settingEnvName(k), 400)
			return
		}
		effective[k], changed[k] = nv, nv
	}
	on := effective["file_storage"] == "s3"
	id, _ := strconv.Atoi(effective["file_storage_id"])
	var target Storage
	if on {
		var err error
		if target, err = loadFileStorage(id); err != nil {
			jsonError(w, err.Error(), 400)
			return
		}
	}
	st, err := readFileState()
	if err != nil {
		databaseDown(w, "read the file storage settings", err)
		return
	}
	repin := on && st.Pins[id] != backupTargetPrint(target)
	if len(changed) == 0 && !repin {
		writeFileStorageView(w)
		return
	}
	if !requireStepUpAlways(w, r, "file_storage.config") {
		return
	}
	if on {
		if st, err := probeFileStorage(r.Context(), target, time.Now()); err != nil {
			auditLog(r, adminID, "file_storage.check_failed", target.Name, map[string]interface{}{"storage_id": target.ID, "error": st.ProbeErr})
			jsonError(w, "WRM cannot use this storage: "+err.Error(), 400)
			return
		}
	}
	// The pin first and the mode last: at no moment may files go to an unconfirmed address.
	var taken []int
	if on {
		if taken, err = takeOverFileObjects(target); err != nil {
			logLine("file storage: %v", err)
			jsonError(w, "Server error", 500)
			return
		}
	}
	if _, err := updateFileState(func(st *fileStorageState) {
		if on {
			for _, old := range taken {
				delete(st.Pins, old)
			}
			st.pin(target.ID, backupTargetPrint(target))
			if st.EnabledAt == "" {
				st.EnabledAt = nowRFC()
			}
		} else {
			st.EnabledAt = ""
		}
		st.everyWork(func(w *fileWork) { *w = fileWork{LastOK: w.LastOK} })
	}); err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	for _, k := range []string{"file_storage_id", "file_storage_prefix", "file_storage"} {
		if v, ok := changed[k]; ok {
			if _, err := setSetting(k, v); err != nil {
				jsonError(w, err.Error(), 400)
				return
			}
		}
	}
	det := map[string]interface{}{"mode": effective["file_storage"], "storage_id": id, "prefix": effective["file_storage_prefix"]}
	if on {
		det["endpoint"], det["bucket"] = target.Endpoint, target.Bucket
	}
	auditLog(r, adminID, "file_storage.config", target.Name, det)
	retryFileStorages()
	writeFileStorageView(w)
}

// takeOverFileObjects: when files are recorded under another storage entry with the same address
// (its owner left, and a new administrator entered it again), s takes them over. It returns the
// entries that are not needed any more.
func takeOverFileObjects(s Storage) (taken []int, err error) {
	st, err := readFileState()
	if err != nil {
		return nil, err
	}
	fp := backupTargetPrint(s)
	for old, print := range st.Pins {
		if old == s.ID || print != fp {
			continue
		}
		if _, err := db.Exec(`UPDATE file_objects SET storage_id=? WHERE storage_id=?`, s.ID, old); err != nil {
			return taken, err
		}
		taken = append(taken, old)
	}
	return taken, nil
}

// changedFileStorages lists the storages with files of WRM whose address is not the confirmed one.
func changedFileStorages() ([]Storage, error) {
	ids, err := fileStoragesUsed()
	if err != nil {
		return nil, err
	}
	out := []Storage{}
	for _, id := range ids {
		if s, err := pinnedFileStorage(id); errors.Is(err, errFileStorageMoved) || errors.Is(err, errFileStorageNew) {
			out = append(out, s)
		}
	}
	return out, nil
}

func confirmFileStorages(r *http.Request, adminID int) error {
	changed, err := changedFileStorages()
	if err != nil {
		return err
	}
	for _, s := range changed {
		if _, err := updateFileState(func(st *fileStorageState) {
			st.pin(s.ID, backupTargetPrint(s))
			st.everyWork(func(w *fileWork) { w.NextTry = "" })
		}); err != nil {
			return err
		}
		auditLog(r, adminID, "file_storage.address_confirmed", s.Name, map[string]interface{}{"storage_id": s.ID, "endpoint": s.Endpoint, "bucket": s.Bucket, "prefix": s.Prefix})
	}
	wakeFileStorages()
	return nil
}

func startFileMove(r *http.Request, adminID int) error {
	var in struct {
		Direction string `json:"direction"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || (in.Direction != "up" && in.Direction != "down") {
		return errors.New("direction must be up or down")
	}
	on := fileStorageOn()
	if in.Direction == "up" && !on {
		return errors.New("first choose the storage for new files, then move the existing ones there")
	}
	if in.Direction == "down" && on {
		return errors.New("first set new files to stay on the local disk, then move the existing ones back")
	}
	if in.Direction == "down" && otherNodesRun() {
		return errMoveDownNodes
	}
	total := 0
	if in.Direction == "up" {
		id := settingInt("file_storage_id")
		if _, err := pinnedFileStorage(id); err != nil {
			return err
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM session_recordings r WHERE NOT EXISTS (SELECT 1 FROM file_objects o WHERE o.kind=? AND o.ref=r.path AND o.state=? AND o.storage_id=?)`,
			fileKindRecording, fileStored, id).Scan(&total); err != nil {
			return err
		}
		all, err := addonsToStore(id)
		if err != nil {
			return err
		}
		fresh, err := addonsToStore(0)
		if err != nil {
			return err
		}
		total += len(all) - len(fresh) // new ones are uploaded anyway
	} else if err := db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE state=?`, fileStored).Scan(&total); err != nil {
		return err
	}
	busy, by := false, usernameOf(adminID)
	if _, err := updateFileState(func(st *fileStorageState) {
		if busy = st.Move != nil && st.Move.Status == "running"; busy {
			return
		}
		st.everyWork(func(w *fileWork) { w.NextTry = "" })
		st.Move = &fileMoveRun{ID: newFileObjectID(), Direction: in.Direction, Status: "running", StartedAt: nowRFC(), UserID: adminID, By: by, Total: total}
	}); err != nil {
		return err
	}
	if busy {
		return errors.New("a move is already running")
	}
	wakeFileStorages()
	return nil
}

// ─── LEFTOVERS ───────────────────────────────────────

// fileLeftovers lists objects in WRM's folder that the database does not know: from an upload
// whose record was lost, or written after the backup this database was restored from. New ones
// are left alone, another node may be uploading them.
func fileLeftovers(ctx context.Context, now time.Time) (out []s3Entry, truncated bool, err error) {
	s, err := pinnedFileStorage(settingInt("file_storage_id"))
	if err != nil {
		return nil, false, err
	}
	c, err := s.clientFor()
	if err != nil {
		return nil, false, err
	}
	folder, err := fileStorageFolder()
	if err != nil {
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(withStorageSource(ctx, "files"), 2*time.Minute)
	defer cancel()
	known := map[string]bool{}
	rows, err := db.Query(`SELECT object_key FROM file_objects`)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return nil, false, err
		}
		known[k] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	for cursor := ""; ; {
		page, err := c.list(ctx, folder+"/", cursor, 1000)
		if err != nil {
			return nil, false, err
		}
		for _, o := range page.Objects {
			at, ok := parseTS(o.LastModified)
			if known[o.Key] || !ok || now.Sub(at) < fileLeftoverAge {
				continue
			}
			if out = append(out, o); len(out) >= 10000 {
				return out, true, nil
			}
		}
		if cursor = page.Next; !page.Truncated || cursor == "" {
			return out, false, nil
		}
	}
}

func deleteFileLeftovers(ctx context.Context, list []s3Entry) (int, error) {
	s, err := pinnedFileStorage(settingInt("file_storage_id"))
	if err != nil {
		return 0, err
	}
	c, err := s.clientFor()
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(withStorageSource(ctx, "files"), 10*time.Minute)
	defer cancel()
	for i, o := range list {
		if err := deleteObject(ctx, c, fileObject{Key: o.Key}); err != nil {
			return i, err
		}
	}
	return len(list), nil
}

// ─── VIEW ────────────────────────────────────────────

func writeFileStorageView(w http.ResponseWriter) {
	view, err := fileStorageView()
	if err != nil {
		databaseDown(w, "read the file storage settings", err)
		return
	}
	jsonOK(w, view)
}

func fileStorageView() (map[string]interface{}, error) {
	st, err := readFileState()
	if err != nil {
		return nil, err
	}
	folder, err := fileStorageFolder()
	if err != nil {
		return nil, err
	}
	edited, err := changedFileStorages()
	if err != nil {
		return nil, err
	}
	config := map[string]interface{}{}
	for _, k := range fileStorageSettings {
		config[k] = map[string]interface{}{"value": getSetting(k), "locked": settingLocked(k), "env": settingEnvName(k)}
	}
	problem, code := "", ""
	if err := fileStorageProblem(); err != nil {
		problem = err.Error()
		for e, c := range map[error]string{errFileStorageGone: "gone", errFileStorageAdmin: "owner", errFileStorageMoved: "changed", errFileStorageNew: "changed"} {
			if errors.Is(err, e) {
				code = c // the page has its own text for these
			}
		}
	}
	changed := []map[string]interface{}{}
	for _, s := range edited {
		changed = append(changed, map[string]interface{}{"id": s.ID, "name": s.Name, "endpoint": s.Endpoint, "bucket": s.Bucket, "prefix": s.Prefix})
	}
	work, node := st.shown()
	files := filesEverywhere(st)
	return map[string]interface{}{
		"config": config, "storages": adminStorageChoices(), "folder": folder, "hands_off": fileStorageHandsOff(), "nodes": otherNodesRun(),
		"problem": problem, "problem_code": code, "changed": changed, "counts": fileStorageCounts(files),
		"state": map[string]interface{}{"failing_since": work.FailSince, "last_error": work.LastError, "next_try": work.NextTry, "last_ok": work.LastOK, "node": node,
			"checked_at": st.ProbeAt, "check_error": st.ProbeErr, "deletable": st.Deletable, "delete_error": st.DeleteErr, "versioned": st.Versioned},
		"problems": files.Problems, "damaged": damagedFiles(), "move": st.Move,
		"checks": fileStoragePosture(levelIndex(securityLevel()) > 0, time.Now()),
	}, nil
}

// adminStorageChoices lists the storages of active administrators.
func adminStorageChoices() []map[string]interface{} {
	out := []map[string]interface{}{}
	rows, err := db.Query(`SELECT s.id, s.name, s.endpoint, s.bucket, s.prefix, u.username FROM storages s JOIN users u ON u.id=s.user_id
		WHERE u.is_admin=1 AND u.disabled=0 ORDER BY s.name, s.id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var name, endpoint, bucket, prefix, owner string
		if rows.Scan(&id, &name, &endpoint, &bucket, &prefix, &owner) == nil {
			out = append(out, map[string]interface{}{"id": id, "name": name, "endpoint": endpoint, "bucket": bucket, "prefix": prefix, "owner": owner})
		}
	}
	return out
}

func fileStorageCounts(files nodeFiles) map[string]interface{} {
	one := func(q string, args ...interface{}) (n, bytes int64) {
		if err := db.QueryRow(q, args...).Scan(&n, &bytes); err != nil {
			log.Printf("file storage: %v", err)
		}
		return n, bytes
	}
	out := map[string]interface{}{}
	for _, kind := range []string{fileKindRecording, fileKindAddon, fileKindDraft} {
		n, bytes := one(`SELECT COUNT(*), COALESCE(SUM(stored_bytes),0) FROM file_objects WHERE kind=? AND state=?`, kind, fileStored)
		out[kind] = map[string]int64{"stored": n, "bytes": bytes}
	}
	n, bytes := one(`SELECT COUNT(*), COALESCE(SUM(size_bytes),0) FROM session_recordings r
		WHERE NOT EXISTS (SELECT 1 FROM file_objects o WHERE o.kind=? AND o.ref=r.path AND o.state=?)`, fileKindRecording, fileStored)
	out["local"] = map[string]int64{"recordings": n, "bytes": bytes}
	out["waiting"] = map[string]interface{}{"recordings": files.Waiting, "bytes": files.Bytes, "oldest": files.Oldest}
	deleting, _ := one(`SELECT COUNT(*), 0 FROM file_objects WHERE state=?`, fileDeleting)
	failed, _ := one(`SELECT COUNT(*), 0 FROM file_objects WHERE state=? AND attempts > 0`, fileDeleting)
	lastErr := ""
	db.QueryRow(`SELECT last_error FROM file_objects WHERE state=? AND attempts > 0 ORDER BY attempts DESC, id LIMIT 1`, fileDeleting).Scan(&lastErr)
	out["deleting"] = map[string]interface{}{"objects": deleting, "failed": failed, "error": lastErr}
	return out
}

func damagedFiles() []map[string]string {
	out := []map[string]string{}
	rows, err := db.Query(`SELECT kind, ref, damaged_at, last_error FROM file_objects WHERE state=? AND damaged_at != '' ORDER BY damaged_at DESC LIMIT 50`, fileStored)
	if err != nil {
		return out
	}
	var refs []string
	for rows.Next() {
		var kind, ref, at, reason string
		if rows.Scan(&kind, &ref, &at, &reason) == nil {
			out = append(out, map[string]string{"kind": kind, "at": at, "error": reason})
			refs = append(refs, ref)
		}
	}
	rows.Close()
	for i, ref := range refs {
		out[i]["name"] = fileRefName(out[i]["kind"], ref)
	}
	return out
}
