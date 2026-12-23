package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
)

// ─── CONNECTION SANDBOX: REMOTE DESKTOP CLIPBOARD AND FILES ───
//
// A remote desktop may exchange more than screen, keyboard and mouse with the browser only
// when both switches are on: the administrator's setting and the connection's own option.
//
//	clipboard        desktop_clipboard      AND  option clipboard      (on unless turned off)
//	files, printing  desktop_file_transfer  AND  option file_transfer  (off unless turned on)
//
// The server enforces the result twice: guacd is told to leave the feature out of the
// session (guacParams), and every instruction in both directions is checked here. That holds
// for everybody who opens the connection: its owner, team members and share guests.

// desktopSandbox is the effective choice for one session and the streams it has open.
type desktopSandbox struct {
	clipboard bool // the connection's option; the setting is checked live
	files     bool
	maxUpload int64 // bytes per file, 0 = no limit (max_upload_mb)
	onFile    func(*desktopFile)

	mu      sync.Mutex
	streams [2][desktopMaxStreams]*desktopStream
}

// Directions of an instruction.
const (
	fromBrowser = 0
	fromGuacd   = 1
)

// desktopMaxStreams is above guacd's own limit (64 per user and 64 for the session).
const desktopMaxStreams = 256

// desktopStream is a stream WRM watches; every other stream is nil.
type desktopStream struct {
	refused bool
	file    *desktopFile
}

type desktopFile struct {
	Upload bool
	Name   string
	Size   int64
	Err    string
	sum    hash.Hash
	logged bool
}

func (f *desktopFile) sha256() string { return hex.EncodeToString(f.sum.Sum(nil)) }

// desktopStreamArg names the instructions that open a stream and the position of its index.
var desktopStreamArg = map[string]int{"clipboard": 1, "file": 1, "pipe": 1, "argv": 1, "audio": 1, "video": 1, "img": 1, "body": 2, "put": 2}

// desktopOption reads a true/false connection option.
func desktopOption(opts map[string]string, key string, def bool) bool {
	if v, ok := opts[key]; ok {
		return v == "true"
	}
	return def
}

func newDesktopSandbox(protocol string, opts map[string]string) *desktopSandbox {
	p := strings.ToUpper(protocol)
	return &desktopSandbox{
		clipboard: desktopOption(opts, "clipboard", true),
		// Only RDP has a way to move files that needs no second login (see guacParams).
		files: p == "RDP" && desktopOption(opts, "file_transfer", false),
	}
}

func (s *desktopSandbox) clipboardOn() bool {
	return s.clipboard && desktopClientOpAllowed("clipboard")
}
func (s *desktopSandbox) filesOn() bool { return s.files && desktopClientOpAllowed("file") }

// state tells the browser what the session got: "on", "off" (the connection's option) or
// "policy" (turned off by the administrator).
func (s *desktopSandbox) state(key string) string {
	op, option := "clipboard", s.clipboard
	if key == "file_transfer" {
		op, option = "file", s.files
	}
	switch {
	case !desktopClientOpAllowed(op):
		return "policy"
	case option:
		return "on"
	}
	return "off"
}

// allows reports whether the content instruction op may pass.
func (s *desktopSandbox) allows(op string) bool {
	switch op {
	case "clipboard":
		return s.clipboardOn()
	case "file", "put", "get", "body", "filesystem":
		return s.filesOn()
	}
	return true
}

type desktopVerdict struct {
	pass  bool
	reply []byte // answer for the sender: its stream was refused
	data  bool   // content of a transferred file: kept out of the session recording
}

// check decides about one instruction of a session. The content of a refused stream is
// dropped together with the instruction that opened it.
func (s *desktopSandbox) check(dir int, el []string) desktopVerdict {
	s.mu.Lock()
	v, done := s.checkLocked(dir, el)
	s.mu.Unlock()
	if done != nil && s.onFile != nil {
		s.onFile(done)
	}
	return v
}

