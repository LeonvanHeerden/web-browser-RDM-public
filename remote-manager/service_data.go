package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ─── SERVICE DATA DIRECTORY (security plan P1) ──────
//
// A system service keeps its database, encryption key, environment file and logs in a
// private data directory, not in the folder WRM happened to be started from:
//   Windows: %ProgramData%\WRM
//   macOS:   /Library/Application Support/WRM
//   Linux, BSD: /var/lib/wrm
// A user service (macOS LaunchAgent) keeps the interactive layout next to the database.
// The directory is 0700 and its files 0600 (on Windows a protected DACL with SYSTEM and
// BUILTIN\Administrators only, see service_data_windows.go). -install-service copies the
// database (VACUUM INTO a temporary file, then rename), the key file and ENCRYPTION_KEY_FILE
// into the data directory and writes the environment file there; the old files stay and get
// a MOVED-TO-<dir>.txt note. A WRM still running on the old database makes the copy refuse.

// defaultServiceDataDir is the data directory of a system service for one OS.
func defaultServiceDataDir(goos string, getenv func(string) string) string {
	switch goos {
	case "windows":
		pd := strings.TrimRight(strings.TrimSpace(getenv("ProgramData")), `\/`)
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return pd + `\WRM`
	case "darwin":
		return "/Library/Application Support/WRM"
	default:
		return "/var/lib/wrm"
	}
}

func systemServiceDataDir() string {
	return defaultServiceDataDir(runtime.GOOS, os.Getenv)
}

func sameCleanPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func pathWithinDir(path, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != ".." && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// serviceEncryptionKeyPath is where a system service writes a newly generated key.
func serviceEncryptionKeyPath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "keys", "wrm.key")
}

// generatedKeyPaths returns where a generated key lives and the older path next to the
// database, which is still read when present.
func generatedKeyPaths(dbPath string, systemService bool) (primary, legacy string) {
	legacy = dbPath + ".key"
	if systemService {
		return serviceEncryptionKeyPath(dbPath), legacy
	}
	return legacy, legacy
}

// prepareServiceData creates the private data directory, copies the database and keys of
// an earlier interactive start into it, and updates the environment for the new paths.
func prepareServiceData(s serviceSpec, env map[string]string) error {
	if err := secureServiceDir(s.DataDir, s.User); err != nil {
		return fmt.Errorf("create the service data directory %s: %v", s.DataDir, err)
	}
	moving := s.moving()
	migrated := false
	keystore := strings.TrimSpace(env["WRM_KEYSTORE"]) != ""
	if keystore { // before the database is copied: a missing wrapped key stops the installation
		copied, err := migrateServiceWrappedKey(s, env, moving)
		if err != nil {
			return err
		}
		migrated = copied
	}
	if moving {
		if strings.TrimSpace(env["DB_URL"]) == "" { // with PostgreSQL a SQLite file there is an old one
			copied, err := migrateServiceDatabase(s)
			if err != nil {
				return err
			}
			if copied {
				s.noteCopied(filepath.Base(s.SourceDBPath))
			}
			migrated = migrated || copied
		}
		if !keystore { // a leftover plain key is not copied into the new directory
			keyCopied, err := migrateServiceKey(s, moving)
			if err != nil {
				return err
			}
			migrated = migrated || keyCopied
		}
		if err := copyServiceSiblings(s, env); err != nil {
			return err
		}
	}
	if p := strings.TrimSpace(env["ENCRYPTION_KEY_FILE"]); p != "" && !keystore && (moving || s.Scope != "user") {
		abs, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("ENCRYPTION_KEY_FILE %s: %v", p, err)
		}
		// The account of the service can write into its settings, so a file that they name is not
		// copied with the rights of root. It stays where it is.
		if !pathWithinDir(abs, s.DataDir) && s.installed["ENCRYPTION_KEY_FILE"] != p {
			dst := filepath.Join(s.DataDir, filepath.Base(abs))
			if sameCleanPath(dst, s.DBPath) || sameCleanPath(dst, s.EnvFile) || sameCleanPath(dst, filepath.Dir(serviceEncryptionKeyPath(s.DBPath))) {
				return fmt.Errorf("ENCRYPTION_KEY_FILE %s has the same name as another file in the service data directory %s", p, s.DataDir)
			}
			err := error(nil)
			if !sameFileContent(abs, dst) { // the same: from an earlier installation
				err = s.copyFile(abs, dst)
			}
			switch {
			case errors.Is(err, errOtherAccount) && slices.Contains(s.oldNamed, abs):
				fmt.Fprintf(os.Stderr, "NOTE: ENCRYPTION_KEY_FILE stays at %s; the account of the service must be able to read it\n", abs)
				env["ENCRYPTION_KEY_FILE"] = abs
			case err != nil:
				return fmt.Errorf("copy ENCRYPTION_KEY_FILE %s: %v", p, err)
			default:
				env["ENCRYPTION_KEY_FILE"] = dst
				migrated = true
			}
		}
	}
	if migrated && moving {
		if err := writeMovedNote(filepath.Dir(s.SourceDBPath), s.DataDir); err != nil {
			return err
		}
	}
	return secureExistingServiceData(s, env)
}

