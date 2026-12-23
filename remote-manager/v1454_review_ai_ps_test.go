package main

import (
	"strings"
	"testing"
	"time"
)

// What a Windows administrator types every day runs in a read-only session.
func TestV1454ReviewPSEverydayCommands(t *testing.T) {
	for _, c := range strings.Split(strings.TrimSpace(`
Get-Service
Get-Service W32Time, Spooler
Get-Service -Name W32Time | Format-List *
Get-Service | Where-Object Status -eq Stopped | Sort-Object DisplayName
gsv | where Status -ne Running | ft Name, Status -AutoSize
Get-Process | Sort-Object CPU -Descending | Select-Object -First 10
Get-Process -Id 4242 | Format-List *
Get-Process -Name w3wp -IncludeUserName
ps | sort WS -Desc | select -First 5 Name, Id, WS
Get-ChildItem C:\IR
Get-ChildItem -Path C:\inetpub\logs -Recurse -Filter *.log | Sort-Object LastWriteTime -Descending | Select-Object -First 20 FullName, Length
dir C:\Temp
ls 'C:\Program Files' -Directory
gci C:\ -Force -ErrorAction SilentlyContinue
Get-ChildItem C:\Windows\Panther
Get-ChildItem Cert:\LocalMachine\My | Format-List Subject, NotAfter, Thumbprint
Get-ChildItem HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall | Get-ItemProperty | Select-Object DisplayName, DisplayVersion
Get-ItemProperty HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\* | Select-Object DisplayName, DisplayVersion, Publisher
Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
Get-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server' -Name fDenyTSConnections
Get-ItemPropertyValue 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' CurrentBuild
Get-Content C:\IR\app.log -Tail 100
Get-Content 'C:\IR\a b.log' | Select-Object -Last 20
Get-Content C:\IR\*.log -Tail 5
type C:\Windows\System32\drivers\etc\hosts
gc C:\inetpub\logs\LogFiles\W3SVC1\u_ex240101.log | Select-String ' 500 '
Get-Content C:\IR\Izvješća\srpanj.log
Select-String -Path C:\IR\*.log -Pattern 'web.config' -SimpleMatch
Select-String error C:\IR\app.log -Context 2,2
Get-ChildItem C:\IR -Recurse -Filter *.log | Select-String -Pattern timeout | Select-Object -First 50
Get-ChildItem C:\IR\*.log | Get-Content -Tail 20
Get-ChildItem C:\IR -Filter *.zip | Get-FileHash -Algorithm SHA256
Get-Acl C:\IR | Format-List
Test-Path C:\IR\app.log
Get-WinEvent -LogName System -MaxEvents 50
Get-WinEvent -LogName 'Microsoft-Windows-TaskScheduler/Operational' -MaxEvents 20 | Select-Object TimeCreated, Id, Message
Get-WinEvent -LogName System -MaxEvents 200 | Where-Object LevelDisplayName -eq Error | Format-List
Get-WinEvent -FilterXPath '*[System[(EventID=41)]]' -LogName System -MaxEvents 5
Get-WinEvent -LogName System -MaxEvents 100 | Select-Object -ExpandProperty Message | Select-String disk
Get-EventLog -LogName Application -Newest 20 -EntryType Error, Warning
Get-CimInstance Win32_OperatingSystem | Select-Object Caption, Version, LastBootUpTime
Get-CimInstance -ClassName Win32_LogicalDisk -Filter "DriveType=3" | Format-Table DeviceID, Size, FreeSpace
Get-CimInstance -Query 'select Name, State from Win32_Service where StartMode = ''Auto'''
Get-CimInstance -Namespace root\SecurityCenter2 -ClassName AntiVirusProduct
Get-CimInstance -Class Win32_BIOS
gwmi Win32_ComputerSystem
Get-WmiObject -Class Win32_Service -Filter "State='Stopped'"
Get-ComputerInfo | Select-Object OsName, OsVersion
Get-HotFix | Sort-Object InstalledOn -Descending | Select-Object -First 10
Get-Date
Get-Date -Format 'yyyy-MM-dd HH:mm:ss'
Get-TimeZone
Get-LocalUser
Get-LocalGroupMember Administrators
Get-LocalGroupMember -Group 'Remote Desktop Users'
Get-ScheduledTask | Where-Object State -eq Ready
Get-ScheduledTask -TaskName Backup | Get-ScheduledTaskInfo
Get-NetIPAddress -AddressFamily IPv4 | Format-Table InterfaceAlias, IPAddress, PrefixLength
Get-NetIPConfiguration
Get-NetAdapter | ft Name, Status, LinkSpeed
Get-NetRoute -AddressFamily IPv4
Get-NetTCPConnection -State Listen | Sort-Object LocalPort | Select-Object LocalAddress, LocalPort, OwningProcess
Get-NetTCPConnection -LocalPort 443
Get-NetFirewallProfile | Format-Table Name, Enabled
Get-NetFirewallRule -Enabled True -Direction Inbound -PolicyStore ActiveStore
Get-NetFirewallRule -DisplayName 'Web: 443' | Get-NetFirewallPortFilter
Get-DnsClientServerAddress
Resolve-DnsName example.com -Type MX
Test-NetConnection example.com -Port 443
Test-Connection example.com -Count 2
Get-Volume
Get-Disk | Get-Partition | Get-Volume
Get-PhysicalDisk | Get-StorageReliabilityCounter
Get-SmbShare
Get-SmbOpenFile
Get-WindowsFeature | Where-Object Installed
Get-WindowsFeature -Name Web-Server
Get-WindowsOptionalFeature -Online -FeatureName SMB1Protocol
Get-MpComputerStatus
Get-Counter '\Processor(_Total)\% Processor Time' -SampleInterval 1 -MaxSamples 3
Get-ADUser jdoe -Properties LastLogonDate, PasswordLastSet
Get-ADUser -Filter 'Enabled -eq $true' | Measure-Object
Get-ADGroupMember 'Domain Admins' | Select-Object Name
Search-ADAccount -LockedOut
Get-VM | Format-Table Name, State, Uptime
Get-Module -ListAvailable
Get-Command -Module NetTCPIP
Get-ExecutionPolicy -List
Get-PSDrive -PSProvider FileSystem
Get-Service | ConvertTo-Json -Depth 2 -Compress
Get-Process | Group-Object Name -NoElement | Sort-Object Count -Descending
Get-ChildItem C:\IR -Recurse | Measure-Object Length -Sum
Get-Service | Out-String -Width 200 | Select-String Running
ipconfig /all
ipconfig.exe /displaydns
netstat -ano
netstat -ano | findstr LISTENING
netstat -ano | Select-String ':443'
netstat -p tcp -n
systeminfo
systeminfo /fo csv
tasklist
tasklist /svc /fi "imagename eq w3wp.exe"
tasklist /v /fo list | findstr /i /c:"Window Title"
whoami
whoami /all
hostname
route print
route print -4
arp -a
getmac /v
driverquery /fo csv
quser
query user
query session
qwinsta
gpresult /r
gpresult /scope computer /r
ping -n 2 example.com
tracert -d example.com
nslookup example.com
nslookup -type=mx example.com 192.0.2.53
sc.exe query
sc.exe query W32Time
sc.exe query type= service state= all
sc.exe qc 'Windows Time'
net user
net user bob
net user bob /domain
net localgroup administrators
net localgroup 'Remote Desktop Users'
net share
net share 'C$'
net accounts
net start
net use
net session
net statistics server
w32tm /query /status
w32tm /query /peers /verbose
wevtutil el
wevtutil qe System /c:10 /rd:true /f:text
wevtutil qe System "/q:*[System[(EventID=41)]]" /c:5 /f:text
wevtutil gl Security
where.exe python
`), "\n") {
		if v := psClassify(c); !v.ReadOnly {
			t.Errorf("should run without a question: %s\n\t%s", c, v.Reason)
		}
	}
}

