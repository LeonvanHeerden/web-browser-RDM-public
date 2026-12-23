package main

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ─── AI and MCP on Windows servers (WinRM) ───────────
//
// An RDP connection with PowerShell remoting switched on (option winrm = http | https)
// can be used by the AI assistant and by AI connections (MCP). WRM reaches the server's
// WinRM listener with the RDP connection's host, user, password and domain, and offers
// the Windows tools below instead of the SSH ones. The permission engine is the same:
// the fixed read tools run directly, run_powershell is classified (read-only cmdlets run,
// everything else needs the user's approval or the session's automatic-mode allow list),
// and destructive cmdlets are refused.

// aiTargetSQL selects the connections the AI can work on (for lists and AI connections).
const aiTargetSQL = `(protocol='SSH' OR (upper(protocol)='RDP' AND (options LIKE '%"winrm":"http"%' OR options LIKE '%"winrm":"https"%')))`

// winrmMode returns http, https or "" for a connection.
func winrmMode(c Connection) string {
	if !strings.EqualFold(c.Protocol, "RDP") || !settingBool("ai_windows") {
		return ""
	}
	m := loadDesktopOptions(c.ID)["winrm"]
	if m == "http" || m == "https" {
		return m
	}
	return ""
}

// aiConnWindows reports whether the AI reaches a connection through WinRM.
func aiConnWindows(connID int) bool {
	c, err := loadConnectionRaw(connID)
	if err != nil {
		return false
	}
	win, ok := aiTargetOK(c)
	return ok && win
}

// aiTargetOK reports whether the AI can work on a connection, and how.
func aiTargetOK(c Connection) (win bool, ok bool) {
	if isSSHProtocol(c) {
		return false, true
	}
	if winrmMode(c) != "" {
		return true, true
	}
	return false, false
}

func winrmTargetFor(c Connection) (winrmTarget, error) {
	mode := winrmMode(c)
	if mode == "" {
		return winrmTarget{}, fmt.Errorf("PowerShell remoting (WinRM) is not enabled on this connection")
	}
	return winrmTargetForMode(c, mode)
}

// winrmTargetForMode builds the target of c for mode (http or https) from its saved options.
func winrmTargetForMode(c Connection, mode string) (winrmTarget, error) {
	if c.authErr != "" {
		return winrmTarget{}, fmt.Errorf("%s", c.authErr)
	}
	opts := loadDesktopOptions(c.ID)
	host, _, err := net.SplitHostPort(ensurePort(c.Host, "RDP"))
	if err != nil {
		return winrmTarget{}, fmt.Errorf("invalid host in the connection")
	}
	t := winrmTarget{Host: host, HTTPS: mode == "https", Verify: opts["winrm_verify"] == "true", Pin: winrmPinNormalize(opts["winrm_pin"]), User: c.Username, Password: c.Password, Domain: opts["domain"]}
	t.Port = 5985
	if t.HTTPS {
		t.Port = 5986
	}
	if p, err := strconv.Atoi(opts["winrm_port"]); err == nil && p > 0 && p < 65536 {
		t.Port = p
	}
	if c.ProxyID != nil && *c.ProxyID > 0 {
		return t, fmt.Errorf("WinRM through a saved proxy is not supported; use a jump host or a direct route")
	}
	userID := c.UserID
	if c.JumpID != nil && *c.JumpID > 0 {
		jumpID := *c.JumpID
		t.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			j, err := loadConnection(jumpID)
			if err != nil {
				return nil, fmt.Errorf("jump host not found")
			}
			j.caActor = c.caActor
			cl, err := dialSSH(c.hop(j), nil)
			if err != nil {
				return nil, fmt.Errorf("jump host %s: %v", j.Name, err)
			}
			conn, err := cl.DialContext(ctx, "tcp", addr)
			if err != nil {
				cl.Close()
				return nil, fmt.Errorf("%s cannot reach %s: %v", j.Name, addr, err)
			}
			return &closeBoth{Conn: conn, also: cl.Close}, nil
		}
	} else {
		t.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			d := 15 * time.Second
			if dl, ok := ctx.Deadline(); ok {
				d = time.Until(dl)
			}
			return dialLocalForUser(userID, "tcp", addr, d)
		}
	}
	return t, nil
}

type closeBoth struct {
	net.Conn
	also func() error
}

func (c *closeBoth) Close() error {
	err := c.Conn.Close()
	c.also()
	return err
}

// execWindows runs a PowerShell script on the session's Windows server.
func (s *aiSession) execWindows(ctx context.Context, script string, timeout time.Duration) (string, int, error) {
	if timeout <= 0 {
		timeout = time.Duration(settingInt("ai_command_timeout_seconds")) * time.Second
	}
	c, err := loadConnection(s.ConnID)
	if err != nil {
		return "", -1, fmt.Errorf("the connection is gone")
	}
	c.caActor, c.by = sshCAActorForAI(s), &s.access
	t, err := winrmTargetFor(c)
	if err != nil {
		return "", -1, err
	}
	return winrmRunPS(ctx, t, script, timeout)
}

// gatherWindows reads the Windows version and the login for the system prompt.
func (s *aiSession) gatherWindows(ctx context.Context) (string, error) {
	out, _, err := s.execWindows(ctx, `$o = Get-CimInstance Win32_OperatingSystem
"$($o.Caption) $($o.Version) $($o.OSArchitecture)"
"PowerShell $($PSVersionTable.PSVersion)"
"WRM-USER $env:USERDOMAIN\$env:USERNAME"
"WRM-HOME $env:USERPROFILE"`, 40*time.Second)
	return out, err
}