// secureExistingServiceData restricts data files that were already in the service data
// directory (for example after a manual move or an earlier service install).
func secureExistingServiceData(s serviceSpec, env map[string]string) error {
	keysDir := filepath.Dir(serviceEncryptionKeyPath(s.DBPath))
	if fi, err := os.Lstat(keysDir); err == nil && !leaveLink(keysDir, fi) { // #nosec G703 -- keys directory in the service data directory
		if err := s.secureDir(keysDir); err != nil {
			return fmt.Errorf("secure %s: %v", keysDir, err)
		}
	}
	paths := []string{s.DBPath, s.DBPath + "-wal", s.DBPath + "-shm", serviceEncryptionKeyPath(s.DBPath), s.DBPath + ".key", s.EnvFile}
	if p := strings.TrimSpace(env["ENCRYPTION_KEY_FILE"]); p != "" && pathWithinDir(p, s.DataDir) {
		paths = append(paths, p)
	}
	if p := strings.TrimSpace(env["WRM_KEYSTORE_WRAPPED_FILE"]); p != "" && pathWithinDir(p, s.DataDir) {
		paths = append(paths, p)
	}
	paths = append(paths, defaultWrappedKeyPath(s.DBPath))
	for _, p := range paths {
		fi, err := os.Lstat(p) // #nosec G703 -- service data path from the service spec
		if err != nil || leaveLink(p, fi) {
			continue
		}
		if err := s.secureFile(p); err != nil {
			return fmt.Errorf("secure %s: %v", p, err)
		}
	}
	return nil
}

// leaveLink: an administrator may keep a file elsewhere, for example the database on another disk.
// The installer does not change the rights of what a link leads to.
func leaveLink(path string, fi os.FileInfo) bool {
	if fi.Mode()&os.ModeSymlink == 0 {
		return false
	}
	fmt.Fprintf(os.Stderr, "NOTE: %s is a link; the rights of what it leads to stay as they are\n", path)
	return true
}

