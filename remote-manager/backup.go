package main

// Protected backups (v14.49.0, access platform plan A3a).
//
// WRM writes encrypted, immutable copies of its database to an S3-compatible storage. The
// design assumes that the WRM server itself may be taken over:
//
//   - every backup is encrypted with age to public recipients. The matching identity (private
//     key) never touches WRM, so WRM can write backups but cannot read old ones;
//   - objects are stored with S3 Object Lock in COMPLIANCE mode, so nobody can delete or
//     overwrite them before the retention ends, and WRM never deletes one itself;
//   - the storage key should only be able to write new objects. WRM checks that by trying to
//     replace and to delete a probe object it just wrote, when the target is saved and once a day.
//
// A backup is a tar (manifest.json, remote_manager.db and, only when the administrator asks
// for it, encryption.key), compressed with gzip and encrypted with age. Restoring is a command
// on the server (backup_restore.go); there is deliberately no web endpoint for it.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/md5" // #nosec G501 -- Content-MD5 is a transport checksum S3 Object Lock asks for, not a security control
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"filippo.io/age"
)

const (
	backupFormat        = "wrm-backup/1"
	backupManifestName  = "manifest.json"
	backupDBName        = "remote_manager.db"
	backupKeyName       = "encryption.key"
	backupSuffix        = ".wrmbak.age"
	backupMaxObject     = 5 << 30 // the largest single PutObject S3 accepts
	backupRunTimeout    = 2 * time.Hour
	backupProbeEvery    = 24 * time.Hour
	backupTestMaxAge    = 35 * 24 * time.Hour
	backupRunsKeep      = 90 * 24 * time.Hour
	backupMaxRecipients = 10
)

// backupSettings are changed only through /api/admin/backups, which checks them together.
var backupSettings = []string{"backup_enabled", "backup_storage_id", "backup_prefix", "backup_interval_minutes",
	"backup_lock_days", "backup_recipients", "backup_include_key"}

func isBackupSetting(key string) bool {
	for _, k := range backupSettings {
		if k == key {
			return true
		}
	}
	return false
}

