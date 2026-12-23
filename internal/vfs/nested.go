package vfs

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Nested owns one working copy per virtual path for the lifetime of both
// panels. Parents always precede their children in opening order.
type Nested struct{ opened []*Archive }

// workingCopy is shared by the panel, editor and transfer snapshots. A
// successful helper operation marks the file even on coarse timestamp filesystems.
type workingCopy struct {
	parent   Archive
	remote   *Remote
	replace  func(name, file, original string) error
	member   string
	original string
	changed  bool
}

// Open resolves local and nested archives through the same extension rules.
// ExtFS needs a real path, so preserve the basename in a private directory.
func (n *Nested) Open(parent *Archive, name, helper string) (*Archive, error) {
	if parent == nil {
		return Open(name, helper)
	}
	if !pathIsMember(name) {
		return nil, fmt.Errorf("invalid archive member %q", name)
	}
	return n.open(&workingCopy{parent: *parent, member: name}, helper)
}

// OpenRemote keeps the original connection alive until all child archives
// have been flushed. The boolean reports a new download for the status line.
// A nil replace function means the server is read-only.
func (n *Nested) OpenRemote(r *Remote, name, helper string, replace func(string, string, string) error) (*Archive, bool, error) {
	w := &workingCopy{remote: r, member: name, replace: replace}
	a, err := n.open(w, helper)
	return a, err == nil && a.inner == w, err
}

// open shares the downloaded file across panels, including two independent
// connections to the same server path. Only the first copy owns a connection.
func (n *Nested) open(w *workingCopy, helper string) (*Archive, error) {
	name := w.member
	for _, a := range n.opened {
		if a.inner.path() == w.path() {
			return a, a.Reload()
		}
	}
	dir, err := os.MkdirTemp("", "mc-go-archive-*")
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, filepath.Base(name))
	if err = w.copyOut(file); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	a, err := Open(file, helper)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	original, err := Digest(os.Open(file))
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	if info, err := w.stat(name); err == nil {
		a.parentTime = info.ModTime()
	}
	if w.remote != nil {
		w.remote.Retain()
	}
	w.original = original
	a.inner = w
	n.opened = append(n.opened, a)
	return a, nil
}

// path is the user-visible address, independent of the temporary filename.
func (w *workingCopy) path() string {
	if w.remote != nil {
		return w.remote.Base + w.member
	}
	return w.parent.Base() + w.member
}

// stat reads timestamps from the enclosing filesystem for the ".." row.
func (w *workingCopy) stat(name string) (os.FileInfo, error) {
	if w.remote != nil {
		return w.remote.Stat(name)
	}
	return w.parent.Stat(name)
}

// copyOut streams a remote archive to disk. Keep the original basename
// because ExtFS helpers may choose their decoder by extension.
func (w *workingCopy) copyOut(file string) error {
	if w.remote == nil {
		return w.parent.CopyOut(w.member, file)
	}
	in, err := w.remote.Open(w.member)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// Close writes children before parents so every enclosing archive picks
// up the new bytes. Keep failed copies available for manual recovery.
func (n *Nested) Close() error {
	var result error
	for i := len(n.opened) - 1; i >= 0; i-- {
		a := n.opened[i]
		if a.inner.remote != nil {
			defer a.inner.remote.Close()
		}
		if a.inner.changed {
			if err := a.inner.save(a.File); err != nil {
				result = errors.Join(result, fmt.Errorf("%w (working copy: %s)", err, a.File))
				continue
			}
		}
		result = errors.Join(result, os.RemoveAll(filepath.Dir(a.File)))
	}
	n.opened = nil
	return result
}

// save refuses to recreate a deleted member or overwrite a changed entry.
func (w *workingCopy) save(file string) error {
	if w.remote != nil {
		return w.replace(w.member, file, w.original)
	}
	if err := w.parent.Reload(); err != nil {
		return err
	}
	current, err := Digest(w.parent.OpenMember(w.member))
	if err != nil {
		return err
	}
	if current != w.original {
		return fmt.Errorf("archive member changed: %s", w.member)
	}
	want, err := Digest(os.Open(file))
	if err != nil {
		return err
	}
	if err = w.parent.Update("copyin", w.member, file); err != nil {
		return err
	}
	got, err := Digest(w.parent.OpenMember(w.member))
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("archive write failed verification: %s", w.member)
	}
	return nil
}

// Digest compares large working copies without holding their contents in memory.
func Digest(file io.ReadCloser, err error) (string, error) {
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	_, err = io.Copy(h, file)
	return string(h.Sum(nil)), err
}
