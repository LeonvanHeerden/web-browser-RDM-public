package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Doctor (v14.25.0): read-only diagnostics for a WRM installation. It never starts the
// server, never returns secret values and gives one clear next step for every problem.

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | warn | fail
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

func runDoctor(w io.Writer, asJSON bool) int {
	checks := collectDoctorChecks()
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.Encode(map[string]interface{}{"version": AppVersion, "checks": checks, "ok": doctorOK(checks)})
	} else {
		fmt.Fprintf(w, "WRM PRO %s doctor (%s/%s)\n\n", AppVersion, runtime.GOOS, runtime.GOARCH)
		for _, c := range checks {
			mark := map[string]string{"ok": "OK  ", "warn": "WARN", "fail": "FAIL"}[c.Status]
			fmt.Fprintf(w, "[%s] %s: %s\n", mark, c.Name, c.Detail)
			if c.Fix != "" && c.Status != "ok" {
				fmt.Fprintf(w, "       fix: %s\n", c.Fix)
			}
		}
	}
	if !doctorOK(checks) {
		return 1
	}
	return 0
}

func doctorOK(checks []doctorCheck) bool {
	for _, c := range checks {
		if c.Status == "fail" {
			return false
		}
	}
	return true
}

func check(name, status, detail, fix string) doctorCheck {
	return doctorCheck{Name: name, Status: status, Detail: detail, Fix: fix}
}

func collectDoctorChecks() []doctorCheck { return collectDoctorChecksFor(false) }

// collectAdminDoctorChecks is the same check list for the Admin panel Diagnostics tab.
// The web server check is trivially ok there (the page is answered by the running server).
func collectAdminDoctorChecks() []doctorCheck { return collectDoctorChecksFor(true) }

func collectDoctorChecksFor(inServer bool) []doctorCheck {
	var out []doctorCheck
	out = append(out, check("version", "ok", AppVersion+" ("+runtime.GOOS+"/"+runtime.GOARCH+")", ""))

	dbPath := resolveDBPath()
	dir := filepath.Dir(dbPath)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		out = append(out, check("data directory", "fail", dir+" does not exist or is not a directory", "Create the directory or set DB_PATH to a writable location"))
	} else if err := doctorWritable(dir); err != nil {
		out = append(out, check("data directory", "fail", "not writable: "+err.Error(), "Give the WRM service account write access to "+dir))
	} else {
		out = append(out, check("data directory", "ok", dir+" is writable", ""))
	}

	dbExists := false
	var roDB *sql.DB
	if databaseURL() != "" {
		var c doctorCheck
		if c, roDB = doctorPostgres(); roDB != nil {
			dbExists = true
			defer roDB.Close()
		}
		out = append(out, c)
	} else if st, err := os.Stat(dbPath); err != nil {
		out = append(out, check("database", "warn", dbPath+" has not been created yet", "Start WRM once; the database is created on first start"))
	} else {
		dbExists = true
		if st.IsDir() {
			out = append(out, check("database", "fail", dbPath+" is a directory", "Set DB_PATH to a file path"))
		} else {
			out = append(out, doctorDatabaseCheck(dbPath))
			if d, err := doctorOpenDB(dbPath); err == nil {
				roDB = d
				defer roDB.Close()
			}
		}
	}

	keyCheck := ""
	if roDB != nil {
		keyCheck, _ = readInternalSetting(context.Background(), roDB, keyCheckSetting)
	}
	out = append(out, doctorEncryptionKey(dbPath, dbExists, keyCheck))
	if c := doctorNodes(roDB); c != nil {
		out = append(out, *c)
	}
	if inServer {
		out = append(out, check("web server", "ok", "serving this page", ""))
	} else {
		out = append(out, doctorServerCheck())
	}
	out = append(out, doctorTLSCheck())
	out = append(out, doctorGuacdCheck(roDB))
	return out
}

func doctorWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".wrm-doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name) // #nosec G703 -- temporary file created by os.CreateTemp in the operator-supplied data directory
}

