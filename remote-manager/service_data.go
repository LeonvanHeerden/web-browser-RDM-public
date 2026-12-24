package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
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
	if s.copied == nil {
		s.copied = &[]string{}
	}
	moving := s.moving()
	if moving && s.old == nil {
		old, err := s.openOldPlace()
		if err != nil {
			return err
		}
		defer old.close()
		s.old = old
	}
	migrated := false
	var taken *takenDatabase
	defer func() { taken.remove() }()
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
			var err error
			if taken, err = takeServiceDatabase(s); err != nil {
				return err
			}
			if taken != nil {
				s.noteCopied(filepath.Base(s.SourceDBPath))
				migrated = true
			}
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
			case notAllowed(err) && s.old != nil && slices.Contains(s.old.named, abs):
				fmt.Fprintf(os.Stderr, "NOTE: ENCRYPTION_KEY_FILE stays at %s; the account of the service must be able to read it\n", abs)
				env["ENCRYPTION_KEY_FILE"] = abs
			case err != nil:
				return fmt.Errorf("copy ENCRYPTION_KEY_FILE %s: %w", p, err)
			default:
				env["ENCRYPTION_KEY_FILE"] = dst
				migrated = true
			}
		}
	}
	if taken != nil {
		if err := placeServiceDatabase(s, taken); err != nil {
			return err
		}
	}
	if migrated && len(*s.copied) > 0 {
		if err := writeMovedNote(s.old.data, s.DataDir); err != nil {
			return err
		}
	}
	return secureExistingServiceData(s, env)
}