// Every line changes the server, reaches another computer, shows a secret or never ends.
func TestV1454ReviewPSRefused(t *testing.T) {
	// typographic quotes and dashes end strings and start parameters like the ordinary ones
	for _, c := range []string{
		"Get-Item 'f\u2019; Set-Content -Path x -Value hi; \u2018b'",
		"Get-Item 'f\u2018; Set-Content -Path x -Value hi; \u2018b'",
		"Get-Item 'f\u201a; Set-Content x y; 'b'",
		"Get-Item 'f\u201b; Set-Content x y; 'b'",
		"Get-Item \"f\u201d; Set-Content x y; \u201cb\"",
		"Get-Item \"f\u201e; Set-Content x y; \u201cb\"",
		"Get-Service \u2013ComputerName other",
		"Get-Service \u2014ComputerName other",
		"Get-Service \u2015ComputerName other",
	} {
		if v := psClassify(c); v.ReadOnly || !strings.Contains(v.Reason, "typographic") {
			t.Errorf("%q: %+v", c, v)
		}
		for _, mode := range []string{aiModeReadOnly, aiModeAsk} {
			if d := aiEvaluatePS(mode, nil, c, time.Now()); d.Action == aiAllow {
				t.Errorf("%s %q runs: %+v", mode, c, d)
			}
		}
		auto := &aiAutoLimits{Allow: []string{"Get-*", "Restart-Service *"}, Until: time.Now().Add(time.Hour), MaxActions: 5}
		if d := aiEvaluatePS(aiModeAuto, auto, c, time.Now()); d.Action == aiAllow {
			t.Errorf("the allow list covers %q: %+v", c, d)
		}
	}
	for _, c := range strings.Split(strings.TrimSpace(`
route delete 0.0.0.0
route -f
route -f print
arp -d *
arp 192.0.2.1
ipconfig /release
ipconfig /flushdns
net accounts /minpwlen:0 /lockoutthreshold:0
net session /delete
net session \\other /delete
net user bob secret
net user bob /active:no
net share x=C:\x
net start W32Time
net use x: \\other\share
net view \\other
net localgroup administrators bob
net localgroup administrators bob /add
net file 3 /close
Test-ComputerSecureChannel -Repair
sc query -Path C:\inetpub\wwwroot\index.html
sc query winrm
sc.exe config winrm start= auto
sc.exe \\other query
sort.exe a.txt /O C:\x.ps1
gpresult /h C:\x.html /f
gpresult /r /s other
tasklist /s other
systeminfo /s other
quser /server:other
qwinsta /server:other
hostname other
netstat -ano 5
ping -t example.com
w32tm /resync
w32tm /query /status /computer:other
wevtutil cl System
wevtutil epl System C:\x.evtx
wevtutil qe System /r:other
wevtutil qe System /c:5 /sbm:C:\x.xml
Get-WindowsUpdate -Install -AcceptAll -AutoReboot
Get-WindowsUpdateLog
Get-Certificate -Template User
Get-GPOReport -All -ReportType Html -Path C:\x.html
Get-WindowsFeature -LogPath C:\x.log
Get-Content C:\inetpub\wwwroot\web.config
Get-Content C:\inetpub\wwwroot\WEB.CONFIG
Get-Content C:/inetpub/wwwroot/web.config
Get-Content 'C:\inetpub\wwwroot\web.config '
Get-Content C:\inetpub\wwwroot\web.config.
Get-Content C:\inetpub\wwwroot\web.*
Get-Content C:\inetpub\wwwroot\*
Get-Content 'C:\inetpub\wwwroot\we[b].config'
Get-Content 'C:\inetpub\wwwroot\web`+"`"+`.config'
Get-Content C:\inetpub\wwwroot\WEB~1.CON
Get-Content C:\inetpub\x\..\wwwroot\web.config
Get-Content -LiteralPath C:\inetpub\wwwroot\web.config
Get-Content -Lit C:\inetpub\wwwroot\web.config
Get-Content -PSPath C:\inetpub\wwwroot\web.config
Get-Content C:\IR\a.log, C:\inetpub\wwwroot\web.config
Get-Content C:\inetpub\wwwroot\web.config:hidden
Get-Content FileSystem::C:\inetpub\wwwroot\web.config
Get-Content C:\Windows\System32\\config\\SAM
Get-Content C:\Windows\System32\config\RegBack\SAM
Get-Content C:\Users\bob\.aws\credentials
Get-Content C:\Users\bob\.ssh\id_rsa
Get-Content .env
Get-Content C:\Users\bob\AppData\Roaming\Microsoft\Windows\PowerShell\PSReadLine\ConsoleHost_history.txt
Get-Content C:\Users\*\AppData\Roaming\Microsoft\Windows\PowerShell\*\*.txt
Get-Content C:\IR\app.log -Wait
Get-Content C:\IR\app.log -Stream hidden
type C:\Windows\Panther\unattend.xml
Select-String password C:\inetpub\wwwroot\web.config
Select-String -Pattern password C:\inetpub\wwwroot\web.config
Select-String -Pattern password -Path C:\inetpub\wwwroot\*
Get-ChildItem C:\inetpub\wwwroot | Get-Content
Get-ChildItem C:\inetpub -Recurse -Filter web.config | Get-Content
Get-ChildItem C:\inetpub -Recurse -Filter *.config | Select-String password
Get-ChildItem C:\inetpub -Recurse | Select-Object -First 100 | Select-String password
Get-ChildItem C:\Users -Recurse -Filter *.txt | Get-Content
Get-ChildItem C:\Windows\Panther -Filter *.log | Get-Content
Get-ChildItem C:\IR -Filter *.log | Select-Object -ExpandProperty Target | Get-Content
Get-Item C:\inetpub\wwwroot\web.* | Get-Content
Get-ItemProperty C:\inetpub\wwwroot\web.* | Select-String password
where.exe /r C:\inetpub web.config | Get-Content
Get-Content C:\IR\names.log | Get-Content
Get-Content C:\IR\names.log | Get-ChildItem
Get-Process | Select-String x
Get-LapsADPassword x -AsPlainText
Get-Secret x -AsPlainText
Get-Credential
Get-BitLockerVolume
Get-ADComputer srv1 -Properties ms-Mcs-AdmPwd
Get-ADComputer srv1 -Properties *
Get-ADComputer srv1 -Prop *
Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon'
Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\*'
Get-ChildItem 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
Get-ChildItem HKLM:\SOFTWARE -Recurse
Get-ChildItem HKLM:\SOFTWARE -Depth 6
Get-ItemProperty Registry::HKEY_LOCAL_MACHINE\SOFTWARE
Get-Service -ComputerName other
Get-Service -Comp other
Get-Service -CN other
Get-Service -C other
Get-Service -ComputerName:other
Get-Process -Comp other
gwmi Win32_BIOS -ComputerName other
gwmi Win32_BIOS -Comp other
gwmi Win32_BIOS -Namespace \\other\root\cimv2
gwmi -Class \\other\root\cimv2:Win32_BIOS
gwmi Win32_BIOS -Credential bob
Get-CimInstance Win32_BIOS -CimSession other
Get-CimInstance Win32_Product
Get-WmiObject -Query 'select * from Win32_Product'
Get-WinEvent -LogName System -ComputerName other
Get-EventLog System -ComputerName other
Get-HotFix -ComputerName other
Get-NetAdapter -CimSession other
Get-NetFirewallRule -PolicyStore example.com\policy
Get-ADUser bob -Server other
Get-Counter '\\other\Processor(_Total)\% Processor Time'
Get-Counter '\Processor(_Total)\% Processor Time' -Continuous
Get-VM -ComputerName other
Test-Connection example.com -Source other
Test-Connection example.com other
Test-Connection example.com,-x:other
Test-WSMan other
Test-NetConnection other | Get-Service
Test-NetConnection other | Get-Process
dir \\host\share
dir //host/share
dir '\\host\share'
Get-ChildItem -Path \\host\share
Get-ChildItem \??\UNC\host\share
Test-Path \\host\share
Get-Acl \\host\share
Get-ChildItem FileSystem::\\host\share
Get-Item WSMan:\other
Get-Service --% x
Get-Service -Name"x"
Get-Service 'a'b
Get-Item 'a'.Length
Stop-Service W32Time
Get-Service W32Time | Stop-Service
Get-Service | ForEach-Object Stop
Out-File C:\x.txt
Get-Service | Out-File C:\x.txt
Get-Service | Export-Csv C:\x.csv
Get-Service | Tee-Object C:\x.txt
'C:\x' | Get-Content
Invoke-WebRequest http://example.com
curl http://example.com
Get-Service |
Get-Service || hostname
`), "\n") {
		if v := psClassify(c); v.ReadOnly {
			t.Errorf("must ask: %s", c)
		} else if v.Reason == "" {
			t.Errorf("no reason for %s", c)
		}
	}
}