func (s *desktopSandbox) checkLocked(dir int, el []string) (desktopVerdict, *desktopFile) {
	op := el[0]
	if pos, ok := desktopStreamArg[op]; ok {
		i, ok := desktopStreamIndex(el, pos)
		if !ok {
			return desktopVerdict{}, nil
		}
		if !s.allows(op) {
			s.streams[dir][i] = &desktopStream{refused: true}
			return desktopVerdict{reply: guacEncode("ack", strconv.Itoa(i), "Refused by WRM", "771")}, nil
		}
		s.streams[dir][i] = nil
		if name, ok := desktopFileName(el); ok {
			s.streams[dir][i] = &desktopStream{file: &desktopFile{Upload: dir == fromBrowser, Name: name, sum: sha256.New()}}
		}
		return desktopVerdict{pass: true}, nil
	}
	switch op {
	case "get", "filesystem":
		return desktopVerdict{pass: s.allows(op)}, nil
	case "blob":
		i, ok := desktopStreamIndex(el, 1)
		if !ok || len(el) < 3 {
			return desktopVerdict{}, nil
		}
		st := s.streams[dir][i]
		if st == nil {
			return desktopVerdict{pass: true}, nil
		}
		if st.refused {
			return desktopVerdict{}, nil
		}
		if !s.filesOn() { // turned off by the administrator during the transfer
			return s.refuseFile(st, i, "file transfer was turned off", "771")
		}
		b, err := base64.StdEncoding.DecodeString(el[2])
		if err != nil {
			return s.refuseFile(st, i, "invalid data", "768")
		}
		if dir == fromBrowser && s.maxUpload > 0 && st.file.Size+int64(len(b)) > s.maxUpload {
			return s.refuseFile(st, i, "the file is larger than the upload limit", "781")
		}
		st.file.Size += int64(len(b))
		st.file.sum.Write(b)
		return desktopVerdict{pass: true, data: true}, nil
	case "end":
		i, ok := desktopStreamIndex(el, 1)
		if !ok {
			return desktopVerdict{}, nil
		}
		st := s.streams[dir][i]
		s.streams[dir][i] = nil
		if st == nil {
			return desktopVerdict{pass: true}, nil
		}
		// A file that was cut off is still closed on the other side.
		return desktopVerdict{pass: st.file != nil}, st.file.finish()
	case "ack": // answers a stream of the other direction; an error ends the transfer
		i, ok := desktopStreamIndex(el, 1)
		if !ok {
			return desktopVerdict{}, nil
		}
		if st := s.streams[1-dir][i]; st != nil && st.file != nil && len(el) > 3 && el[3] != "0" {
			st.file.Err = firstNonEmpty(el[2], "error "+el[3])
			return desktopVerdict{pass: true}, st.file.finish()
		}
	}
	return desktopVerdict{pass: true}, nil
}

func (s *desktopSandbox) refuseFile(st *desktopStream, i int, why, code string) (desktopVerdict, *desktopFile) {
	st.refused = true
	st.file.Err = why
	return desktopVerdict{reply: guacEncode("ack", strconv.Itoa(i), why, code)}, st.file.finish()
}

// finish returns the file the first time it is called, so a transfer is logged once.
func (f *desktopFile) finish() *desktopFile {
	if f == nil || f.logged {
		return nil
	}
	f.logged = true
	return f
}

// closeAll reports the transfers the end of the session interrupted.
func (s *desktopSandbox) closeAll() {
	var open []*desktopFile
	s.mu.Lock()
	for dir := range s.streams {
		for i, st := range s.streams[dir] {
			if st != nil {
				if f := st.file.finish(); f != nil {
					f.Err = "the session ended"
					open = append(open, f)
				}
				s.streams[dir][i] = nil
			}
		}
	}
	s.mu.Unlock()
	for _, f := range open {
		if s.onFile != nil {
			s.onFile(f)
		}
	}
}

func desktopStreamIndex(el []string, pos int) (int, bool) {
	if len(el) <= pos {
		return 0, false
	}
	i, err := strconv.Atoi(el[pos])
	return i, err == nil && i >= 0 && i < desktopMaxStreams
}

// desktopFileName returns the name of the file an instruction starts to transfer.
func desktopFileName(el []string) (string, bool) {
	switch {
	case el[0] == "file" && len(el) > 3: // file,stream,mimetype,name
		return truncateStr(el[3], 500), true
	case (el[0] == "put" || el[0] == "body") && len(el) > 4: // put|body,object,stream,mimetype,name
		if strings.HasSuffix(el[3], "stream-index+json") { // a folder listing
			return "", false
		}
		return truncateStr(el[4], 500), true
	}
	return "", false
}

