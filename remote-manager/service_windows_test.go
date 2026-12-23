//go:build windows

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// restoreTestDataPermissions gives the test account, SYSTEM and Administrators full
// control again, so t.TempDir can remove files whose DACL the installer restricted.
func restoreTestDataPermissions(root string) {
	tok := windows.GetCurrentProcessToken()
	tu, err := tok.GetTokenUser()
	if err != nil {
		return
	}
	sddl := fmt.Sprintf("D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;%s)", tu.User.Sid.String())
	set := func(p string) {
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			return
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			runtime.KeepAlive(sd)
			return
		}
		_ = windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
		runtime.KeepAlive(sd)
	}
	set(root)
	var visit func(p string, depth int)
	visit = func(p string, depth int) {
		set(p)
		if depth > 32 {
			return
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return
		}
		for _, e := range entries {
			child := filepath.Join(p, e.Name())
			if e.IsDir() {
				if e.Type()&os.ModeSymlink != 0 {
					continue
				}
				visit(child, depth+1)
			} else {
				set(child)
			}
		}
	}
	visit(root, 0)
}

func windowsTestSDDL(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo %s: %v", path, err)
	}
	return sd.String()
}

// windowsTestDACLSIDs parses the ACE account SIDs out of the DACL part of an SDDL string.
func windowsTestDACLSIDs(t *testing.T, sddl string) []string {
	t.Helper()
	i := strings.Index(sddl, "D:")
	if i < 0 {
		t.Fatalf("no DACL in SDDL %q", sddl)
	}
	d := sddl[i+2:]
	var sids []string
	for {
		start := strings.IndexByte(d, '(')
		if start < 0 {
			break
		}
		end := strings.IndexByte(d[start:], ')')
		if end < 0 {
			t.Fatalf("unterminated ACE in SDDL %q", sddl)
		}
		fields := strings.Split(d[start+1:start+end], ";")
		if len(fields) != 6 {
			t.Fatalf("bad ACE %q in SDDL %q", d[start+1:start+end], sddl)
		}
		sids = append(sids, fields[5])
		d = d[start+end+1:]
	}
	return sids
}