func initBackupSchema() {
	ensureTable("backup_runs", `CREATE TABLE IF NOT EXISTS backup_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		started_at TEXT NOT NULL,
		finished_at TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'interval',
		status TEXT NOT NULL DEFAULT 'ok',
		storage_id INTEGER NOT NULL DEFAULT 0,
		object_key TEXT NOT NULL DEFAULT '',
		size_bytes INTEGER NOT NULL DEFAULT 0,
		db_bytes INTEGER NOT NULL DEFAULT 0,
		manifest_sha256 TEXT NOT NULL DEFAULT '',
		retain_until TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '')`,
		"id", "started_at", "finished_at", "kind", "status", "storage_id", "object_key", "size_bytes", "db_bytes",
		"manifest_sha256", "retain_until", "error")
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_backup_runs_manifest ON backup_runs(manifest_sha256)`)
	ensureTable("backup_restore_tests", `CREATE TABLE IF NOT EXISTS backup_restore_tests (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		received_at TEXT NOT NULL,
		tested_at TEXT NOT NULL,
		backup_at TEXT NOT NULL DEFAULT '',
		ok INTEGER NOT NULL DEFAULT 0,
		manifest_sha256 TEXT NOT NULL DEFAULT '',
		ip TEXT NOT NULL DEFAULT '',
		report TEXT NOT NULL DEFAULT '')`,
		"id", "received_at", "tested_at", "backup_at", "ok", "manifest_sha256", "ip", "report")
}

// ─── SETTINGS ────────────────────────────────────────

// parseBackupRecipients accepts age public keys only. A pasted private key is refused with a
// clear message and never repeated in it.
func parseBackupRecipients(v string) ([]age.Recipient, string, error) {
	var out []age.Recipient
	var names []string
	seen := map[string]bool{}
	pq := 0
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t' }) {
		if strings.HasPrefix(strings.ToUpper(part), "AGE-SECRET-KEY-") {
			return nil, "", errors.New("this is an age private key. Never enter it in WRM: treat it as exposed, create a new pair with age-keygen on another computer and enter only the public key (age1…)")
		}
		part = strings.ToLower(part)
		var rc age.Recipient
		var err error
		if strings.HasPrefix(part, "age1pq1") {
			rc, err = age.ParseHybridRecipient(part)
			pq++
		} else {
			//lint:ignore SA1019 older versions of age, still in many distributions, make only classic keys
			rc, err = age.ParseX25519Recipient(part)
		}
		if err != nil {
			return nil, "", fmt.Errorf("%q is not an age public key (age1…)", truncateStr(part, 20))
		}
		if seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, rc)
		names = append(names, part)
	}
	if len(out) > backupMaxRecipients {
		return nil, "", fmt.Errorf("at most %d recipients", backupMaxRecipients)
	}
	if pq > 0 && pq != len(out) {
		return nil, "", errors.New("post-quantum (age1pq1…) and classic (age1…) recipients cannot be mixed")
	}
	return out, strings.Join(names, ","), nil
}

var backupPrefixRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)

func validateBackupPrefix(v string) (string, error) {
	p, err := normalizePrefix(v)
	if err != nil {
		return "", err
	}
	if !backupPrefixRE.MatchString(p) {
		return "", errors.New("use letters, digits, dots, dashes and slashes, such as wrm-backups")
	}
	return p, nil
}

func backupInterval() time.Duration {
	return time.Duration(settingInt("backup_interval_minutes")) * time.Minute
}

// ─── STATE ───────────────────────────────────────────

// backupState is what WRM remembers about the backup target between runs (one internal row
// in app_settings).
type backupState struct {
	EnabledAt string `json:"enabled_at,omitempty"`
	TargetID  int    `json:"target_id,omitempty"`
	Target    string `json:"target,omitempty"` // fingerprint of endpoint, bucket and prefix when the target was confirmed

	ProbeAt   string `json:"probe_at,omitempty"`
	Deletable string `json:"deletable,omitempty"` // yes, marker, no, unknown
	DeleteErr string `json:"delete_error,omitempty"`
	Lock      string `json:"lock,omitempty"` // yes, no, unknown
	LockMode  string `json:"lock_mode,omitempty"`
	LockDays  int    `json:"lock_days,omitempty"`
	LockErr   string `json:"lock_error,omitempty"`
	Overwrite string `json:"overwrite,omitempty"` // refused, avoided, possible, unknown (probeOverwrite)
	// NoCondition: the storage refuses a write with If-None-Match, so WRM does not send it.
	NoCondition bool `json:"no_condition,omitempty"`

	Failures   int    `json:"failures,omitempty"`
	NotifiedAt string `json:"notified_at,omitempty"`

	ReportHash string `json:"report_hash,omitempty"` // SHA-256 of the report token
	ReportAt   string `json:"report_at,omitempty"`
	ReportBy   string `json:"report_by,omitempty"`
}

var backupStateMu sync.Mutex

// readBackupState: an error means that the state is not known. That is not an empty state, which
// would confirm the current target and forget the report token.
func readBackupState() (backupState, error) {
	v, err := readInternalSetting(context.Background(), db, "backup_state")
	if err != nil {
		return backupState{}, fmt.Errorf("the state of the backups could not be read: %w", err)
	}
	return parseBackupState(v), nil
}

func parseBackupState(v string) (st backupState) {
	if v != "" {
		if err := json.Unmarshal([]byte(v), &st); err != nil {
			log.Printf("backup: stored state is unreadable: %v", err)
		}
	}
	return st
}

// updateBackupState changes the state; change must not use db (changeInternal). Nothing is written
// over a state that could not be read.
func updateBackupState(change func(*backupState)) (st backupState, err error) {
	backupStateMu.Lock()
	defer backupStateMu.Unlock()
	err = changeInternal("backup_state", func(old string) (string, error) {
		st = parseBackupState(old)
		change(&st)
		b, err := json.Marshal(st)
		return string(b), err
	})
	if err != nil {
		return st, fmt.Errorf("the state of the backups could not be changed: %w", err)
	}
	return st, nil
}

// backupInstallID names this installation's folder in the bucket.
func backupInstallID() (string, error) {
	id, err := internalOnce("backup_install_id", sha256Hex(randomToken(16))[:16])
	if err != nil {
		return "", fmt.Errorf("the ID of this installation could not be read: %w", err)
	}
	return id, nil
}

// ─── TARGET ──────────────────────────────────────────

func backupTargetPrint(s Storage) string {
	return sha256Hex(strings.Join([]string{strings.TrimRight(s.Endpoint, "/"), s.Bucket, s.Prefix}, "\n"))
}

// backupStorage loads the target. It must belong to an active administrator: the owner of a
// storage may change where it points.
func backupStorage(id int) (Storage, error) {
	if id <= 0 {
		return Storage{}, errors.New("choose the storage for backups")
	}
	var owner, admin int
	err := db.QueryRow(`SELECT s.user_id, (u.is_admin=1 AND u.disabled=0) FROM storages s JOIN users u ON u.id=s.user_id WHERE s.id=?`, id).Scan(&owner, &admin)
	if errors.Is(err, sql.ErrNoRows) {
		return Storage{}, errors.New("the backup storage does not exist any more")
	}
	if err != nil {
		return Storage{}, err
	}
	if admin != 1 {
		return Storage{}, errors.New("the backup storage must belong to an active administrator")
	}
	return loadStorage(id, owner)
}

// confirmedBackupStorage also refuses a storage whose address changed after an administrator
// confirmed it as the backup target, so an edited storage cannot silently redirect backups.
func confirmedBackupStorage() (Storage, error) {
	s, err := backupStorage(settingInt("backup_storage_id"))
	if err != nil {
		return s, err
	}
	fp := backupTargetPrint(s)
	st, err := readBackupState()
	if err != nil {
		return s, err
	}
	if st.TargetID != s.ID || st.Target == "" { // chosen through WRM_BACKUP_STORAGE_ID
		_, err = updateBackupState(func(b *backupState) {
			b.TargetID, b.Target, b.ProbeAt, b.Deletable, b.Lock, b.Overwrite, b.NoCondition = s.ID, fp, "", "", "", "", false
		})
		return s, err
	}
	if !hmac.Equal([]byte(st.Target), []byte(fp)) {
		return s, errors.New("the address, bucket or prefix of the backup storage was changed; check it and save the target again in Admin → Backups")
	}
	return s, nil
}

func backupObjectBase() (string, error) {
	p, err := validateBackupPrefix(getSetting("backup_prefix"))
	if err != nil {
		p = "wrm-backups"
	}
	id, err := backupInstallID()
	return p + "/" + id, err
}

func backupObjectKey(at time.Time, kind string) (string, error) {
	base, err := backupObjectBase()
	if err != nil {
		return "", err
	}
	at = at.UTC()
	name := at.Format("20060102T150405Z")
	if kind == "daily" {
		name += "-daily"
	}
	return base + at.Format("/2006/01/02/") + name + backupSuffix, nil
}

// ─── DELETE PROBE AND OBJECT LOCK ────────────────────

func checksumHeaders(sha, md []byte) http.Header {
	h := http.Header{}
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-MD5", base64.StdEncoding.EncodeToString(md))
	h.Set("x-amz-checksum-sha256", base64.StdEncoding.EncodeToString(sha))
	return h
}

// deleteRefused: the storage understood the request and said no. Everything else (network
// errors, 5xx, unknown answers) proves nothing.
func deleteRefused(err error) bool {
	var e *s3Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Status == http.StatusForbidden || e.Code == "AccessDenied" || e.Code == "ObjectLocked" ||
		(e.Status == http.StatusBadRequest && strings.Contains(e.Message, "WORM"))
}

// probeBackupTarget writes a small probe object and tries to delete it, and reads the
// bucket's Object Lock configuration. The result goes to the security posture.
func probeBackupTarget(ctx context.Context, s Storage) (backupState, error) {
	ctx = withStorageSource(ctx, "backup")
	var got backupState
	c, err := s.clientFor()
	if err != nil {
		return got, err
	}
	base, err := backupObjectBase()
	if err != nil {
		return got, err
	}
	switch lock, err := c.objectLock(ctx); {
	case errors.Is(err, errNoObjectLock):
		got.Lock, got.LockErr = "no", err.Error()
	case err != nil:
		got.Lock, got.LockErr = "unknown", truncateStr(err.Error(), 300)
	case lock.Enabled:
		got.Lock, got.LockMode, got.LockDays = "yes", lock.Mode, lock.Days
	default:
		got.Lock = "no"
	}

	// A path of its own each time, like a backup: the policy may refuse a second version of one.
	key := base + "/probe/" + time.Now().UTC().Format("20060102T150405Z") + "-" + newFileObjectID()[:8] + "/delete-probe"
	content := "WRM writes this object to check that its storage key can neither delete nor replace backups.\n"
	sha := sha256.Sum256([]byte(content))
	md := md5.Sum([]byte(content)) // #nosec G401 -- transport checksum required by S3 Object Lock
	put := func(onlyNew bool) (http.Header, error) {
		h := checksumHeaders(sha[:], md[:])
		if onlyNew {
			h.Set("If-None-Match", "*")
		}
		return c.putFile(ctx, key, func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil },
			int64(len(content)), hex.EncodeToString(sha[:]), h)
	}
	hdr, err := put(true)
	conditional := err == nil
	if conditionUnknown(err) {
		hdr, err = put(false)
		got.NoCondition = err == nil // the storage works, but only without the condition
	}
	if err != nil {
		got.Deletable, got.DeleteErr, got.Overwrite = "unknown", "the probe object could not be written: "+truncateStr(err.Error(), 250), "unknown"
	} else {
		var more []string // versions of the probe that a second write made
		if got.Overwrite = "possible"; conditional {
			got.Overwrite, more = probeOverwrite(put)
		}
		defer func() {
			for _, v := range more {
				c.deleteVersion(ctx, key, v)
			}
		}()
		version := hdr.Get("x-amz-version-id")
		err := c.deleteVersion(ctx, key, version)
		switch {
		case err == nil:
			got.Deletable = "yes"
		case !deleteRefused(err):
			got.Deletable, got.DeleteErr = "unknown", truncateStr(err.Error(), 300)
		case version == "":
			got.Deletable = "no"
		default:
			// The version is safe. A plain delete would still hide it behind a delete marker.
			switch err := c.deleteVersion(ctx, key, ""); {
			case err == nil:
				got.Deletable = "marker"
			case deleteRefused(err):
				got.Deletable = "no"
			default:
				got.Deletable, got.DeleteErr = "unknown", truncateStr(err.Error(), 300)
			}
		}
	}
	return updateBackupState(func(b *backupState) {
		b.ProbeAt = nowRFC()
		b.Deletable, b.DeleteErr, b.Lock, b.LockMode, b.LockDays, b.LockErr = got.Deletable, got.DeleteErr, got.Lock, got.LockMode, got.LockDays, got.LockErr
		b.Overwrite, b.NoCondition = got.Overwrite, got.NoCondition
	})
}

// conditionUnknown: the storage does not know the header If-None-Match, or not together with the
// other ones. (A storage may also ignore it without a word; the probe finds that.)
func conditionUnknown(err error) bool {
	var e *s3Error
	return errors.As(err, &e) && (e.Status == http.StatusNotImplemented || e.Code == "NotImplemented" ||
		e.Status == http.StatusBadRequest && (e.Code == "" || e.Code == "InvalidArgument" || e.Code == "InvalidRequest"))
}

// nameTaken: an object with this name exists, or another write to it is under way.
func nameTaken(err error) bool {
	var e *s3Error
	return errors.As(err, &e) && (e.Status == http.StatusPreconditionFailed || e.Status == http.StatusConflict)
}

// probeOverwrite tries to write an object that exists. Object Lock keeps the old version of a
// backup, but a second one on the same path hides it: whoever took over WRM could put a backup of
// their own on the path of an earlier day. The answer:
//
//	refused   the storage refuses it with and without the condition (the policy of the guide)
//	avoided   the storage honours the condition that WRM sends, but its key may write without it
//	possible  the storage does not know the condition
func probeOverwrite(put func(onlyNew bool) (http.Header, error)) (result string, versions []string) {
	switch hdr, err := put(true); {
	case err == nil:
		return "possible", []string{hdr.Get("x-amz-version-id")}
	case conditionUnknown(err):
		return "possible", nil
	case !nameTaken(err):
		return "unknown", nil
	}
	switch hdr, err := put(false); {
	case err == nil:
		return "avoided", []string{hdr.Get("x-amz-version-id")}
	case deleteRefused(err):
		return "refused", nil
	}
	return "unknown", nil
}

// ─── ARCHIVE ─────────────────────────────────────────

type backupAuditHead struct {
	Rows   int    `json:"rows"`
	LastID int    `json:"last_id"`
	Head   string `json:"head"` // hash of the last entry
}

type backupManifest struct {
	Format      string          `json:"format"`
	InstallID   string          `json:"install_id"`
	WRMVersion  string          `json:"wrm_version"`
	Schema      string          `json:"schema"` // fingerprint of the table definitions
	CreatedAt   string          `json:"created_at"`
	Kind        string          `json:"kind"`
	DBBytes     int64           `json:"db_bytes"`
	DBSHA256    string          `json:"db_sha256"`
	Audit       backupAuditHead `json:"audit"`
	KeyIncluded bool            `json:"key_included"`
	KeyID       string          `json:"key_id"` // tells whether a key belongs to this backup, without revealing it
	// WrappedKey is the wrapped key file of an installation with a key store (keystore.go). Only
	// the key store can open it, and a restore needs it, because the server that held it is gone.
	WrappedKey *wrappedKey `json:"wrapped_key,omitempty"`
}

func encryptionKeyID(key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("wrm-key-id"))
	return hex.EncodeToString(m.Sum(nil)[:8])
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path) // #nosec G304 -- WRM's own snapshot or the backup file named by the operator
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// auditHeadOf reads the row count and the last hash of the audit log of a database.
func auditHeadOf(d *sql.DB) (backupAuditHead, error) {
	var a backupAuditHead
	if err := d.QueryRow(`SELECT COUNT(*), COALESCE(MAX(id),0) FROM audit_log`).Scan(&a.Rows, &a.LastID); err != nil {
		return a, err
	}
	err := d.QueryRow(`SELECT hash FROM audit_log WHERE hash != '' ORDER BY id DESC LIMIT 1`).Scan(&a.Head)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return a, err
}

func schemaFingerprint(d *sql.DB) (string, error) {
	rows, err := d.Query(`SELECT type, name, COALESCE(sql,'') FROM sqlite_master ORDER BY type, name`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var typ, name, def string
		if err := rows.Scan(&typ, &name, &def); err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", typ, name, def)
	}
	return hex.EncodeToString(h.Sum(nil))[:16], rows.Err()
}

// backupTempPrefix marks WRM's private work directories next to the database.
func backupTempPrefix(what, dbPath string) string {
	return ".wrm-" + what + "-" + filepath.Base(dbPath) + "-"
}

func backupDBFile() string { return strings.SplitN(resolveDBPath(), "?", 2)[0] }

// newPrivateTempDir creates a work directory only the WRM account can open (MkdirTemp uses
// 0700; on Windows it inherits the data directory's access list).
func newPrivateTempDir(parent, prefix string) (string, error) {
	d, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return "", err
	}
	return d, os.Chmod(d, 0o700) // #nosec G302 -- a directory needs the execute bit; owner only
}

// cleanBackupLeftovers removes plaintext copies a crash left behind. It runs at start, before
// the backup loop. A restore directory is removed only when it is old: a restore may be
// running for another copy.
func cleanBackupLeftovers(dbPath string) {
	dir := filepath.Dir(dbPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		stale := strings.HasPrefix(e.Name(), backupTempPrefix("backup", dbPath))
		if strings.HasPrefix(e.Name(), backupTempPrefix("restore", dbPath)) {
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
				stale = true
			}
		}
		if !stale || !e.IsDir() {
			continue
		}
		err := os.RemoveAll(filepath.Join(dir, e.Name())) // #nosec G703 -- a directory WRM made next to its own database (DB_PATH of the operator)
		if err != nil {
			log.Printf("backup: cannot remove the leftover directory %q: %v", e.Name(), err) // #nosec G706 -- quoted name with WRM's own prefix
			continue
		}
		log.Printf("backup: removed the leftover directory %q of an interrupted run", e.Name()) // #nosec G706 -- quoted name with WRM's own prefix
	}
}

// backupWrappedKey returns the wrapped key file for the manifest, nil without a key store. A
// backup whose key could not be found again would look good and be worthless, so a missing or
// foreign file is an error, unless the key itself is in the backup.
func backupWrappedKey(keyIncluded bool) (*wrappedKey, error) {
	if !keystoreInUse() {
		return nil, nil
	}
	k := currentDataKey
	w, err := readWrappedKey(k.Path)
	if check := keyCheckValue(encryptionKey); err == nil && w.KeyCheck != check {
		// After an interrupted rotation the file may still be waiting to be moved.
		if w, err = readWrappedKey(followLink(k.Path) + keyFileNextSuffix); err != nil || w.KeyCheck != check {
			err = fmt.Errorf("%s holds another key than the one WRM uses", k.Path)
		}
	}
	if err != nil && !keyIncluded {
		return nil, fmt.Errorf("the wrapped encryption key cannot be read, so nobody could open the secrets in this backup: %w. While WRM is still running, turn on \"Include the encryption key\" and make a backup", err)
	}
	if err != nil {
		return nil, nil
	}
	return w, nil
}

// makeSnapshot writes a consistent copy of the live database to path and describes it.
func makeSnapshot(ctx context.Context, path, kind string, at time.Time, withKey bool) (backupManifest, error) {
	var m backupManifest
	if dbPostgres { // the backup holds a SQLite file as well, so the same commands check and restore it
		if _, err := exportToSQLite(ctx, db, path, nil); err != nil {
			return m, fmt.Errorf("copy the database: %w", err)
		}
	} else if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return m, fmt.Errorf("copy the database: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return m, err
	}
	return describeSnapshot(path, kind, at, withKey)
}

// describeSnapshot makes the manifest of a copy of this database.
func describeSnapshot(path, kind string, at time.Time, withKey bool) (backupManifest, error) {
	var m backupManifest
	d, err := sql.Open("sqlite", path)
	if err != nil {
		return m, err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	install, err := backupInstallID()
	if err != nil {
		return m, err
	}
	m = backupManifest{Format: backupFormat, InstallID: install, WRMVersion: AppVersion, CreatedAt: at.UTC().Format(time.RFC3339),
		Kind: kind, KeyIncluded: withKey, KeyID: encryptionKeyID(encryptionKey)}
	if m.WrappedKey, err = backupWrappedKey(m.KeyIncluded); err != nil {
		return m, err
	}
	if m.Audit, err = auditHeadOf(d); err != nil {
		return m, fmt.Errorf("read the audit log of the copy: %w", err)
	}
	if m.Schema, err = schemaFingerprint(d); err != nil {
		return m, err
	}
	if err := d.Close(); err != nil {
		return m, err
	}
	m.DBSHA256, m.DBBytes, err = hashFile(path)
	return m, err
}

// writeBackupArchive encrypts manifest, database and optionally the key to dst.
func writeBackupArchive(dst io.Writer, recipients []age.Recipient, manifest []byte, dbPath string, key []byte) error {
	enc, err := age.Encrypt(dst, recipients...)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)
	add := func(name string, size int64, r io.Reader) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := io.Copy(tw, r)
		return err
	}
	if err := add(backupManifestName, int64(len(manifest)), strings.NewReader(string(manifest))); err != nil {
		return err
	}
	f, err := os.Open(dbPath) // #nosec G304 -- WRM's own snapshot in its private work directory
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := add(backupDBName, st.Size(), f); err != nil {
		return err
	}
	if len(key) > 0 {
		k := hex.EncodeToString(key) + "\n"
		if err := add(backupKeyName, int64(len(k)), strings.NewReader(k)); err != nil {
			return err
		}
	}
	for _, c := range []io.Closer{tw, gz, enc} { // enc last: it writes the final authenticated chunk
		if err := c.Close(); err != nil {
			return err
		}
	}
	return nil
}

// ─── RUN ─────────────────────────────────────────────

type backupRun struct {
	ID             int64  `json:"id"`
	StartedAt      string `json:"started_at"`
	FinishedAt     string `json:"finished_at"`
	Kind           string `json:"kind"` // interval, daily, manual
	Status         string `json:"status"`
	StorageID      int    `json:"storage_id"`
	ObjectKey      string `json:"object_key"`
	Size           int64  `json:"size"`
	DBBytes        int64  `json:"db_bytes"`
	ManifestSHA256 string `json:"manifest_sha256"`
	RetainUntil    string `json:"retain_until"`
	Error          string `json:"error,omitempty"`
}

var (
	backupRunning sync.Mutex  // one backup at a time
	backupActive  atomic.Bool // shown on the page
)

var errBackupBusy = errors.New("a backup is already running")

// runBackup makes one backup and records the result, whatever it is.
func runBackup(ctx context.Context, kind string, userID int) (backupRun, error) {
	if !backupRunning.TryLock() {
		return backupRun{}, errBackupBusy
	}
	defer backupRunning.Unlock()
	return runBackupLocked(ctx, kind, userID)
}

func runBackupLocked(ctx context.Context, kind string, userID int) (backupRun, error) {
	backupActive.Store(true)
	defer backupActive.Store(false)
	release, ok := holdWork("backup")
	if !ok {
		return backupRun{}, errBackupBusy // the leader before this one is still at it
	}
	defer release()
	ctx, cancel := context.WithTimeout(withStorageSource(ctx, "backup"), backupRunTimeout)
	defer cancel()
	at := time.Now().UTC()
	run := backupRun{StartedAt: at.Format(time.RFC3339), Kind: kind, Status: "ok", StorageID: settingInt("backup_storage_id")}
	err := makeBackup(ctx, &run, at)
	run.FinishedAt = nowRFC()
	if err != nil {
		run.Status, run.Error = "failed", truncateStr(err.Error(), 400)
	}
	res, dberr := db.Exec(`INSERT INTO backup_runs (started_at, finished_at, kind, status, storage_id, object_key, size_bytes, db_bytes, manifest_sha256, retain_until, error)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, run.StartedAt, run.FinishedAt, run.Kind, run.Status, run.StorageID, run.ObjectKey, run.Size, run.DBBytes, run.ManifestSHA256, run.RetainUntil, run.Error)
	if dberr != nil {
		log.Printf("backup: the run could not be recorded: %v", dberr)
	} else {
		run.ID, _ = res.LastInsertId()
	}
	det := map[string]interface{}{"kind": run.Kind, "storage_id": run.StorageID, "object": run.ObjectKey}
	action := "backup.run"
	if err != nil {
		action, det["error"] = "backup.run_failed", run.Error
	} else {
		det["size"], det["manifest_sha256"], det["retain_until"] = run.Size, run.ManifestSHA256, run.RetainUntil
	}
	by := "system"
	if userID > 0 {
		by = usernameOf(userID)
	}
	auditLogAs(nil, userID, by, action, fmt.Sprintf("storage #%d", run.StorageID), det)
	backupOutcome(err)
	return run, err
}

