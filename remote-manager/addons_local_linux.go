//go:build linux

package main

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Linux: offers are /etc/wrm/addon-offers.d/<id>.json, root-owned and writable by root only.
var addonOfferDir = "/etc/wrm/addon-offers.d"

// addonOfferRootUID is the owner that counts as the computer's administrator (tests override it).
var addonOfferRootUID = 0

func localOffersSupported() bool { return true }

func addonOfferBases() []string {
	if addonOfferBasesOverride != nil {
		return addonOfferBasesOverride
	}
	return []string{"/opt", "/usr"}
}

// localCheckSecure: not a link, owned by the administrator (root), not writable by group or others.
func localCheckSecure(p string) error {
	fi, err := os.Lstat(p)
	if err != nil {
		return fmt.Errorf("%s cannot be read", p)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link", p)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: owner unknown", p)
	}
	if int(st.Uid) != addonOfferRootUID {
		return fmt.Errorf("%s is not owned by root", p)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s is writable by others than root", p)
	}
	return nil
}

func localFinalPath(p string) (string, error) { return filepath.EvalSymlinks(p) }

func localPathEqual(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }

func localSameExe(a, b string) bool { return a != "" && filepath.Clean(a) == filepath.Clean(b) }

func localReadOffers() []addonOfferRaw {
	entries, err := os.ReadDir(addonOfferDir)
	if err != nil {
		return nil
	}
	dirErr := localCheckSecure(addonOfferDir)
	if dirErr == nil {
		dirErr = localCheckSecure(filepath.Dir(addonOfferDir))
	}
	out := []addonOfferRaw{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		if len(out) >= 50 {
			break
		}
		raw := addonOfferRaw{ID: strings.TrimSuffix(name, ".json")}
		p := filepath.Join(addonOfferDir, name)
		err := dirErr
		if err == nil {
			err = localCheckSecure(p)
		}
		if err != nil {
			raw.Err = err
			out = append(out, raw)
			continue
		}
		f, ferr := os.Open(p)
		if ferr != nil {
			raw.Err = ferr
			out = append(out, raw)
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(f, 16<<10))
		f.Close()
		if jerr := json.Unmarshal(b, &raw); jerr != nil {
			raw.Err = fmt.Errorf("%s is not valid JSON", p)
		}
		raw.ID = strings.TrimSuffix(name, ".json")
		out = append(out, raw)
	}
	return out
}

// ── the process behind a loopback connection (/proc) ───────────────

type procTCPRow struct {
	local, remote *net.TCPAddr
	state         string
	uid           string
	inode         string
}

func procParseAddr(s string) *net.TCPAddr {
	h, p, ok := strings.Cut(s, ":")
	if !ok {
		return nil
	}
	port, err := strconv.ParseUint(p, 16, 16)
	if err != nil {
		return nil
	}
	raw, err := hex.DecodeString(h)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return nil
	}
	// The kernel prints each 32-bit word of the address in host byte order.
	ip := make(net.IP, len(raw))
	for i := 0; i < len(raw); i += 4 {
		w := binary.BigEndian.Uint32(raw[i : i+4])
		binary.NativeEndian.PutUint32(ip[i:i+4], w)
	}
	return &net.TCPAddr{IP: ip, Port: int(port)}
}

func procTCPRows() ([]procTCPRow, error) {
	var out []procTCPRow
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		fh, err := os.Open(f)
		if err != nil {
			if f == "/proc/net/tcp" {
				return nil, err
			}
			continue
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fs := strings.Fields(sc.Text())
			if len(fs) < 10 {
				continue
			}
			l, r := procParseAddr(fs[1]), procParseAddr(fs[2])
			if l == nil || r == nil {
				continue
			}
			out = append(out, procTCPRow{local: l, remote: r, state: fs[3], uid: fs[7], inode: fs[9]})
		}
		fh.Close()
	}
	return out, nil
}

func sameTCPAddr(a, b *net.TCPAddr) bool {
	return a.Port == b.Port && a.IP.Equal(b.IP)
}

// procPIDsOfInode lists the processes that hold socket inode.
func procPIDsOfInode(inode string) []int {
	want := "socket:[" + inode + "]"
	procs, _ := os.ReadDir("/proc")
	var pids []int
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err != nil {
			continue
		}
		dir := "/proc/" + p.Name() + "/fd"
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			if l, err := os.Readlink(dir + "/" + fd.Name()); err == nil && l == want {
				pids = append(pids, pid)
				break
			}
		}
	}
	return pids
}

// procExeOfInode returns the program holding a socket; every holder must run the same one.
func procExeOfInode(inode string) (string, error) {
	pids := procPIDsOfInode(inode)
	if len(pids) == 0 {
		return "", fmt.Errorf("no process found for the socket (WRM may lack the rights to see it)")
	}
	exe := ""
	for _, pid := range pids {
		e, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
		if err != nil {
			return "", fmt.Errorf("the program of process %d cannot be read", pid)
		}
		if exe != "" && e != exe {
			return "", fmt.Errorf("the socket is shared by different programs")
		}
		exe = e
	}
	return exe, nil
}

func localConnPeer(conn net.Conn) (localPeer, error) {
	la, ok1 := conn.LocalAddr().(*net.TCPAddr)
	ra, ok2 := conn.RemoteAddr().(*net.TCPAddr)
	if !ok1 || !ok2 {
		return localPeer{}, fmt.Errorf("not a TCP connection")
	}
	// A connection still waiting in the listener's queue has no inode yet.
	for i := 0; i < 50; i++ {
		rows, err := procTCPRows()
		if err != nil {
			return localPeer{}, err
		}
		for _, r := range rows {
			if r.state == "01" && sameTCPAddr(r.local, ra) && sameTCPAddr(r.remote, la) && r.inode != "0" {
				exe, err := procExeOfInode(r.inode)
				if err != nil {
					return localPeer{}, err
				}
				p := localPeer{Exe: exe, Owner: r.uid, OwnerName: "uid " + r.uid}
				if u, err := user.LookupId(r.uid); err == nil {
					p.OwnerName = u.Username
				}
				return p, nil
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return localPeer{}, fmt.Errorf("the other end of the connection was not found")
}

// localListenerExes lists the programs of every socket listening on port at 127.0.0.1 or
// on all addresses (IPv6 sockets on :: accept IPv4 too).
func localListenerExes(port int) ([]string, error) {
	rows, err := procTCPRows()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if r.state != "0A" || r.local.Port != port {
			continue
		}
		ip := r.local.IP
		if !(ip.Equal(net.IPv4(127, 0, 0, 1)) || ip.IsUnspecified() || ip.Equal(net.IPv4zero)) {
			continue
		}
		exe, err := procExeOfInode(r.inode)
		if err != nil {
			return nil, err
		}
		out = append(out, exe)
	}
	return out, nil
}

// ── Change 3: the address file ───────────────

func localURLPath(service bool) string {
	if service || os.Geteuid() == 0 {
		return "/etc/wrm/url"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "wrm", "url")
}

func localURLWrite(u string, service bool) error {
	p := localURLPath(service)
	if p == "" {
		return fmt.Errorf("no home folder")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(u+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func localURLDelete(service bool) error {
	p := localURLPath(service)
	if p == "" {
		return nil
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
