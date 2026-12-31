package settings

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// aces returns the SIDs path lets in, and whether it inherits none.
func aces(t *testing.T, path string) (sids []string, protected bool) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("no access list: %v", err)
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			t.Fatalf("entry %d has the type %d", i, ace.Header.AceType)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)) //nolint:gosec // G103: the SID that ends the entry
		sids = append(sids, sid.String())
	}
	slices.Sort(sids)

	return sids, control&windows.SE_DACL_PROTECTED != 0
}

// The directory, and a file it held under a wide access list, let in the user,
// SYSTEM and the Administrators only.
func TestSpoolDirAccessList(t *testing.T) {
	me, err := userSID()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{me.String(), "S-1-5-18", "S-1-5-32-544"}
	slices.Sort(want)

	own := PrivateSpoolDir(t.TempDir())
	if err := os.Mkdir(own, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(own, "retyc-spool-1")
	write(t, file, "x")
	wide, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := wide.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(own, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := aces(t, file); !slices.Contains(got, "S-1-1-0") {
		t.Fatalf("before: %v, want Everyone", got)
	}

	if err := CheckSpoolDir(own); err != nil {
		t.Fatal(err)
	}
	got, protected := aces(t, own)
	if !slices.Equal(got, want) || !protected {
		t.Errorf("the directory lets in %v (protected: %t), want %v", got, protected, want)
	}
	if got, _ := aces(t, file); !slices.Equal(got, want) {
		t.Errorf("the file lets in %v, want %v", got, want)
	}
}

func TestSpoolDirBehindAJunction(t *testing.T) {
	target := t.TempDir()
	spool := filepath.Join(target, "retyc-spool-1")
	write(t, spool, "x")
	before, _ := aces(t, target)
	own := PrivateSpoolDir(t.TempDir())
	//nolint:gosec // G204: paths of the test
	mklink := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", own, target)
	if out, err := mklink.CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	if err := CheckSpoolDir(own); !errors.Is(err, ErrSpoolDir) {
		t.Errorf("CheckSpoolDir of a junction = %v", err)
	}
	if after, _ := aces(t, target); !slices.Equal(before, after) {
		t.Errorf("the access list behind the junction changed: %v, then %v", before, after)
	}
	if n := PurgeSpool(own); n != 0 {
		t.Errorf("PurgeSpool through a junction = %d", n)
	}
	if _, err := os.Stat(spool); err != nil {
		t.Error("the file behind the junction is gone")
	}
}

func TestSpoolDirOfAnotherAccountWindows(t *testing.T) {
	// The Windows directory belongs to TrustedInstaller.
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkOwnDir(dir); err == nil || err.Error() != "owned by another account" {
		t.Fatalf("checkOwnDir = %v", err)
	}
}
