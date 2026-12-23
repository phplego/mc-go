package panel

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mc-go/internal/vfs"
)

// OpenArchive keeps the directory listing available for an immediate return.
func (p *Panel) OpenArchive(archive *vfs.Archive) {
	saved := *p
	p.local = &saved
	// Only the saved parent addresses the server. Member operations must
	// go through the archive, even when the outer file lives on SFTP.
	p.Remote = nil
	p.Archive = archive
	p.Member = ""
	p.browse("")
}

// browse builds a virtual panel without passing member names to local file
// operations. Returning from the root restores the original cursor and marks.
func (p *Panel) browse(name string) {
	if name == ".." && p.Member == "" {
		*p = *p.local
		return
	}
	old := p.Member
	p.Member = filepath.Join(old, name)
	if p.Member == "." {
		p.Member = ""
	}
	p.Title = filepath.Base(p.Archive.File) + "/" + filepath.Base(p.Archive.Helper) + "://" + p.Member
	p.Space = ""
	now := time.Now()
	stamp := p.Dates.Date(p.Archive.ParentTime(p.Member), now)
	p.Rows = []Entry{{Modified: stamp, Name: "..", Directory: true, Marker: "/", Kind: "directory", Size: "UP--DIR"}}
	for base, child := range p.Archive.Children(p.Member) {
		if p.HideDotFiles && strings.HasPrefix(base, ".") {
			continue
		}
		e := Entry{Name: base, Marker: " ", Size: compact(uint64(child.Size), 7, 0, p.SI), Bytes: child.Size, Directory: child.Dir, modifiedTime: child.Modified}
		e.Marker, e.Kind, e.Directory = classify(p.Member, child.Info(), p.Archive.Stat)
		e.Target = child.Target
		// Device records carry a major/minor pair instead of file data.
		if child.Perm&os.ModeDevice != 0 {
			e.Marker, e.Kind = "+", "device"
			if child.Perm&os.ModeCharDevice != 0 {
				e.Marker = "-"
			}
			e.Size = fmt.Sprintf("%d,%d", child.Major, child.Minor)
		}
		if child.Modified.IsZero() {
			e.Modified = p.Dates.Date(p.Archive.Opened, now)
		} else {
			e.Modified = p.Dates.Date(child.Modified, now)
		}
		if p.visible(e) {
			p.Rows = append(p.Rows, e)
		}
	}
	p.Index, p.Top = 0, 0
	p.sortRows()
	if name == ".." {
		p.SelectName(filepath.Base(old))
	}
}

// Location is the full VFS address. Path alone points to the local return
// directory while browsing an archive. Remote paths already include the host.
func (p *Panel) Location() string {
	if p.Archive != nil {
		return p.Archive.Base() + p.Member
	}
	return p.Path
}

// OpenArchivePath follows an explicit command-line address such as
// outer.zip/uzip://inner.zip/uzip://docs. Build the normal Enter history
// on a copy so a missing member leaves the starting directory untouched.
func (p *Panel) OpenArchivePath(address string, nested *vfs.Nested) {
	next := *p
	for {
		layer, rest, ok := strings.Cut(address, "://")
		if !ok {
			break
		}
		dir, helper := filepath.Split(layer)
		name := filepath.Clean(dir)
		if next.Archive == nil {
			file, err := filepath.Abs(name)
			if err != nil || next.Change(filepath.Dir(file)) != nil {
				return
			}
			name = file
		} else if err := next.Change(filepath.Dir(name)); err != nil {
			return
		}
		archive, err := nested.Open(next.Archive, name, helper)
		if err != nil {
			return
		}
		next.SelectName(filepath.Base(name))
		next.OpenArchive(archive)
		address = rest
	}
	if next.Archive == nil {
		return
	}
	if address != "" {
		info, err := next.Archive.Stat(address)
		if err != nil || !info.IsDir() {
			return
		}
		next.browse(address)
	}
	*p = next
}
