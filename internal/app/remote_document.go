package app

import (
	"errors"
	"io"
	"os"
	"path"
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/operations"
	"mc-go/internal/vfs"
	"mc-go/internal/viewer"
)

// remoteFile binds the bytes read at open time to the server and resolved
// path used for writeback. A nil slice means a new name, not an empty file.
type remoteFile struct {
	server operations.Endpoint
	target string
	data   []byte
	view   *viewer.Viewer
}

// readRemote accepts addresses on either connected panel. Resolve links
// before opening so saving never replaces the symlink itself.
func (a *session) readRemote(name string, create bool) (*remoteFile, error) {
	for _, i := range []int{a.active, 1 - a.active} {
		r := a.panels[i].Remote
		if r == nil || !strings.HasPrefix(name, r.Base+"/") {
			continue
		}
		target := path.Clean(strings.TrimPrefix(name, r.Base))
		f := &remoteFile{server: operations.Endpoint{Client: r.Client}, target: target}
		// Only an absent directory entry may become a new file. A dangling
		// link or a permission error must remain visible to the user.
		info, err := r.Lstat(target)
		if create && errors.Is(err, os.ErrNotExist) {
			return f, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			f.target, err = r.RealPath(target)
			if err != nil {
				return nil, err
			}
			info, err = r.Stat(f.target)
			if err != nil {
				return nil, err
			}
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("Select a regular file")
		}
		file, err := r.Open(f.target)
		if err != nil {
			return nil, err
		}
		// F3 transfers ownership of the SFTP handle to the viewer. F4 needs
		// the complete original for conflict detection when saving.
		if !create {
			f.view, err = viewer.OpenSource(strings.TrimPrefix(f.target, "/"), file, info.Size())
			return f, err
		}
		defer file.Close()
		f.data, err = io.ReadAll(file)
		return f, err
	}
	return nil, errors.New("No matching remote connection")
}

// save uses the editor's latest baseline, including changes made by F2.
func (f *remoteFile) save(original, text string, create bool) error {
	return f.server.SaveEdit(f.target, original, text, create)
}

// readVirtual loads a writable snapshot for an editor or association.
// A missing file has nil data. Only the editor may create it.
func (a *session) readVirtual(name string) (*remoteFile, error) {
	if vfs.ServerPath(name) {
		return a.readRemote(name, true)
	}
	return a.readArchive(name)
}

// editorBuffer gives Open and Save As the same rules for names and conflicts.
func (a *session) editorBuffer(name string) (*editor.Buffer, error) {
	if !strings.Contains(name, "://") {
		return editor.Open(name)
	}
	f, err := a.readVirtual(name)
	if err != nil {
		return nil, err
	}
	// The bound save method lives with the buffer. Release the read buffer
	// once the editor owns the original text for its conflict check.
	b, err := editor.FromBytes(name, f.data, f.save)
	f.data = nil
	return b, err
}

// readArchive binds the editor to its original archive and relative member.
// Save uses the same byte-for-byte conflict check as SFTP editing.
func (a *session) readArchive(name string) (*remoteFile, error) {
	for _, p := range a.panels {
		if p.Archive == nil {
			continue
		}
		member, ok := strings.CutPrefix(name, p.Archive.Base())
		if !ok {
			continue
		}
		archive := *p.Archive
		f := &remoteFile{server: operations.Endpoint{Archive: &archive}, target: member}
		file, err := archive.OpenMember(member)
		if os.IsNotExist(err) {
			return f, nil
		}
		if err != nil {
			return nil, err
		}
		defer file.Close()
		f.data, err = io.ReadAll(file)
		return f, err
	}
	return nil, errors.New("No matching archive panel")
}
