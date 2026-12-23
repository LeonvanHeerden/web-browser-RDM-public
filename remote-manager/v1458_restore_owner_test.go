//go:build !windows

package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

// A restore as root leaves nothing that the account of the service cannot read, and names that
// account for the key that the operator copies.
func TestV1458RestoreOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	clearKeystoreEnv(t)
	e := newBackupEnv(t, "v1458owner")
	e.on(t)
	_, plain := e.fetch(t, "manual")
	setSetting("backup_include_key", "1")
	_, bundled := e.fetch(t, "manual")
	for name, file := range map[string]string{"without the key": plain, "with the key": bundled} {
		dir, target, serviceKey := v1458RestoreDir(t)
		os.Chown(dir, 12345, 12346)
		msg, code := v1458Restore(t, file, e.identity, dir, true)
		if code != 0 {
			t.Fatal(msg)
		}
		files := []string{target}
		if file == bundled {
			files = append(files, serviceKey)
		} else if !strings.Contains(msg, "-o 12345 -g 12346 YOUR-COPY "+serviceKey) {
			t.Errorf("%s: the owner of the key is not named:\n%s", name, msg)
		}
		for _, f := range files {
			fi, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			if st := fi.Sys().(*syscall.Stat_t); st.Uid != 12345 || st.Gid != 12346 || fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: %s belongs to %d:%d, mode %v", name, f, st.Uid, st.Gid, fi.Mode())
			}
		}
	}
}
