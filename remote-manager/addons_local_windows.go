//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	offerRegPath = `SOFTWARE\WRM PRO\AddonOffers`
	wrmRegPath   = `SOFTWARE\WRM PRO`
)

func localOffersSupported() bool { return true }

func addonOfferBases() []string {
	if addonOfferBasesOverride != nil {
		return addonOfferBasesOverride
	}
	// The known folder, not %ProgramFiles%: the environment belongs to whoever started WRM.
	p, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil || p == "" {
		return nil
	}
	return []string{filepath.Clean(p)}
}

// Owners and principals trusted to write: SYSTEM, Administrators, TrustedInstaller.
var trustedWriterSIDs = []string{"S-1-5-18", "S-1-5-32-544", "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"}

func trustedSID(s *windows.SID) bool {
	if s == nil {
		return false
	}
	str := s.String()
	for _, t := range trustedWriterSIDs {
		if str == t {
			return true
		}
	}
	return false
}

const (
	fileWriteMask = 0x2 | 0x4 | 0x40 | 0x10000 | 0x40000 | 0x80000 | 0x10000000 | 0x40000000 // write, append, delete-child, DELETE, WRITE_DAC, WRITE_OWNER, GENERIC_ALL, GENERIC_WRITE
	keyWriteMask  = 0x2 | 0x4 | 0x20 | 0x10000 | 0x40000 | 0x80000 | 0x10000000 | 0x40000000 // set value, create sub key, create link, DELETE, WRITE_DAC, WRITE_OWNER, GENERIC_*
)

