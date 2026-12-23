//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// runningAsSystemService reports whether this process runs as the Windows service.
func runningAsSystemService() bool {
	return isWindowsService()
}

// The private DACL of the service data directory and files: SYSTEM (SY) and
// BUILTIN\Administrators (BA) have full control, nothing is inherited.
const (
	windowsServiceDirSDDL  = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	windowsServiceFileSDDL = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
)

// secureServiceDir creates or restricts a service data directory with the private DACL.
func secureServiceDir(dir, user string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G703 -- service data directory from the service spec or -data-dir
		return err
	}
	return setPrivateWindowsACL(dir, true)
}

// secureServiceFile restricts a service data file with the private DACL.
func secureServiceFile(path, user string) error {
	_ = os.Chmod(path, 0o600) // #nosec G703 -- service data file from the service spec
	return setPrivateWindowsACL(path, false)
}

func setPrivateWindowsACL(path string, dir bool) error {
	sddl := windowsServiceFileSDDL
	if dir {
		sddl = windowsServiceDirSDDL
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("security descriptor: %v", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("security descriptor DACL: %v", err)
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	runtime.KeepAlive(sd)
	if err != nil {
		return err
	}
	return nil
}

const windowsWriteAccessMask = 0x00000002 | // FILE_WRITE_DATA
	0x00000004 | // FILE_APPEND_DATA
	0x00000010 | // FILE_WRITE_EA
	0x00000100 | // FILE_WRITE_ATTRIBUTES
	0x00010000 | // DELETE
	0x00040000 | // WRITE_DAC
	0x00080000 | // WRITE_OWNER
	0x10000000 | // GENERIC_ALL
	0x40000000 // GENERIC_WRITE

// sddlRightsWrite reports whether an SDDL rights field includes a write permission.
func sddlRightsWrite(rights string) bool {
	r := strings.ToUpper(strings.TrimSpace(rights))
	if r == "" {
		return false
	}
	if strings.HasPrefix(r, "0X") {
		v, err := strconv.ParseUint(r[2:], 16, 32)
		return err == nil && uint32(v)&windowsWriteAccessMask != 0 // #nosec G115 -- parsed as a 32-bit access mask
	}
	writeTokens := map[string]bool{
		"FA": true, // FILE_ALL_ACCESS
		"GA": true, // GENERIC_ALL
		"GW": true, // GENERIC_WRITE
		"FW": true, // FILE_GENERIC_WRITE
		"WD": true, // WRITE_DAC
		"WO": true, // WRITE_OWNER
		"SD": true, // DELETE
	}
	for i := 0; i+2 <= len(r); i += 2 {
		if writeTokens[r[i:i+2]] {
			return true
		}
	}
	return false
}

// windowsDACLAllowsOthersWrite parses an SDDL security descriptor and reports whether an
// allow ACE grants write access to any account other than SYSTEM and Administrators.
func windowsDACLAllowsOthersWrite(sddl string) bool {
	i := strings.Index(sddl, "D:")
	if i < 0 {
		return false
	}
	d := sddl[i+2:]
	for {
		start := strings.IndexByte(d, '(')
		if start < 0 {
			return false
		}
		end := strings.IndexByte(d[start:], ')')
		if end < 0 {
			return false
		}
		ace := d[start+1 : start+end]
		d = d[start+end+1:]
		fields := strings.Split(ace, ";")
		if len(fields) != 6 {
			continue
		}
		typ := strings.ToUpper(fields[0])
		if typ != "A" && typ != "OA" {
			continue
		}
		if !sddlRightsWrite(fields[2]) {
			continue
		}
		sid := strings.ToUpper(strings.TrimSpace(fields[5]))
		if sid == "SY" || sid == "BA" || strings.HasPrefix(sid, "S-1-5-18") || strings.HasPrefix(sid, "S-1-5-32-544") {
			continue
		}
		return true
	}
}

// dataPermissionIssue checks the Windows DACL of the service data paths.
func dataPermissionIssue(paths []string) string {
	var issues []string
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, err := os.Stat(p); err != nil { // #nosec G703 -- service data paths from the service spec or the environment
			continue
		}
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			issues = append(issues, fmt.Sprintf("%s (cannot read the security descriptor: %v)", p, err))
			continue
		}
		sddl := sd.String()
		if sddl == "" {
			issues = append(issues, fmt.Sprintf("%s (its security descriptor could not be read)", p))
			continue
		}
		if windowsDACLAllowsOthersWrite(sddl) {
			issues = append(issues, fmt.Sprintf("%s (its access control list lets another account write)", p))
		}
	}
	return strings.Join(issues, "; ")
}

// dirOwner: a file made or copied into the data directory gets its access list from there.
func dirOwner(string) (uid, gid uint32, ok bool) { return 0, 0, false }

// matchOwner does nothing on Windows: files made inside the data directory inherit its
// access list.
func matchOwner(path, dir string) {}
