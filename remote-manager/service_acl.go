package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// The access rules of the Windows service folder, read from the text form of a security
// descriptor (SDDL). They need nothing of Windows, so they are tested on every system;
// service_data_windows.go reads and writes the descriptors.

// The private descriptor of the service data directory and files: they belong to
// BUILTIN\Administrators (BA), and only SYSTEM (SY) and the administrators have access.
// Nothing is inherited from above. The owner is part of it: an owner may always change the
// access list.
const (
	windowsServiceDirSDDL  = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	windowsServiceFileSDDL = "O:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)"
)

const windowsReadAccessMask = 0x00000001 | // FILE_READ_DATA, FILE_LIST_DIRECTORY
	0x10000000 | // GENERIC_ALL
	0x80000000 // GENERIC_READ

const windowsWriteAccessMask = 0x00000002 | // FILE_WRITE_DATA
	0x00000004 | // FILE_APPEND_DATA
	0x00000010 | // FILE_WRITE_EA
	0x00000040 | // FILE_DELETE_CHILD
	0x00000100 | // FILE_WRITE_ATTRIBUTES
	0x00010000 | // DELETE
	0x00040000 | // WRITE_DAC
	0x00080000 | // WRITE_OWNER
	0x10000000 | // GENERIC_ALL
	0x40000000 // GENERIC_WRITE

// sddlRightTokens are the two-letter rights of SDDL as access masks.
var sddlRightTokens = map[string]uint32{
	"GA": 0x10000000, "GR": 0x80000000, "GW": 0x40000000, "GX": 0x20000000,
	"RC": 0x00020000, "SD": 0x00010000, "WD": 0x00040000, "WO": 0x00080000,
	"CC": 0x00000001, "DC": 0x00000002, "LC": 0x00000004, "SW": 0x00000008,
	"RP": 0x00000010, "WP": 0x00000020, "DT": 0x00000040, "LO": 0x00000080, "CR": 0x00000100,
	"FA": 0x001f01ff, "FR": 0x00120089, "FW": 0x00120116, "FX": 0x001200a0,
	"KA": 0x000f003f, "KR": 0x00020019, "KW": 0x00020006, "KX": 0x00020019,
}

// sddlRights turns the rights field of an access entry into its mask. What it does not know
// counts as every right.
func sddlRights(rights string) uint32 {
	r := strings.ToUpper(strings.TrimSpace(rights))
	if strings.HasPrefix(r, "0X") {
		v, err := strconv.ParseUint(r[2:], 16, 32)
		if err != nil {
			return ^uint32(0)
		}
		return uint32(v) // #nosec G115 -- parsed as a 32-bit access mask
	}
	if len(r)%2 != 0 {
		return ^uint32(0)
	}
	var mask uint32
	for i := 0; i < len(r); i += 2 {
		m, ok := sddlRightTokens[r[i:i+2]]
		if !ok {
			return ^uint32(0)
		}
		mask |= m
	}
	return mask
}

// windowsOthersAccess reports whether the access list of a security descriptor lets an account
// other than SYSTEM and the administrators read or write. No access list at all gives
// everybody every right.
func windowsOthersAccess(sddl string) (read, write bool) {
	i := strings.Index(sddl, "D:")
	if i < 0 {
		return true, true
	}
	d := sddl[i+2:]
	if flags, _, _ := strings.Cut(d, "("); strings.Contains(flags, "NO_ACCESS_CONTROL") {
		return true, true
	}
	for {
		start := strings.IndexByte(d, '(')
		if start < 0 {
			return read, write
		}
		end := strings.IndexByte(d[start:], ')')
		if end < 0 {
			return read, write
		}
		fields := strings.Split(d[start+1:start+end], ";")
		d = d[start+end+1:]
		if len(fields) < 6 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "A", "OA", "XA", "ZA": // allowed; the last two under a condition
		default:
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(fields[5])) {
		case "SY", "BA", "S-1-5-18", "S-1-5-32-544":
			continue
		}
		mask := sddlRights(fields[2])
		read = read || mask&windowsReadAccessMask != 0
		write = write || mask&windowsWriteAccessMask != 0
	}
}

// sddlOwner returns the owner of a security descriptor, "" when it names none.
func sddlOwner(sddl string) string {
	rest, ok := strings.CutPrefix(sddl, "O:")
	if !ok {
		return ""
	}
	if i := strings.IndexByte(rest, ':'); i > 0 { // the next part: G:, D: or S:
		rest = rest[:i-1]
	}
	return rest
}

// windowsOwnerTrusted: SYSTEM, the administrators, the built-in Administrator account and the
// account this process runs as may own service data. self is that account's SID.
func windowsOwnerTrusted(owner, self string) bool {
	switch strings.ToUpper(owner) {
	case "SY", "BA", "LA", "DA", "S-1-5-18", "S-1-5-32-544":
		return true
	case "":
		return false
	}
	return strings.EqualFold(owner, self) || (strings.HasPrefix(owner, "S-1-5-21-") && strings.HasSuffix(owner, "-500"))
}

// windowsAccessIssue says in words what is wrong with the security descriptor of a service
// data path, "" when only SYSTEM and administrators have access.
func windowsAccessIssue(sddl, self string) string {
	read, write := windowsOthersAccess(sddl)
	owner := sddlOwner(sddl)
	switch {
	case write:
		return "its access control list lets another account write"
	case read:
		return "its access control list lets another account read"
	case !windowsOwnerTrusted(owner, self):
		return fmt.Sprintf("it belongs to another account, %s, which can give itself access", ownerName(owner))
	}
	return ""
}

func ownerName(owner string) string {
	if owner == "" {
		return "unknown"
	}
	return owner
}

// windowsFolderRefusal decides about a folder that is already there when WRM wants to make it
// its private data folder. Everybody may create folders in C:\ProgramData, so one of another
// account may hold planted files: WRM takes over only an empty one.
func windowsFolderRefusal(dir, sddl, self string, reparse, empty bool) error {
	switch {
	case reparse:
		return fmt.Errorf("%s is a link or a mount point to another folder; remove it, or give the real folder with -data-dir", dir)
	case !empty && !windowsOwnerTrusted(sddlOwner(sddl), self):
		return fmt.Errorf(`%s is not empty and belongs to another account (%s), so its files may not be yours. Look at what is in it, then move it away, or, when the files are WRM's, take it over with: icacls "%s" /setowner *S-1-5-32-544 /T`,
			dir, ownerName(sddlOwner(sddl)), filepath.Clean(dir))
	}
	return nil
}
