package main

// PowerShell remoting against a real Windows (WRM_REAL_WINRM, prepared by
// tools/real-systems/winrm.ps1). The test runs on that computer itself.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func realWinRM(t *testing.T) winrmTarget {
	t.Helper()
	host := os.Getenv("WRM_REAL_WINRM")
	if host == "" {
		t.Skip("WRM_REAL_WINRM is not set, see tools/real-systems/winrm.ps1")
	}
	return winrmTarget{Host: host, Port: 5985, User: "wrm-admin", Password: os.Getenv("WRM_REAL_WINRM_PASSWORD"),
		Dial: func(ctx context.Context, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		}}
}

func (t winrmTarget) secure(pin string) winrmTarget {
	t.Port, t.HTTPS, t.Verify, t.Pin = 5986, true, true, pin
	return t
}

func wantPS(t *testing.T, target winrmTarget, script string, code int, text string) string {
	t.Helper()
	out, got, err := winrmRunPS(context.Background(), target, script, time.Minute)
	if err != nil || got != code || !strings.Contains(out, text) {
		t.Errorf("%s\n\tcode %d (want %d), error %v, output without %q:\n%s", truncateStr(script, 200), got, code, err, text, truncateStr(out, 1500))
	}
	return out
}

func TestRealWinRMSignIn(t *testing.T) {
	d := realWinRM(t)
	info, err := winrmFetchCert(context.Background(), d.secure(""))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("certificate: %+v", info)
	pin := info.Pin

	name, _ := os.Hostname()
	for what, target := range map[string]winrmTarget{"HTTP": d, "HTTPS with a pin": d.secure(pin)} {
		for _, user := range []string{"wrm-admin", `.\wrm-admin`, name + `\wrm-admin`} {
			target.User, target.Domain = winrmSplitUser(user, "")
			if out := wantPS(t, target, "whoami", 0, `\wrm-admin`); out == "" {
				t.Errorf("%s as %s", what, user)
			}
		}
		target.User, target.Domain = "wrm-allowed", ""
		wantPS(t, target, "whoami", 0, `\wrm-allowed`)
		for _, user := range []string{"wrm-remote", "wrm-plain"} { // the first one is in Remote Management Users
			target.User = user
			if _, _, err := winrmRunPS(context.Background(), target, "whoami", time.Minute); err == nil || !strings.Contains(err.Error(), "winrm configSDDL") {
				t.Errorf("%s: %s has no right to a shell: %v", what, user, err)
			}
		}
		for _, c := range [][2]string{{"wrm-admin", "wrong"}, {"nobody", d.Password}} {
			bad := target
			bad.User, bad.Password = c[0], c[1]
			_, _, err := winrmRunPS(context.Background(), bad, "whoami", time.Minute)
			t.Logf("%s, %s: %v", what, c[0], err)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "refused") && !strings.Contains(strings.ToLower(err.Error()), "denied") && !strings.Contains(strings.ToLower(err.Error()), "password") {
				t.Errorf("%s: a wrong login as %s: %v", what, c[0], err)
			}
		}
	}
	for what, target := range map[string]winrmTarget{"no pin": d.secure(""), "another pin": d.secure(strings.Repeat("ab", 32))} {
		_, _, err := winrmRunPS(context.Background(), target, "whoami", time.Minute)
		t.Logf("%s: %v", what, err)
		if err == nil {
			t.Errorf("%s: the certificate was accepted", what)
		}
	}
}

