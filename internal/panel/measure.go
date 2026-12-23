package panel

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// Measure implements Ctrl+Space. A marked directory selects batch mode,
// even if the cursor is on a plain file. On ".." measure all directories.
// Only a single-entry command may advance the cursor.
func (p *Panel) Measure(advance bool, height int) error {
	if p.Archive != nil {
		return errors.New("Cannot measure archive directories")
	}
	marked := false
	for _, e := range p.Rows {
		if e.Directory && e.Target == "" && e.Marked {
			marked = true
			break
		}
	}
	all := p.Current() != nil && p.Current().Name == ".."
	for i := range p.Rows {
		e := &p.Rows[i]
		if !e.Directory || e.Name == ".." || e.Target != "" {
			continue
		}
		if marked && !e.Marked || !marked && !all && i != p.Index {
			continue
		}
		total, err := p.directorySize(e.Name)
		if err != nil {
			return err
		}
		e.Bytes, e.measured = total, true
		e.Size = compact(uint64(total), 7, 0, p.SI)
	}
	if !all && !marked && advance {
		p.Move(1, height)
	}
	if p.Order == BySize {
		p.ApplySort(p.Sorting)
	}
	return nil
}

// directorySize sums non-directory entries, including the length of each
// symlink itself. Neither traversal follows a link to its target.
func (p *Panel) directorySize(name string) (int64, error) {
	if p.Remote != nil {
		return p.remoteSize(filepath.Join(p.Member, name))
	}
	var total int64
	err := filepath.WalkDir(filepath.Join(p.Path, name), func(_ string, item fs.DirEntry, err error) error {
		if err != nil || item.IsDir() {
			return err
		}
		info, err := item.Info()
		if err == nil {
			total += info.Size()
		}
		return err
	})
	return total, err
}

// remoteSize uses the attributes returned by one SFTP listing per directory.
// A server may supply a single child name but never a traversal path.
func (p *Panel) remoteSize(dir string) (int64, error) {
	files, err := p.Remote.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, f := range files {
		if !f.IsDir() {
			total += f.Size()
			continue
		}
		name := f.Name()
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "/\x00") {
			return 0, fmt.Errorf("invalid remote filename %q", name)
		}
		size, err := p.remoteSize(filepath.Join(dir, name))
		if err != nil {
			return 0, err
		}
		total += size
	}
	return total, nil
}
