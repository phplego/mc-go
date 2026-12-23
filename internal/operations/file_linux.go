package operations

import "golang.org/x/sys/unix"

// renameExclusive publishes a file or directory only if the destination
// is still absent. Checking first would race with another writer.
func renameExclusive(src, dst string) error {
	return unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
}

// preallocate reserves space without extending a partial copy on cancellation.
func preallocate(fd uintptr, size int64) error {
	return unix.Fallocate(int(fd), unix.FALLOC_FL_KEEP_SIZE, 0, size)
}
