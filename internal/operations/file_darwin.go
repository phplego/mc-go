package operations

import "golang.org/x/sys/unix"

// renameExclusive leaves an existing destination intact even when another
// process creates it while a copy is in progress.
func renameExclusive(src, dst string) error {
	return unix.RenamexNp(src, dst, unix.RENAME_EXCL)
}

// preallocate reserves blocks past the physical end of a new temporary file.
// F_PREALLOCATE does not change the logical length visible to readers.
func preallocate(fd uintptr, size int64) error {
	return unix.FcntlFstore(fd, unix.F_PREALLOCATE, &unix.Fstore_t{
		Flags: unix.F_ALLOCATEALL, Posmode: unix.F_PEOFPOSMODE, Length: size,
	})
}
