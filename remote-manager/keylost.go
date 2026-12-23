package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// newEncryptionKeyCLI is wrm -new-encryption-key: the key of this database is lost, and WRM
// starts over with another one. It takes the key that the environment names or that lies in the
// place of the key file, and makes one when there is none. It is a command and not a way to
// start, so that an option that is forgotten in a service definition cannot do it again.
func newEncryptionKeyCLI(out io.Writer) error {
	ctx := context.Background()
	conn, closeAll, err := lockForKeyChange(ctx)
	if err != nil {
		return err
	}
	defer closeAll()
	if ok, err := hasTable(ctx, conn, "app_settings"); err != nil || !ok {
		return errors.Join(err, errors.New("this is not a database of WRM; an empty one gets its key at the first start"))
	}
	check, err := storedKeyCheck(ctx, conn)
	if err != nil {
		return err
	}
	k, err := loadDataKey(check, keyLoadOptions{attempts: keystoreAttempts})
	if err == nil && k != nil {
		walk := newSecretWalk(k.Key, nil)
		if err := walk.database(ctx, conn); err != nil {
			return err
		}
		if check != "" || walk.readable > 0 || walk.unreadableCount() == 0 {
			return fmt.Errorf("nothing was changed: the key of this database is here (%s). To replace it without losing anything, use -rotate-encryption-key", k.Source)
		}
	}
	keystore, kerr := keystoreFromEnv()
	if kerr != nil {
		return kerr
	}
	switch {
	case keystore != nil && err == nil && k != nil: // wrapped, but not the one of this database
	case keystore != nil:
		if _, serr := os.Lstat(keystore.Wrapped); serr == nil { // #nosec G703 -- wrapped key file path
			return fmt.Errorf("nothing was changed: there is a wrapped key in %s (%w). While the key store is only out of reach, wait for it. If its key is gone for good, move this file away and run the command again", keystore.Wrapped, err)
		}
		if k, err = newKeyInPlace(keystore.Wrapped, &dataKey{Kind: keyKindKeystore, Source: keystore.describe()}); err != nil {
			return err
		}
	default:
		if k, err = loadDataKey("", keyLoadOptions{}); err == nil && k != nil {
			break // a key that is not the one of this database, but the one to go on with
		}
		path, _ := generatedKeyPaths(resolveDBPath(), systemServiceActive())
		if p := os.Getenv("ENCRYPTION_KEY_FILE"); p != "" {
			path = p
		} else if err != nil {
			return err
		}
		if k, err = newKeyInPlace(path, &dataKey{Kind: keyKindFile, Source: "file " + path, protected: runtime.GOOS == "windows" && os.Getenv("ENCRYPTION_KEY_DPAPI") == "1"}); err != nil {
			return err
		}
	}

	walk := newSecretWalk(k.Key, nil)
	if _, err := conn.ExecContext(ctx, `BEGIN EXCLUSIVE`); err != nil {
		return err
	}
	if err := startOverWithKey(ctx, conn, walk, k); err != nil {
		conn.ExecContext(ctx, `ROLLBACK`)
		return fmt.Errorf("the database was not changed: %w. The key from %s is only used after this command succeeded", err, k.Source)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("the transaction could not be committed: %w. Run the command again", err)
	}

	fmt.Fprintf(out, "WRM uses another encryption key from now on.\n  Key:  %s\n", k.Source)
	if n := walk.unreadableCount(); n > 0 {
		fmt.Fprintf(out, "  Lost: %d value(s) that only the earlier key opens: %s\n", n, walk.unreadableText())
	}
	fmt.Fprint(out, `
What was encrypted with the earlier key cannot be read any more. The values stay in the database, unreadable:
  - enter the passwords, keys and tokens of connections, credentials, storages, sign-in providers, notifications and AI again;
  - users with two-factor authentication cannot sign in with it: wrm -reset-password USER -reset-2fa for an administrator, who resets the others;
  - "Verify integrity" reports the audit log as changed from here on, because its entries up to now were signed with that key.
    The copy in your SIEM is the proof for them;
  - backups from before now still need the earlier key.
Back up the new key, apart from the database.
`)
	return nil
}

// newKeyInPlace writes a new random key to path. A file that is there stays with another name.
func newKeyInPlace(path string, k *dataKey) (*dataKey, error) {
	k.Key, k.Path = make([]byte, 32), path
	if _, err := rand.Read(k.Key); err != nil {
		return nil, err
	}
	target, data, err := newKeyFile(k, k.Key)
	if err != nil {
		return nil, err
	}
	next := target + ".tmp"
	like := resolveDBPath()
	if _, err := os.Stat(like); err != nil && os.Geteuid() == 0 { // #nosec G703 -- database file of this installation
		// PostgreSQL: the account of the service owns the earlier key file, or the folder.
		if like = target; !isRegularFile(target) {
			like = filepath.Dir(target)
		}
	}
	if err := writeNewKeyFile(next, data, like); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(target); err == nil { // #nosec G703 -- key file of this installation
		if err := os.Rename(target, target+".before-new-key-"+time.Now().UTC().Format("20060102T150405Z")); err != nil { // #nosec G703 -- key file of this installation
			os.Remove(next) // #nosec G703 -- file written above
			return nil, err
		}
	}
	return k, replaceFile(next, target)
}

// startOverWithKey is everything that belongs to the transaction.
func startOverWithKey(ctx context.Context, d dbHandle, walk *secretWalk, k *dataKey) error {
	if err := walk.database(ctx, d); err != nil {
		return err
	}
	// Records of earlier rotations, which only the lost key opens. They would stop the next one.
	for _, name := range []string{previousKeysSetting, auditChainKeysSetting} {
		enc, err := readInternalSetting(ctx, d, name)
		if err != nil {
			return err
		}
		if _, err := decryptWith(k.Key, enc); err != nil {
			if _, err := d.ExecContext(ctx, `DELETE FROM app_settings WHERE key=?`, "_"+name); err != nil {
				return err
			}
		}
	}
	if err := writeInternalSetting(ctx, d, keyCheckSetting, keyCheckValue(k.Key)); err != nil {
		return err
	}
	if _, err := d.ExecContext(ctx, `DELETE FROM app_settings WHERE key=?`, "_"+keyIDSetting); err != nil {
		return err
	}
	key := auditChainKeyOf(k.Key)
	mark, state, err := auditMarkNow(ctx, d, key, func() ([]auditChainKey, error) { return loadAuditChainKeys(ctx, d, k.Key) }, auditMark{})
	if err != nil {
		return err
	}
	details := map[string]interface{}{"source": k.Kind, "values_lost": walk.unreadableCount(), "where": strings.TrimSpace(walk.unreadableText()), "key_id": encryptionKeyID(k.Key)}
	_, _, err = auditExtend(ctx, d, key, mark, state, auditRow{ts: nowRFC(), username: "cli", action: "security.key_replaced", details: string(jsonMarshal(redactDetails(details)))})
	return err
}