func TestRealWinRMScripts(t *testing.T) {
	d := realWinRM(t)
	for _, c := range []struct {
		script string
		code   int
		text   string
	}{
		{"'čćšđž ČĆŠĐŽ € 日本 😀'", 0, "čćšđž ČĆŠĐŽ € 日本 😀"},
		{"cmd /c echo čćšđž", 0, "čćšđž"},
		{"\"a`tb\"; 'two'", 0, "a\tb\ntwo"},
		{"exit 3", 3, ""},
		{"cmd /c exit 5", 5, ""},
		{"throw 'broken č'", 1, "ERROR: broken č"},
		{"Write-Error 'soft'; 'after'", 1, "after"},
		{`Get-Item C:\no-such-folder`, 1, "no-such-folder"},
		{"if (", 1, "ERROR"},
		{"Read-Host 'name'", 1, "ERROR"},
		{"[Console]::Error.WriteLine('from stderr č')", 0, "from stderr č"},
		{"Write-Host 'host'; Write-Warning 'warning č'; Write-Verbose 'v' -Verbose", 0, "WARNING: warning č"},
		{"Write-Host 'host'; Write-Warning 'warning'; Write-Verbose 'v' -Verbose", 0, "VERBOSE: v"},
		{"Write-Host 'host'; Write-Warning 'warning'", 0, "host"},
		{"Write-Warning \"no setup_x64.dll`ttab 😀\"", 0, "WARNING: no setup_x64.dll\ttab 😀"},
		{"1..80 | % { Write-Verbose \"v $_\" -Verbose }; [Console]::Error.WriteLine('tool: a < b & c failed'); 1..80 | % { Write-Warning \"w $_\" }", 0, "tool: a < b & c failed"},
		{"1..80 | % { Write-Verbose \"v $_\" -Verbose }; [Console]::Error.WriteLine('tool: a < b & c failed'); 1..80 | % { Write-Warning \"w $_\" }", 0, "WARNING: w 80"},
		{"Write-Progress 'x'; 'no progress'", 0, "no progress"},
		{"$x = @'\nhere ' \" $(1+1) `\n'@\n$x", 0, "here ' \" $(1+1) `"},
		{"Start-Sleep 25; 'awake'", 0, "awake"}, // longer than one Receive waits
		{"", 0, ""},
	} {
		wantPS(t, d, c.script, c.code, c.text)
	}
	long := "'" + strings.Repeat("dugačak redak ", 20) + "'\n"
	if out := wantPS(t, d, strings.Repeat(long, 500)+"'last'", 0, "last"); strings.Count(out, "dugačak") != 10000 {
		t.Errorf("a script of %d characters: %d words", len(long)*500, strings.Count(out, "dugačak"))
	}
	if out := wantPS(t, d, "1..60000 | ForEach-Object { 'line ' + $_ + ' ' + ('x' * 100) }", 0, "line 1 "); len(out) > winrmOutputMax+200 || len(out) < winrmOutputMax/2 {
		t.Errorf("a big output: %d bytes", len(out))
	}
}

