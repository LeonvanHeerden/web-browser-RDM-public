package main

// Restoring a protected backup (backup.go) from the command line:
//
//   wrm -restore FILE -age-identity FILE -data-dir DIR [-force]
//   wrm -restore-test FILE -age-identity FILE [-data-dir DIR]
//
// Both decrypt into a private temporary directory, compare the database with the manifest,
// run SQLite's integrity check and verify the audit log. Only then does -restore put the
// database in place. -restore-test deletes everything again and prints a JSON report, which an
// isolated host may post to Admin → Backups.
//
// The audit log's current hashes are keyed with the installation's encryption key. Without
// that key only the links between the entries, the older unkeyed hashes, the number of entries
// and the last hash can be compared; the report says so instead of claiming a full check.
//
// The key can come from the backup, from ENCRYPTION_KEY or ENCRYPTION_KEY_FILE, from the data
// directory (also a key that a rotation kept there), or from the key store: with WRM_KEYSTORE
// set, the wrapped key in the manifest is unwrapped and put in place.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"modernc.org/sqlite"
)

// Check results in a report.
const (
	checkOK         = "ok"
	checkFailed     = "failed"
	checkNotChecked = "not_checked"
)

// restoreReport is the JSON of -restore-test. Checks: decrypt, manifest, sha256, integrity,
// audit_links (every entry points to the one before), audit_head (row count and last hash
// match the manifest) and audit_entries (the content of every entry; needs the key).
type restoreReport struct {
	OK             bool              `json:"ok"`
	TestedAt       string            `json:"tested_at"`
	WRMVersion     string            `json:"wrm_version"` // of the program that ran the test
	File           string            `json:"file"`
	ManifestSHA256 string            `json:"manifest_sha256"`
	Backup         *backupManifest   `json:"backup,omitempty"`
	Checks         map[string]string `json:"checks"`
	EncryptionKey  string            `json:"encryption_key"` // bundled, environment, data_dir, keystore, not_available, mismatch
	KeyedEntries   int               `json:"keyed_audit_entries"`
	Note           string            `json:"note,omitempty"`
	Error          string            `json:"error,omitempty"`
	DurationMS     int64             `json:"duration_ms"`
}

// trim bounds a report that came over the network before it is stored.
func (r *restoreReport) trim() {
	r.File, r.Error, r.Note = truncateStr(r.File, 300), truncateStr(r.Error, 500), truncateStr(r.Note, 500)
	r.EncryptionKey, r.WRMVersion = truncateStr(r.EncryptionKey, 30), truncateStr(r.WRMVersion, 30)
	checks := map[string]string{}
	for _, k := range []string{"decrypt", "manifest", "sha256", "integrity", "audit_links", "audit_head", "audit_entries"} {
		if v := r.Checks[k]; v == checkOK || v == checkFailed || v == checkNotChecked {
			checks[k] = v
		}
	}
	r.Checks = checks
	if r.Backup != nil {
		r.Backup.WrappedKey = nil
	}
}

