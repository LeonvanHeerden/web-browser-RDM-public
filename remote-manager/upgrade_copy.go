package main

// A copy of the database and its encryption key before every upgrade (v14.59.0).
//
// Nobody has to remember it: the first start of another version copies the SQLite database
// before it touches a table, whatever way the program was replaced (self-update, a new file, a
// new container image). The copy is a folder <database>.copies/<time>_<from>_to_<to> with the
// database, the key and a manifest; wrm -restore FOLDER brings it back. The last three stay.
//
// The copies lie next to the database and hold no secret that is not in that folder already.
// A key that the operator keeps somewhere else on purpose (ENCRYPTION_KEY, ENCRYPTION_KEY_FILE
// outside the data directory, a key store) is therefore not copied. Against the loss of the
// computer only a copy outside of it helps: recovery_file.go.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	upgradeCopiesKept     = 3
	upgradeCopyUnfinished = ".unfinished"
	runVersionSetting     = "run_version"  // the version that last ran on this database
	upgradeCopySetting    = "upgrade_copy" // upgradeCopyInfo of the last upgrade
)

// upgradeCopyInfo is what administrators see about the last copy.
type upgradeCopyInfo struct {
	At      string `json:"at"`
	From    string `json:"from"` // "" for a version that did not note itself
	To      string `json:"to"`
	Dir     string `json:"dir,omitempty"`
	WithKey bool   `json:"with_key"`
	Size    int64  `json:"size"`
	Error   string `json:"error,omitempty"`
}

type upgradeCopy struct {
	info upgradeCopyInfo
	at   time.Time
	dir  string // the folder while it is not complete
}

var upgradeCopyRe = regexp.MustCompile(`^\d{8}T\d{6}Z_[0-9A-Za-z.+-]+_to_[0-9A-Za-z.+-]+$`)

func upgradeCopiesDir(dbFile string) string { return dbFile + ".copies" }

// copyBeforeUpgrade copies the database when another version ran on it last. The caller holds
// the database, and nothing has changed in it yet. nil: there is nothing to copy. An error does
// not stop the start: every change of the schema is additive, and a full disk must not lock
// people out of their servers.
func copyBeforeUpgrade(dbFile string) *upgradeCopy {
	if st, err := os.Stat(dbFile); err != nil || st.IsDir() || st.Size() == 0 {
		return nil
	}
	ctx := context.Background()
	d, err := sql.Open("sqlite", dbFile+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return nil // the start reports it
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	if ok, err := hasTable(ctx, d, "users"); err != nil || !ok {
		return nil
	}
	from, err := readInternalSetting(ctx, d, runVersionSetting)
	if err != nil || from == AppVersion {
		return nil
	}
	if _, ok := parseVersion(from); !ok {
		from = ""
	}
	c := &upgradeCopy{at: time.Now().UTC(), info: upgradeCopyInfo{From: from, To: AppVersion}}
	c.info.At = c.at.Format(time.RFC3339)
	log.Printf("%s runs on this database for the first time; copying the database first", AppVersion)
	if err := c.copyDatabase(ctx, d, dbFile); err != nil {
		c.failed(err)
	}
	return c
}

func (c *upgradeCopy) failed(err error) {
	if c.dir != "" {
		os.RemoveAll(c.dir)
		c.dir = ""
	}
	c.info.Dir, c.info.WithKey, c.info.Size, c.info.Error = "", false, 0, truncateStr(err.Error(), 400)
	log.Printf("WARNING: the copy before the upgrade could not be made: %v. WRM starts without it.", err)
}

func (c *upgradeCopy) copyDatabase(ctx context.Context, d *sql.DB, dbFile string) error {
	root := upgradeCopiesDir(dbFile)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	matchOwner(root, filepath.Dir(dbFile))
	if left, err := filepath.Glob(filepath.Join(root, "*"+upgradeCopyUnfinished)); err == nil {
		for _, p := range left {
			os.RemoveAll(p)
		}
	}
	from := c.info.From
	if from == "" {
		from = "older"
	}
	c.dir = filepath.Join(root, c.at.Format("20060102T150405Z")+"_"+from+"_to_"+c.info.To+upgradeCopyUnfinished)
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		c.dir = ""
		return err
	}
	matchOwner(c.dir, filepath.Dir(dbFile))
	file := filepath.Join(c.dir, backupDBName)
	if _, err := d.ExecContext(ctx, `VACUUM INTO ?`, file); err != nil {
		return fmt.Errorf("copy the database: %w", err)
	}
	matchOwner(file, filepath.Dir(dbFile))
	return os.Chmod(file, 0o600)
}

