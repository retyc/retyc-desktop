package transfer

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// volumeKeepsIDs reports whether f is on a local NTFS or ReFS volume. File
// identifiers depend on the file system (BY_HANDLE_FILE_INFORMATION): the one
// of FAT is the place of the entry in its folder, and a server answers what it
// wants.
func volumeKeepsIDs(f *os.File) bool {
	h := windows.Handle(f.Fd())
	// Only a remote file has a protocol (FILE_REMOTE_PROTOCOL_INFO).
	var remote [64]uint64
	if windows.GetFileInformationByHandleEx(h, windows.FileRemoteProtocolInfo,
		(*byte)(unsafe.Pointer(&remote[0])), uint32(unsafe.Sizeof(remote))) == nil { //nolint:gosec // G103: Win32 call
		return false
	}
	var name [windows.MAX_PATH + 1]uint16
	if err := windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, nil, &name[0], uint32(len(name))); err != nil {
		return false
	}
	fs := windows.UTF16ToString(name[:])

	return fs == "NTFS" || fs == "ReFS"
}