func readAgeIdentities(path string) ([]age.Identity, error) {
	if path == "" {
		return nil, errors.New("-age-identity FILE is required: the private key made by age-keygen")
	}
	f, err := os.Open(path) // #nosec G304 -- the operator's identity file from the command line
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ids, err := age.ParseIdentities(io.LimitReader(f, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%s holds no usable age private key (a key protected with a passphrase must be decrypted with age first)", path)
	}
	return ids, nil
}

// extracted is what unpackBackup found.
type extracted struct {
	Manifest     backupManifest
	ManifestRaw  []byte
	DBPath       string
	DBSHA256     string
	Key          []byte
	usedKey      []byte // the key of this backup, wherever it came from
	FailedCheck  string // the check during which unpacking stopped
	manifestSeen bool
}

// unpackBackup decrypts file into dir. It accepts exactly the three known names, so an
// archive can never write anywhere else.
func unpackBackup(file string, ids []age.Identity, dir string) (extracted, error) {
	x := extracted{FailedCheck: "decrypt"}
	f, err := os.Open(file) // #nosec G304 -- the backup file named by the operator
	if err != nil {
		return x, err
	}
	defer f.Close()
	plain, err := age.Decrypt(f, ids...)
	if err != nil {
		var no *age.NoIdentityMatchError
		if errors.As(err, &no) {
			return x, errNoIdentity(ids)
		}
		return x, fmt.Errorf("the file is not a readable age backup: %w", err)
	}
	gz, err := gzip.NewReader(plain)
	if err != nil {
		return x, damaged(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return x, damaged(err)
		}
		switch {
		case h.Typeflag != tar.TypeReg:
			return x, fmt.Errorf("unexpected entry %q in the backup", h.Name)
		case h.Name == backupManifestName && !x.manifestSeen:
			if x.ManifestRaw, err = io.ReadAll(io.LimitReader(tr, 1<<20)); err != nil {
				return x, damaged(err)
			}
			x.FailedCheck = "manifest"
			if err := json.Unmarshal(x.ManifestRaw, &x.Manifest); err != nil {
				return x, fmt.Errorf("the manifest is unreadable: %w", err)
			}
			if x.Manifest.Format != backupFormat {
				return x, fmt.Errorf("unknown backup format %q; use the WRM version that wrote it or a newer one", truncateStr(x.Manifest.Format, 40))
			}
			x.manifestSeen, x.FailedCheck = true, "decrypt"
		case h.Name == backupDBName && x.manifestSeen && x.DBPath == "":
			if h.Size != x.Manifest.DBBytes {
				x.FailedCheck = "sha256"
				return x, errors.New("the database in the backup does not have the size its manifest states")
			}
			p := filepath.Join(dir, backupDBName)
			out, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- fixed name in the private temporary directory
			if err != nil {
				return x, err
			}
			sum := sha256.New()
			_, err = io.Copy(io.MultiWriter(out, sum), tr) // #nosec G110 -- bounded by the tar entry's size, which equals the manifest's
			if serr := out.Sync(); err == nil {
				err = serr
			}
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return x, damaged(err)
			}
			x.DBPath, x.DBSHA256 = p, hex.EncodeToString(sum.Sum(nil))
		case h.Name == backupKeyName && x.manifestSeen && x.Key == nil:
			b, err := io.ReadAll(io.LimitReader(tr, 4096))
			if err != nil {
				return x, damaged(err)
			}
			x.Key = keyFromFileContent(b)
		default:
			return x, fmt.Errorf("unexpected entry %q in the backup", truncateStr(h.Name, 80))
		}
	}
	// Read to the very end: only then has age authenticated the last block, so a file that was
	// cut off is noticed.
	if _, err := io.Copy(io.Discard, gz); err != nil { // #nosec G110 -- discarded
		return x, damaged(err)
	}
	if n, err := io.Copy(io.Discard, plain); err != nil {
		return x, damaged(err)
	} else if n > 0 {
		return x, errors.New("unexpected data after the end of the backup")
	}
	if !x.manifestSeen || x.DBPath == "" {
		return x, errors.New("the backup has no manifest or no database")
	}
	x.FailedCheck = ""
	return x, nil
}

func damaged(err error) error {
	return fmt.Errorf("the backup is damaged or was changed: %w", err)
}

// restoreKeyCandidate is an encryption key the operator has at hand.
type restoreKeyCandidate struct {
	source, name string
	key          []byte
}

// operatorKeys reads ENCRYPTION_KEY or ENCRYPTION_KEY_FILE, or the key files already in the
// data directory. With a key store WRM ignores those, and so does the restore (keystoreKey).
func operatorKeys(dbPath string) ([]restoreKeyCandidate, error) {
	if keystoreEnabled() {
		return nil, nil
	}
	if v := os.Getenv("ENCRYPTION_KEY"); v != "" {
		return []restoreKeyCandidate{{"environment", "ENCRYPTION_KEY", legacyDeriveKey(v)}}, nil
	}
	if p := os.Getenv("ENCRYPTION_KEY_FILE"); p != "" {
		b, err := os.ReadFile(p) // #nosec G304 G703 -- operator-supplied ENCRYPTION_KEY_FILE
		if err != nil {
			return nil, fmt.Errorf("ENCRYPTION_KEY_FILE: %w", err)
		}
		return []restoreKeyCandidate{{"environment", "ENCRYPTION_KEY_FILE", keyFromFileContent(b)}}, nil
	}
	return dataDirKeys(dbPath)
}