func migrationDSN(path string) string {
	if strings.Contains(path, "#") {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "_pragma=busy_timeout(0)"
}

// migrateServiceDatabase copies the old SQLite database into the data directory with
// VACUUM INTO a temporary file and a rename. It refuses when another WRM (or anything
// else) holds a write lock on the old database.
func migrateServiceDatabase(s serviceSpec) (bool, error) {
	src, dst := s.SourceDBPath, s.DBPath
	if _, err := os.Stat(src); err != nil { // #nosec G703 -- old database path from the service spec
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("old database %s: %v", src, err)
	}
	if _, err := os.Stat(dst); err == nil { // #nosec G703 -- destination in the service data directory
		return false, fmt.Errorf("the service data directory already contains a database at %s, perhaps the one with your data. To go on with it, run this with DB_PATH=%s; to put %s in its place, stop the service and move the file to a folder where you keep it, or choose another -data-dir", dst, dst, src)
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("check the destination database %s: %v", dst, err)
	}
	held, err := s.openOld(src) // closed after SQLite, whose locks it would take away
	if err != nil {
		return false, fmt.Errorf("old database: %v", err)
	}
	defer held.Close()
	d, err := sql.Open("sqlite", migrationDSN(src))
	if err != nil {
		return false, fmt.Errorf("open the old database %s: %v", src, err)
	}
	defer d.Close()
	if _, err := d.Exec(`BEGIN IMMEDIATE`); err != nil {
		return false, fmt.Errorf("WRM is still running on the old database %s (%v); stop WRM first, then run -install-service again", src, err)
	}
	d.Exec(`ROLLBACK`)
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*") // #nosec G703 -- temporary file in the service data directory
	if err != nil {
		return false, fmt.Errorf("create a temporary database file in %s: %v", filepath.Dir(dst), err)
	}
	tmp := f.Name()
	f.Close()
	os.Remove(tmp)       // #nosec G703 -- temporary file created above
	defer os.Remove(tmp) // #nosec G703 -- temporary file created above
	if _, err := d.Exec(`VACUUM INTO ?`, tmp); err != nil {
		return false, fmt.Errorf("copy the old database %s into %s: %v", src, dst, err)
	}
	if err := d.Close(); err != nil {
		return false, fmt.Errorf("close the old database %s: %v", src, err)
	}
	if is, err := held.Stat(); err != nil {
		return false, err
	} else if now, err := os.Stat(src); err != nil || !os.SameFile(is, now) { // #nosec G703 -- only looked at
		return false, fmt.Errorf("the old database %s was replaced just now", src)
	}
	if err := s.secureFile(tmp); err != nil {
		return false, fmt.Errorf("secure the copied database: %v", err)
	}
	if err := os.Rename(tmp, dst); err != nil { // #nosec G703 -- target database in the service data directory
		return false, fmt.Errorf("move the copied database to %s: %v", dst, err)
	}
	return true, nil
}

// migrateServiceKey copies the generated key next to the old database (or an earlier
// keys/wrm.key) into the new data directory.
func migrateServiceKey(s serviceSpec, moving bool) (bool, error) {
	if !moving {
		return false, nil
	}
	oldDir := filepath.Dir(s.SourceDBPath)
	candidates := []string{s.SourceDBPath + ".key", filepath.Join(oldDir, "keys", "wrm.key")}
	src := ""
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() { // #nosec G703 -- old key candidates in the old data directory
			src = c
			break
		}
	}
	if src == "" {
		return false, nil
	}
	dst := serviceEncryptionKeyPath(s.DBPath)
	if _, err := os.Stat(dst); err == nil { // #nosec G703 -- destination in the service data directory
		return false, fmt.Errorf("the service data directory already contains an encryption key at %s", dst)
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("check the destination encryption key %s: %v", dst, err)
	}
	if err := s.secureDir(filepath.Dir(dst)); err != nil {
		return false, fmt.Errorf("create the keys directory: %v", err)
	}
	if err := s.copyFile(src, dst); err != nil {
		return false, fmt.Errorf("copy the encryption key %s: %v", src, err)
	}
	for _, c := range candidates { // the other one is a different key, or the same once more
		if sameFileContent(c, dst) {
			s.noteCopiedPath(c)
		}
	}
	return true, nil
}

// migrateServiceWrappedKey copies the wrapped key file (keystore.go) into the data directory,
// where the service can also replace it. The files with the key store login stay where they
// are: an agent may renew them there.
func migrateServiceWrappedKey(s serviceSpec, env map[string]string, moving bool) (bool, error) {
	explicit := strings.TrimSpace(env["WRM_KEYSTORE_WRAPPED_FILE"])
	src := explicit
	if src == "" {
		src = defaultWrappedKeyPath(s.DBPath)
		if moving {
			src = defaultWrappedKeyPath(s.SourceDBPath)
		}
	}
	src, err := filepath.Abs(src)
	if err != nil {
		return false, fmt.Errorf("WRM_KEYSTORE_WRAPPED_FILE: %v", err)
	}
	dst := src
	if !pathWithinDir(src, s.DataDir) && (moving || s.Scope != "user") && (explicit == "" || s.installed["WRM_KEYSTORE_WRAPPED_FILE"] != explicit) {
		dst = filepath.Join(s.DataDir, filepath.Base(src))
	}
	_, srcErr := os.Stat(src) // #nosec G703 -- wrapped key file from the service environment
	_, dstErr := os.Stat(dst) // #nosec G703 -- destination in the service data directory
	if srcErr != nil && dstErr != nil {
		return false, fmt.Errorf("WRM_KEYSTORE is set, but there is no wrapped key at %s; run wrm -keystore-wrap first", src)
	}
	copied := false
	if srcErr == nil && !sameCleanPath(src, dst) && !sameFileContent(src, dst) { // the same: an earlier, unfinished installation
		err := s.copyFile(src, dst)
		if errors.Is(err, errOtherAccount) && slices.Contains(s.oldNamed, src) {
			fmt.Fprintf(os.Stderr, "NOTE: WRM_KEYSTORE_WRAPPED_FILE stays at %s; the account of the service must be able to read it\n", src)
			env["WRM_KEYSTORE_WRAPPED_FILE"] = src
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("copy the wrapped encryption key %s: %v", src, err)
		}
		copied = true
	}
	if explicit != "" {
		env["WRM_KEYSTORE_WRAPPED_FILE"] = dst
	}
	return copied, nil
}

