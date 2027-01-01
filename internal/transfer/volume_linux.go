package transfer

import (
	"os"
	"slices"

	"golang.org/x/sys/unix"
)

// idVolumes are the file systems whose inode numbers are written on the disk, or
// kept in memory as long as they are mounted. The others make them up: FAT,
// exFAT, most of the FUSE ones (NTFS-3G, SSHFS, the network mounts of GNOME and
// KDE) and the shares of the network.
var idVolumes = []uint32{
	unix.EXT4_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.F2FS_SUPER_MAGIC,
	unix.NILFS_SUPER_MAGIC, unix.REISERFS_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.RAMFS_MAGIC,
	0x2fc12fc1, // ZFS
	0xca451a4e, // bcachefs
	0x3153464a, // JFS
	0x7366746e, // NTFS, by the driver of the kernel (ntfs3)
}

// volumeKeepsIDs reports whether f is on a volume that keeps the identity of its
// files from one opening to the next.
func volumeKeepsIDs(f *os.File) bool {
	var st unix.Statfs_t
	if err := unix.Fstatfs(int(f.Fd()), &st); err != nil {
		return false
	}

	return slices.Contains(idVolumes, uint32(st.Type)) //nolint:gosec // G115: a magic number of 32 bits
}