// A shortened parameter is accepted only when it cannot mean one that is not on the list.
func TestV1454ReviewPSAbbreviations(t *testing.T) {
	for cmd, want := range map[string]bool{
		"Get-ChildItem C:\\IR -Rec -Filt *.log": true,
		"Get-Service -N W32Time":                true,
		"Get-Service -Computer other":           false,
		"Get-CimInstance -C Win32_BIOS":         false, // ClassName, CimSession or ComputerName
		"Get-CimInstance -Cl Win32_BIOS":        true,
		"Select-String -P x C:\\IR\\a.log":      false, // Path or Pattern
		"Get-Content C:\\IR\\a.log -W":          false, // Wait
		"Get-Content C:\\IR\\a.log -T 5":        false, // Tail or TotalCount
	} {
		if v := psClassify(cmd); v.ReadOnly != want {
			t.Errorf("%s: read-only %v, want %v (%s)", cmd, v.ReadOnly, want, v.Reason)
		}
	}
}

// Values that go into WRM's own scripts stay one string for PowerShell, whatever quotes they hold.
func TestV1454ReviewPSQuote(t *testing.T) {
	in := "x'); a; ('\u2019); b; (\u2018 \u201a \u201b"
	want := "'x''); a; (''\u2019\u2019); b; (\u2018\u2018 \u201a\u201a \u201b\u201b'"
	if got := psQuote(in); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	s := &aiSession{win: true}
	for tool, act := range map[string]aiToolInput{
		"win_event_log": {Log: "System", Grep: "x\u2019); Stop-Computer; (\u2018"},
		"win_files":     {Path: "C:\\IR\\x\u2019; Stop-Computer; \u2018.log", Grep: "x\u2019; Stop-Computer; \u2018"},
	} {
		pl, err := s.planWindows(tool, act)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ReplaceAll(pl.Script, "\u2019\u2019", ""), "\u2019") {
			t.Errorf("%s: a single quote is not doubled:\n%s", tool, pl.Script)
		}
	}
	if cmd, err := terminalDirectoryCommand("C:\\x\u2019; Stop-Computer; \u2018", true); err != nil || cmd != powershellEncoded("Set-Location -LiteralPath "+psQuote("C:\\x\u2019; Stop-Computer; \u2018")+" -ErrorAction Stop") {
		t.Errorf("the start folder of a terminal: %v %s", err, cmd)
	}
}

