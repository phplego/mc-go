package vfs

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
)

// ErrNotEmpty lets the panel ask for recursive deletion before touching
// any child. Other errors, including permission failures, must be reported.
var ErrNotEmpty = errors.New("directory is not empty")

// Delete removes one selected entry. Lstat is essential at every level:
// a link to a directory must be unlinked, never walked as a directory.
func (r *Remote) Delete(name string, recursive bool) error {
	if !path.IsAbs(name) || path.Clean(name) == "/" || name != path.Clean(name) {
		return fmt.Errorf("invalid remote removal path: %q", name)
	}
	info, err := r.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return r.Remove(name)
	}
	children, err := r.ReadDir(name)
	if err != nil {
		return err
	}
	if !recursive && len(children) > 0 {
		return ErrNotEmpty
	}
	for _, child := range children {
		// Reject path components from a server before joining the child.
		base := child.Name()
		if !fs.ValidPath(base) || path.Base(base) != base || base == "." {
			return fmt.Errorf("invalid remote filename: %q", base)
		}
		if err := r.Delete(path.Join(name, base), true); err != nil {
			return err
		}
	}
	// A concurrent addition makes rmdir fail instead of deleting a new file.
	return r.RemoveDirectory(name)
}
