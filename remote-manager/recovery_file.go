package main

// The recovery file (v14.59.0): the database and its encryption key in one file for a place
// outside this computer, encrypted with a password that WRM makes up and shows once.
//
// It is for people who do not want to handle key files or set up protected backups. Everything
// that WRM stores is in this file, so:
//   - only an administrator gets it, after confirming the sign-in, never an API token;
//   - the password is random (126 bits) and cannot be chosen: whoever finds the file can try
//     passwords as fast as they like;
//   - WRM keeps neither the password nor a copy of the file, only the time and which key it holds;
//   - where secrets may not leave WRM (allow_secret_export off, a key store) there is none.
//     Protected backups (backup.go) are the way there.
//
// The format is the one of the protected backups, encrypted with age to a password, so
// wrm -restore and age itself can open it.

import (
	"bufio"
	"context"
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
	"time"

	"filippo.io/age"
)

const (
	recoverySetting = "recovery_file"
	// recoveryWorkFactor: the password is random, so the cost of one attempt matters little, and
	// age's default (18) needs 256 MB of memory.
	recoveryWorkFactor = 15
)

// recoveryPasswordRe is what the page makes: five groups of five from 33 characters.
var recoveryPasswordRe = regexp.MustCompile(`^[a-km-z2-9]{5}(-[a-km-z2-9]{5}){4}$`)

type recoveryInfo struct {
	At    string `json:"at"`
	By    string `json:"by"`
	KeyID string `json:"key_id"`
}

// recoveryBlocked says why there is no recovery file here ("" = there is one).
func recoveryBlocked() string {
	switch {
	case keystoreInUse():
		return "key_store"
	case !settingBool("allow_secret_export"):
		return "policy"
	}
	return ""
}

func lastRecoveryFile() (recoveryInfo, error) {
	var info recoveryInfo
	v, err := readInternalSetting(context.Background(), db, recoverySetting)
	if err != nil || v == "" {
		return info, err
	}
	return info, json.Unmarshal([]byte(v), &info)
}

// recoveryPosture: is there a copy outside this computer that holds the present key?
func recoveryPosture() []postureCheck {
	if recoveryBlocked() != "" || settingBool("backup_enabled") && settingBool("backup_include_key") {
		return nil
	}
	c := postureCheck{ID: "recovery_file", Kind: "check", Status: "warn", Value: "none"}
	info, err := lastRecoveryFile()
	switch {
	case err != nil:
		c.Value = "unknown"
	case info.At == "":
	case info.KeyID != encryptionKeyID(encryptionKey):
		c.Value = "old_key"
	default:
		c.Status, c.Value = "ok", "ok"
		if at, ok := parseTS(info.At); ok {
			c.Count = int(time.Since(at) / (24 * time.Hour))
		}
	}
	return []postureCheck{c}
}