func doctorOpenDB(path string) (*sql.DB, error) {
	dsn := path
	if !strings.Contains(path, "?") {
		dsn += "?mode=ro&_pragma=busy_timeout(2000)"
	} else {
		dsn += "&mode=ro&_pragma=busy_timeout(2000)"
	}
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := d.Ping(); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func doctorDatabaseCheck(path string) doctorCheck {
	f, err := os.Open(path) // #nosec G304 G703 -- operator-supplied DB_PATH from the local CLI configuration
	if err != nil {
		return check("database", "fail", "cannot open "+path+": "+err.Error(), "Check file permissions")
	}
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	f.Close()
	if n < 16 || string(head) != "SQLite format 3\x00" {
		return check("database", "fail", path+" is not a SQLite database", "Restore the database from a backup; do not start WRM on this file")
	}
	d, err := doctorOpenDB(path)
	if err != nil {
		return check("database", "warn", path+" exists but could not be opened read-only: "+err.Error(), "Check file permissions or run doctor as the WRM service account")
	}
	defer d.Close()
	var res string
	if err := d.QueryRow(`PRAGMA quick_check`).Scan(&res); err != nil {
		return check("database", "warn", "read-only quick check failed: "+err.Error(), "Check that the database is not locked by another process")
	}
	if !strings.EqualFold(strings.TrimSpace(res), "ok") {
		return check("database", "fail", "SQLite quick_check reported: "+truncateStr(strings.ReplaceAll(res, "\n", " "), 200), "Back up the database and restore a healthy copy")
	}
	var tables int
	d.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table'`).Scan(&tables)
	return check("database", "ok", fmt.Sprintf("%s (%d tables, quick_check ok)", path, tables), "")
}

// doctorEncryptionKey checks the key without changing anything. keyCheck is the check value
// stored in the database ("" when there is none).
func doctorEncryptionKey(dbPath string, dbExists bool, keyCheck string) doctorCheck {
	if keystoreEnabled() {
		return doctorKeystore(keyCheck)
	}
	_, wrappedErr := os.Stat(wrappedKeyPath()) // #nosec G703 -- wrapped key next to the operator-supplied DB_PATH
	if keyCheck != "" || wrappedErr == nil {
		if _, err := loadPlainKey(keyCheck, keyLoadOptions{readOnly: true}); err != nil {
			return check("encryption key", "fail", err.Error(), "Give WRM the key this database is encrypted with; it does not start without it")
		}
	}
	return doctorPlainKey(dbPath, dbExists)
}

// doctorKeystore asks the key store to unwrap the key, as the next start will.
func doctorKeystore(keyCheck string) doctorCheck {
	k, err := loadKeystoreKey(keyCheck, keyLoadOptions{readOnly: true, attempts: 1})
	if err != nil {
		return check("encryption key", "fail", err.Error(), "WRM does not start until this works. Check the WRM_KEYSTORE variables, the network path to the key store, and its permissions and audit log")
	}
	if left := plainKeyLeftovers(k.Key); len(left) > 0 {
		return check("encryption key", "warn", k.Source+" works, but the same key is still stored in plain: "+strings.Join(left, ", "), "Keep an offline copy of the plain key and remove it from this server")
	}
	return check("encryption key", "ok", k.Source, "")
}

func doctorPlainKey(dbPath string, dbExists bool) doctorCheck {
	if os.Getenv("ENCRYPTION_KEY") != "" {
		if weakEnvironmentKey(&dataKey{Kind: keyKindEnvironment}) {
			return check("encryption key", "warn", "ENCRYPTION_KEY is shorter than 32 characters or publicly known", weakKeyFix)
		}
		return check("encryption key", "ok", "provided by ENCRYPTION_KEY", "")
	}
	if p := os.Getenv("ENCRYPTION_KEY_FILE"); p != "" {
		if st, err := os.Stat(p); err != nil || st.IsDir() { // #nosec G703 -- operator-supplied ENCRYPTION_KEY_FILE
			return check("encryption key", "fail", "ENCRYPTION_KEY_FILE "+p+" is not readable", "Mount the key file or correct ENCRYPTION_KEY_FILE")
		} else {
			return doctorKeyFileCheck(p, "from ENCRYPTION_KEY_FILE")
		}
	}
	primary, legacy := serviceEncryptionKeyPath(dbPath), dbPath+".key"
	var p string
	source := "from file"
	for _, c := range []string{primary, legacy} {
		if st, err := os.Stat(c); err == nil { // #nosec G703 -- key paths next to the operator-supplied DB_PATH
			if st.IsDir() {
				return check("encryption key", "fail", c+" is a directory", "Point the key file to a file, or set ENCRYPTION_KEY")
			}
			p = c
			break
		}
	}
	if p == "" {
		if dbExists {
			return check("encryption key", "fail", "no key found ("+primary+" and "+legacy+" missing and ENCRYPTION_KEY not set)", "Restore the encryption key file from backup; stored passwords and keys cannot be decrypted without it")
		}
		return check("encryption key", "warn", "no key yet; one is generated on first start", "Back up the generated key apart from database backups")
	}
	if p == primary {
		source = "from file (" + filepath.Join("keys", "wrm.key") + ")"
	}
	return doctorKeyFileCheck(p, source)
}

func doctorKeyFileCheck(path, source string) doctorCheck {
	b, err := os.ReadFile(path) // #nosec G304 G703 -- operator-supplied encryption key file path
	if err != nil {
		return check("encryption key", "fail", "key file "+path+" is not readable", "Check permissions of the key file")
	}
	dec, err := decodeEncryptionKeyFile(b)
	if err != nil {
		return check("encryption key", "fail", "key file "+path+" cannot be decrypted on this machine", "Restore the original key file from this machine or use ENCRYPTION_KEY")
	}
	raw := strings.TrimSpace(string(dec))
	valid := false
	if dec, err := hex.DecodeString(raw); err == nil && len(dec) == 32 {
		valid = true
	} else if len(raw) >= 16 {
		valid = true
	}
	if !valid {
		return check("encryption key", "fail", "key file "+path+" does not contain a valid key", "Restore the original key file from backup")
	}
	status := "ok"
	fix := ""
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 { // #nosec G703 -- operator-supplied key file path
			status = "warn"
			fix = "chmod 600 " + path
		}
	}
	return check("encryption key", status, source+" ("+path+")", fix)
}

