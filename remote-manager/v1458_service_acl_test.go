package main

import (
	"strings"
	"testing"
)

// The access rules of the Windows service folder. TestWindowsServiceFolderOwner applies them
// to real folders, on Windows only.

func TestV1458ServiceACLOthers(t *testing.T) {
	const private = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	for _, c := range []struct {
		sddl        string
		read, write bool
	}{
		{private, false, false},
		{"O:BAG:SYD:PAI(A;OICI;FA;;;S-1-5-18)(A;OICI;FA;;;S-1-5-32-544)", false, false},
		{private + "(A;;0x2;;;BU)", false, true},
		{"D:P(A;;FRFW;;;AU)", true, true},
		{"D:P(A;;GW;;;WD)", false, true},
		{"D:P(A;OICI;FA;;;IU)", true, true},
		{private + "(A;;FA;;;S-1-5-21-1-2-3-1001)", true, true},
		{private + "(A;;FA;;;S-1-5-180)", true, true},
		// Read rights, in every form Windows writes them.
		{private + "(A;OICI;0x1200a9;;;BU)", true, false},
		{private + "(A;;FR;;;BU)", true, false},
		{private + "(A;;GR;;;WD)", true, false},
		{private + "(A;;CC;;;BU)", true, false},
		{private + "(XA;;FR;;;BU;(WIN://X == 1))", true, false},
		// Only looking at the rights or the attributes shows no data.
		{private + "(A;;RC;;;BU)", false, false},
		{private + "(A;;0x120080;;;BU)", false, false},
		{private + "(A;;DT;;;BU)", false, true}, // may delete what is in the folder
		{private + "(D;;FA;;;BU)", false, false},
		// No access list: everybody has every right.
		{"O:BAG:SY", true, true},
		{"O:BAD:NO_ACCESS_CONTROL", true, true},
		{private + "(A;;QQ;;;BU)", true, true},
	} {
		if read, write := windowsOthersAccess(c.sddl); read != c.read || write != c.write {
			t.Errorf("%s: read %v write %v, want %v %v", c.sddl, read, write, c.read, c.write)
		}
	}
}

func TestV1458ServiceACLOwner(t *testing.T) {
	const self = "S-1-5-21-1-2-3-1007"
	const list = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
	for _, c := range []struct {
		sddl, owner, issue string
	}{
		{windowsServiceDirSDDL, "BA", ""},
		{windowsServiceFileSDDL, "BA", ""},
		{"O:SYG:SY" + list, "SY", ""},
		{"O:LAG:S-1-5-21-1-2-3-513" + list, "LA", ""},
		{"O:S-1-5-21-1-2-3-500" + list, "S-1-5-21-1-2-3-500", ""},
		{"O:" + self + "G:BU" + list, self, ""},
		{"O:S-1-5-21-1-2-3-1001G:BU" + list, "S-1-5-21-1-2-3-1001", "belongs to another account, S-1-5-21-1-2-3-1001"},
		{"O:BU" + list, "BU", "belongs to another account, BU"},
		{list, "", "belongs to another account, unknown"},
		{"O:BAD:P(A;;FA;;;SY)(A;;FR;;;BU)", "BA", "another account read"},
		{"O:BAD:P(A;;FA;;;SY)(A;;FA;;;BU)", "BA", "another account write"},
	} {
		if got := sddlOwner(c.sddl); got != c.owner {
			t.Errorf("%s: owner %q, want %q", c.sddl, got, c.owner)
		}
		got := windowsAccessIssue(c.sddl, self)
		if (c.issue == "") != (got == "") || !strings.Contains(got, c.issue) {
			t.Errorf("%s: issue %q, want %q", c.sddl, got, c.issue)
		}
	}
	if windowsOwnerTrusted("", "") {
		t.Error("an unknown owner is trusted when the own account is unknown too")
	}
}

func TestV1458ServiceFolderTakeover(t *testing.T) {
	const self = "S-1-5-21-1-2-3-1007"
	const list = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
	for _, c := range []struct {
		name, owner    string
		reparse, empty bool
		want           string
	}{
		{"new", "BA", false, true, ""},
		{"earlier installation", "BA", false, false, ""},
		{"made by the administrator who installs", self, false, false, ""},
		{"made beforehand by another account, empty", "S-1-5-21-1-2-3-1001", false, true, ""},
		{"with planted files", "S-1-5-21-1-2-3-1001", false, false, `icacls "C:\ProgramData\WRM" /setowner *S-1-5-32-544 /T`},
		{"link", "BA", true, true, "link or a mount point"},
	} {
		err := windowsFolderRefusal(`C:\ProgramData\WRM`, "O:"+c.owner+list, self, c.reparse, c.empty)
		if (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
