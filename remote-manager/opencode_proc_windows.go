//go:build windows

package main

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

// ocSysProcAttr starts OpenCode without a console window.
func ocSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// ocKillTree kills OpenCode and the processes it started (taskkill /T), then the process itself.
func ocKillTree(cmd *exec.Cmd) {
	kill := childCommand(context.Background(), "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	kill.Run()
	cmd.Process.Kill()
}