// logDesktopFile records a file that went through a desktop session like any other transfer.
func logDesktopFile(r *http.Request, acc *connAccess, c Connection, f *desktopFile) {
	t := transferRec{Direction: "download", SrcConn: &c, SrcPath: f.Name, Size: f.Size, SHA256: f.sha256(), Error: f.Err}
	if f.Upload {
		t.Direction, t.SrcConn, t.SrcPath, t.DstConn, t.DstPath = "upload", nil, "", &c, f.Name
	}
	if f.Err != "" {
		t.Status, t.SHA256 = "failed", ""
	}
	logFileTransfer(r, acc, t)
}

// ─── the connection's switches ───────────────────────

// PUT /api/connections/{id}/desktop-sandbox {"clipboard": bool, "file_transfer": bool}
// The switches of the desktop toolbar. Only the owner reaches this handler; the other
// options stay as they are. The next session uses the new value.
func desktopSandboxHandler(w http.ResponseWriter, r *http.Request, userID int, cur Connection) {
	if r.Method != http.MethodPut {
		jsonError(w, "Method not allowed", 405)
		return
	}
	var in struct {
		Clipboard    *bool `json:"clipboard"`
		FileTransfer *bool `json:"file_transfer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		jsonError(w, "Bad JSON", 400)
		return
	}
	spec := desktopOptionSpec[strings.ToUpper(cur.Protocol)]
	old, err := loadConnectionOptions(cur.ID)
	if err != nil {
		databaseDown(w, "read the options of a connection", err)
		return
	}
	for _, o := range []struct {
		key string
		val *bool
	}{{"clipboard", in.Clipboard}, {"file_transfer", in.FileTransfer}} {
		if o.val == nil {
			continue
		}
		if _, ok := spec[o.key]; !ok {
			jsonError(w, fmt.Sprintf("This connection has no option %s", o.key), 400)
			return
		}
		if err := setConnectionOption(cur.ID, userID, o.key, strconv.FormatBool(*o.val)); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
	}
	opts, err := loadConnectionOptions(cur.ID)
	if err != nil {
		databaseDown(w, "read the options of a connection", err)
		return
	}
	auditDesktopSandbox(r, userID, cur.Name, cur.ID, cur.Protocol, old, opts)
	jsonOK(w, map[string]interface{}{"ok": true, "options": opts})
}

// setConnectionOption changes one option of a connection and keeps what another request changes
// at the same time.
func setConnectionOption(id, userID int, key, value string) error {
	for range 10 {
		var old string
		if err := db.QueryRow(`SELECT COALESCE(options,'') FROM connections WHERE id=? AND user_id=?`, id, userID).Scan(&old); err != nil {
			return err
		}
		opts := map[string]json.RawMessage{}
		if old != "" {
			if err := json.Unmarshal([]byte(old), &opts); err != nil {
				return fmt.Errorf("the options of the connection cannot be read: %w", err)
			}
		}
		opts[key] = jsonMarshal(value)
		res, err := db.Exec(`UPDATE connections SET options=? WHERE id=? AND user_id=? AND COALESCE(options,'')=?`, string(jsonMarshal(opts)), id, userID, old)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	return errors.New("the connection is being changed by somebody else; try again")
}

// auditDesktopSandbox records a changed clipboard or file transfer switch of a connection.
func auditDesktopSandbox(r *http.Request, userID int, name string, connID int, protocol string, oldOpts, newOpts map[string]string) {
	if !isDesktopProtocol(protocol) {
		return
	}
	was, is := newDesktopSandbox(protocol, oldOpts), newDesktopSandbox(protocol, newOpts)
	d := map[string]interface{}{"id": connID}
	changed := []string{}
	if was.clipboard != is.clipboard {
		changed = append(changed, "clipboard")
		d["clipboard"] = is.clipboard
	}
	if was.files != is.files {
		changed = append(changed, "file_transfer")
		d["file_transfer"] = is.files
	}
	if len(changed) == 0 {
		return
	}
	d["changed"] = changed
	auditLogRef(r, userID, usernameOf(userID), "connection.updated", name, d, auditRef{ConnID: connID})
}

// ─── who keeps the clipboard after an upgrade ────────

// desktopClipboardMarker (stored as _desktop_clipboard_upgrade) makes the decision once per
// database. Its value names the outcome.
const desktopClipboardMarker = "desktop_clipboard_upgrade"

const (
	clipUpgradeNew     = "new"     // no connections: a new installation starts with the clipboard off
	clipUpgradeAdmin   = "admin"   // an administrator stored a value: unchanged
	clipUpgradeEnv     = "env"     // the environment decides: nothing stored
	clipUpgradeLevel   = "level"   // the security level requires the clipboard off: nothing stored
	clipUpgradeEnabled = "enabled" // stored desktop_clipboard=1, not in the audit log yet
	clipUpgradeAudited = "enabled-audited"
)

// migrateDesktopClipboard runs in initDB. v14.24.0 turned the remote desktop clipboard off
// for everybody; an installation that already has connections gets it back once, unless
// somebody decided otherwise. A stored row is always somebody's decision: only the settings
// page and the security level write one, and a stored value is never removed.
func migrateDesktopClipboard() {
	var stored, level sql.NullString
	var done, conns int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM app_settings WHERE key=?), (SELECT value FROM app_settings WHERE key='desktop_clipboard'),
		(SELECT value FROM app_settings WHERE key='security_level'), (SELECT COUNT(*) FROM connections)`,
		"_"+desktopClipboardMarker).Scan(&done, &stored, &level, &conns); err != nil {
		log.Printf("desktop clipboard upgrade: %v", err) // decided at the next start
		return
	}
	if done > 0 {
		return
	}
	outcome := clipUpgradeEnabled
	switch {
	case stored.Valid:
		outcome = clipUpgradeAdmin
	case conns == 0:
		outcome = clipUpgradeNew
	case settingLocked("desktop_clipboard"):
		outcome = clipUpgradeEnv
	case levelNeed(levelBeforeSettings(level.String), "desktop_clipboard") != "":
		outcome = clipUpgradeLevel
	}
	tx, err := db.Begin()
	if err != nil {
		log.Printf("desktop clipboard upgrade: %v", err)
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`, "_"+desktopClipboardMarker, outcome)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			return // another process decided at the same moment
		}
		if outcome == clipUpgradeEnabled {
			_, err = tx.Exec(`INSERT INTO app_settings (key, value) VALUES ('desktop_clipboard', '1') ON CONFLICT(key) DO NOTHING`)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		log.Printf("desktop clipboard upgrade: %v", err)
		return
	}
	switch outcome {
	case clipUpgradeEnabled:
		log.Printf("Upgrade: the remote desktop clipboard stays available (desktop_clipboard=1). Turn it off in Security policies, Remote desktop, or per connection.")
	case clipUpgradeLevel:
		log.Printf("Upgrade: the remote desktop clipboard stays off, as the security level requires.")
	}
}

// levelBeforeSettings is the security level while initDB runs, before the stored settings are
// loaded: the environment, the stored level, or the initial level this start will apply.
func levelBeforeSettings(stored string) string {
	if env, _ := settingEnv("security_level"); env != "" {
		if l, ok := validSecurityLevel(env); ok {
			return l
		}
	}
	for _, v := range []string{stored, initialSecurityLevel, os.Getenv(initialSecurityLevelEnv)} {
		if l, ok := validSecurityLevel(v); ok {
			return l
		}
	}
	return ""
}

// auditDesktopClipboardUpgrade writes the upgrade's change to the audit log. initDB cannot:
// the hash chain needs the encryption key, which is loaded later.
func auditDesktopClipboardUpgrade() {
	if getInternal(desktopClipboardMarker) != clipUpgradeEnabled {
		return
	}
	auditLogAs(nil, 0, "system", "security.setting_migrated", "desktop_clipboard",
		map[string]string{"value": "1", "why": "upgrade: this installation had connections and no stored value"})
	if err := setInternal(desktopClipboardMarker, clipUpgradeAudited); err != nil {
		log.Printf("desktop clipboard upgrade: %v", err)
	}
}