// psQuote quotes a value as a PowerShell single-quoted string.
func psQuote(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }

var (
	reWinLog     = regexp.MustCompile(`^[A-Za-z0-9 /_.()-]{1,160}$`)
	reWinName    = regexp.MustCompile(`^[A-Za-z0-9 _.$@*?()-]{1,160}$`)
	reWinProcess = regexp.MustCompile(`^[A-Za-z0-9 _.*?-]{1,100}$`)
	reWinPath    = regexp.MustCompile(`^[A-Za-z]:\\`)
	reWinFilter  = regexp.MustCompile(`^[A-Za-z0-9_.*?, -]{1,200}$`)
)

// aiWinReadDeny are Windows files the assistant does not read without the user's approval:
// registry hives with password hashes, the AD database, answer files and key stores.
var aiWinReadDeny = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`(?i)\\system32\\config\\(sam|security|system)(\.|$)`), "registry hive with password hashes"},
	{regexp.MustCompile(`(?i)\\ntds\.dit$|\\ntds\\`), "Active Directory database"},
	{regexp.MustCompile(`(?i)(unattend|autounattend|sysprep)\.(xml|inf)$|\\panther\\`), "Windows setup answer file (may hold passwords)"},
	{regexp.MustCompile(`(?i)\.(pfx|p12|pem|key|kdbx|ppk|rdg|vhdx?)$`), "key, certificate or password store"},
	{regexp.MustCompile(`(?i)\\microsoft\\(protect|credentials|crypto)\\`), "Windows credential store"},
	{regexp.MustCompile(`(?i)web\.config$|applicationhost\.config$`), "configuration with connection strings or passwords"},
}

func aiWinReadDenied(p string) string {
	for _, r := range aiWinReadDeny {
		if r.re.MatchString(p) {
			return r.why
		}
	}
	return ""
}