func TestRealWinRMStop(t *testing.T) {
	d := realWinRM(t)
	left := func(mark string) string {
		return wantPS(t, d, "@(Get-CimInstance Win32_Process -Filter \"Name='ping.exe'\" | Where-Object { $_.CommandLine -like '*"+mark+"*' }).Count", 0, "")
	}
	start := time.Now()
	if _, _, err := winrmRunPS(context.Background(), d, "ping -n 99 127.0.0.77", 8*time.Second); err == nil || !strings.Contains(err.Error(), "did not finish") || time.Since(start) > 20*time.Second {
		t.Errorf("time limit: %v after %s", err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(6*time.Second, cancel)
	if _, _, err := winrmRunPS(ctx, d, "ping -n 99 127.0.0.78", time.Minute); err == nil || time.Since(start) > 30*time.Second {
		t.Errorf("stopped: %v", err)
	}
	for _, mark := range []string{"127.0.0.77", "127.0.0.78"} {
		n := ""
		for range 15 {
			if n = left(mark); n == "0" {
				break
			}
			time.Sleep(2 * time.Second)
		}
		if n != "0" {
			t.Errorf("%s: the stopped command still runs (%s)", mark, n)
		}
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() { wantPS(t, d, fmt.Sprintf("Start-Sleep 1; 'run %d'", i), 0, fmt.Sprintf("run %d", i)) })
	}
	wg.Wait()
	if out := wantPS(t, d, "@(Get-WSManInstance -ResourceURI shell -Enumerate | Where-Object { $_.Owner -like '*wrm-admin' }).Count", 0, ""); out != "1" {
		t.Errorf("shells left open: %s", out)
	}
}

// Every tool of the AI for Windows servers, with the files an administrator may have.
func TestRealWinRMTools(t *testing.T) {
	d := realWinRM(t)
	if runtime.GOOS != "windows" {
		t.Skip("the files are made on this computer")
	}
	root := `C:\wrm real č [test]`
	os.RemoveAll(root)
	t.Cleanup(func() { os.RemoveAll(root) })
	write := func(name string, data []byte) {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	utf16le := []byte{0xff, 0xfe}
	for _, r := range "utf16 čćšđž needle\r\n" {
		utf16le = append(utf16le, byte(r), byte(r>>8))
	}
	write("app.log", []byte("one\r\ntwo čćšđž Needle\r\nlast ščž\r\n"))
	write("bom.log", append([]byte{0xef, 0xbb, 0xbf}, "bom čćšđž needle\r\n"...))
	write("wide.log", utf16le)
	write("ansi.log", []byte("ansi caf\xe9 needle\r\n"))
	write(`sub dir\it's $HOME `+"`x`"+`.log`, []byte("quoted needle\r\n"))
	write(`sub dir\secret.pem`, []byte("needle in a key\r\n"))
	write("cut.log", []byte("needle čćšđž before a broken byte \xe9 and a cut letter \xc4"))
	write(`sub dir\deep\deeper.log`, []byte("deep needle\r\n"))
	write("empty.log", nil)
	os.Symlink(filepath.Join(root, `sub dir\secret.pem`), filepath.Join(root, "current.log"))
	if err := os.Symlink(filepath.Join(root, "sub dir"), filepath.Join(root, "link")); err != nil {
		t.Logf("no symbolic link: %v", err)
	}
	s := &aiSession{}
	run := func(name string, in aiToolInput, code int, texts ...string) string {
		t.Helper()
		pl, err := s.planWindows(name, in)
		if err != nil {
			t.Errorf("%s %+v: %v", name, in, err)
			return ""
		}
		out, got, err := winrmRunPS(context.Background(), d, pl.Script, 3*time.Minute)
		if err != nil || got != code {
			t.Errorf("%s (%s): code %d, %v\n%s", name, pl.Display, got, err, truncateStr(out, 3000))
		}
		for _, text := range texts {
			if !strings.Contains(out, text) {
				t.Errorf("%s (%s): no %q in\n%s", name, pl.Display, text, truncateStr(out, 3000))
			}
		}
		return out
	}
	run("win_system_info", aiToolInput{}, 0, "System: Microsoft Windows", "PowerShell: 5.1", "days.hours", "MB free")
	run("win_event_log", aiToolInput{}, 0, "20")
	run("win_event_log", aiToolInput{Log: "Application", Level: "information", Hours: 200, Grep: "e", Limit: 5}, 0, "20")
	run("win_event_log", aiToolInput{Provider: "Service Control Manager", EventID: 7036, Hours: 900}, 0)
	run("win_event_log", aiToolInput{EventID: 64999, Hours: 1}, 0, "No matching events in the last 1 hours.")
	run("win_event_log", aiToolInput{Log: "No-Such-Log"}, 1, "ERROR")
	run("win_services", aiToolInput{}, 0, "WinRM", "Running")
	run("win_services", aiToolInput{Name: "WinRM"}, 0, "Depends on: ", "PathName")
	run("win_services", aiToolInput{Name: "Win*"}, 0, "WinRM")
	run("win_services", aiToolInput{Name: "no such"}, 0, "No service matches")
	run("win_services", aiToolInput{Filter: "problems"}, 0)
	run("win_disks", aiToolInput{}, 0, "C:", "Free GB")
	run("win_processes", aiToolInput{}, 0, "ProcessName")
	run("win_processes", aiToolInput{Sort: "mem", Name: "sv*", Limit: 3}, 0, "svchost")
	run("win_network", aiToolInput{}, 0, "5985", "0.0.0.0")
	run("win_files", aiToolInput{Path: root}, 0, "WRM-REAL "+root, "app.log", "sub dir")
	run("win_files", aiToolInput{Path: root, Recurse: true, Filter: "*.log"}, 0, "it's $HOME `x`.log")
	run("win_files", aiToolInput{Path: root + `\app.log`}, 0, "two čćšđž Needle", "last ščž")
	run("win_files", aiToolInput{Path: root + `\app.log`, Grep: "ČĆ"}, 0, "2: two čćšđž Needle")
	run("win_files", aiToolInput{Path: root + `\bom.log`}, 0, "bom čćšđž needle")
	run("win_files", aiToolInput{Path: root + `\wide.log`}, 0, "utf16 čćšđž needle")
	run("win_files", aiToolInput{Path: root + `\ansi.log`}, 0, "ansi café needle")
	run("win_files", aiToolInput{Path: root + `\empty.log`}, 0, "(0 bytes")
	found := run("win_files", aiToolInput{Path: root, Grep: "needle"}, 0, "two čćšđž Needle", "bom čćšđž needle", "utf16 čćšđž needle", "ansi café needle", "quoted needle", "needle čćšđž before", "deep needle")
	if strings.Contains(found, "in a key") || strings.Contains(found, `\link\`) {
		t.Errorf("the search read a key or followed a link:\n%s", found)
	}
	run("win_files", aiToolInput{Path: root, Grep: "needle", Filter: "*.pem,*.log"}, 0, "quoted needle")
	run("win_files", aiToolInput{Path: root + `\link\secret.pem`}, 1, "link or junction")
	run("win_files", aiToolInput{Path: root + `\link\deep\deeper.log`}, 1, "link or junction")
	run("win_files", aiToolInput{Path: root + `\link\deep`, Grep: "needle"}, 1, "link or junction")
	run("win_files", aiToolInput{Path: root + `\cut.log`, Grep: "čćš"}, 0, "needle čćšđž before")
	run("win_files", aiToolInput{Path: root + `\nothing`}, 1, "No such file or folder")
	run("win_files", aiToolInput{Path: `C:\Windows\System32\drivers\etc\hosts`}, 0, "File: ")
	sec := run("win_security_check", aiToolInput{}, 0, "== System ==", "== SMB server ==", "Network Level Authentication required", "== Antivirus ==", "wrm-admin", "LmCompatibilityLevel")
	if strings.Contains(sec, "ERROR:") {
		t.Errorf("the security check has errors:\n%s", sec)
	}
	t.Log(sec)
}

// The lists of ai_winrm_cmdlets.go against the cmdlets of a real Windows: a name that means
// something else there would let a command run without a question that should ask.
func TestRealWinRMCmdletTable(t *testing.T) {
	d := realWinRM(t)
	names := []string{}
	for n := range psCmdlets {
		names = append(names, n)
	}
	sort.Strings(names)
	var list []struct {
		Name, Real, Kind string
		Params           []struct {
			Name    string
			Aliases []string
			Switch  bool
		}
		Order [][]string // the parameters that need no name, for each set of parameters
	}
	for len(names) > 0 {
		n := min(40, len(names))
		script := "$out = foreach ($n in " + psList(strings.Join(names[:n], ",")) + `) {
  # "?" is an alias, and a pattern for Get-Command
  $c = if (Test-Path -LiteralPath "Alias:$n") { Get-Item -LiteralPath "Alias:$n" } else { Get-Command $n -ErrorAction SilentlyContinue | Select-Object -First 1 }
  $kind = "$($c.CommandType)"
  while ($c -and $c.CommandType -eq 'Alias') { $c = $c.ResolvedCommand }
  $ps = @(); if ($c -and $c.Parameters) { $ps = @(foreach ($p in $c.Parameters.Values) {
    @{Name = $p.Name; Aliases = @($p.Aliases); Switch = [bool]$p.SwitchParameter} }) }
  $order = @(); if ($c) { $order = @(foreach ($set in $c.ParameterSets) { ,@($set.Parameters | Where-Object { $_.Position -ge 0 } | Sort-Object Position | ForEach-Object { $_.Name }) }) }
  @{Name = $n; Real = "$($c.Name)"; Kind = $kind; Params = $ps; Order = $order}
}
[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes((ConvertTo-Json @($out) -Depth 6 -Compress)))`
		names = names[n:]
		out, code, err := winrmRunPS(context.Background(), d, script, 3*time.Minute)
		raw, derr := decodeBase64Any(strings.Join(strings.Fields(out), ""))
		if err != nil || code != 0 || derr != nil {
			t.Fatalf("%d %v %v\n%s", code, err, derr, truncateStr(out, 2000))
		}
		var part = list[:0:0]
		if err := json.Unmarshal(raw, &part); err != nil {
			t.Fatal(err)
		}
		list = append(list, part...)
	}
	missing := []string{}
	for _, real := range list {
		s := psCmdlets[real.Name]
		if real.Real == "" {
			missing = append(missing, real.Name)
			continue
		}
		if real.Kind == "Alias" && psCmdlets[strings.ToLower(real.Real)] != s {
			t.Errorf("%s stands for %s on Windows, not for what the list says", real.Name, real.Real)
			continue
		}
		means, switches := map[string]string{}, map[string]bool{}
		for _, p := range real.Params {
			switches[strings.ToLower(p.Name)] = p.Switch
			for _, a := range append(p.Aliases, p.Name) {
				means[strings.ToLower(a)] = strings.ToLower(p.Name)
			}
		}
		for n, p := range s.names {
			switch {
			case means[n] == "":
				t.Logf("%s has no parameter -%s", real.Real, n)
			case means[p] != "" && means[n] != means[p]:
				t.Errorf("%s: -%s means -%s on Windows, the list says -%s", real.Real, n, means[n], p)
			case switches[means[n]] != (s.kinds[p] == psFlag):
				t.Errorf("%s: -%s is a switch: %v on Windows, %v in the list", real.Real, n, switches[means[n]], s.kinds[p] == psFlag)
			}
		}
		// A shortened name: Windows takes it when only one parameter starts with it.
		for full := range means {
			for i := 1; i < len(full); i++ {
				short := full[:i]
				hits := []string{}
				for n, p := range means {
					if strings.HasPrefix(n, short) && !slices.Contains(hits, p) {
						hits = append(hits, p)
					}
				}
				if means[short] != "" || len(hits) != 1 {
					continue
				}
				if p, why := s.param(short); why == "" && means[p] != "" && means[p] != hits[0] {
					t.Errorf("%s: -%s is short for -%s on Windows, the list takes it for -%s", real.Real, short, hits[0], p)
				}
			}
		}
		for i, p := range s.pos {
			at := []string{}
			for _, order := range real.Order {
				if i < len(order) && !slices.Contains(at, strings.ToLower(order[i])) {
					at = append(at, strings.ToLower(order[i]))
				}
			}
			switch {
			case len(at) == 0:
				t.Logf("%s takes no word %d without a name (the list says -%s)", real.Real, i+1, p)
			case means[p] != "" && !slices.Contains(at, means[p]):
				t.Errorf("%s: word %d is %v on Windows, the list says -%s", real.Real, i+1, at, p)
			}
		}
	}
	t.Logf("%d names checked; not on this Windows: %s", len(list)-len(missing), strings.Join(missing, " "))
}