func makeBackup(ctx context.Context, run *backupRun, at time.Time) error {
	s, err := confirmedBackupStorage()
	if err != nil {
		return err
	}
	recipients, _, err := parseBackupRecipients(getSetting("backup_recipients"))
	if err != nil {
		return err
	}
	if len(recipients) == 0 {
		return errors.New("no recipient (age public key) is set")
	}
	client, err := s.clientFor()
	if err != nil {
		return err
	}
	dbPath := backupDBFile()
	dir, err := newPrivateTempDir(filepath.Dir(dbPath), backupTempPrefix("backup", dbPath))
	if err != nil {
		return fmt.Errorf("create the work directory: %w", err)
	}
	defer os.RemoveAll(dir)

	snap := filepath.Join(dir, backupDBName)
	m, err := makeSnapshot(ctx, snap, run.Kind, at, settingBool("backup_include_key"))
	if err != nil {
		return err
	}
	manifest, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	var key []byte
	if m.KeyIncluded {
		key = encryptionKey
	}
	archive := filepath.Join(dir, "backup"+backupSuffix)
	out, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- inside the private work directory
	if err != nil {
		return err
	}
	sha, md := sha256.New(), md5.New() // #nosec G401 -- Content-MD5 is a transport checksum S3 Object Lock asks for
	err = writeBackupArchive(io.MultiWriter(out, sha, md), recipients, manifest, snap, key)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	os.Remove(snap) // the plaintext copy is not needed any more
	if err != nil {
		return fmt.Errorf("encrypt the backup: %w", err)
	}
	st, err := os.Stat(archive)
	if err != nil {
		return err
	}
	if st.Size() > backupMaxObject {
		return fmt.Errorf("the encrypted backup is %s, more than the 5 GB one upload may have", humanSize(st.Size()))
	}

	retain := at.Add(time.Duration(settingInt("backup_lock_days")) * 24 * time.Hour).Format(time.RFC3339)
	h := checksumHeaders(sha.Sum(nil), md.Sum(nil))
	h.Set("x-amz-object-lock-mode", "COMPLIANCE")
	h.Set("x-amz-object-lock-retain-until-date", retain)
	run.Size, run.DBBytes = st.Size(), m.DBBytes
	run.ManifestSHA256 = sha256Hex(string(manifest))
	if err := putBackup(ctx, client, run, at, archive, hex.EncodeToString(sha.Sum(nil)), h); err != nil {
		return err
	}
	run.RetainUntil = retain
	return nil
}