// POST /api/admin/backups/recovery {password}: the file as a download.
func apiRecoveryFile(w http.ResponseWriter, r *http.Request, adminID int) {
	switch recoveryBlocked() {
	case "key_store":
		jsonError(w, "The encryption key is in a key store and does not leave it. Use protected backups.", 409)
		return
	case "policy":
		jsonError(w, "The policy allow_secret_export keeps secrets inside WRM. Use protected backups.", 403)
		return
	}
	if !requireStepUpAlways(w, r, "backup.recovery") {
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || !recoveryPasswordRe.MatchString(body.Password) {
		jsonError(w, "The password must be the one this page makes", 400)
		return
	}
	if !backupRunning.TryLock() {
		jsonError(w, "A backup is already running", 409)
		return
	}
	defer backupRunning.Unlock()
	dbPath := backupDBFile()
	dir, err := newPrivateTempDir(filepath.Dir(dbPath), backupTempPrefix("backup", dbPath))
	if err != nil {
		log.Printf("recovery file: %v", err)
		jsonError(w, "The file could not be made: "+err.Error(), 500)
		return
	}
	defer os.RemoveAll(dir)
	at := time.Now().UTC()
	file, err := makeRecoveryFile(r.Context(), dir, body.Password, at)
	if err != nil {
		log.Printf("recovery file: %v", err)
		auditLog(r, adminID, "backup.recovery_failed", "", map[string]interface{}{"error": truncateStr(err.Error(), 300)})
		jsonError(w, "The file could not be made: "+err.Error(), 500)
		return
	}
	f, err := os.Open(file) // #nosec G304 -- the file made above in WRM's private work directory
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		jsonError(w, "Server error", 500)
		return
	}
	// Before the first byte leaves: the audit log must know about every copy.
	auditLog(r, adminID, "backup.recovery_file", "", map[string]interface{}{"size": st.Size(), "key_id": encryptionKeyID(encryptionKey)})
	by := usernameOf(adminID)
	for _, id := range activeAdminIDs() {
		if id != adminID {
			notifyUser(id, "backup.recovery", func(lang string) (string, string) {
				if lang == "hr" {
					return "Preuzeta je datoteka za oporavak WRM-a", "Korisnički račun " + by + " preuzeo je zaključanu kopiju cijele baze i ključa za šifriranje. Ako to nije bilo dogovoreno, provjeri zapis revizije."
				}
				return "A WRM recovery file was downloaded", by + " downloaded an encrypted copy of the whole database and its encryption key. If this was not agreed, look at the audit log."
			})
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="wrm-recovery-`+at.Format("2006-01-02")+backupSuffix+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(st.Size()))
	w.Header().Set("Cache-Control", "no-store")
	// The page asks for the state as soon as it has the whole file, so the last byte waits until
	// the file is noted. A download that breaks off before is not noted.
	if _, err := io.CopyN(w, f, st.Size()-1); err != nil {
		return
	}
	defer io.Copy(w, f)
	b, err := json.Marshal(recoveryInfo{At: at.Format(time.RFC3339), By: by, KeyID: encryptionKeyID(encryptionKey)})
	if err == nil {
		err = writeInternalSetting(context.Background(), db, recoverySetting, string(b))
	}
	if err != nil {
		logLine("note the recovery file: %v", err)
	}
}

func makeRecoveryFile(ctx context.Context, dir, password string, at time.Time) (string, error) {
	rc, err := age.NewScryptRecipient(password)
	if err != nil {
		return "", err
	}
	rc.SetWorkFactor(recoveryWorkFactor)
	snap := filepath.Join(dir, backupDBName)
	m, err := makeSnapshot(ctx, snap, "recovery", at, true)
	if err != nil {
		return "", err
	}
	manifest, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "recovery"+backupSuffix)
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- inside the private work directory
	if err != nil {
		return "", err
	}
	err = writeBackupArchive(out, []age.Recipient{rc}, manifest, snap, encryptionKey)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	os.Remove(snap) // the readable copy is not needed any more
	return file, err
}

// ─── OPENING ONE ON THE COMMAND LINE ─────────────────

func isDir(path string) bool {
	st, err := os.Stat(path) // #nosec G703 -- a path from the command line
	return err == nil && st.IsDir()
}

// restoreIdentities returns what opens file: nothing for a folder with a copy, the password
// for a recovery file, otherwise the private keys of the operator.
func restoreIdentities(file, identity string) ([]age.Identity, error) {
	if isDir(file) {
		return nil, nil
	}
	if identity != "" || !hasPassword(file) {
		return readAgeIdentities(identity)
	}
	password, err := readRecoveryPassword()
	if err != nil {
		return nil, err
	}
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return nil, err
	}
	return []age.Identity{id}, nil
}

// hasPassword: the header of an age file names the kind of its recipient in the second line.
func hasPassword(file string) bool {
	f, err := os.Open(file) // #nosec G304 G703 -- the backup file named by the operator
	if err != nil {
		return false
	}
	defer f.Close()
	head, _ := io.ReadAll(io.LimitReader(f, 64))
	return strings.HasPrefix(string(head), "age-encryption.org/v1\n-> scrypt ")
}

func readRecoveryPassword() (string, error) {
	fmt.Fprint(os.Stderr, "Password of the recovery file: ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" {
		return "", errors.New("no password was entered")
	}
	return line, nil
}

func errNoIdentity(ids []age.Identity) error {
	for _, id := range ids {
		if _, ok := id.(*age.ScryptIdentity); ok {
			return errors.New("this is not the password of the recovery file")
		}
	}
	return errors.New("this age identity does not open the backup; it was encrypted for other recipients")
}
