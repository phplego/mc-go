package panel

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"

	"mc-go/internal/vfs"

	"github.com/pkg/sftp"
)

// Virtual reports whether local filesystem calls would address the wrong host.
func (p *Panel) Virtual() bool { return p.Remote != nil || p.Archive != nil }

// CloseRemote releases the connection owned by this panel.
func (p *Panel) CloseRemote() {
	// Leaving an archive via a bookmark or quitting bypasses the ".." row.
	for p.Archive != nil && p.local != nil {
		p = p.local
	}
	if p.Remote != nil {
		p.Remote.Close()
		p.Remote = nil
	}
}

// Connect prepares the first listing before replacing a working connection.
// Keep the local snapshot to restore its cursor and marks on leaving the server.
func (p *Panel) Connect(address string) error {
	remote, dir, err := vfs.ConnectWithOptions(address, p.AskPass, p.FTP)
	if err != nil {
		return err
	}
	next := *p
	// Reconnecting from inside an archive also closes its underlying
	// server. Return to the original local listing, never a closed client.
	parent := p
	for parent.Virtual() && parent.local != nil {
		parent = parent.local
	}
	saved := *parent
	next.local = &saved
	next.Remote, next.Archive, next.Panelized = remote, nil, false
	next.Member = ""
	if err = next.remoteDir(dir); err != nil {
		remote.Close()
		return err
	}
	p.CloseRemote()
	*p = next
	return nil
}

// remoteDir joins only POSIX paths. The VFS prefix is a display address,
// never part of a server filename or a path passed to a local command.
func (p *Panel) remoteDir(dir string) error {
	if dir == ".." && p.Member == "/" {
		p.CloseRemote()
		*p = *p.local
		return nil
	}
	if !path.IsAbs(dir) {
		dir = path.Join(p.Member, dir)
	}
	dir = path.Clean(dir)
	timeout := 0
	switch {
	case strings.HasPrefix(p.Remote.Base, "/ftp://"):
		timeout = p.FTPDirectoryTimeout
	case strings.HasPrefix(p.Remote.Base, "/sh://"):
		timeout = p.ShellDirectoryTimeout
	}
	files, err := p.Remote.Listing(dir, timeout)
	if err != nil {
		return err
	}
	now := time.Now()
	// SFTP ReadDir omits "..". Ask for the parent's timestamp separately.
	// A restricted server can allow listing a child but deny its parent.
	stamp := ""
	// At the VFS root ".." leaves the server, so MC shows the local root.
	var parent fs.FileInfo
	if dir == "/" {
		parent, _ = os.Stat("/")
	} else {
		parent, _ = p.Remote.Stat(path.Dir(dir))
	}
	if parent != nil && !parent.ModTime().IsZero() {
		stamp = p.Dates.Date(parent.ModTime(), now)
	}
	rows := []Entry{{Name: "..", Marker: "/", Size: "UP--DIR", Kind: "directory", Directory: true, Modified: stamp}}
	for i, f := range files {
		name := f.Name()
		// A server supplies names, never paths. Reject traversal before a
		// selected entry can become a local download destination.
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "/\x00") {
			return fmt.Errorf("invalid remote filename %q", name)
		}
		if p.HideDotFiles && strings.HasPrefix(name, ".") {
			continue
		}
		e := Entry{Name: name, Bytes: f.Size(), Size: compact(uint64(f.Size()), 7, 0, p.SI), Modified: p.Dates.Date(f.ModTime(), now), modifiedTime: f.ModTime(), position: i}
		if stat, ok := f.Sys().(*sftp.FileStat); ok {
			e.Stat = syscall.Stat_t{Mode: statMode(stat.Mode), Uid: stat.UID, Gid: stat.GID, Size: f.Size()}
		}
		e.Marker, e.Kind, e.Directory = classify(dir, f, p.Remote.Stat)
		if f.Mode()&fs.ModeSymlink != 0 {
			e.Target, _ = p.Remote.ReadLink(path.Join(dir, name))
		}
		if p.visible(e) {
			rows = append(rows, e)
		}
	}
	old := p.Member
	p.Member, p.Rows, p.Space = dir, rows, ""
	p.Path = p.Remote.Base + dir
	p.Title = strings.TrimPrefix(p.Path, "/")
	p.Index, p.Top = 0, 0
	p.sortRows()
	if dir == path.Dir(old) {
		p.SelectName(path.Base(old))
	}
	return nil
}

// ChildPath joins a relative name inside the panel's filesystem. Cleaning
// only the member path preserves the double slash in a VFS address.
func (p *Panel) ChildPath(name string) string {
	if p.Remote != nil {
		return p.Remote.Base + path.Join(p.Member, name)
	}
	return path.Join(p.Path, name)
}