// putBackup stores the archive, always as a new object: a path never gets a second version from
// WRM. A name that is taken is one of ours whose answer got lost, or one that somebody else wrote;
// which of them cannot be seen with a key that may only write, so the next name is used.
func putBackup(ctx context.Context, client *s3Client, run *backupRun, at time.Time, archive, sha string, h http.Header) error {
	open := func() (io.ReadCloser, error) { return os.Open(archive) } // #nosec G304 -- inside the private work directory
	st, err := readBackupState()
	if err != nil {
		return err
	}
	if !st.NoCondition {
		h.Set("If-None-Match", "*")
	}
	first, err := backupObjectKey(at, run.Kind)
	if err != nil {
		return err
	}
	for number := 1; number <= 3; number++ {
		object := first
		if number > 1 {
			object = strings.TrimSuffix(first, backupSuffix) + fmt.Sprintf("-%d", number) + backupSuffix
		}
		run.ObjectKey = client.fullKey(object)
		if _, err = client.putFile(ctx, object, open, run.Size, sha, h); conditionUnknown(err) && h.Get("If-None-Match") != "" {
			h.Del("If-None-Match")
			if _, err = client.putFile(ctx, object, open, run.Size, sha, h); err == nil {
				noteNoCondition()
			}
		}
		if !nameTaken(err) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	return nil
}

// noteNoCondition keeps in the state, for the page and the security check, that the storage
// refuses the condition. The daily check of the target asks again.
func noteNoCondition() {
	log.Printf("backup: this storage does not take the condition \"only as a new object\" (If-None-Match); backups are stored without it")
	if _, err := updateBackupState(func(b *backupState) { b.Overwrite, b.NoCondition = "possible", true }); err != nil {
		logLine("backup: %v", err)
	}
}

// activeAdminIDs lists who gets the messages for administrators. A list that could not be read to
// its end is only logged: those who are in it are told.
func activeAdminIDs() []int {
	var ids []int
	rows, err := db.Query(`SELECT id FROM users WHERE is_admin=1 AND disabled=0`)
	if err != nil {
		logLine("the administrators could not be read: %v", err)
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		logLine("the administrators could not be read: %v", err)
	}
	return ids
}

// backupOutcome tells the administrators about the first failure of a series and once a day
// while it lasts, and raises a security alert on the second failure in a row.
func backupOutcome(runErr error) {
	now := time.Now()
	tell := false
	st, err := updateBackupState(func(b *backupState) {
		if runErr == nil {
			b.Failures, b.NotifiedAt = 0, ""
			return
		}
		b.Failures++
		if t, ok := parseTS(b.NotifiedAt); !ok || now.Sub(t) >= 24*time.Hour {
			b.NotifiedAt, tell = now.UTC().Format(time.RFC3339), true
		}
	})
	if err != nil {
		logLine("backup: %v", err)
	}
	if runErr == nil {
		return
	}
	reason := truncateStr(runErr.Error(), 300)
	logLine("backup failed: %s", reason)
	if tell {
		for _, id := range activeAdminIDs() {
			notifyUser(id, "backup.failed", func(lang string) (string, string) {
				if lang == "hr" {
					return "WRM backup nije uspio", "Zaštićeni backup baze nije spremljen: " + reason + " Pogledaj Administracija → Backupovi."
				}
				return "WRM backup failed", "The protected database backup was not stored: " + reason + " See Admin → Backups."
			})
		}
	}
	if st.Failures == 2 {
		raiseAlert("backup_failed", alertInput{Action: "backup.run_failed", Username: "system"}, "Two WRM backups in a row failed: "+reason,
			"Dva WRM backupa zaredom nisu uspjela: "+reason, true)
	}
}

// ─── SCHEDULE ────────────────────────────────────────

// backupDue decides whether a run is due at now, and of which kind. The first run of each UTC
// day is the daily snapshot; it does not wait for the interval. While the earlier runs cannot be
// read nothing is due: a copy of the database would fail as well.
func backupDue(now time.Time) (string, bool) {
	now = now.UTC()
	kind := "interval"
	var today int
	if err := db.QueryRow(`SELECT COUNT(*) FROM backup_runs WHERE kind='daily' AND status='ok' AND started_at >= ?`, now.Format("2006-01-02")+"T00:00:00Z").Scan(&today); err != nil {
		logLine("backup: the earlier runs could not be read: %v", err)
		return kind, false
	}
	if today == 0 {
		kind = "daily"
	}
	var started, status, lastKind string
	switch err := db.QueryRow(`SELECT started_at, status, kind FROM backup_runs ORDER BY id DESC LIMIT 1`).Scan(&started, &status, &lastKind); {
	case errors.Is(err, sql.ErrNoRows):
		return kind, true
	case err != nil:
		logLine("backup: the earlier runs could not be read: %v", err)
		return kind, false
	}
	last, ok := parseTS(started)
	if !ok || last.After(now.Add(time.Minute)) { // the clock was set back
		return kind, true
	}
	wait := backupInterval()
	if status != "ok" && wait > 15*time.Minute {
		wait = 15 * time.Minute // do not wait a day to try again
	}
	if kind == "daily" && status == "ok" && last.Format("2006-01-02") != now.Format("2006-01-02") {
		return kind, true
	}
	return kind, now.Sub(last) >= wait
}

func backupTick(ctx context.Context, now time.Time) {
	if !settingBool("backup_enabled") {
		return
	}
	st, err := readBackupState()
	if err != nil {
		logLine("backup: %v", err)
		return
	}
	if st.EnabledAt == "" { // turned on through WRM_BACKUP_ENABLED
		st, _ = updateBackupState(func(b *backupState) { b.EnabledAt = now.UTC().Format(time.RFC3339) })
	}
	if kind, due := backupDue(now); due {
		if _, err := runBackup(ctx, kind, 0); errors.Is(err, errBackupBusy) {
			logLine("backup: the one that is due waits: %v", err)
		} else if err != nil {
			return // recorded and reported by runBackup
		}
		if st, err = readBackupState(); err != nil {
			logLine("backup: %v", err)
			return
		}
	}
	if t, ok := parseTS(st.ProbeAt); !ok || now.Sub(t) >= backupProbeEvery {
		s, err := confirmedBackupStorage()
		if err != nil {
			return
		}
		old := st.Deletable
		pctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		got, err := probeBackupTarget(pctx, s)
		if err != nil {
			log.Printf("backup: target check: %v", err)
			return
		}
		if got.Deletable != old || got.Lock != st.Lock || got.Overwrite != st.Overwrite {
			auditLogAs(nil, 0, "system", "backup.target_checked", s.Name, map[string]interface{}{"storage_id": s.ID, "deletable": got.Deletable, "object_lock": got.Lock, "overwrite": got.Overwrite})
		}
	}
}

func backupLoop() {
	time.Sleep(20 * time.Second)
	for i := 0; ; i++ {
		if isLeader() {
			backupTick(context.Background(), time.Now())
		}
		if i%120 == 0 && isLeader() {
			db.Exec(`DELETE FROM backup_runs WHERE started_at < ?`, time.Now().UTC().Add(-backupRunsKeep).Format(time.RFC3339))
		}
		time.Sleep(30 * time.Second)
	}
}

// ─── SECURITY POSTURE ────────────────────────────────

func lastBackupOK() (time.Time, bool) {
	var at string
	if db.QueryRow(`SELECT started_at FROM backup_runs WHERE status='ok' ORDER BY id DESC LIMIT 1`).Scan(&at) != nil {
		return time.Time{}, false
	}
	return parseTS(at)
}

// backupPosture grades the backups: is there a fresh one, can the storage key delete it, is
// it immutable, can a newer version hide it, and did anybody prove lately that it can be restored.
func backupPosture(strict bool, now time.Time) []postureCheck {
	grade := func(bad bool) string {
		if bad && strict {
			return "bad"
		}
		return "warn"
	}
	missing := postureCheck{ID: "backup_missing", Kind: "check", Status: "ok", Value: "ok"}
	if !settingBool("backup_enabled") {
		missing.Status, missing.Value = map[bool]string{true: "bad", false: "info"}[strict], "off"
		return []postureCheck{missing}
	}
	st, err := readBackupState()
	if err != nil { // nothing is known: that must not look like an installation without problems
		logLine("backup: %v", err)
		missing.Status, missing.Value = grade(true), "unknown"
		return []postureCheck{missing}
	}
	enabled, haveEnabled := parseTS(st.EnabledAt)
	if !haveEnabled {
		enabled = now
	}
	last, have := lastBackupOK()
	ref := last
	if !have {
		ref = enabled
	}
	age := now.Sub(ref)
	missing.Count = int(age / time.Minute)
	badAfter := 24 * time.Hour
	if every := backupInterval() + time.Hour; every > badAfter {
		badAfter = every // a daily schedule is not late the moment its next run starts
	}
	switch {
	case age > badAfter:
		missing.Status, missing.Value = grade(true), "stale"
	case have && age > 2*backupInterval()+2*time.Minute:
		missing.Status, missing.Value = "warn", "stale"
	}
	if !have {
		missing.Value = "none"
		if missing.Status == "ok" {
			missing.Status = "warn"
		}
	}

	del := postureCheck{ID: "backup_deletable", Kind: "check", Status: "warn", Value: "unknown"}
	switch st.Deletable {
	case "no":
		del.Status, del.Value = "ok", "no"
	case "yes":
		del.Status, del.Value = "bad", "yes"
	case "marker":
		del.Status, del.Value = "bad", "marker"
	}
	lock := postureCheck{ID: "backup_no_lock", Kind: "check", Status: "warn", Value: "unknown"}
	switch st.Lock {
	case "yes":
		lock.Status, lock.Value = "ok", "yes"
	case "no":
		lock.Status, lock.Value = grade(true), "no"
	}

	// Not a warning: not every storage can do it, and WRM itself never replaces a backup.
	over := postureCheck{ID: "backup_overwrite", Kind: "check", Status: "info", Value: "unknown"}
	switch st.Overwrite {
	case "refused":
		over.Status, over.Value = "ok", "refused"
	case "avoided", "possible":
		over.Value = st.Overwrite
	}

	test := postureCheck{ID: "restore_test_stale", Kind: "check", Status: "ok", Value: "ok"}
	cutoff := now.UTC().Add(-backupTestMaxAge).Format(time.RFC3339)
	var tested string
	db.QueryRow(`SELECT COALESCE(MAX(tested_at),'') FROM backup_restore_tests WHERE ok=1`).Scan(&tested)
	var fresh int
	db.QueryRow(`SELECT COUNT(*) FROM backup_restore_tests WHERE ok=1 AND tested_at >= ? AND backup_at >= ?`, cutoff, cutoff).Scan(&fresh)
	if fresh == 0 {
		test.Status, test.Value = grade(true), "stale"
		if tested == "" {
			test.Value = "none"
			if now.Sub(enabled) < backupTestMaxAge {
				test.Status = "warn"
			}
		}
		if !strict {
			test.Status = "info"
		}
	}
	if t, ok := parseTS(tested); ok {
		test.Count = int(now.Sub(t) / (24 * time.Hour))
	}
	return []postureCheck{missing, del, lock, over, test}
}
