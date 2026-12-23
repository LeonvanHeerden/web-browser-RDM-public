package main

import (
	"context"
	"log"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ─── REMOTE DESKTOP: THE FILES OF A SESSION ON GUACD'S MACHINE ───
//
// guacd keeps the drive of an RDP session as a folder in /tmp and never deletes it. WRM removes
// the folder after the session where it can: guacd on the same computer, or WRM's own guacd
// container. A daily sweep takes what is left, for example after a crash. The guacd service of
// docker-compose.yml sweeps by itself; for guacd on another machine, or as a user whose files
// WRM may not delete, README.md has a rule for systemd-tmpfiles.

const desktopDrivePrefix = "/tmp/wrm-drive-"

// desktopDriveMaxAge is when the sweep takes a folder that does not belong to an open session.
// Another WRM on this computer may use the younger ones.
const desktopDriveMaxAge = 24 * time.Hour

var (
	desktopDrives      sync.Map // folders of the open sessions
	desktopDriveWarned atomic.Bool
)

// removeDesktopDrive deletes the drive folder of a session that has ended.
func removeDesktopDrive(drive string) {
	defer desktopDrives.Delete(drive)
	if _, local := guacdLocalTarget(); !local || !strings.HasPrefix(drive, desktopDrivePrefix) || drive != path.Clean(drive) {
		return
	}
	if !removeDriveFolder(drive) {
		guacdContainerExec("rm", "-rf", "--", drive)
	}
}

// removeDriveFolder reports whether the folder was on this computer.
func removeDriveFolder(drive string) bool {
	if _, err := os.Lstat(drive); err != nil {
		return false
	}
	if err := os.RemoveAll(drive); err != nil && !desktopDriveWarned.Swap(true) {
		log.Printf("remote desktop: cannot delete the files of a session: %v. They stay until you delete them; README.md, “File transfer”, has a rule for systemd-tmpfiles", err)
	}
	return true
}

// sweepDesktopDrives deletes the drive folders that no session can be using any more.
func sweepDesktopDrives() {
	if _, local := guacdLocalTarget(); !local {
		return
	}
	list, _ := filepath.Glob(desktopDrivePrefix + "*")
	for _, p := range list {
		if _, open := desktopDrives.Load(p); open {
			continue
		}
		if fi, err := os.Lstat(p); err == nil && fi.IsDir() && time.Since(fi.ModTime()) > desktopDriveMaxAge {
			removeDriveFolder(p)
		}
	}
	args := []string{"find", "/tmp", "-maxdepth", "1", "-name", "wrm-drive-*", "-mmin", "+" + strconv.Itoa(int(desktopDriveMaxAge.Minutes()))}
	desktopDrives.Range(func(k, _ any) bool {
		args = append(args, "!", "-name", path.Base(k.(string)))
		return true
	})
	guacdContainerExec(append(args, "-exec", "rm", "-rf", "{}", "+")...)
}

// guacdContainerExec runs a command in WRM's guacd container, if there is one.
func guacdContainerExec(args ...string) {
	if guacdDockerCLI() == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	guacdDockerCommand(ctx, append([]string{"exec", guacdManagedContainer}, args...)...)
}