// checkSD: owner trusted, and no other principal may write the object itself. Inherit-only
// entries do not apply to the object and are skipped.
func checkSD(name string, sd *windows.SECURITY_DESCRIPTOR, writeMask uint32) error {
	owner, _, err := sd.Owner()
	if err != nil || !trustedSID(owner) {
		return fmt.Errorf("%s is not owned by SYSTEM, Administrators or TrustedInstaller", name)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return fmt.Errorf("%s has no access list (everybody may write it)", name)
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return fmt.Errorf("%s: its access list cannot be read", name)
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE, 9: // 9 = ACCESS_ALLOWED_CALLBACK_ACE, same layout
		default:
			return fmt.Errorf("%s has an unusual access entry", name)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if uint32(ace.Mask)&writeMask != 0 && !trustedSID(sid) {
			who := sid.String()
			if a, d, _, err := sid.LookupAccount(""); err == nil {
				who = d + `\` + a
			}
			return fmt.Errorf("%s is writable by %s", name, who)
		}
	}
	return nil
}

func localCheckSecure(p string) error {
	fi, err := os.Lstat(p)
	if err != nil {
		return fmt.Errorf("%s cannot be read", p)
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return fmt.Errorf("%s is a link or junction", p)
	}
	if a, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok && a.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%s is a reparse point", p)
	}
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("%s: its permissions cannot be read", p)
	}
	return checkSD(p, sd, fileWriteMask)
}

func finalPathOfHandle(h windows.Handle) (string, error) {
	buf := make([]uint16, 1024)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if int(n) > len(buf) {
		buf = make([]uint16, n)
		if n, err = windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0); err != nil {
			return "", err
		}
	}
	s := windows.UTF16ToString(buf[:n])
	if strings.HasPrefix(s, `\\?\UNC\`) {
		return `\\` + s[8:], nil
	}
	return strings.TrimPrefix(s, `\\?\`), nil
}

// localFinalPath opens p (following links, as a program would) and returns where it really is.
func localFinalPath(p string) (string, error) {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(u, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	return finalPathOfHandle(h)
}

func localPathEqual(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

func localSameExe(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	fa, err1 := localFinalPath(a)
	fb, err2 := localFinalPath(b)
	return err1 == nil && err2 == nil && strings.EqualFold(fa, fb)
}

func regKeyCheck(k registry.Key, name string) error {
	sd, err := windows.GetSecurityInfo(windows.Handle(k), windows.SE_REGISTRY_KEY, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("%s: its permissions cannot be read", name)
	}
	return checkSD(name, sd, keyWriteMask)
}

func localReadOffers() []addonOfferRaw {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, offerRegPath, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return nil
	}
	defer root.Close()
	rootErr := regKeyCheck(root, `HKLM\`+offerRegPath)
	names, _ := root.ReadSubKeyNames(50)
	out := []addonOfferRaw{}
	for _, n := range names {
		raw := addonOfferRaw{ID: n}
		k, err := registry.OpenKey(root, n, registry.READ|registry.WOW64_64KEY)
		if err != nil {
			raw.Err = err
			out = append(out, raw)
			continue
		}
		raw.Err = rootErr
		if raw.Err == nil {
			raw.Err = regKeyCheck(k, `HKLM\`+offerRegPath+`\`+n)
		}
		get := func(v string) string {
			s, _, _ := k.GetStringValue(v)
			if len(s) > 1024 {
				s = s[:1024]
			}
			return s
		}
		raw.Path, raw.Version, raw.Name, raw.Exe, raw.Target, raw.Instance = get("Path"), get("Version"), get("Name"), get("Exe"), get("Target"), get("Instance")
		k.Close()
		out = append(out, raw)
	}
	return out
}

// ── the process behind a loopback connection (iphlpapi) ───────────────

var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
)

const (
	tcpTableOwnerPIDListener    = 3
	tcpTableOwnerPIDConnections = 4
	tcpStateEstablished         = 5
)

type tcpOwnerRow struct {
	State, LocalAddr, LocalPort, RemoteAddr, RemotePort, PID uint32
}

func tcpTable(class uint32) ([]tcpOwnerRow, error) {
	var size uint32
	for i := 0; i < 5; i++ {
		var buf []byte
		var p uintptr
		if size > 0 {
			buf = make([]byte, size)
			p = uintptr(unsafe.Pointer(&buf[0]))
		}
		r, _, _ := procGetExtendedTcpTable.Call(p, uintptr(unsafe.Pointer(&size)), 0, uintptr(windows.AF_INET), uintptr(class), 0)
		if r == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || buf == nil {
			continue
		}
		if r != 0 {
			return nil, syscall.Errno(r)
		}
		n := binary.LittleEndian.Uint32(buf[:4])
		rowSize := uint32(unsafe.Sizeof(tcpOwnerRow{}))
		if 4+n*rowSize > uint32(len(buf)) {
			return nil, fmt.Errorf("short TCP table")
		}
		out := make([]tcpOwnerRow, n)
		for j := uint32(0); j < n; j++ {
			out[j] = *(*tcpOwnerRow)(unsafe.Pointer(&buf[4+j*rowSize]))
		}
		return out, nil
	}
	return nil, fmt.Errorf("the TCP table cannot be read")
}

// rowIP turns a DWORD in network order into an IP; rowPort the low word in network order.
func rowIP(v uint32) net.IP {
	ip := make(net.IP, 4)
	binary.LittleEndian.PutUint32(ip, v)
	return ip
}

func rowPort(v uint32) int { return int((v&0xff)<<8 | (v>>8)&0xff) }

func processImage(pid uint32) (string, *windows.SID, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", nil, fmt.Errorf("process %d cannot be opened", pid)
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", nil, fmt.Errorf("the program of process %d cannot be read", pid)
	}
	img := windows.UTF16ToString(buf[:n])
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return img, nil, nil
	}
	defer tok.Close()
	tu, err := tok.GetTokenUser()
	if err != nil {
		return img, nil, nil
	}
	sid, err := tu.User.Sid.Copy()
	if err != nil {
		return img, nil, nil
	}
	return img, sid, nil
}

func localConnPeer(conn net.Conn) (localPeer, error) {
	la, ok1 := conn.LocalAddr().(*net.TCPAddr)
	ra, ok2 := conn.RemoteAddr().(*net.TCPAddr)
	if !ok1 || !ok2 {
		return localPeer{}, fmt.Errorf("not a TCP connection")
	}
	rows, err := tcpTable(tcpTableOwnerPIDConnections)
	if err != nil {
		return localPeer{}, err
	}
	for _, r := range rows {
		if r.State != tcpStateEstablished || rowPort(r.LocalPort) != ra.Port || rowPort(r.RemotePort) != la.Port ||
			!rowIP(r.LocalAddr).Equal(ra.IP) || !rowIP(r.RemoteAddr).Equal(la.IP) {
			continue
		}
		img, sid, err := processImage(r.PID)
		if err != nil {
			return localPeer{}, err
		}
		p := localPeer{Exe: img}
		if sid != nil {
			p.Owner = sid.String()
			p.OwnerName = p.Owner
			if a, d, _, err := sid.LookupAccount(""); err == nil {
				p.OwnerName = d + `\` + a
			}
		}
		return p, nil
	}
	return localPeer{}, fmt.Errorf("the other end of the connection was not found")
}

func localListenerExes(port int) ([]string, error) {
	rows, err := tcpTable(tcpTableOwnerPIDListener)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		ip := rowIP(r.LocalAddr)
		if rowPort(r.LocalPort) != port || !(ip.Equal(net.IPv4(127, 0, 0, 1)) || ip.Equal(net.IPv4zero)) {
			continue
		}
		img, _, err := processImage(r.PID)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

// ── Change 3: the address in the registry ───────────────

func localURLKey(service bool) registry.Key {
	if service {
		return registry.LOCAL_MACHINE
	}
	return registry.CURRENT_USER
}

func localURLWrite(u string, service bool) error {
	k, _, err := registry.CreateKey(localURLKey(service), wrmRegPath, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("Url", u)
}

func localURLDelete(service bool) error {
	k, err := registry.OpenKey(localURLKey(service), wrmRegPath, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return nil
	}
	defer k.Close()
	if err := k.DeleteValue("Url"); err != nil && err != registry.ErrNotExist && err != syscall.ERROR_FILE_NOT_FOUND {
		return err
	}
	return nil
}
