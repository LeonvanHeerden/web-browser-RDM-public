//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// runningAsSystemService reports whether this process is the installed system service
// (a unit/rc.d service; on macOS the LaunchDaemon runs as root, the LaunchAgent as a user).
func runningAsSystemService() bool {
	if serviceMode == "" {
		return false
	}
	if runtime.GOOS == "darwin" && os.Geteuid() != 0 {
		return false
	}
	return true
}

// secureServiceDir creates or restricts a service data directory: 0700, owned by the
// service account.
func secureServiceDir(dir, user string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G703 -- service data directory from the service spec or -data-dir
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 G703 -- owner-only service data directory
		return err
	}
	chownToUser(dir, user)
	return nil
}

// secureServiceFile restricts a service data file to 0600 and the service account.
func secureServiceFile(path, user string) error {
	if err := os.Chmod(path, 0o600); err != nil { // #nosec G703 -- service data file from the service spec
		return err
	}
	chownToUser(path, user)
	return nil
}

// dataPermissionIssues checks Unix permissions of the service data paths: a group/other
// permission bit or an owner other than the service account or root is reported and stops the
// service at Business and Enterprise.
func dataPermissionIssues(paths []string) (issue string, stops bool) {
	var issues []string
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		fi, err := os.Stat(p) // #nosec G703 -- service data paths from the service spec or the environment
		if err != nil {
			continue
		}
		if perm := fi.Mode().Perm(); perm&0o077 != 0 {
			issues = append(issues, fmt.Sprintf("%s (mode %04o, accessible by group or others)", p, perm))
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			if int(st.Uid) != os.Geteuid() && int(st.Uid) != 0 {
				issues = append(issues, fmt.Sprintf("%s (owned by uid %d)", p, st.Uid))
			}
		}
	}
	return strings.Join(issues, "; "), len(issues) > 0
}

// dirOwner returns the account that owns a directory.
func dirOwner(dir string) (uid, gid uint32, ok bool) {
	fi, err := os.Stat(dir) // #nosec G703 -- data directory from the command line
	if err != nil {
		return 0, 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return st.Uid, st.Gid, true
}

// matchOwner gives a restored file to the owner of the data directory, so that a restore run
// as root leaves a database the service account can open.
func matchOwner(path, dir string) {
	if os.Geteuid() != 0 {
		return
	}
	fi, err := os.Stat(dir) // #nosec G703 -- data directory from the command line
	if err != nil {
		return
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if err := os.Chown(path, int(st.Uid), int(st.Gid)); err != nil { // #nosec G703 -- a file WRM just wrote into the operator's data directory
			fmt.Fprintf(os.Stderr, "WARNING: %s could not be given to the owner of %s: %v\n", path, dir, err)
		}
	}
}

// giveToServiceUser gives a file copied into the service data directory to its account.
func giveToServiceUser(path, user string) { chownToUser(path, user) }

// platformMovePlan: only Windows has an installation that people start from Downloads and that
// WRM can move by itself. Elsewhere -install-service does it.
func platformMovePlan() *movePlan { return nil }

func platformMove() (int, error) { return 0, errors.New("not supported on this system") }