func sameFileContent(a, b string) bool {
	x, errX := os.ReadFile(a) // #nosec G304 G703 -- data files of the service
	y, errY := os.ReadFile(b) // #nosec G304 G703 -- data files of the service
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

func movedNoteName(newDir string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '_'
	}, newDir)
	safe = strings.Trim(safe, "_")
	if safe == "" {
		safe = "data"
	}
	return "MOVED-TO-" + safe + ".txt"
}

func writeMovedNote(oldDir, newDir string) error {
	p := filepath.Join(oldDir, movedNoteName(newDir))
	body := fmt.Sprintf("WRM's service data was copied to:\n  %s\n\n"+
		"The database, the encryption key and the environment file in this folder are left in place\n"+
		"and are no longer used by the service. After you verify that the service works, back up and\n"+
		"remove the old database and key files from here.\n", newDir)
	if err := (serviceSpec{}).writeFileMode(p, []byte(body), 0o644); err != nil { // for the people who used this folder
		return fmt.Errorf("write %s: %v", p, err)
	}
	return nil
}

// systemServiceActive is a variable so tests can exercise the service checks.
var systemServiceActive = runningAsSystemService

// serviceDataPaths lists the data directory and the files whose permissions a system
// service checks at startup and on the security posture page.
func serviceDataPaths() []string {
	dbPath := resolveDBPath()
	paths := []string{filepath.Dir(dbPath), dbPath}
	paths = append(paths, serviceEncryptionKeyPaths(dbPath, systemServiceActive())...)
	if p := strings.TrimSpace(os.Getenv("ENCRYPTION_KEY_FILE")); p != "" {
		paths = append(paths, p)
	}
	if p := wrappedKeyPath(); keystoreEnabled() && pathWithinDir(p, filepath.Dir(dbPath)) {
		paths = append(paths, p)
	}
	paths = append(paths, serviceEnvFilePath())
	return paths
}

func serviceEncryptionKeyPaths(dbPath string, systemService bool) []string {
	primary, legacy := generatedKeyPaths(dbPath, systemService)
	if sameCleanPath(primary, legacy) {
		return []string{primary}
	}
	return []string{primary, legacy}
}

// serviceDataPermissionIssue returns a description of data files that other accounts can
// read or change, or "" when a non-service process or a private data directory is checked.
func serviceDataPermissionIssue() string {
	if !systemServiceActive() {
		return ""
	}
	return dataPermissionIssue(serviceDataPaths())
}

func dataPermissionIssue(paths []string) string {
	issue, _ := dataPermissionIssues(paths)
	return issue
}

// enforceServiceDataPermissions logs insecure service data permissions at startup, records
// them in the audit log and refuses to start on Business and Enterprise. Home continues with
// the warning so an existing installation is never locked out before it is reinstalled.
func enforceServiceDataPermissions() {
	if !systemServiceActive() {
		return
	}
	issue, stops := dataPermissionIssues(serviceDataPaths())
	if issue == "" {
		return
	}
	log.Printf("WARNING: service data can be read or changed by other accounts: %s", issue)
	auditLogAs(nil, 0, "system", "system.insecure_service_data", "", map[string]interface{}{"detail": issue})
	if !stops { // Windows: read rights or the owner; Admin panel -> Security says it too
		return
	}
	if levelIndex(securityLevel()) > 0 {
		log.Fatalf("Refusing to start at security level %s: service data is accessible to other accounts (%s). Run -install-service again to move the data into the private service data directory or restrict its permissions, then start again.", securityLevel(), issue)
	}
	log.Printf("WARNING: continuing at the home security level; move the service data with -install-service (or restrict its permissions) before raising the level.")
}
