package vfs

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// memberInfo exposes the ExtFS listing to the same transfer loop as local
// and SFTP files. Synthesized parent directories have no stored mode or date.
type memberInfo struct{ entry Entry }

func (m memberInfo) Name() string       { return path.Base(m.entry.Path) }
func (m memberInfo) Size() int64        { return m.entry.Size }
func (m memberInfo) ModTime() time.Time { return m.entry.Modified }
func (m memberInfo) IsDir() bool        { return m.entry.Dir }
func (m memberInfo) Sys() any           { return nil }

// Mode supplies ordinary permissions for entries without Unix attributes.
func (m memberInfo) Mode() os.FileMode {
	if m.entry.Dir {
		return os.ModeDir | 0755
	}
	if m.entry.Perm != 0 {
		return m.entry.Perm
	}
	return 0644
}

// Info supplies the same type information to the panel and transfer code.
func (e Entry) Info() os.FileInfo { return memberInfo{e} }

// Stat resolves a name relative to the archive, including implicit directories.
func (a *Archive) Stat(member string) (os.FileInfo, error) {
	resolved, err := a.resolve(member)
	if err != nil {
		return nil, err
	}
	return a.Lstat(resolved)
}

// Lstat follows directory aliases but preserves the selected link itself.
func (a *Archive) Lstat(member string) (os.FileInfo, error) {
	member = path.Clean(member)
	if member == "." {
		return memberInfo{Entry{Dir: true, Modified: a.parentTime}}, nil
	}
	if i, ok := a.index[member]; ok {
		return a.Entries[i].Info(), nil
	}
	dir, name := path.Split(member)
	entry, ok := a.Children(strings.TrimSuffix(dir, "/"))[name]
	if !ok {
		return nil, &os.PathError{Op: "stat", Path: member, Err: os.ErrNotExist}
	}
	if entry.Modified.IsZero() {
		entry.Modified = a.Opened
	}
	return memberInfo{entry}, nil
}

// OpenMember unlinks the private copy as soon as the reader owns the file.
// ExtFS commands need a filename, but the transfer only needs a seekable fd.
func (a *Archive) OpenMember(member string) (*os.File, error) {
	f, err := os.CreateTemp("", "mc-go-member-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if err = f.Close(); err != nil {
		return nil, err
	}
	if err = a.CopyOut(member, f.Name()); err != nil {
		return nil, err
	}
	return os.Open(f.Name())
}

// Base retains the double slash separating an ExtFS archive from its members.
func (a *Archive) Base() string {
	file := a.File
	if a.inner != nil {
		file = a.inner.path()
	}
	return fmt.Sprintf("%s/%s://", file, path.Base(a.Helper))
}

// Update invokes a single ExtFS mutation, then checks the resulting listing.
// A helper may silently ignore unsupported verbs. Never assume exit code zero
// alone is sufficient to remove the source of a move.
func (a *Archive) Update(verb, member string, local ...string) error {
	if a.ReadOnly() {
		return fmt.Errorf("read-only archive: %s", a.File)
	}
	// 7z expands wildcards even in quoted arguments, including for delete.
	if path.Base(a.Helper) == "u7z" && strings.ContainsAny(member, "*?") {
		return fmt.Errorf("ambiguous 7z name %q", member)
	}
	if !pathIsMember(member) || strings.HasPrefix(member, "-") {
		return fmt.Errorf("invalid archive member %q", member)
	}
	args := append([]string{verb, a.File, member}, local...)
	if err := exec.Command(a.Helper, args...).Run(); err != nil {
		return fmt.Errorf("%s %s: %w", verb, member, err)
	}
	if a.inner != nil {
		a.inner.changed = true
	}
	if err := a.Reload(); err != nil {
		return err
	}
	info, err := a.Stat(member)
	switch verb {
	case "rm", "rmdir":
		if os.IsNotExist(err) {
			return nil
		}
	case "copyin", "mkdir":
		if err == nil && info.IsDir() == (verb == "mkdir") {
			return nil
		}
	}
	return fmt.Errorf("cannot verify %s of %s", verb, member)
}

// pathIsMember excludes absolute paths, traversal and the archive root.
// Helpers receive these strings literally, including any embedded slashes.
func pathIsMember(name string) bool {
	return name != "." && filepath.IsLocal(name) && path.Clean(name) == name
}

// Mkdir refuses to replace an existing file or an implicit directory.
func (a *Archive) Mkdir(member string) error {
	if _, err := a.Stat(member); err == nil {
		return &os.PathError{Op: "mkdir", Path: member, Err: os.ErrExist}
	}
	return a.Update("mkdir", member)
}

// Delete asks the caller for recursive confirmation before touching children.
// ZIP writers may omit directory records, so removing the last child can
// also remove its parent from the listing.
func (a *Archive) Delete(member string, recursive bool) error {
	if !pathIsMember(member) {
		return fmt.Errorf("invalid archive path %q", member)
	}
	info, err := a.Stat(member)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return a.Update("rm", member)
	}
	children := a.Children(member)
	if len(children) > 0 && !recursive {
		return ErrNotEmpty
	}
	for _, child := range children {
		if err := a.Delete(child.Path, true); err != nil {
			return err
		}
	}
	if _, err := a.Stat(member); os.IsNotExist(err) {
		return nil
	}
	return a.Update("rmdir", member)
}

// IsContainer identifies the local file behind this index, even through aliases.
func (a *Archive) IsContainer(info os.FileInfo) bool { return os.SameFile(a.source, info) }