// aiWinPath checks an absolute local Windows path (C:\…).
func aiWinPath(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "/", `\`))
	if !reWinPath.MatchString(p) {
		return "", fmt.Errorf("use an absolute Windows path such as C:\\IR")
	}
	if strings.ContainsAny(p, "\x00\r\n*?\"<>|") || len(p) > 1024 {
		return "", fmt.Errorf("invalid path")
	}
	// Forms that name a file other than the text says are refused, so the sensitive
	// file patterns see the real name: alternate data streams (web.config::$DATA),
	// 8.3 short names (C:\WINDOW~1), trailing dots or spaces that Windows drops
	// (web.config.), and . or .. components.
	if strings.Contains(p[2:], ":") {
		return "", fmt.Errorf("alternate data streams (file:stream) are not supported")
	}
	for _, part := range strings.Split(p[3:], `\`) {
		switch {
		case part == "." || part == "..":
			return "", fmt.Errorf("use a path without . or .. components")
		case reWinShortName.MatchString(part):
			return "", fmt.Errorf("use the long file name instead of the short name %s", part)
		case part != "" && strings.TrimRight(part, ". ") != part:
			return "", fmt.Errorf("a path component must not end with a dot or a space")
		}
	}
	return p, nil
}

var reWinShortName = regexp.MustCompile(`~[0-9]`)

// psWinReadDenyFilter is a PowerShell condition on $_.FullName that is true for a file the
// assistant may read: listings and searches leave out the files of aiWinReadDeny.
func psWinReadDenyFilter() string {
	var res []string
	for _, r := range aiWinReadDeny {
		res = append(res, psQuote(strings.TrimPrefix(r.re.String(), "(?i)")))
	}
	return "$f = $_.FullName; -not (@(" + strings.Join(res, ", ") + ") | Where-Object { $f -match $_ })"
}

var aiWinLevels = map[string]string{"critical": "1", "error": "1,2", "warning": "1,2,3", "information": "1,2,3,4,0", "": ""}

// planWindows turns a Windows tool call into a PowerShell script.
func (s *aiSession) planWindows(name string, in aiToolInput) (*aiPlanned, error) {
	read := func(display, script string) (*aiPlanned, error) {
		return &aiPlanned{Act: aiAction{Tool: name, Kind: "read"}, Display: display, Script: script}, nil
	}
	switch name {
	case "win_system_info":
		return read("Windows system information", `$o = Get-CimInstance Win32_OperatingSystem; $c = Get-CimInstance Win32_ComputerSystem
"Server date: " + (Get-Date -Format 'yyyy-MM-dd HH:mm:ss zzz')
"Computer: $($c.Name)   Domain: $($c.Domain)   Joined to a domain: $($c.PartOfDomain)"
"System: $($o.Caption) $($o.Version) (build $($o.BuildNumber), $($o.OSArchitecture))"
"Last boot: $($o.LastBootUpTime)   Uptime: $(((Get-Date) - $o.LastBootUpTime).ToString('d\.hh\:mm')) (days.hours:minutes)"
"Memory: {0:N0} MB total, {1:N0} MB free" -f ($o.TotalVisibleMemorySize / 1KB), ($o.FreePhysicalMemory / 1KB)
"Logical processors: $($c.NumberOfLogicalProcessors)"
"PowerShell: $($PSVersionTable.PSVersion)"
""
"Last installed updates:"
Get-HotFix | Sort-Object InstalledOn -Descending -ErrorAction SilentlyContinue | Select-Object -First 8 HotFixID, Description, InstalledOn | Format-Table -AutoSize`)
	case "win_event_log":
		log := nonEmpty(strings.TrimSpace(in.Log), "System")
		if !reWinLog.MatchString(log) {
			return nil, fmt.Errorf("invalid log name")
		}
		levels, ok := aiWinLevels[strings.ToLower(strings.TrimSpace(in.Level))]
		if !ok {
			return nil, fmt.Errorf("level must be critical, error, warning or information")
		}
		hours := aiClamp(in.Hours, 24, 1, 24*90)
		n := aiClamp(in.Limit, 50, 1, 500)
		f := "@{LogName=" + psQuote(log) + "; StartTime=(Get-Date).AddHours(-" + strconv.Itoa(hours) + ")"
		if levels != "" {
			f += "; Level=" + levels
		}
		if p := strings.TrimSpace(in.Provider); p != "" {
			if !reWinLog.MatchString(p) {
				return nil, fmt.Errorf("invalid provider name")
			}
			f += "; ProviderName=" + psQuote(p)
		}
		if in.EventID > 0 {
			f += "; Id=" + strconv.Itoa(in.EventID)
		}
		f += "}"
		max := n
		filter := ""
		if g := in.Grep; g != "" {
			if len(g) > 200 || strings.ContainsAny(g, "\x00\r\n") {
				return nil, fmt.Errorf("invalid search text")
			}
			max = 5000
			filter = " | Where-Object { $_.Message -and $_.Message.IndexOf(" + psQuote(g) + ", [StringComparison]::OrdinalIgnoreCase) -ge 0 }"
		}
		script := "try { Get-WinEvent -FilterHashtable " + f + " -MaxEvents " + strconv.Itoa(max) + " -ErrorAction Stop" + filter +
			" | Select-Object -First " + strconv.Itoa(n) +
			" | ForEach-Object { '{0:yyyy-MM-dd HH:mm:ss}  {1,-11} {2,6}  {3}' -f $_.TimeCreated, $_.LevelDisplayName, $_.Id, $_.ProviderName; " +
			"$m = ($_.Message -replace '\\s+', ' '); if ($m.Length -gt 600) { $m = $m.Substring(0, 600) + ' …' }; '    ' + $m } } " +
			"catch { if ($_.Exception.Message -match 'No events were found') { 'No matching events in the last " + strconv.Itoa(hours) + " hours.' } else { throw } }"
		disp := fmt.Sprintf("event log %s, last %dh", log, hours)
		if levels != "" {
			disp += ", " + strings.ToLower(in.Level) + " and worse"
		}
		return read(disp, script)
	case "win_services":
		nm := strings.TrimSpace(in.Name)
		if nm != "" && !reWinName.MatchString(nm) {
			return nil, fmt.Errorf("invalid service name")
		}
		sel := " | Sort-Object Name | Format-Table Name, State, StartMode, StartName, DisplayName -AutoSize"
		switch {
		case strings.EqualFold(in.Filter, "problems"):
			return read("automatic services that are not running",
				`Get-CimInstance Win32_Service | Where-Object { $_.StartMode -eq 'Auto' -and $_.State -ne 'Running' }`+sel)
		case nm != "":
			return read("service "+nm, `$s = Get-CimInstance Win32_Service | Where-Object { $_.Name -like `+psQuote(nm)+` -or $_.DisplayName -like `+psQuote(nm)+` }
if (-not $s) { 'No service matches ' + `+psQuote(nm)+` } elseif (@($s).Count -eq 1) { $s | Format-List Name, DisplayName, State, Status, StartMode, StartName, ProcessId, PathName, Description
"Depends on: " + ((Get-Service -Name $s.Name).ServicesDependedOn.Name -join ', ') } else { $s`+sel+` }`)
		}
		return read("list services", `Get-CimInstance Win32_Service`+sel)
	case "win_disks":
		return read("volumes and free space", `Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' | Format-Table DeviceID, VolumeName, FileSystem, @{n='Size GB';e={[math]::Round($_.Size/1GB,1)}}, @{n='Free GB';e={[math]::Round($_.FreeSpace/1GB,1)}}, @{n='Free %';e={if ($_.Size) {[math]::Round(100*$_.FreeSpace/$_.Size,1)}}} -AutoSize
try { Get-PhysicalDisk -ErrorAction Stop | Format-Table FriendlyName, MediaType, HealthStatus, OperationalStatus, @{n='Size GB';e={[math]::Round($_.Size/1GB,1)}} -AutoSize } catch {}`)
	case "win_processes":
		key := "CPU"
		if in.Sort == "mem" {
			key = "WorkingSet64"
		}
		n := aiClamp(in.Limit, 25, 1, 200)
		filter := ""
		if nm := strings.TrimSpace(in.Name); nm != "" {
			if !reWinProcess.MatchString(nm) {
				return nil, fmt.Errorf("invalid process name")
			}
			filter = " | Where-Object { $_.ProcessName -like " + psQuote(nm) + " }"
		}
		return read("processes by "+map[bool]string{true: "memory", false: "CPU"}[key != "CPU"],
			"Get-Process"+filter+" | Sort-Object "+key+" -Descending | Select-Object -First "+strconv.Itoa(n)+
				" | Format-Table Id, ProcessName, @{n='CPU s';e={[math]::Round($_.CPU,1)}}, @{n='Memory MB';e={[math]::Round($_.WorkingSet64/1MB,1)}}, StartTime -AutoSize")
	case "win_network":
		return read("addresses, routes and listening ports", `Get-NetIPAddress | Where-Object { $_.IPAddress -notlike 'fe80*' } | Format-Table InterfaceAlias, IPAddress, PrefixLength, AddressFamily -AutoSize
Get-NetRoute -AddressFamily IPv4 | Where-Object { $_.DestinationPrefix -eq '0.0.0.0/0' } | Format-Table InterfaceAlias, NextHop, RouteMetric -AutoSize
Get-DnsClientServerAddress -AddressFamily IPv4 | Where-Object { $_.ServerAddresses } | Format-Table InterfaceAlias, ServerAddresses -AutoSize
Get-NetTCPConnection -State Listen | Sort-Object LocalPort | Select-Object LocalAddress, LocalPort, OwningProcess, @{n='Process';e={(Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).ProcessName}} | Format-Table -AutoSize`)
	case "win_files":
		p, err := aiWinPath(in.Path)
		if err != nil {
			return nil, err
		}
		g := in.Grep
		if len(g) > 200 || strings.ContainsAny(g, "\x00\r\n") {
			return nil, fmt.Errorf("invalid search text")
		}
		filter := strings.TrimSpace(in.Filter)
		if filter != "" && !reWinFilter.MatchString(filter) {
			return nil, fmt.Errorf("invalid filter")
		}
		lines := aiClamp(in.Lines, 200, 1, 5000)
		limit := aiClamp(in.Limit, 300, 1, 3000)
		inc := "@(" + psList(nonEmpty(filter, "*")) + ")"
		incSearch := "@(" + psList(nonEmpty(filter, "*.log,*.txt,*.csv,*.xml,*.json,*.ini,*.conf,*.cfg,*.out,*.err")) + ")"
		rec := ""
		if in.Recurse || g != "" {
			rec = " -Recurse"
		}
		script := "$p = " + psQuote(p) + "\nif (-not (Test-Path -LiteralPath $p)) { throw ('No such file or folder: ' + $p) }\n$i = Get-Item -LiteralPath $p -Force\n" +
			// a link or junction on the way would hide the real file from the checks
			"$x = $i; while ($x) { if ($x.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw ('The path goes through a link or junction: ' + $x.FullName + '. Use the real path.') }; if ($x.PSIsContainer) { $x = $x.Parent } else { $x = $x.Directory } }\n" +
			"'WRM-REAL ' + $i.FullName\n" +
			"if ($i.PSIsContainer) {\n"
		if g == "" {
			script += "  $inc = " + inc + "\n  Get-ChildItem -LiteralPath $p -Force" + rec + " -ErrorAction SilentlyContinue | Where-Object { $n = $_.Name; @($inc | Where-Object { $n -like $_ }).Count -gt 0 } | Sort-Object LastWriteTime -Descending | Select-Object -First " + strconv.Itoa(limit) +
				" | Format-Table Mode, LastWriteTime, @{n='Size KB';e={if (-not $_.PSIsContainer) {[math]::Round($_.Length/1KB,1)}}}, FullName -AutoSize\n"
		} else {
			script += "  Get-ChildItem -LiteralPath $p -Force -Recurse -File -Include " + incSearch + " -ErrorAction SilentlyContinue | Where-Object { $_.Length -lt 200MB } | Where-Object { " + psWinReadDenyFilter() + " } | Select-String -SimpleMatch -Pattern " + psQuote(g) +
				" -ErrorAction SilentlyContinue | Select-Object -First " + strconv.Itoa(limit) + " | ForEach-Object { '{0}:{1}: {2}' -f $_.Path, $_.LineNumber, $_.Line.Trim() }\n"
		}
		script += "} else {\n  'File: {0}  ({1:N0} bytes, changed {2:yyyy-MM-dd HH:mm:ss})' -f $i.FullName, $i.Length, $i.LastWriteTime\n"
		if g == "" {
			script += "  Get-Content -LiteralPath $p -Tail " + strconv.Itoa(lines) + "\n"
		} else {
			script += "  Select-String -LiteralPath $p -SimpleMatch -Pattern " + psQuote(g) + " | Select-Object -Last " + strconv.Itoa(lines) + " | ForEach-Object { '{0}: {1}' -f $_.LineNumber, $_.Line }\n"
		}
		script += "}"
		disp := "files " + p
		if g != "" {
			disp = "search " + strconv.Quote(g) + " in " + p
		}
		return &aiPlanned{Act: aiAction{Tool: name, Kind: "read", Path: p}, Display: disp, Script: script}, nil
	case "win_security_check":
		pl := &aiPlanned{Act: aiAction{Tool: name, Kind: "read"}, Display: "Windows security check", Script: psSecurityCheck}
		if in.Updates {
			pl.Display += " with a search for missing updates"
			pl.Script += psMissingUpdates
			pl.Timeout = 10 * time.Minute
		}
		return pl, nil
	case "run_powershell":
		cmd := strings.TrimSpace(nonEmpty(in.Script, in.Command))
		if cmd == "" {
			return nil, fmt.Errorf("the script is empty")
		}
		if len(cmd) > psScriptMax || strings.ContainsRune(cmd, 0) {
			return nil, fmt.Errorf("the script is longer than %d characters; split it into smaller steps", psScriptMax)
		}
		return &aiPlanned{Act: aiAction{Tool: name, Kind: "powershell", Command: cmd}, Display: "PowerShell: " + cmd, Script: cmd}, nil
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

// psList quotes a comma-separated list of wildcards for -Include.
func psList(v string) string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, psQuote(p))
		}
	}
	return strings.Join(out, ",")
}

// psSecurityCheck reads the settings a hardening or vulnerability review starts with.
// Every section is read-only and tolerates missing cmdlets (Windows Server 2012 R2 and later).
const psSecurityCheck = `function Sec($t) { ''; '== ' + $t + ' ==' }
Sec 'System'
$o = Get-CimInstance Win32_OperatingSystem; $cv = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
"$($o.Caption) $($o.Version) build $($o.BuildNumber).$($cv.UBR)  release $($cv.ReleaseId)$($cv.DisplayVersion)"
"Last boot: $($o.LastBootUpTime)"
$pend = @()
if (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') { $pend += 'component servicing' }
if (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired') { $pend += 'Windows Update' }
if ((Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager' -ErrorAction SilentlyContinue).PendingFileRenameOperations) { $pend += 'file renames' }
"Restart pending: " + $(if ($pend) { 'YES (' + ($pend -join ', ') + ')' } else { 'no' })
Sec 'Installed updates'
$h = @(Get-HotFix | Sort-Object InstalledOn -Descending -ErrorAction SilentlyContinue)
"Installed: $($h.Count); newest: $($h[0].HotFixID) on $($h[0].InstalledOn)"
$h | Select-Object -First 10 HotFixID, Description, InstalledOn | Format-Table -AutoSize | Out-String -Width 200
try { $au = (New-Object -ComObject Microsoft.Update.AutoUpdate).Results; "Last successful update search: $($au.LastSearchSuccessDate) UTC; last install: $($au.LastInstallationSuccessDate) UTC" } catch {}
Sec 'Local administrators'
net localgroup administrators | Where-Object { $_ -and $_ -notmatch '^(Alias name|Comment|Members|-+|The command completed)' }
Sec 'Local accounts'
Get-CimInstance Win32_UserAccount -Filter 'LocalAccount=True' | Format-Table Name, Disabled, Lockout, PasswordRequired, PasswordExpires -AutoSize | Out-String -Width 200
Sec 'Password and lockout policy'
net accounts | Where-Object { $_ -and $_ -notmatch 'command completed' }
Sec 'Firewall'
try { Get-NetFirewallProfile | Format-Table Name, Enabled, DefaultInboundAction, DefaultOutboundAction, LogBlocked -AutoSize | Out-String -Width 200 } catch { 'not available' }
Sec 'Listening TCP ports'
Get-NetTCPConnection -State Listen | Sort-Object LocalPort -Unique | ForEach-Object { '{0,6}  {1,-15} {2}' -f $_.LocalPort, $_.LocalAddress, (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).ProcessName }
Sec 'SMB server'
try { Get-SmbServerConfiguration | Format-List EnableSMB1Protocol, EnableSMB2Protocol, RequireSecuritySignature, EnableSecuritySignature, EncryptData | Out-String -Width 200 } catch { 'not available' }
try { Get-SmbShare | Format-Table Name, Path, Description -AutoSize | Out-String -Width 200 } catch {}
Sec 'Remote Desktop'
try { $ts = Get-CimInstance -Namespace root\cimv2\TerminalServices -ClassName Win32_TSGeneralSetting -Filter "TerminalName='RDP-tcp'"; "Network Level Authentication required: $([bool]$ts.UserAuthenticationRequired); security layer: $($ts.SecurityLayer) (2 = TLS); minimum encryption level: $($ts.MinEncryptionLevel)" } catch { 'not available' }
Sec 'SCHANNEL protocols (server side; not set = Windows default)'
foreach ($pr in 'SSL 2.0','SSL 3.0','TLS 1.0','TLS 1.1','TLS 1.2','TLS 1.3') { $k = Get-ItemProperty "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols\$pr\Server" -ErrorAction SilentlyContinue
  '{0,-8} Enabled={1}  DisabledByDefault={2}' -f $pr, $(if ($k -and $k.PSObject.Properties['Enabled']) { $k.Enabled } else { 'not set' }), $(if ($k -and $k.PSObject.Properties['DisabledByDefault']) { $k.DisabledByDefault } else { 'not set' }) }
$lsa = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Lsa'
"LmCompatibilityLevel (NTLM; 5 = NTLMv2 only): $(if ($lsa.PSObject.Properties['LmCompatibilityLevel']) { $lsa.LmCompatibilityLevel } else { 'not set (default 3)' })"
"WDigest UseLogonCredential (1 = clear-text passwords in memory): $((Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\WDigest' -ErrorAction SilentlyContinue).UseLogonCredential)"
Sec 'Antivirus'
try { Get-MpComputerStatus -ErrorAction Stop | Format-List AMServiceEnabled, RealTimeProtectionEnabled, AntivirusSignatureLastUpdated, QuickScanEndTime | Out-String -Width 200 } catch { try { Get-CimInstance -Namespace root\SecurityCenter2 -ClassName AntiVirusProduct -ErrorAction Stop | Format-Table displayName, productState -AutoSize | Out-String } catch { 'Windows Defender status not available (Server 2012 R2 has no Defender cmdlets)' } }
Sec 'Automatic services that are not running'
Get-CimInstance Win32_Service | Where-Object { $_.StartMode -eq 'Auto' -and $_.State -ne 'Running' } | Format-Table Name, State, StartName -AutoSize | Out-String -Width 200
`

// psMissingUpdates asks the Windows Update agent which updates are missing (can take minutes).
const psMissingUpdates = `Sec 'Missing updates (Windows Update search)'
try { $r = (New-Object -ComObject Microsoft.Update.Session).CreateUpdateSearcher().Search("IsInstalled=0 and Type='Software' and IsHidden=0")
  "Missing: $($r.Updates.Count)"
  foreach ($u in $r.Updates) { '{0,-10} {1,-9} {2}' -f $(if ($u.KBArticleIDs.Count) { 'KB' + $u.KBArticleIDs.Item(0) } else { '' }), $u.MsrcSeverity, $u.Title }
} catch { 'The Windows Update search failed: ' + $_.Exception.Message + ' (remote sessions may be refused by the update agent, or the server cannot reach its update source)' }
`

// aiWinTools are offered on Windows servers instead of the SSH tools.
var aiWinTools = []aiToolSpec{
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_system_info", Description: "Windows servers (WinRM): the server's date and time, Windows version and build, domain, uptime, memory, processors, PowerShell version and the last installed updates.", Schema: obj(map[string]interface{}{})}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_event_log", Description: "Windows servers (WinRM): read the Windows Event Log (Get-WinEvent), newest first. Start here for \"why did X fail\" or \"what happened at night\".",
		Schema: obj(map[string]interface{}{"log": strProp("Log name: System (default), Application, Security, Setup, or a channel such as Microsoft-Windows-TaskScheduler/Operational"),
			"level": strProp("critical, error, warning or information: that level and worse; empty means all"), "hours": intProp("How many hours back, 1-2160, default 24"),
			"provider": strProp("Optional event source (provider) name, e.g. Service Control Manager"), "event_id": intProp("Optional event id, e.g. 7031"),
			"grep": strProp("Optional literal text the message must contain"), "limit": intProp("Maximum events, 1-500, default 50")})}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_services", Description: "Windows servers (WinRM): list services with state, start mode and account; give a name (wildcards allowed) for one service's details and dependencies, or filter=problems for automatic services that are not running.",
		Schema: obj(map[string]interface{}{"name": strProp("Service name or display name, wildcards * ? allowed"), "filter": strProp("problems: automatic services that are not running")})}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_disks", Description: "Windows servers (WinRM): volumes with size and free space, and the health of the physical disks.", Schema: obj(map[string]interface{}{})}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_processes", Description: "Windows servers (WinRM): the processes using the most CPU time or memory.",
		Schema: obj(map[string]interface{}{"sort": strProp("cpu (default) or mem"), "name": strProp("Optional process name filter, wildcards allowed"), "limit": intProp("Maximum processes, 1-200, default 25")})}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_network", Description: "Windows servers (WinRM): IP addresses, default gateways, DNS servers and listening TCP ports with their processes.", Schema: obj(map[string]interface{}{})}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_files", Description: "Windows servers (WinRM): work with files and log folders such as C:\\IR. A folder: list it (newest first; recurse=true for subfolders, filter such as *.log). A folder with grep: search the text files in it and its subfolders for a literal text (file:line: text). A file: its last lines, or with grep the matching lines. Files that may hold secrets need the user's approval and are redacted.",
		Schema: obj(map[string]interface{}{"path": strProp("Absolute Windows path of a folder or file, e.g. C:\\IR or C:\\IR\\report.log"), "grep": strProp("Optional literal text to search for (case-insensitive)"),
			"filter": strProp("Optional comma-separated wildcards, e.g. *.log,*.txt"), "recurse": map[string]interface{}{"type": "boolean", "description": "List subfolders too"},
			"lines": intProp("File: how many last lines or matches, 1-5000, default 200"), "limit": intProp("Folder: maximum entries or matches, 1-3000, default 300")}, "path")}},
	{Kind: "read", Win: true, Def: aiToolDef{Name: "win_security_check", Description: "Windows servers (WinRM): a read-only security and vulnerability review: OS build and patch level, installed updates, pending restart, local administrators and accounts, password policy, firewall profiles, listening ports, SMB (SMBv1, signing), Remote Desktop NLA, SCHANNEL TLS/SSL protocols, NTLM level, WDigest, antivirus and stopped automatic services. With updates=true it also asks Windows Update which updates are missing (can take several minutes). Compare the build and the missing updates with current Microsoft security advisories.",
		Schema: obj(map[string]interface{}{"updates": map[string]interface{}{"type": "boolean", "description": "Also search for missing updates with the Windows Update agent (slow)"}})}},
	{Kind: "command", Win: true, Def: aiToolDef{Name: "run_powershell", Description: "Windows servers (WinRM): run a PowerShell script (at most 8000 characters) as the connection's Windows user. Read-only scripts (a pipeline of Get-*, Test-*, Select-Object, Where-Object, Sort-Object, Format-* … without variables, script blocks or other commands) run directly; anything else needs the user's approval (or the session's automatic-mode allow list) and is refused in read-only mode. Destructive cmdlets (formatting or clearing disks, clearing event logs, deleting shadow copies …) are always refused. Non-interactive only: no prompts, no Read-Host, use -Confirm:$false where a cmdlet would ask.",
		Schema: obj(map[string]interface{}{"script": strProp("The PowerShell script"), "reason": strProp("Why you run it (shown to the user)")}, "script")}},
}

func init() { aiTools = append(aiTools, aiWinTools...) }

// aiWinMismatch explains a tool that does not fit the session's server.
func (s *aiSession) aiWinMismatch(spec aiToolSpec) string {
	if spec.Host {
		return ""
	}
	if s.win && !spec.Win {
		return "This is a Windows server reached through PowerShell remoting (WinRM): " + spec.Def.Name + " is a Linux/SSH tool. Use win_system_info, win_event_log, win_services, win_disks, win_processes, win_network or run_powershell."
	}
	if !s.win && spec.Win {
		return spec.Def.Name + " is for Windows servers reached through WinRM; this server is reached over SSH. Use the SSH tools (system_info, journal, service_status, run_command …)."
	}
	return ""
}

// ─── PowerShell policy ───────────────────────────────

// psReadOnlyCmdlets are cmdlets (and aliases) that only read. Any other command makes a
// script a change.
var psReadOnlyVerbs = []string{"get-", "test-", "measure-", "select-", "where-", "sort-", "format-", "group-", "compare-", "convertto-", "resolve-", "find-", "search-"}

var psReadOnlyNames = map[string]bool{"out-string": true, "out-null": true, "write-output": true, "hostname": true, "whoami": true, "ipconfig": true,
	"systeminfo": true, "dir": true, "ls": true, "gci": true, "gc": true, "cat": true, "type": true, "gsv": true, "gps": true, "ps": true, "where": true, "select": true,
	"sort": true, "ft": true, "fl": true, "fw": true, "measure": true, "group": true, "?": true, "gwmi": true, "gcim": true, "netstat": true, "route": true, "tasklist": true,
	"nslookup": true, "ping": true, "tracert": true, "pathping": true, "query": true, "quser": true, "qwinsta": true, "driverquery": true, "getmac": true, "arp": true,
	"gpresult": true}

// psExtraReadOnly keeps some native commands read-only only with certain arguments.
var psExtraReadOnly = map[string]*regexp.Regexp{
	"sc":       regexp.MustCompile(`^(?i)(query|queryex|qc|qdescription|qfailure|qtriggerinfo|qprivs|qsidtype|enumdepend|getdisplayname|getkeyname)$`),
	"wevtutil": regexp.MustCompile(`^(?i)(el|enum-logs|gl|get-log|gli|get-loginfo|qe|query-events|ep|enum-publishers|gp|get-publisher)$`),
	"net":      regexp.MustCompile(`^(?i)(statistics|view|accounts|config|share|session|use|user|localgroup|group|start)$`),
	"w32tm":    regexp.MustCompile(`^(?i)/(query|stripchart|monitor|tz)$`),
}

// psUnsafe characters make a script more than a plain pipeline of commands.
const psUnsafe = "$;&{}()[]`<>@#\r\n"

// psClassify says whether a script only reads: a pipeline of read-only cmdlets with plain
// arguments. Variables, script blocks, sub-expressions, redirections, calls and anything
// WRM cannot see through make it a change, so it asks.
func psClassify(script string) roVerdict {
	s := strings.TrimSpace(script)
	if s == "" {
		return roVerdict{Reason: "empty"}
	}
	// quoted arguments may hold the unsafe characters; double quotes expand variables
	stripped, ok := psStripQuotes(s)
	if !ok {
		return roVerdict{Reason: "it cannot be parsed (unbalanced quotes or an expanding double-quoted string)"}
	}
	if strings.ContainsAny(stripped, psUnsafe) {
		return roVerdict{Reason: "it uses variables, script blocks, sub-expressions, redirections or several statements"}
	}
	for _, stage := range strings.Split(stripped, "|") {
		words := strings.Fields(stage)
		if len(words) == 0 {
			return roVerdict{Reason: "it has an empty pipeline stage"}
		}
		name := strings.ToLower(strings.TrimSuffix(words[0], ".exe"))
		if strings.ContainsAny(name, `\/:.`) {
			return roVerdict{Reason: words[0] + " is a path or a module-qualified command"}
		}
		if re := psExtraReadOnly[name]; re != nil {
			if len(words) > 1 && re.MatchString(words[1]) && !(name == "net" && strings.EqualFold(words[1], "user") && len(words) > 3) && !(name == "net" && oneOf(strings.ToLower(words[1]), "start", "use", "share", "localgroup", "group") && len(words) > 2) {
				continue
			}
			return roVerdict{Reason: words[0] + " " + strings.Join(words[1:min(len(words), 2)], " ") + " can change the system"}
		}
		if psReadOnlyNames[name] {
			continue
		}
		ro := false
		for _, v := range psReadOnlyVerbs {
			if strings.HasPrefix(name, v) {
				ro = true
			}
		}
		if !ro {
			return roVerdict{Reason: words[0] + " can change the system"}
		}
		for _, w := range words[1:] {
			if lw := strings.ToLower(w); strings.HasPrefix(lw, "-computername") || strings.HasPrefix(lw, "-credential") || strings.HasPrefix(lw, "-session") {
				return roVerdict{Reason: "it reaches other computers (" + w + ")"}
			}
		}
	}
	return roVerdict{ReadOnly: true}
}

// psStripQuotes removes single-quoted strings, and double-quoted ones without $ or `.
func psStripQuotes(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch != '\'' && ch != '"' {
			b.WriteByte(ch)
			continue
		}
		j := i + 1
		for ; j < len(s); j++ {
			if s[j] == ch {
				if j+1 < len(s) && s[j+1] == ch { // doubled quote inside the string
					j++
					continue
				}
				break
			}
			if ch == '"' && (s[j] == '$' || s[j] == '`') {
				return "", false
			}
		}
		if j >= len(s) {
			return "", false
		}
		b.WriteString("Q")
		i = j
	}
	return b.String(), true
}

type psBlock struct {
	re    *regexp.Regexp
	rule  string
	why   string
	power bool
}

var psBlocked = []psBlock{
	{regexp.MustCompile(`(?i)\b(format-volume|clear-disk|initialize-disk|remove-partition|set-disk\b.*-isoffline|diskpart|format(\.com)?\s+[a-z]:)`), "ps_disk", "formats, clears or repartitions a disk", false},
	{regexp.MustCompile(`(?i)\b(clear-eventlog|remove-eventlog|wevtutil(\.exe)?\s+(cl|clear-log)\b|limit-eventlog)`), "ps_eventlog", "clears or shrinks the Windows event logs", false},
	{regexp.MustCompile(`(?i)\b(vssadmin(\.exe)?\s+(delete|resize)|wbadmin(\.exe)?\s+delete|wmic(\.exe)?\s+shadowcopy\s+delete|bcdedit|cipher(\.exe)?\s+/w)`), "ps_recovery", "deletes backups or shadow copies, or changes the boot configuration", false},
	{regexp.MustCompile(`(?i)\b(remove-item|rm|del|erase|rd|rmdir|ri)\b[^|;]*\b[a-z]:\\(windows|program files|programdata|users)?\\?['"]?\s*(-|$|\||;)`), "ps_rmroot", "deletes a drive root or a system folder", false},
	{regexp.MustCompile(`(?i)\b(remove-item|rm|del|erase|rd|rmdir|ri)\b[^|;]*\b[a-z]:\\windows\\system32`), "ps_rmroot", "deletes a part of the Windows system folder", false},
	{regexp.MustCompile(`(?i)\b(disable-psremoting|stop-service\s+(-name\s+)?['"]?winrm|set-item\s+wsman:|winrm(\.cmd)?\s+(delete|set))`), "ps_winrm", "cuts off PowerShell remoting, WRM's own access", false},
	{regexp.MustCompile(`(?i)\b(disable-netadapter|remove-netipaddress)\b`), "ps_network", "takes the server's network down", false},
	{regexp.MustCompile(`(?i)\b(restart-computer|stop-computer|shutdown(\.exe)?\s)`), "power", "restarts or shuts down the server", true},
}

func psDestructive(script string) *psBlock {
	for i := range psBlocked {
		if psBlocked[i].re.MatchString(script) {
			return &psBlocked[i]
		}
	}
	return nil
}

// aiEvaluatePS decides a run_powershell call (see aiEvaluate for the shell).
func aiEvaluatePS(mode string, auto *aiAutoLimits, cmd string, now time.Time) aiDecision {
	if b := psDestructive(cmd); b != nil {
		if b.power && getSetting("ai_allow_power") == "ask" && mode != aiModeReadOnly {
			return aiDecision{Action: aiApprove, Rule: "power", Reason: "power command (" + b.why + "): always needs an approval"}
		}
		return aiDecision{Action: aiDeny, Rule: b.rule, Reason: "blocked: " + b.why}
	}
	// PowerShell goes through the same central destructive guard as POSIX commands so
	// encoded scripts, loops, recovery deletion and user-data wipes cannot slip through.
	if b := aiDestructive(cmd); b != nil {
		if b.Power && getSetting("ai_allow_power") == "ask" && mode != aiModeReadOnly {
			return aiDecision{Action: aiApprove, Rule: "power", Reason: "power command (" + b.Why + "): always needs an approval"}
		}
		return aiDecision{Action: aiDeny, Rule: b.Rule, Reason: "blocked: " + b.Why}
	}
	v := psClassify(cmd)
	if v.ReadOnly {
		return aiDecision{Action: aiAllow, Rule: "readonly", ReadOnly: true}
	}
	switch mode {
	case aiModeReadOnly:
		return aiDecision{Action: aiDeny, Rule: "mode", Reason: "the session is read-only and the script is not read-only: " + v.Reason}
	case aiModeAuto:
		if auto == nil {
			return aiDecision{Action: aiApprove, Rule: "ask", Reason: v.Reason}
		}
		trimmed := strings.Join(strings.Fields(cmd), " ")
		if m := matchAny(auto.Deny, trimmed, false); m != "" {
			return aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "the script matches the session's deny list (" + m + ")"}
		}
		if ok, why := auto.active(now); !ok {
			return aiDecision{Action: aiApprove, Rule: "auto_limit", Reason: why}
		}
		if allowsAll(auto.Allow) {
			return aiDecision{Action: aiAllow, Rule: "auto", Auto: true, Reason: "allowed: the session allows every command (*)"}
		}
		// an allow-list pattern only covers a plain pipeline, stage by stage
		stripped, ok := psStripQuotes(cmd)
		if !ok || strings.ContainsAny(stripped, psUnsafe) {
			return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "the script cannot be checked against the allow list (" + v.Reason + ")"}
		}
		for _, stage := range strings.Split(trimmed, "|") {
			st := strings.TrimSpace(stage)
			if psClassify(st).ReadOnly {
				continue
			}
			if matchAny(auto.Allow, st, false) == "" {
				return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: strconv.Quote(truncateStr(st, 80)) + " is not in the session's allow list"}
			}
		}
		return aiDecision{Action: aiAllow, Rule: "auto", Auto: true, Reason: "allowed by the session's allow list"}
	}
	return aiDecision{Action: aiApprove, Rule: "ask", Reason: v.Reason}
}
