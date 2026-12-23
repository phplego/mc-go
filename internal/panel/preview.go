package panel

import (
	"errors"
	"path/filepath"
	"strings"

	"mc-go/internal/viewer"
)

// OpenViewer gives the viewer ownership of the selected source. The display
// name inside a VFS excludes the host or container, just as in MC's F3.
func (p *Panel) OpenViewer(name string) (*viewer.Viewer, error) {
	if !p.Virtual() {
		return viewer.Open(filepath.Join(p.Path, name))
	}
	member := filepath.Join(p.Member, name)
	if p.Archive != nil {
		file, err := p.Archive.OpenMember(member)
		if err != nil {
			return nil, err
		}
		// Archive listings report a symlink's own size, not the target size.
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}
		return viewer.OpenSource(member, file, info.Size())
	}
	info, err := p.Remote.Stat(member)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Select a regular file")
	}
	file, err := p.Remote.Open(member)
	if err != nil {
		return nil, err
	}
	return viewer.OpenSource(strings.TrimPrefix(member, "/"), file, info.Size())
}
