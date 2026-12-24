//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
)

// runningAsSystemService reports whether this process runs as the Windows service.
func runningAsSystemService() bool {
	return isWindowsService()
}

// secureServiceDir creates or restricts a service data directory: it belongs to the
// administrators, and only they and SYSTEM have access. A folder that is already there and
// belongs to another account is taken over only when it is empty (windowsFolderRefusal).
func secureServiceDir(dir, user string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G703 -- service data directory from the service spec or -data-dir
		return err
	}
	sddl, err := windowsPathSDDL(dir)
	if err != nil {
		return fmt.Errorf("read the security descriptor: %v", err)
	}
	reparse, err := isReparsePoint(dir)
	if err != nil {
		return err
	}
	empty, err := isEmptyDir(dir)
	if err != nil {
		return err
	}
	self := ownAccountSID()
	if err := windowsFolderRefusal(dir, sddl, self, reparse, empty); err != nil {
		return err
	}
	if err := setPrivateWindowsACL(dir, true); err != nil {
		return err
	}
	if windowsOwnerTrusted(sddlOwner(sddl), self) {
		return nil
	}
	// Its former owner may have put something in between the look and the lock.
	if empty, err = isEmptyDir(dir); err != nil {
		return err
	}
	if !empty {
		return fmt.Errorf("another account put files into %s while WRM took the folder over; look at them, delete the folder and try again", dir)
	}
	return nil
}

func isEmptyDir(dir string) (bool, error) {
	entries, err := os.ReadDir(dir) // #nosec G304 G703 -- service data directory from the service spec or -data-dir
	return len(entries) == 0, err
}

const openNoWait = 0

const openDir = 0

// Everybody can make a folder that leads elsewhere, so allowed goes by the place alone.
func onlyOwner(os.FileInfo) int { return -1 }

func authorOf(int, os.FileInfo) int { return -1 }

func openOldRoot(dir string) (*os.Root, error) { return os.OpenRoot(dir) }

// allowed: the installer may copy what it has open into the folder of the service, which only
// administrators can read, when no link or setting led out of the old folder.
func (o *oldPlace) allowed(f *os.File, in *oldFolder, name string, _ bool) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() && !fi.IsDir() {
		return errors.New("is not a file")
	}
	if in == nil {
		return errOtherAccount
	}
	if _, err := in.Stat(name); err != nil { // the way through a link that leads out
		return errOtherAccount
	}
	return nil
}

// sqliteFileInUse: a WRM, or another program, has the open SQLite database in use. SQLite locks
// these bytes, in WAL mode for as long as the database is open.
func sqliteFileInUse(f *os.File) (bool, error) {
	const shared, bytes = 0x40000002, 510
	h, at := windows.Handle(f.Fd()), &windows.Overlapped{Offset: shared}
	err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, bytes, 0, at)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, windows.UnlockFileEx(h, 0, bytes, 0, at)
}

// privateFolder makes a folder that only administrators can reach, like the data directory.
func (s serviceSpec) privateFolder() (string, error) {
	removeLeftovers(s.DataDir)
	return os.MkdirTemp(s.DataDir, ".wrm-install-*")
}

// secureServiceFile restricts a service data file in the same way.
func secureServiceFile(path, user string) error {
	_ = os.Chmod(path, 0o600) // #nosec G703 -- service data file from the service spec
	return setPrivateWindowsACL(path, false)
}

// setPrivateWindowsACL sets the owner and the access list in one step.
func setPrivateWindowsACL(path string, dir bool) error {
	sddl := windowsServiceFileSDDL
	if dir {
		sddl = windowsServiceDirSDDL
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("security descriptor: %v", err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("security descriptor owner: %v", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("security descriptor DACL: %v", err)
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, dacl, nil)
	runtime.KeepAlive(sd)
	return err
}

// windowsPathSDDL reads the owner and the access list of a path.
func windowsPathSDDL(path string) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	sddl := sd.String()
	if sddl == "" {
		return "", errors.New("it has no text form")
	}
	return sddl, nil
}

func isReparsePoint(path string) (bool, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		return false, err
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}

// ownAccountSID is the account this process runs as, "" when Windows does not say.
func ownAccountSID() string {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return ""
	}
	return tu.User.Sid.String()
}

// dataPermissionIssues checks the owner and the access list of the service data paths. Only
// what lets another account write stops the service: earlier versions did not look at read
// rights and the owner, and a service that ran must start after an update.
func dataPermissionIssues(paths []string) (issue string, stops bool) {
	var issues []string
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, err := os.Stat(p); err != nil { // #nosec G703 -- service data paths from the service spec or the environment
			continue
		}
		sddl, err := windowsPathSDDL(p)
		if err != nil {
			issues = append(issues, fmt.Sprintf("%s (cannot read the security descriptor: %v)", p, err))
			stops = true
			continue
		}
		if issue := windowsAccessIssue(sddl, ownAccountSID()); issue != "" {
			issues = append(issues, fmt.Sprintf("%s (%s)", p, issue))
			_, write := windowsOthersAccess(sddl)
			stops = stops || write
		}
	}
	return strings.Join(issues, "; "), stops
}

// dirOwner: a file made or copied into the data directory gets its access list from there.
func dirOwner(string) (uid, gid uint32, ok bool) { return 0, 0, false }

// matchOwner does nothing on Windows: files made inside the data directory inherit its
// access list.
func matchOwner(path, dir string) {}

func (f *serviceFolder) secure(name string) error {
	return secureServiceFile(filepath.Join(f.Name(), name), f.user)
}

func (f *serviceFolder) secureDir(name string) error {
	return secureServiceDir(filepath.Join(f.Name(), name), f.user)
}

// giveTo: a new file inherits the private access list of the data directory.
func giveTo(*os.File, string, os.FileMode) error { return nil }

func (f *serviceFolder) giveLink(string) error { return nil }
