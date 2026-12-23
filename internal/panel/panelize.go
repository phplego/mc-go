package panel

import (
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// RememberResults anchors matches to the search root so changing directory
// never causes a later Panelize to operate on unrelated files.
func (p *Panel) RememberResults(names []string) {
	p.results = nil
	for _, name := range names {
		if !filepath.IsAbs(name) {
			name = filepath.Join(p.Path, name)
		}
		p.results = append(p.results, name)
	}
}

// RestoreResults rechecks the paths from Find file without running a shell.
func (p *Panel) RestoreResults() { p.Panelize(p.results) }

// localEntry keeps normal listings and shell-generated lists consistent.
// Resolve a nested symlink relative to its own directory.
func localEntry(path, name string, info os.FileInfo, pos int, now time.Time, opts Options) Entry {
	e := Entry{position: pos, Stat: *info.Sys().(*syscall.Stat_t), modifiedTime: info.ModTime(), Name: name, Bytes: info.Size(), Modified: opts.Dates.Date(info.ModTime(), now), Size: compact(uint64(info.Size()), 7, 0, opts.SI)}
	e.Marker, e.Kind, e.Directory = classify(filepath.Dir(filepath.Join(path, name)), info, os.Stat)
	if info.Mode()&os.ModeSymlink != 0 {
		e.Target, _ = os.Readlink(filepath.Join(path, name))
	}
	return e
}

// Panelize reads one path per line. A missing file can be an ordinary
// race with the command that produced the list, so omit it.
func (p *Panel) Panelize(names []string) {
	now := time.Now()
	p.Rows = []Entry{{Name: "..", Marker: "/", Directory: true, Size: "UP--DIR", Kind: "directory", Modified: p.Dates.Date(time.Unix(0, 0), now)}}
	for i, name := range names {
		if name == "" {
			continue
		}
		if filepath.IsAbs(name) {
			relative, err := filepath.Rel(p.Path, name)
			if err != nil {
				continue
			}
			name = relative
		}
		name = filepath.Clean(name)
		if name == "." || name == ".." {
			continue
		}
		info, err := os.Lstat(filepath.Join(p.Path, name))
		if err == nil {
			p.Rows = append(p.Rows, localEntry(p.Path, name, info, i, now, p.Options))
		}
	}
	p.Panelized = true
	p.Index, p.Top = 0, 0
	p.sortRows()
}
