//go:build !windows

package settings

import (
	"errors"
	"os"
	"strconv"
	"syscall"
)

// spoolUser tells apart the accounts that chose the same spool_dir.
func spoolUser() string { return strconv.Itoa(os.Geteuid()) }

// checkOwnDir accepts a directory, not a link to one, of the current user.
func checkOwnDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return pathless(err)
	}
	if !info.IsDir() {
		return errors.New("not a directory")
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return errors.New("owned by another account")
	}

	return nil
}

// restrictDir keeps the other accounts out of dir, checked by checkOwnDir.
func restrictDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return pathless(err)
	}
	if info.Mode().Perm()&0o077 == 0 {
		return nil
	}

	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // G302: a directory
		return pathless(err)
	}

	return checkClosed(dir)
}

// checkClosed refuses dir when its mode lets other accounts in: a volume without
// modes may ignore a chmod, and report no error. It does not see exFAT on macOS,
// which shows 0700, and the current account as the owner, whatever is set.
func checkClosed(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return pathless(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("its volume cannot keep other accounts out")
	}

	return nil
}