// dataDirKeys reads the key files that a WRM with this database would use: a service looks
// first into keys, any other start first next to the database.
func dataDirKeys(dbPath string) (keys []restoreKeyCandidate, err error) {
	if dbPath == "" || keystoreEnabled() {
		return nil, nil
	}
	for _, p := range []string{serviceEncryptionKeyPath(dbPath), dbPath + ".key"} {
		b, err := os.ReadFile(p) // #nosec G304 -- key file in the data directory being restored
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		dec, err := decodeEncryptionKeyFile(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		keys = append(keys, restoreKeyCandidate{"data_dir", p, keyFromFileContent(dec)})
	}
	return keys, nil
}

// restoreKeyPath is where a restored key goes, and where the operator puts their own: the first
// place in which the WRM of this data directory looks.
func restoreKeyPath(dbPath string) string {
	p := serviceEncryptionKeyPath(dbPath)
	if fi, err := os.Stat(filepath.Dir(p)); err == nil && fi.IsDir() { // #nosec G703 -- data directory the operator named with -data-dir
		return p
	}
	return dbPath + ".key"
}

// markRestoredKey writes into the restored database which key it belongs to, so that WRM does not
// start with a missing or a foreign one. Without the key only its id is known.
func markRestoredKey(ctx context.Context, dbFile string, m *backupManifest, key []byte) error {
	d, err := sql.Open("sqlite", dbFile)
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	if ok, err := hasTable(ctx, d, "app_settings"); err != nil || !ok {
		return err
	}
	if check, err := readInternalSetting(ctx, d, keyCheckSetting); err != nil || check != "" {
		return err
	}
	switch {
	case len(key) > 0:
		return writeInternalSetting(ctx, d, keyCheckSetting, keyCheckValue(key))
	case m.WrappedKey != nil && len(m.WrappedKey.KeyCheck) == 32:
		return writeInternalSetting(ctx, d, keyCheckSetting, m.WrappedKey.KeyCheck)
	case m.KeyID != "":
		return writeInternalSetting(ctx, d, keyIDSetting, m.KeyID)
	}
	return nil
}

// keystoreKey unwraps the key of a backup with the configured key store: the wrapped key in
// the manifest, or for a backup without one the wrapped key file of this data directory.
func keystoreKey(m *backupManifest, dbPath string) (*restoreKeyCandidate, error) {
	c, err := keystoreFromEnv()
	if err != nil {
		return nil, err
	}
	w := m.WrappedKey
	if w == nil {
		if dbPath == "" && strings.TrimSpace(os.Getenv("WRM_KEYSTORE_WRAPPED_FILE")) == "" {
			return nil, nil
		}
		if w, err = readWrappedKey(restoreWrappedPath(dbPath)); os.IsNotExist(err) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	key, err := c.unwrap(w, keystoreAttempts)
	if err != nil {
		return nil, fmt.Errorf("the key store did not unwrap the encryption key of this backup: %w", err)
	}
	return &restoreKeyCandidate{"keystore", c.Provider + ", key " + c.Key, key}, nil
}

// restoreWrappedPath is where a WRM with this database looks for its wrapped key.
func restoreWrappedPath(dbPath string) string {
	if p := strings.TrimSpace(os.Getenv("WRM_KEYSTORE_WRAPPED_FILE")); p != "" {
		return p
	}
	return defaultWrappedKeyPath(dbPath)
}

// keptKeyWithID finds an earlier key that a rotation kept next to the key file: a backup from
// before the rotation needs it.
func keptKeyWithID(keyFile, id string) []byte {
	for _, f := range filesStartingWith(followLink(keyFile) + keyFileOldInfix) {
		if k, err := readPlainKey(f, true); err == nil && k != nil && encryptionKeyID(k.Key) == id {
			return k.Key
		}
	}
	return nil
}

// checkBackup unpacks and verifies a backup in dir. rep is filled in as far as it got. dbPath
// is the database being restored, "" for a test.
func checkBackup(ctx context.Context, file string, ids []age.Identity, dir string, keys []restoreKeyCandidate, dbPath string, rep *restoreReport) (extracted, error) {
	for _, k := range []string{"decrypt", "manifest", "sha256", "integrity", "audit_links", "audit_head", "audit_entries"} {
		rep.Checks[k] = checkNotChecked
	}
	fail := func(check string, err error) error {
		if check != "" {
			rep.Checks[check] = checkFailed
		}
		return err
	}
	unpack := func() (extracted, error) { return unpackBackup(file, ids, dir) }
	if isDir(file) {
		unpack = func() (extracted, error) { return unpackCopy(file, dir) }
	}
	x, err := unpack()
	if len(x.ManifestRaw) > 0 {
		rep.ManifestSHA256 = sha256Hex(string(x.ManifestRaw))
	}
	if x.manifestSeen {
		m := x.Manifest
		m.WrappedKey = nil // of no use in a report
		rep.Backup, rep.Checks["manifest"] = &m, checkOK
	}
	if err != nil {
		return x, fail(x.FailedCheck, err)
	}
	rep.Checks["decrypt"] = checkOK
	if x.DBSHA256 != x.Manifest.DBSHA256 {
		return x, fail("sha256", errors.New("the database does not match the SHA-256 in its manifest"))
	}
	rep.Checks["sha256"] = checkOK

	// The key: the one in the backup, or the operator's own. A key that belongs to another
	// installation must be found now, not after the disaster.
	key := x.Key
	rep.EncryptionKey = "not_available"
	var own *restoreKeyCandidate
	for i := range keys {
		if own == nil || encryptionKeyID(keys[i].key) == x.Manifest.KeyID {
			own = &keys[i]
		}
	}
	if len(key) > 0 {
		rep.EncryptionKey = "bundled"
		if encryptionKeyID(key) != x.Manifest.KeyID {
			rep.EncryptionKey = "mismatch"
			return x, errors.New("the encryption key inside the backup is not the one its secrets were encrypted with")
		}
	}
	if own == nil && keystoreEnabled() {
		own, err = keystoreKey(&x.Manifest, dbPath)
		if err != nil && len(key) == 0 { // a key in the backup is the way back when the key store is gone
			return x, err
		}
		if err != nil {
			rep.Note = err.Error() + ". The key in the backup was used instead."
		}
	}
	if own != nil && own.source == "data_dir" && encryptionKeyID(own.key) != x.Manifest.KeyID {
		for i := 0; i < len(keys) && len(key) == 0; i++ {
			if key = keptKeyWithID(keys[i].name, x.Manifest.KeyID); key != nil {
				x.Key, rep.EncryptionKey = key, own.source // -restore puts it in place of the present one
			}
		}
	}
	if own != nil {
		switch match := encryptionKeyID(own.key) == x.Manifest.KeyID; {
		case match && (len(key) == 0 || own.source == "keystore"):
			key, rep.EncryptionKey = own.key, own.source
		case !match && (own.source == "environment" || own.source == "keystore" && len(key) == 0):
			rep.EncryptionKey = "mismatch"
			return x, fmt.Errorf("the key in %s does not belong to this backup: the stored passwords and keys could not be decrypted with it. A backup from before a key rotation needs the key from before it (….old-<id>)", own.name)
		}
	}
	x.usedKey = key

	d, err := sql.Open("sqlite", x.DBPath)
	if err != nil {
		return x, fail("integrity", err)
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	var res string
	if err := d.QueryRow(`PRAGMA integrity_check(1)`).Scan(&res); err != nil {
		return x, fail("integrity", err)
	}
	if res != "ok" {
		return x, fail("integrity", fmt.Errorf("SQLite reports a damaged database: %s", truncateStr(res, 200)))
	}
	rep.Checks["integrity"] = checkOK

	head, err := auditHeadOf(d)
	if err != nil {
		return x, fail("audit_head", err)
	}
	if head != x.Manifest.Audit {
		return x, fail("audit_head", errors.New("the audit log does not end where the manifest says"))
	}
	rep.Checks["audit_head"] = checkOK
	// Links and unkeyed hashes first, so a failure is attributed to the right check.
	links := verifyAuditChainIn(ctx, d, nil)
	if !links.OK {
		return x, fail("audit_links", fmt.Errorf("the audit log is broken at entry %d: %s", links.BrokenAt, links.Reason))
	}
	rep.Checks["audit_links"], rep.KeyedEntries = checkOK, links.Keyed
	if len(key) == 0 {
		if links.Keyed == 0 {
			rep.Checks["audit_entries"] = checkOK // only unkeyed hashes, all checked above
		} else {
			how := "Set ENCRYPTION_KEY or ENCRYPTION_KEY_FILE to check it, and to prove that the key you keep belongs to this backup."
			if w := x.Manifest.WrappedKey; w != nil {
				how = fmt.Sprintf("It is wrapped by the key store %s, key %s: set the WRM_KEYSTORE variables to check it.", truncateStr(w.Provider, 40), truncateStr(w.Key, 250))
			}
			rep.Note = fmt.Sprintf("The content of %d audit entries was not checked, because the encryption key is not available here. %s", links.Keyed, how)
		}
		return x, d.Close()
	}
	if full := verifyAuditChainIn(ctx, d, key); !full.OK {
		return x, fail("audit_entries", fmt.Errorf("the audit log is broken at entry %d: %s", full.BrokenAt, full.Reason))
	}
	rep.Checks["audit_entries"] = checkOK
	return x, d.Close()
}

func newRestoreReport(file string) *restoreReport {
	return &restoreReport{TestedAt: nowRFC(), WRMVersion: AppVersion, File: filepath.Base(file), Checks: map[string]string{}, EncryptionKey: "not_available"}
}

// removeOnInterrupt deletes the plaintext work directory when the operator stops the command.
func removeOnInterrupt(dir string) (stop func()) {
	ch := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-ch:
			os.RemoveAll(dir)
			os.Exit(130)
		case <-done:
		}
	}()
	return func() { signal.Stop(ch); close(done) }
}

// runRestoreTestCLI checks a backup in a temporary directory and prints the report. The exit
// code is 0 only when every check that could be made passed.
func runRestoreTestCLI(file, identity, workDir string, stdout, stderr io.Writer) int {
	start := time.Now()
	rep := newRestoreReport(file)
	err := func() error {
		ids, err := restoreIdentities(file, identity)
		if err != nil {
			return err
		}
		own, err := operatorKeys("")
		if err != nil {
			return err
		}
		dir, err := newPrivateTempDir(workDir, ".wrm-restore-test-") // "" = the system's temporary directory
		if err != nil {
			return err
		}
		defer removeOnInterrupt(dir)()
		defer func() {
			if rerr := os.RemoveAll(dir); rerr != nil {
				fmt.Fprintf(stderr, "WARNING: delete %s yourself, it holds a readable copy of the database: %v\n", dir, rerr)
			}
		}()
		_, err = checkBackup(context.Background(), file, ids, dir, own, "", rep)
		return err
	}()
	rep.OK = err == nil
	if err != nil {
		rep.Error = err.Error()
	}
	rep.DurationMS = time.Since(start).Milliseconds()
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if !rep.OK {
		fmt.Fprintln(stderr, "restore test FAILED: "+rep.Error)
		return 1
	}
	fmt.Fprintln(stderr, backupOriginNote(rep.Backup, rep.ManifestSHA256))
	return 0
}

// backupOriginNote says what no check of the file can prove: that it is from the time it claims.
// Whoever took over WRM has the public age key, a copy of the database and the storage key, so
// they can make a backup with any date in it, and write it to a path of an earlier day.
func backupOriginNote(m *backupManifest, sum string) string {
	return fmt.Sprintf(`NOTE: these checks do not prove when the backup was made. It says %s itself. After an incident compare two things that the WRM
server could not change:
  - the time at which the storage wrote the object (LastModified, of the oldest version of this path) must fit that time;
  - the audit log in your SIEM must have a backup.run entry from then with manifest_sha256 %s.
See docs/DISASTER-RECOVERY.md, section 6.`, m.CreatedAt, sum)
}

// keyOwnerText: a key that is copied with sudo belongs to root, and the service cannot read it.
func keyOwnerText(dataDir string) string {
	uid, gid, ok := dirOwner(dataDir)
	if !ok {
		return ""
	}
	return fmt.Sprintf("\nIt must belong to the account WRM runs as. As root: install -m 600 -o %d -g %d YOUR-COPY %s", uid, gid, restoreKeyPath(restoreTargetDB(dataDir)))
}

// databaseInUse reports whether a WRM (or anything else) works with the database: a fresh
// server heartbeat, which also covers another host or container on shared storage, or an open
// connection. Leaving WAL mode needs the file exclusively, so it fails while any process
// has it open, even an idle one; when it succeeds it also folds the write-ahead log into the
// file, so the old copy that -force keeps is complete.
func databaseInUse(path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	d, err := sql.Open("sqlite", migrationDSN(path))
	if err != nil {
		return "", err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	classify := func(err error) (string, error) {
		var se *sqlite.Error
		if errors.As(err, &se) {
			switch se.Code() & 0xff {
			case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
				return "another process has it open", nil
			case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB: a damaged file is a reason to restore
				return "", nil
			}
		}
		return "", err
	}
	var mode string
	if err := d.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		return classify(err)
	}
	var at, host string
	var pid int
	switch err := d.QueryRow(`SELECT at, host, pid FROM server_heartbeat WHERE id=1`).Scan(&at, &host, &pid); {
	case err == nil:
		if ts, ok := parseTS(at); ok && time.Since(ts) < time.Minute && time.Since(ts) > -time.Minute {
			return fmt.Sprintf("WRM on %s, process %d, was active less than a minute ago", host, pid), nil
		}
	case errors.Is(err, sql.ErrNoRows) || strings.Contains(err.Error(), "no such table"):
	default:
		return classify(err)
	}
	if strings.EqualFold(mode, "wal") {
		if err := d.QueryRow(`PRAGMA journal_mode=DELETE`).Scan(&mode); err != nil {
			return classify(err)
		}
		if strings.EqualFold(mode, "wal") {
			return "another process has it open", nil
		}
		return "", nil
	}
	if _, err := d.Exec(`BEGIN EXCLUSIVE`); err != nil {
		return classify(err)
	}
	_, err = d.Exec(`ROLLBACK`)
	return "", err
}

// restoreTargetDB is the database file inside the data directory.
func restoreTargetDB(dataDir string) string {
	if p := os.Getenv("DB_PATH"); p != "" && !strings.ContainsAny(p, "?#") && sameCleanPath(filepath.Dir(p), dataDir) {
		return p
	}
	return filepath.Join(dataDir, backupDBName)
}

func runRestoreCLI(file, identity, dataDir string, force bool, stdout, stderr io.Writer) int {
	if err := restoreDatabase(file, identity, dataDir, force, stdout); err != nil {
		fmt.Fprintln(stderr, "restore failed: "+err.Error())
		fmt.Fprintln(stderr, "The existing data was not changed.")
		return 1
	}
	return 0
}

func restoreDatabase(file, identity, dataDir string, force bool, stdout io.Writer) error {
	if dataDir == "" {
		return errors.New("-data-dir DIR is required: the directory WRM keeps its database in")
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	ids, err := restoreIdentities(file, identity)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil { // #nosec G703 -- files of the data directory the operator named with -data-dir
		return err
	}
	target := restoreTargetDB(dataDir)
	exists := false
	if _, err := os.Lstat(target); err == nil {
		exists = true
	} else if !os.IsNotExist(err) {
		return err
	}
	if exists && !force {
		return fmt.Errorf("%s already exists; add -force to replace it (the old one is kept next to it)", target)
	}
	inUse := func() error {
		by, err := databaseInUse(target)
		if err != nil {
			return fmt.Errorf("cannot tell whether %s is in use: %w", target, err)
		}
		if by != "" {
			return fmt.Errorf("%s is in use (%s); stop WRM, wait a minute and try again", target, by)
		}
		return nil
	}
	if err := inUse(); err != nil {
		return err
	}
	own, err := operatorKeys(target)
	if err != nil {
		return err
	}
	keyFiles, err := dataDirKeys(target)
	if err != nil {
		return err
	}
	dir, err := newPrivateTempDir(dataDir, backupTempPrefix("restore", target))
	if err != nil {
		return err
	}
	stopWatching := removeOnInterrupt(dir)
	defer func() { stopWatching() }()
	defer os.RemoveAll(dir)

	rep := newRestoreReport(file)
	x, err := checkBackup(context.Background(), file, ids, dir, own, target, rep)
	if err != nil {
		return err
	}
	var foreign []string // key files here that do not belong to the backup: WRM would find them
	haveKey := false
	for _, k := range append(keyFiles, own...) {
		switch {
		case encryptionKeyID(k.key) == x.Manifest.KeyID:
			haveKey = true
		case k.source == "data_dir" && !slices.Contains(foreign, k.name):
			foreign = append(foreign, k.name)
		}
	}
	if len(foreign) > 0 && !force && rep.EncryptionKey != "data_dir" {
		return fmt.Errorf("the key file %s belongs to another installation, so the restored passwords and keys could not be decrypted with it; put the right key there, or add -force (the file is then kept with another name)", foreign[0])
	}
	if err := markRestoredKey(context.Background(), x.DBPath, &x.Manifest, x.usedKey); err != nil {
		return fmt.Errorf("mark the key of the restored database: %w", err)
	}

	// Everything is checked. Swap the files; the old ones stay with a suffix.
	if err := inUse(); err != nil { // WRM may have been started meanwhile
		return err
	}
	stopWatching() // from here an interrupt must not leave the directory without a database
	stopWatching = func() {}
	signal.Ignore(os.Interrupt, syscall.SIGTERM)
	defer signal.Reset(os.Interrupt, syscall.SIGTERM)
	stamp := ".before-restore-" + time.Now().UTC().Format("20060102T150405Z")
	for n, first := 2, stamp; len(filesStartingWith(target+stamp)) > 0; n++ { // never over what an earlier restore kept
		stamp = first + "-" + strconv.Itoa(n)
	}
	var undo []func()
	rollback := func(err error) error {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		return err
	}
	setAside := func(p string) error {
		if err := os.Rename(p, p+stamp); err != nil { // #nosec G703 -- files of the data directory the operator named with -data-dir
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		undo = append(undo, func() { os.Rename(p+stamp, p) }) // #nosec G703 -- files of the data directory the operator named with -data-dir
		return nil
	}
	// A write-ahead log of the old database must never be applied to the new one.
	for _, p := range []string{target, target + "-wal", target + "-shm", target + "-journal"} {
		if err := setAside(p); err != nil {
			return rollback(err)
		}
	}
	for _, p := range foreign {
		if err := setAside(p); err != nil {
			return rollback(err)
		}
	}
	matchOwner(x.DBPath, dataDir)
	keyPath, wrappedPath := "", ""
	switch w := x.Manifest.WrappedKey; {
	case len(x.Key) > 0 && rep.EncryptionKey != "keystore" && !haveKey:
		keyPath = restoreKeyPath(target)
		if err := setAside(keyPath); err != nil {
			return rollback(err)
		}
		data, err := encodeEncryptionKeyFile([]byte(hex.EncodeToString(x.Key)+"\n"), runtime.GOOS == "windows" && os.Getenv("ENCRYPTION_KEY_DPAPI") == "1")
		if err != nil {
			return rollback(err)
		}
		tmp := filepath.Join(dir, backupKeyName)
		if err := os.WriteFile(tmp, data, 0o600); err != nil { // #nosec G703 -- files of the data directory the operator named with -data-dir
			return rollback(err)
		}
		matchOwner(tmp, dataDir)
		if err := os.Rename(tmp, keyPath); err != nil { // #nosec G703 -- files of the data directory the operator named with -data-dir
			return rollback(err)
		}
		undo = append(undo, func() { os.Remove(keyPath) }) // #nosec G703 -- files of the data directory the operator named with -data-dir
	case w != nil:
		p := defaultWrappedKeyPath(target)
		if keystoreEnabled() {
			p = followLink(restoreWrappedPath(target))
		}
		wrappedPath = p
		if have, err := readWrappedKey(p); err == nil && *have == *w {
			break
		}
		data, err := json.MarshalIndent(w, "", "  ")
		if err != nil {
			return rollback(err)
		}
		if err := setAside(p); err != nil {
			return rollback(err)
		}
		if err := writeKeyFile(p, append(data, '\n'), x.DBPath); err != nil {
			return rollback(err)
		}
		undo = append(undo, func() { os.Remove(p) }) // #nosec G703 -- wrapped key file written above
	}
	if err := os.Rename(x.DBPath, target); err != nil { // #nosec G703 -- files of the data directory the operator named with -data-dir
		return rollback(err)
	}

	fmt.Fprintf(stdout, "Restored %s\n  backup made:  %s by WRM %s\n  manifest:     SHA-256 %s\n  database:     SHA-256 and SQLite integrity ok\n", target, x.Manifest.CreatedAt, x.Manifest.WRMVersion, rep.ManifestSHA256)
	if rep.Checks["audit_entries"] == checkOK {
		fmt.Fprintf(stdout, "  audit log:    complete, %d entries checked\n", x.Manifest.Audit.Rows)
	} else {
		fmt.Fprintf(stdout, "  audit log:    links, entry count and last hash ok; the content of %d entries was NOT checked (no encryption key)\n", rep.KeyedEntries)
	}
	if exists {
		fmt.Fprintf(stdout, "  old database: kept as %s; delete it when you no longer need it\n", target+stamp)
	}
	for _, p := range foreign {
		fmt.Fprintf(stdout, "  other key:    %s is not the key of this backup; kept as %s\n", p, filepath.Base(p)+stamp)
	}
	switch {
	case keyPath != "" && x.Manifest.WrappedKey != nil:
		fmt.Fprintf(stdout, "  key:          written to %s\n\nIMPORTANT: this installation used a key store, and the key is a plain file now. Start WRM without the WRM_KEYSTORE variables,\nor set them and run wrm -keystore-wrap first.\n", keyPath)
	case keyPath != "":
		fmt.Fprintf(stdout, "  key:          written to %s\n", keyPath)
	case rep.EncryptionKey == "keystore":
		fmt.Fprintf(stdout, "  key:          opened by the key store\n")
	case wrappedPath != "" && rep.EncryptionKey == "not_available":
		fmt.Fprintf(stdout, "  key:          wrapped, written to %s\n\nIMPORTANT: the key store %s (key %s) must unwrap it. Start WRM with the WRM_KEYSTORE variables of the old installation.\n", wrappedPath, x.Manifest.WrappedKey.Provider, x.Manifest.WrappedKey.Key)
	case rep.EncryptionKey == "environment":
		fmt.Fprintf(stdout, "  key:          the one in %s fits. WRM needs it at every start: where the service does not have this variable, put the key in\n                %s%s\n", own[0].name, restoreKeyPath(target), keyOwnerText(dataDir))
	case rep.EncryptionKey == "not_available":
		fmt.Fprintf(stdout, "\nIMPORTANT: the encryption key of this backup is not here, and WRM does not start without it. Put your copy of the key in\n  %s%s\nor set ENCRYPTION_KEY / ENCRYPTION_KEY_FILE.\n", restoreKeyPath(target), keyOwnerText(dataDir))
	}
	fmt.Fprintln(stdout, "\nStart WRM, sign in and check Admin → Security.")
	return nil
}
