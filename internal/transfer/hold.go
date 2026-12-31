package transfer

import (
	"io/fs"
	"os"
)

// hold checks that each source still is the regular file that the user added,
// and keeps it open until release: the core opens sources by name, maybe long
// after this check (corePath). It reads their size again, which may have
// changed, and returns the total.
func hold(sources []source) (size int64, release func(), failure *Failure) {
	var held []*os.File
	release = func() {
		for _, f := range held {
			_ = f.Close()
		}
	}
	limit := maxHeld()
	for i := range sources {
		s := &sources[i]
		f, info, problem := openAdded(s.path, s.info)
		if problem != "" {
			release()

			return 0, func() {}, &Failure{Problem: problem, Name: s.name}
		}
		s.size, s.mod, s.open = info.Size(), info.ModTime(), s.path
		size += info.Size()
		// Past the limit the file is only checked, to leave descriptors to
		// the upload itself.
		if len(held) < limit {
			held = append(held, f)
			s.open = corePath(f, s.path)
		} else {
			_ = f.Close()
		}
	}

	return size, release, nil
}

// openAdded opens path if it still is the file added. The check is made on the
// handle: what path names may change at any time, a folder above it included.
func openAdded(path string, added fs.FileInfo) (*os.File, fs.FileInfo, Problem) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, ProblemFile
	}
	// Refused before it is opened: opening a pipe or a device has effects.
	if !sendable(path, info.Mode()) {
		return nil, nil, ProblemFileReplaced
	}
	f, info, err := openFile(path)
	if err != nil {
		return nil, nil, ProblemFile
	}
	if !sendable(path, info.Mode()) || !sameAdded(f, added, info) {
		_ = f.Close()

		return nil, nil, ProblemFileReplaced
	}

	return f, info, ""
}

// stableIDs reports whether the volume of an open file keeps the identity of
// its files, which os.SameFile compares. A variable for the tests.
var stableIDs = volumeKeepsIDs

// sameAdded reports whether f, described by info, is the file added. FAT, exFAT
// and network shares may give one file another identity at its next opening (on
// macOS, the first cluster of its content): its size and date stand in there.
func sameAdded(f *os.File, added, info fs.FileInfo) bool {
	if os.SameFile(added, info) {
		return true
	}

	return !stableIDs(f) && added.Size() == info.Size() && added.ModTime().Equal(info.ModTime())
}

// sendable reports whether mode is the one of a file to send, which may be
// irregular (a file kept online).
func sendable(path string, mode fs.FileMode) bool {
	return mode&(fs.ModeType&^fs.ModeIrregular) == 0 && !isJunction(path, mode)
}

// openFile opens path without following a link there, where the system can.
func openFile(path string) (*os.File, fs.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|openFlags, 0) //nolint:gosec // G304: a file the user chose to send
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()

		return nil, nil, err
	}

	return f, info, nil
}