func doctorServerCheck() doctorCheck {
	url, client, ok := localHealthURL(3 * time.Second)
	if !ok {
		return check("web server", "fail", "LISTEN_ADDR or PORT is not a valid host:port", "Set LISTEN_ADDR=127.0.0.1:8080 (or a valid address)")
	}
	resp, err := client.Get(url)
	if err != nil {
		return check("web server", "warn", "not running or not reachable at "+url, "Start the WRM service or run WRM; this check can run while it is stopped")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return check("web server", "ok", "healthy at "+url, "")
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return check("web server", "fail", "answers "+resp.Status+" at "+url+" (database unavailable)", "Check database permissions, disk space and the WRM log")
	}
	return check("web server", "warn", "answers "+resp.Status+" at "+url, "Open "+url+" or check the reverse proxy")
}

func doctorTLSCheck() doctorCheck {
	cert, key := os.Getenv("HTTPS_CERT_FILE"), os.Getenv("HTTPS_KEY_FILE")
	if (cert != "") != (key != "") {
		return check("HTTPS", "fail", "HTTPS_CERT_FILE and HTTPS_KEY_FILE must be set together", "Set both files or remove the one that is set")
	}
	if cert != "" {
		if _, err := os.Stat(cert); err != nil { // #nosec G703 -- operator-supplied HTTPS_CERT_FILE
			return check("HTTPS", "fail", "HTTPS_CERT_FILE is not readable", "Correct HTTPS_CERT_FILE")
		}
		if _, err := os.Stat(key); err != nil { // #nosec G703 -- operator-supplied HTTPS_KEY_FILE
			return check("HTTPS", "fail", "HTTPS_KEY_FILE is not readable", "Correct HTTPS_KEY_FILE")
		}
		return check("HTTPS", "ok", "certificate configured", "")
	}
	if os.Getenv("HTTPS_SELF_SIGNED") == "1" {
		return check("HTTPS", "ok", "self-signed HTTPS enabled", "")
	}
	return check("HTTPS", "warn", "plain HTTP (no certificate configured)", "Put WRM behind an HTTPS reverse proxy, or set HTTPS_SELF_SIGNED=1 on a trusted LAN")
}

func doctorGuacdCheck(db *sql.DB) doctorCheck {
	enabled, addr := "1", "127.0.0.1:4822"
	if db != nil {
		var v string
		if db.QueryRow(`SELECT value FROM app_settings WHERE key='desktop_enabled'`).Scan(&v) == nil && v == "0" {
			enabled = "0"
		}
		if db.QueryRow(`SELECT value FROM app_settings WHERE key='guacd_address'`).Scan(&v) == nil && strings.TrimSpace(v) != "" {
			addr = strings.TrimSpace(v)
		}
	}
	if enabled == "0" {
		return check("guacd", "ok", "remote desktop is turned off (desktop_enabled=0)", "")
	}
	v, err := guacdCheckAt(addr)
	if err != nil {
		return check("guacd", "warn", "not reachable at "+addr+" (needed only for RDP/VNC/Telnet)", "Install/start guacd or set guacd_address in Security policies")
	}
	if guacdOutdated(v) {
		return check("guacd", "warn", "version "+v+" at "+addr, guacdOldText)
	}
	return check("guacd", "ok", "version "+v+" reachable at "+addr, "")
}