// secureExistingServiceData restricts data files that were already in the service data
// directory (for example after a manual move or an earlier service install).
func secureExistingServiceData(s serviceSpec, env map[string]string) error {
	paths := []string{s.EnvFile}
	// The account of the service can write into its settings. When only they name a database
	// elsewhere, that must not get it the rights to any file.
	if pathWithinDir(s.DBPath, s.DataDir) || os.Getenv("DB_PATH") != "" {
		keysDir := filepath.Dir(serviceEncryptionKeyPath(s.DBPath))
		if fi, err := os.Lstat(keysDir); err == nil && !leaveLink(keysDir, fi) { // #nosec G703 -- keys directory in the service data directory
			if err := s.secureDir(keysDir); err != nil {
				return fmt.Errorf("secure %s: %v", keysDir, err)
			}
		}
		paths = append(paths, s.DBPath, s.DBPath+"-wal", s.DBPath+"-shm", serviceEncryptionKeyPath(s.DBPath), s.DBPath+".key", defaultWrappedKeyPath(s.DBPath))
	}
	if p := strings.TrimSpace(env["ENCRYPTION_KEY_FILE"]); p != "" && pathWithinDir(p, s.DataDir) {
		paths = append(paths, p)
	}
	if p := strings.TrimSpace(env["WRM_KEYSTORE_WRAPPED_FILE"]); p != "" && pathWithinDir(p, s.DataDir) {
		paths = append(paths, p)
	}
	for _, p := range paths {
		fi, err := os.Lstat(p) // #nosec G703 -- service data path from the service spec
		if err != nil || leaveLink(p, fi) || s.behindLink(p) {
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

// behindLink: a folder on the way from the data directory to path is a link, such as a folder with
// the keys on another disk.
func (s serviceSpec) behindLink(path string) bool {
	for p := filepath.Dir(path); pathWithinDir(p, s.DataDir); p = filepath.Dir(p) {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 { // #nosec G703 -- only looked at
			return true
		}
	}
	return false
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

// takenDatabase is a copy of the old SQLite database in a folder that nobody else can reach. It
// goes into the data directory when everything else is there.
type takenDatabase struct {
	dir, path string
}

func (t *takenDatabase) remove() {
	if t != nil {
		if err := os.RemoveAll(t.dir); err != nil { // #nosec G703 -- the folder of privateFolder
			fmt.Fprintf(os.Stderr, "WARNING: the copy of the database in %s could not be removed: %v\n", t.dir, err)
		}
	}
}

// superJournalMagic ends a rollback journal that names a file which SQLite removes afterwards.
var superJournalMagic = []byte{0xd9, 0xd5, 0x05, 0xf9, 0x20, 0xa1, 0x63, 0xd7}

// takeServiceDatabase copies the old SQLite database, nil when there is none. SQLite opens files
// by name and takes over what lies next to them, so it only gets to work on copies in a private
// folder. It refuses when another WRM (or anything else) uses the old database.
func takeServiceDatabase(s serviceSpec) (taken *takenDatabase, err error) {
	src, dst := s.SourceDBPath, s.DBPath
	base := filepath.Base(src)
	held, err := s.old.open(src)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(src); err == nil { // #nosec G703 -- only looked at
			return nil, fmt.Errorf("the old database %s is a link to a file that is not there; is its disk mounted?", src)
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("old database: %w", err)
	}
	defer held.Close()
	if _, err := os.Lstat(dst); err == nil { // #nosec G703 -- destination in the service data directory
		return nil, fmt.Errorf("the service data directory already contains a database at %s, perhaps the one with your data. To go on with it, run this with DB_PATH=%s; to put %s in its place, stop the service and move the file to a folder where you keep it, or choose another -data-dir", dst, dst, src)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("check the destination database %s: %v", dst, err)
	}
	logs := []string{"-wal", "-journal"} // SQLite keeps them next to the file itself
	if fi, err := s.old.data.Lstat(base); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		real, err := filepath.EvalSymlinks(src)
		if err != nil {
			return nil, fmt.Errorf("old database: %w", err)
		}
		for _, x := range logs {
			if fi, err := os.Stat(real + x); err == nil && fi.Size() > 0 { // #nosec G703 -- only looked at
				return nil, fmt.Errorf("%s has changes that are not in the database yet; start WRM in the old folder once, stop it and run -install-service again", real+x)
			}
		}
		logs = nil // what lies next to the link is from the time before it
	}
	running := func() error {
		if used, err := sqliteFileInUse(held); err != nil {
			return fmt.Errorf("check whether WRM is running on the old database %s: %w", src, err)
		} else if used {
			return fmt.Errorf("WRM is still running on the old database %s; stop WRM first, then run -install-service again", src)
		}
		return nil
	}
	if err := running(); err != nil {
		return nil, err
	}
	// A WRM that starts now waits for this lock.
	if lock, err := s.old.data.OpenFile(base+".lock", os.O_RDWR|openNoWait, 0); err == nil {
		defer lock.Close()
		if errors.Is(tryLockFile(lock), errFileLocked) {
			return nil, fmt.Errorf("WRM is still running on the old database %s; stop WRM first, then run -install-service again", src)
		}
	}
	dir, err := s.privateFolder()
	if err != nil {
		return nil, fmt.Errorf("make a private folder for the database: %w", err)
	}
	taken = &takenDatabase{dir, filepath.Join(dir, "new.db")}
	defer func() {
		if err != nil {
			taken.remove()
			taken = nil
		}
	}()
	was, err := held.Stat()
	if err != nil {
		return taken, err
	}
	raw := filepath.Join(dir, "old.db")
	if err := copyOpenFile(held, raw); err != nil {
		return taken, fmt.Errorf("copy the old database %s: %w", src, err)
	}
	for _, x := range logs {
		f, err := s.old.open(src + x)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return taken, fmt.Errorf("old database: %w", err)
		}
		err = copyOpenFile(f, raw+x)
		f.Close()
		if err != nil {
			return taken, fmt.Errorf("copy %s: %w", src+x, err)
		}
	}
	if j, err := os.ReadFile(raw + "-journal"); err == nil && len(j) > 512 && bytes.HasSuffix(j, superJournalMagic) { // #nosec G304 G703 -- copied above
		return taken, fmt.Errorf("%s-journal belongs to a change in more than one database; start WRM in the old folder once, stop it and run -install-service again", src)
	}
	if err := running(); err != nil {
		return taken, err
	}
	if is, err := held.Stat(); err != nil || is.Size() != was.Size() || !is.ModTime().Equal(was.ModTime()) {
		return taken, fmt.Errorf("the old database %s changed while it was copied; stop WRM first, then run -install-service again", src)
	}
	d, err := sql.Open("sqlite", raw+"?_pragma=busy_timeout(0)")
	if err != nil {
		return taken, err
	}
	_, err = d.Exec(`VACUUM INTO ?`, taken.path)
	if err = errors.Join(err, d.Close()); err != nil {
		return taken, fmt.Errorf("copy the old database %s: %w", src, err)
	}
	for _, x := range []string{"", "-wal", "-journal", "-shm"} { // room for the next copy
		if err := os.Remove(raw + x); err != nil && !os.IsNotExist(err) { // #nosec G703 -- copied above
			return taken, err
		}
	}
	return taken, nil
}

// removeLeftovers removes what an installer that was killed left of privateFolder.
func removeLeftovers(dir string) {
	entries, _ := os.ReadDir(dir) // #nosec G304 G703 -- the data directory, or a folder of root above it
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && fi.IsDir() && strings.HasPrefix(e.Name(), ".wrm-install-") && time.Since(fi.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(filepath.Join(dir, e.Name())) // #nosec G703 -- a folder of an earlier installer
		}
	}
}

func copyOpenFile(from *os.File, to string) error {
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 G703 -- in the folder of privateFolder
	if err != nil {
		return err
	}
	_, err = io.Copy(out, from)
	return errors.Join(err, out.Close())
}

// placeServiceDatabase notes in the copy which old files can be deleted and puts it into the data
// directory.
func placeServiceDatabase(s serviceSpec, taken *takenDatabase) error {
	if err := noteMovedData(s, taken.path); err != nil {
		return fmt.Errorf("note the old place of the data: %w", err)
	}
	in, err := os.Open(taken.path)
	if err != nil {
		return err
	}
	defer in.Close()
	f, name, err := s.folderOf(s.DBPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.replace(name, in, 0o600, runtime.GOOS == "windows"); err != nil {
		return fmt.Errorf("put the copied database to %s: %w", s.DBPath, err)
	}
	return nil
}

// migrateServiceKey copies the generated key next to the old database (or an earlier
// keys/wrm.key) into the new data directory.
func migrateServiceKey(s serviceSpec, moving bool) (bool, error) {
	if !moving {
		return false, nil
	}
	candidates := []string{s.SourceDBPath + ".key", filepath.Join(filepath.Dir(s.SourceDBPath), "keys", "wrm.key")}
	src := ""
	for _, c := range candidates {
		f, err := s.old.open(c)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("copy the encryption key: %w", err)
		}
		f.Close()
		src = c
		break
	}
	if src == "" {
		return false, nil
	}
	dst := serviceEncryptionKeyPath(s.DBPath)
	if _, err := os.Lstat(dst); err == nil { // #nosec G703 -- destination in the service data directory
		return false, fmt.Errorf("the service data directory already contains an encryption key at %s", dst)
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("check the destination encryption key %s: %v", dst, err)
	}
	if err := s.secureDir(filepath.Dir(dst)); err != nil {
		return false, fmt.Errorf("create the keys directory: %v", err)
	}
	if err := s.copyFile(src, dst); err != nil {
		return false, fmt.Errorf("copy the encryption key %s: %w", src, err)
	}
	for _, c := range candidates { // the other one is a different key, or the same once more
		if s.old.sameAs(c, dst) {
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
		if notAllowed(err) && s.old != nil && slices.Contains(s.old.named, src) {
			fmt.Fprintf(os.Stderr, "NOTE: WRM_KEYSTORE_WRAPPED_FILE stays at %s; the account of the service must be able to read it\n", src)
			env["WRM_KEYSTORE_WRAPPED_FILE"] = src
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("copy the wrapped encryption key %s: %w", src, err)
		}
		copied = true
	}
	if explicit != "" {
		env["WRM_KEYSTORE_WRAPPED_FILE"] = dst
	}
	return copied, nil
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

// writeMovedNote leaves a note in the old folder, for the people who used it.
func writeMovedNote(old oldFolder, newDir string) error {
	name := movedNoteName(newDir)
	body := fmt.Sprintf("WRM's service data was copied to:\n  %s\n\n"+
		"The database, the encryption key and the environment file in this folder are left in place\n"+
		"and are no longer used by the service. After you verify that the service works, back up and\n"+
		"remove the old database and key files from here.\n", newDir)
	if err := (&serviceFolder{old.Root, ""}).replace(name, strings.NewReader(body), 0o644, false); err != nil {
		return fmt.Errorf("write %s: %v", filepath.Join(old.dir, name), err)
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
