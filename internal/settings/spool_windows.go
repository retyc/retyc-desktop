package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// spoolUser tells apart the accounts that chose the same spool_dir.
func spoolUser() string {
	sid, err := userSID()
	if err != nil {
		return "user" // checkOwnDir fails for the same reason
	}
	sum := sha256.Sum256([]byte(sid.String()))

	return hex.EncodeToString(sum[:4])
}

// userSID returns the SID of the current user.
func userSID() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("current user: %w", err)
	}

	return u.User.Sid, nil
}

// checkOwnDir accepts a directory, not a link or a junction to one, of the
// current user (of the Administrators, as an elevated process creates it).
func checkOwnDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return pathless(err)
	}
	if info.Mode().Type() != os.ModeDir {
		return errors.New("not a directory")
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("reading the owner: %w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("reading the owner: %w", err)
	}
	me, err := userSID()
	if err != nil {
		return err
	}
	if !owner.Equals(me) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return errors.New("owned by another account")
	}

	return nil
}

// restrictDir replaces the access list of dir, and of what it holds, with one
// that lets in the user, the system and the administrators only: the modes of
// os.Mkdir do nothing on Windows, where dir inherits the list of its parent.
// A volume without access lists (FAT, exFAT) is refused.
func restrictDir(dir string) error {
	if err := checkACLSupport(dir); err != nil {
		return err
	}
	me, err := userSID()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(
		"D:P(A;OICI;FA;;;" + me.String() + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return fmt.Errorf("access list: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("access list: %w", err)
	}
	err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	if err != nil {
		return fmt.Errorf("setting the access list: %w", err)
	}

	return nil
}

// checkACLSupport refuses a volume that keeps no access list.
func checkACLSupport(dir string) error {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return errors.New("invalid name")
	}
	h, err := windows.CreateFile(p, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fmt.Errorf("opening: %w", err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var flags uint32
	if err := windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return fmt.Errorf("reading the volume: %w", err)
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return errors.New("its volume cannot keep other accounts out")
	}

	return nil
}