// finishUpgradeCopy adds the key and the manifest once the key is loaded, and notes the version
// that runs now. With an error the version is not noted, so the next start tries again.
func finishUpgradeCopy(c *upgradeCopy) {
	if c == nil {
		if !dbPostgres {
			if err := writeInternalSetting(context.Background(), db, runVersionSetting, AppVersion); err != nil {
				logLine("note the running version: %v", err)
			}
		}
		return
	}
	if c.info.Error == "" {
		if err := c.complete(); err != nil {
			c.failed(err)
		}
	}
	b, err := json.Marshal(c.info)
	if err == nil {
		err = writeInternalSetting(context.Background(), db, upgradeCopySetting, string(b))
	}
	if err == nil && c.info.Error == "" {
		err = writeInternalSetting(context.Background(), db, runVersionSetting, AppVersion)
	}
	if err != nil {
		logLine("note the copy before the upgrade: %v", err)
	}
	action, det := "system.upgrade_copy", map[string]interface{}{"from": c.info.From, "to": c.info.To, "folder": c.info.Dir, "size": c.info.Size}
	if c.info.Error != "" {
		action, det["error"] = "system.upgrade_copy_failed", c.info.Error
	} else {
		log.Printf("Copy before the upgrade: %s", c.info.Dir)
	}
	auditLogAs(nil, 0, "system", action, c.info.To, det)
}

func (c *upgradeCopy) complete() error {
	dataDir := filepath.Dir(backupDBFile())
	if k := currentDataKey; k != nil && k.Kind == keyKindFile && pathWithinDir(k.Path, dataDir) {
		// As it is on the disk: a key protected with DPAPI stays protected.
		raw, err := os.ReadFile(k.Path) // #nosec G304 -- WRM's own key file in its data directory
		if err != nil {
			return err
		}
		p := filepath.Join(c.dir, backupKeyName)
		if err := os.WriteFile(p, raw, 0o600); err != nil { // #nosec G703 -- the private folder of this copy, next to the database
			return err
		}
		matchOwner(p, dataDir)
		c.info.WithKey = true
	}
	file := filepath.Join(c.dir, backupDBName)
	m, err := describeSnapshot(file, "upgrade", c.at, c.info.WithKey)
	if err != nil {
		return err
	}
	if m.WRMVersion = c.info.From; m.WRMVersion == "" {
		m.WRMVersion = "an older version"
	}
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	p := filepath.Join(c.dir, backupManifestName)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	matchOwner(p, dataDir)
	done := strings.TrimSuffix(c.dir, upgradeCopyUnfinished)
	if err := renameRetry(runtime.GOOS, c.dir, done); err != nil {
		return err
	}
	c.dir, c.info.Dir, c.info.Size = done, done, m.DBBytes
	pruneUpgradeCopies(filepath.Dir(done))
	return nil
}

// pruneUpgradeCopies keeps the newest copies. Only folders with a name of ours are deleted.
func pruneUpgradeCopies(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && upgradeCopyRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names) // they begin with the time
	for i := 0; i < len(names)-upgradeCopiesKept; i++ {
		if err := os.RemoveAll(filepath.Join(root, names[i])); err != nil { // #nosec G703 -- a name that WRM gave (upgradeCopyRe) in its own folder
			logLine("an old copy could not be deleted: %v", err)
		}
	}
}

func lastUpgradeCopy() (upgradeCopyInfo, error) {
	var info upgradeCopyInfo
	v, err := readInternalSetting(context.Background(), db, upgradeCopySetting)
	if err != nil || v == "" {
		return info, err
	}
	return info, json.Unmarshal([]byte(v), &info)
}

// unpackCopy reads a folder made by copyBeforeUpgrade like an unpacked backup: the original is
// never opened as a database, because that could change it.
func unpackCopy(folder, dir string) (extracted, error) {
	x := extracted{FailedCheck: "manifest"}
	raw, err := os.ReadFile(filepath.Join(folder, backupManifestName)) // #nosec G304 -- the copy named by the operator
	if err != nil {
		return x, fmt.Errorf("%s is not a complete copy made by WRM: %w", folder, err)
	}
	x.ManifestRaw = raw
	if err := json.Unmarshal(raw, &x.Manifest); err != nil {
		return x, fmt.Errorf("the manifest is unreadable: %w", err)
	}
	if x.Manifest.Format != backupFormat {
		return x, fmt.Errorf("unknown backup format %q; use the WRM version that wrote it or a newer one", truncateStr(x.Manifest.Format, 40))
	}
	x.manifestSeen, x.FailedCheck = true, "decrypt"
	dst := filepath.Join(dir, backupDBName)
	if err := copyDataFile(filepath.Join(folder, backupDBName), dst); err != nil {
		return x, err
	}
	if x.DBSHA256, _, err = hashFile(dst); err != nil {
		return x, err
	}
	x.DBPath = dst
	key, err := os.ReadFile(filepath.Join(folder, backupKeyName)) // #nosec G304 -- the copy named by the operator
	if err == nil {
		if key, err = decodeEncryptionKeyFile(key); err != nil {
			return x, fmt.Errorf("the key in the copy can only be read on the computer that made it: %w", err)
		}
		x.Key = keyFromFileContent(key)
	} else if !errors.Is(err, os.ErrNotExist) {
		return x, err
	}
	x.FailedCheck = ""
	return x, nil
}

// copyDataFile copies one file to a new one that only this account can read, and syncs it.
func copyDataFile(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 G703 -- data files of this installation, named by the operator or found next to the database
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 G703 -- a new file in a private directory of WRM
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if serr := out.Sync(); err == nil {
		err = serr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
