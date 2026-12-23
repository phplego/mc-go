package diff

import (
	"errors"
	"os"
	"strings"

	"mc-go/internal/editor"
)

// Backups tracks the files created by this comparison. The first merge
// keeps the original until F2 or the exit prompt resolves all pending edits.
type Backups [2]os.FileInfo

// Merge replaces the entire changed group at the top of the viewport.
// F5 writes the first file and Shift+F5 the second, even after Ctrl+U.
func (b *Backups) Merge(c *Comparison, row, dst int) error {
	if len(c.Rows) == 0 || !c.Rows[row].Changed {
		return nil
	}
	start, end := row, row+1
	for start > 0 && c.Rows[start-1].Changed {
		start--
	}
	for end < len(c.Rows) && c.Rows[end].Changed {
		end++
	}

	// Read real lines from the opposite side inside the group. Skipping
	// gaps implements insert, delete and replace without separate cases.
	var text strings.Builder
	for i, r := range c.Rows {
		side := dst
		if i >= start && i < end {
			side = 1 - dst
		}
		if n := r.Line[side]; n != 0 {
			text.WriteString(c.Lines[side][n-1])
		}
	}
	file, err := c.destination(dst)
	if err != nil {
		return err
	}
	if b[dst] == nil {
		info, err := backup(file.Path+"~~~", file.Text)
		if err != nil {
			return err
		}
		b[dst] = info
	}
	file.Text = text.String()
	return file.Save()
}

// destination checks the displayed snapshot before using the editor's
// atomic save. An external edit requires Ctrl+R and a fresh comparison.
func (c *Comparison) destination(side int) (*editor.Buffer, error) {
	file, err := editor.Open(c.Paths[side])
	if err != nil {
		return nil, err
	}
	if file.Text != strings.Join(c.Lines[side], "") {
		return nil, errors.New("file changed on disk, reload with Ctrl+R")
	}
	file.SaveMode = editor.SafeSave
	return file, nil
}

// backup refuses existing names, including symlinks and recovery copies
// from interrupted sessions. Never expose private contents through umask.
func backup(path, text string) (os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil {
		_, err = f.WriteString(text)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(path)
		return nil, err
	}
	return info, nil
}

// Finish keeps the current version on Save or restores the first backup
// on No. Never remove a backup replaced by another process.
func (b *Backups) Finish(c *Comparison, save bool) error {
	for side, original := range b {
		if original == nil {
			continue
		}
		path := c.Paths[side] + "~~~"
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(info, original) {
			return errors.New("merge backup was replaced")
		}
		if !save {
			file, err := c.destination(side)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			file.Text = string(data)
			if err := file.Save(); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		b[side] = nil
	}
	return nil
}
