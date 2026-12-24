//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

func programFilesDir() string {
	if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
		return filepath.Join(pf, "WRM")
	}
	return `C:\Program Files\WRM`
}

// platformMovePlan: a service whose program or data other accounts can change or read, or a WRM
// that somebody started from a folder of their own. A service with private folders elsewhere
// (-data-dir) stays where it is.
func platformMovePlan() *movePlan {
	exe, err := selfExecutable()
	if err != nil {
		return nil
	}
	dbFile, err := filepath.Abs(backupDBFile())
	if err != nil {
		return nil
	}
	p := &movePlan{Mode: "program", ExeFrom: exe, ExeTo: filepath.Join(programFilesDir(), "wrm-pro.exe"), DataFrom: filepath.Dir(dbFile), DataTo: systemServiceDataDir()}
	if !systemServiceActive() {
		if serviceInstalled(currentServiceName) || pathWithinDir(exe, programFilesDir()) {
			return nil
		}
		return p
	}
	p.Mode = "service"
	exeOpen := false
	if !pathWithinDir(exe, programFilesDir()) {
		_, exeOpen = dataPermissionIssues([]string{filepath.Dir(exe), exe})
	}
	dataOpen := dataPermissionIssue([]string{filepath.Dir(dbFile), dbFile}) != "" && !sameCleanPath(p.DataFrom, p.DataTo)
	if !exeOpen && !dataOpen {
		return nil
	}
	if !exeOpen {
		p.ExeTo = exe
	}
	if !dataOpen {
		p.DataTo = p.DataFrom
	}
	return p
}

// platformMove runs after the server stopped.
func platformMove() (int, error) {
	p := platformMovePlan()
	if p == nil {
		return 0, errors.New("there is nothing to move")
	}
	if p.Mode == "program" {
		// Windows asks for administrator rights; the installer copies everything and starts the
		// service on the same port.
		if err := installElevated(serviceOptions{Name: currentServiceName, NewSettings: true}); err != nil {
			return 0, err
		}
		fmt.Println("WRM now runs as a service; this window can be closed.")
		return 0, nil
	}
	return exitRestart, moveService(p)
}

// moveService gives the running service its new program and data. It changes the service only
// after the new program has read the new data; Windows then starts it again.
func moveService(p *movePlan) error {
	s, err := collectServiceSpec(serviceOptions{Name: currentServiceName, DataDir: p.DataTo, NewSettings: true})
	if err != nil {
		return err
	}
	exe := p.ExeFrom
	if !sameCleanPath(p.ExeFrom, p.ExeTo) {
		if exe, err = programFilesServiceExe(p.ExeFrom); err != nil {
			return err
		}
	}
	args := os.Args[1:]
	undo := func() {}
	if !sameCleanPath(p.DataFrom, p.DataTo) {
		if undo, err = prepareServiceMove(s); err != nil {
			return err
		}
		s.Exe, s.WorkDir = exe, s.DataDir
		args = serviceArgs(s, svcWindows)
		if err := verifyInstalled(s); err != nil {
			undo()
			return err
		}
	}
	if err := setServiceCommand(windowsCommandLine(exe, args)); err != nil {
		undo()
		return err
	}
	endMove(s)
	copyFirewallRules(p.ExeFrom, exe)
	log.Printf("WRM now runs from %s with its data in %s", exe, p.DataTo)
	return nil
}

func setServiceCommand(line string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	ws, err := m.OpenService(currentServiceName)
	if err != nil {
		return err
	}
	defer ws.Close()
	cfg, err := ws.Config()
	if err != nil {
		return err
	}
	cfg.BinaryPathName = line
	return ws.UpdateConfig(cfg)
}

// verifyInstalled lets the installed program check the copied database and key.
func verifyInstalled(s serviceSpec) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out, err := childCommand(ctx, s.Exe, "-env-file", s.EnvFile, "-doctor", "-doctor-json").Output() // it ends with 1 on any failed check
	var rep struct {
		Checks []doctorCheck `json:"checks"`
	}
	if jerr := json.Unmarshal(out, &rep); jerr != nil {
		return fmt.Errorf("the installed program does not run: %v", errors.Join(err, jerr))
	}
	return copiedDataFailure(rep.Checks)
}

// copyFirewallRules gives the program at its new place what Windows allowed at the old one:
// such a rule names the file. It never opens anything that was closed.
func copyFirewallRules(oldExe, newExe string) {
	if sameCleanPath(oldExe, newExe) {
		return
	}
	const script = `$ErrorActionPreference = 'Stop'
$have = @(Get-NetFirewallApplicationFilter | Where-Object { $_.Program -and ([Environment]::ExpandEnvironmentVariables($_.Program) -ieq $env:MOVE_NEW_EXE) })
if ($have.Count -eq 0) {
  Get-NetFirewallApplicationFilter | Where-Object { $_.Program -and ([Environment]::ExpandEnvironmentVariables($_.Program) -ieq $env:MOVE_OLD_EXE) } | Get-NetFirewallRule |
    Where-Object { $_.Direction -eq 'Inbound' -and $_.Action -eq 'Allow' -and $_.Enabled -eq 'True' } | ForEach-Object {
      $name = 'WRM-' + [guid]::NewGuid().ToString()
      $_ | Copy-NetFirewallRule -NewName $name
      Set-NetFirewallRule -Name $name -Program $env:MOVE_NEW_EXE
    }
}`
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := childCommand(ctx, ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = childEnv("MOVE_OLD_EXE="+oldExe, "MOVE_NEW_EXE="+newExe)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("WARNING: the firewall rules of %s could not be copied: %v %s. If other computers cannot reach WRM, allow %s in Windows Defender Firewall.", oldExe, err, truncateStr(strings.TrimSpace(string(out)), 300), newExe)
	}
}

// ─── RUNNING THE INSTALLER AS ADMINISTRATOR ──────────

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size         uint32
	mask         uint32
	hwnd         uintptr
	verb         *uint16
	file         *uint16
	parameters   *uint16
	directory    *uint16
	show         int32
	instApp      uintptr
	idList       uintptr
	class        *uint16
	keyClass     uintptr
	hotKey       uint32
	iconOrScreen uintptr
	process      windows.Handle
}

// runElevated starts a program as administrator, which Windows asks for, and waits for its end:
// copying large recordings takes time, and two WRMs must not work with two copies.
func runElevated(exe, params, dir string) (uint32, error) {
	const noCloseProcess, noAsync = 0x40, 0x100
	info := shellExecuteInfo{mask: noCloseProcess | noAsync, show: windows.SW_SHOWNORMAL}
	info.size = uint32(unsafe.Sizeof(info)) // #nosec G115 -- the size of a small struct
	for _, x := range []struct {
		to   **uint16
		text string
	}{{&info.verb, "runas"}, {&info.file, exe}, {&info.parameters, params}, {&info.directory, dir}} {
		p, err := windows.UTF16PtrFromString(x.text)
		if err != nil {
			return 0, err
		}
		*x.to = p
	}
	ok, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))) // #nosec G103 -- the Windows API takes a pointer to this struct
	runtime.KeepAlive(&info)
	if ok == 0 {
		return 0, err
	}
	if info.process == 0 {
		return 0, errors.New("Windows did not say which program it started")
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return 0, err
	}
	return code, nil
}