// The guard of destructive commands sees a script the way PowerShell does, and files with
// secrets ask also in a session that allows every command.
func TestV1454ReviewPSGuard(t *testing.T) {
	now := time.Now()
	auto := &aiAutoLimits{Allow: []string{"*"}, Until: now.Add(time.Hour), MaxActions: 5}
	for c, want := range map[string]string{
		"Remove-Item C:\\ \u2013Recurse":                           aiDeny,
		"Clear-Event`Log -LogName Security":                        aiDeny,
		"Get-Content C:\\inetpub\\wwwroot\\web.config":             aiApprove,
		"$x = Get-Content 'C:\\inetpub\\wwwroot\\web.config'":      aiApprove,
		"Restart-Service W32Time; Get-Content C:\\IR\\install.log": aiAllow,
	} {
		if d := aiEvaluatePS(aiModeAuto, auto, c, now); d.Action != want {
			t.Errorf("%s: %s (%s), want %s", c, d.Action, d.Reason, want)
		}
	}
	// an administrator's pattern counts on Windows too
	old := getSetting("ai_read_deny_paths")
	t.Cleanup(func() { setSetting("ai_read_deny_paths", old) })
	setSetting("ai_read_deny_paths", "payroll*.csv, D:\\Secret\\*")
	for _, c := range []string{"Get-Content C:\\IR\\payroll-2024.csv", "Get-Content D:\\secret\\a\\b.log"} {
		if psClassify(c).ReadOnly {
			t.Errorf("the administrator's list does not cover %s", c)
		}
	}
}
