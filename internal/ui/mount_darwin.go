package ui

import (
	"strings"

	"golang.org/x/sys/unix"
)

// mountInfo reuses the snapshot used for free space. Darwin includes the
// mount point, backing device and filesystem name as NUL-terminated arrays.
func mountInfo(dir string, disk *unix.Statfs_t) (mount, device, kind string) {
	mount = unix.ByteSliceToString(disk.Mntonname[:])
	// APFS firmlinks can resolve /private/tmp to the Data volume. MC
	// matches visible path components, so use the enclosing root mount.
	if mount != "/" && dir != mount && !strings.HasPrefix(dir, mount+"/") {
		var root unix.Statfs_t
		if unix.Statfs("/", &root) == nil {
			*disk = root
			mount = "/"
		}
	}
	return mount, unix.ByteSliceToString(disk.Mntfromname[:]), unix.ByteSliceToString(disk.Fstypename[:])
}
