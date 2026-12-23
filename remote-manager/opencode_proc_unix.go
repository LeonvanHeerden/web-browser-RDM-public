//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// ocSysProcAttr puts OpenCode in its own process group, so a terminal signal to WRM does not
// reach it and WRM decides when it stops. Builds on the WRM host use it too.
func ocSysProcAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// ocKillTree kills OpenCode and everything it started (its process group).
func ocKillTree(cmd *exec.Cmd) {
	if cmd.Process.Pid > 0 {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.Process.Kill()
}