func TestWindowsServiceDataACL(t *testing.T) {
	base := t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	dir := filepath.Join(base, "data")
	if err := secureServiceDir(dir, ""); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "wrm.env")
	if err := os.WriteFile(file, []byte("PORT=8443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := secureServiceFile(file, ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, file} {
		sddl := windowsTestSDDL(t, path)
		if !strings.Contains(sddl, "D:P") {
			t.Fatalf("%s DACL is not protected: %s", path, sddl)
		}
		sids := windowsTestDACLSIDs(t, sddl)
		seen := map[string]bool{}
		for _, sid := range sids {
			seen[sid] = true
			if sid != "SY" && sid != "BA" && sid != "S-1-5-18" && sid != "S-1-5-32-544" {
				t.Fatalf("%s DACL grants access to %s: %s", path, sid, sddl)
			}
		}
		if !(seen["SY"] || seen["S-1-5-18"]) || !(seen["BA"] || seen["S-1-5-32-544"]) {
			t.Fatalf("%s DACL lacks SYSTEM or Administrators: %s", path, sddl)
		}
		if read, write := windowsOthersAccess(sddl); read || write {
			t.Fatalf("%s considered open to others: %s", path, sddl)
		}
	}
	if issue := dataPermissionIssue([]string{dir, file}); issue != "" {
		t.Fatalf("private service data flagged: %s", issue)
	}

	// An explicit write ACE for another account on a real directory is flagged too.
	openDir := filepath.Join(base, "open")
	if err := os.Mkdir(openDir, 0o700); err != nil {
		t.Fatal(err)
	}
	tok := windows.GetCurrentProcessToken()
	tu, err := tok.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sddl := fmt.Sprintf("D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;%s)", tu.User.Sid.String())
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(openDir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	runtime.KeepAlive(sd)
	if issue := dataPermissionIssue([]string{openDir}); !strings.Contains(issue, openDir) {
		t.Fatalf("writable directory not flagged: %q", issue)
	}
}

func TestWindowsDPAPIKeyFile(t *testing.T) {
	plain := []byte(strings.Repeat("ab", 32) + "\n")
	encoded, err := encodeEncryptionKeyFile(plain, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(encoded, []byte(keyFileDPAPIPrefix)) || bytes.Contains(encoded, bytes.TrimSpace(plain)) {
		t.Fatalf("DPAPI key file was not protected: %q", encoded)
	}
	decoded, err := decodeEncryptionKeyFile(encoded)
	if err != nil || !bytes.Equal(decoded, plain) {
		t.Fatalf("DPAPI key round trip: %q %v", decoded, err)
	}
	if decoded, err := decodeEncryptionKeyFile(plain); err != nil || !bytes.Equal(decoded, plain) {
		t.Fatalf("existing plain key file must still be read: %q %v", decoded, err)
	}
	unchanged, err := encodeEncryptionKeyFile(plain, false)
	if err != nil || !bytes.Equal(unchanged, plain) {
		t.Fatalf("key file must stay plain without ENCRYPTION_KEY_DPAPI=1: %q %v", unchanged, err)
	}
	// The generated key content is a valid hex key.
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	text := []byte(hex.EncodeToString(raw) + "\n")
	enc, err := encodeEncryptionKeyFile(text, true)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := decodeEncryptionKeyFile(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got := keyFromFileContent(dec); !bytes.Equal(got, raw) {
		t.Fatal("DPAPI-protected generated key gives a different key")
	}
}

// TestWindowsKeyRotation replaces a key file on NTFS: the rename over the old file, its
// private access list, and the DPAPI protection of a generated key. The other rotation tests
// do not run on Windows in CI.
func TestWindowsKeyRotation(t *testing.T) {
	for _, dpapi := range []bool{false, true} {
		t.Run(fmt.Sprintf("dpapi=%v", dpapi), func(t *testing.T) {
			e := newV1452Env(t)
			if dpapi {
				e.env = []string{"ENCRYPTION_KEY_DPAPI=1"}
			}
			e.start()
			keyFile := e.db + ".key"
			oldKey := v1452FileKey(t, keyFile)
			e.seed(oldKey)
			if err := secureServiceFile(keyFile, ""); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { restoreTestDataPermissions(e.dir) })
			before := windowsTestSDDL(t, keyFile)
			if code, out := e.run("rotate"); code != 0 {
				t.Fatalf("rotate: %s", out)
			}
			if after := windowsTestSDDL(t, keyFile); after != before {
				t.Errorf("access list of the key file: %s, before %s", after, before)
			}
			raw, err := os.ReadFile(keyFile)
			if err != nil || bytes.HasPrefix(raw, []byte(keyFileDPAPIPrefix)) != dpapi {
				t.Errorf("DPAPI protection of the new key: want %v (%v)", dpapi, err)
			}
			r := e.start()
			e.wantReadable("after the rotation", r)
			if r.Check == keyCheckValue(oldKey) {
				t.Error("the key did not change")
			}
			if kept := filesStartingWith(keyFile + keyFileOldInfix); len(kept) != 1 {
				t.Errorf("kept keys: %v", kept)
			}
		})
	}
}

// TestWindowsServiceFolderOwner: the service folder and its files belong to the
// administrators afterwards, a folder of another account is taken over only when it is empty,
// and one that others can read, or that belongs to another account, is reported.
func TestWindowsServiceFolderOwner(t *testing.T) {
	base := t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(base) })
	// Giving a file to another account needs a privilege that is there but not switched on.
	setOwner := func(path, sddl string) {
		t.Helper()
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Fatal(err)
		}
		owner, _, err := sd.Owner()
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		var tok windows.Token
		if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
			t.Fatal(err)
		}
		defer tok.Close()
		tp := windows.Tokenprivileges{PrivilegeCount: 1}
		tp.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
		if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeRestorePrivilege"), &tp.Privileges[0].Luid); err != nil {
			t.Fatal(err)
		}
		if err := windows.AdjustTokenPrivileges(tok, false, &tp, 0, nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
			windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, dacl, nil); err != nil {
			t.Skipf("this account cannot give a folder away: %v", err)
		}
		runtime.KeepAlive(sd)
	}
	ownerOf := func(path string) string {
		t.Helper()
		sddl, err := windowsPathSDDL(path)
		if err != nil {
			t.Fatal(err)
		}
		return sddlOwner(sddl)
	}
	const foreign = "O:BUD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)" // the group Users

	dir := filepath.Join(base, "empty")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	setOwner(dir, foreign)
	if issue := dataPermissionIssue([]string{dir}); !strings.Contains(issue, "belongs to another account") {
		t.Errorf("folder of another account not flagged: %q", issue)
	}
	if err := secureServiceDir(dir, ""); err != nil {
		t.Fatalf("an empty folder must be taken over: %v", err)
	}
	if got := ownerOf(dir); got != "BA" {
		t.Errorf("owner of the folder: %s", got)
	}
	file := filepath.Join(dir, "wrm.env")
	if err := os.WriteFile(file, []byte("PORT=8443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := secureServiceFile(file, ""); err != nil {
		t.Fatal(err)
	}
	if got := ownerOf(file); got != "BA" {
		t.Errorf("owner of the file: %s", got)
	}

	full := filepath.Join(base, "full")
	if err := os.Mkdir(full, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "wrm.env"), []byte("PATH=C:\\evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setOwner(full, foreign)
	if err := secureServiceDir(full, ""); err == nil || !strings.Contains(err.Error(), "icacls") {
		t.Errorf("a folder with files of another account: %v", err)
	}
	if got := ownerOf(full); got != "BU" {
		t.Errorf("the refused folder was changed: owner %s", got)
	}

	open := filepath.Join(base, "readable")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	setOwner(open, "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FR;;;BU)")
	if issue := dataPermissionIssue([]string{open}); !strings.Contains(issue, "another account read") {
		t.Errorf("readable folder not flagged: %q", issue)
	}
}

// TestWindowsDatabaseLock: a second WRM on the same database is refused, and can read which
// process has it.
func TestWindowsDatabaseLock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "wrm.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := holdDatabaseFile(file, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holdDatabaseFile(file, 0); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("(process %d)", os.Getpid())) {
		t.Errorf("second lock: %v", err)
	}
	release()
	again, err := holdDatabaseFile(file, 0)
	if err != nil {
		t.Fatalf("after the first one ended: %v", err)
	}
	again()
}
