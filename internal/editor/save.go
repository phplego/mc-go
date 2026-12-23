package editor

import (
	"errors"
	"os"
	"strings"
)

// ErrSaveCancelled leaves the editor open and its pending edits intact.
var ErrSaveCancelled = errors.New("save cancelled")

// Save modes use the numeric values stored in MC's ini.
const (
	QuickSave = iota
	SafeSave
	BackupSave
)

// checkOriginal refuses stale data before any write to an existing file.
func (b *Buffer) checkOriginal() error {
	current, err := os.ReadFile(b.target)
	if err != nil {
		return err
	}
	if string(current) != b.original {
		return errors.New("file changed on disk, save cancelled")
	}
	return nil
}

// quickSave keeps the inode. Verify the opened file before writing so a
// replaced link cannot redirect the write between the initial stat and open.
func (b *Buffer) quickSave(info os.FileInfo) error {
	f, err := os.OpenFile(b.target, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	opened, err := f.Stat()
	if err == nil && !os.SameFile(info, opened) {
		err = errors.New("file replaced during save")
	}
	if err == nil {
		err = b.checkOriginal()
	}
	if err == nil {
		_, err = f.WriteString(b.Text)
	}
	if err == nil {
		err = f.Truncate(int64(len(b.Text)))
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// backup publishes the previous inode under the chosen suffix before
// replacing the document. An interrupted save still leaves the original.
func (b *Buffer) backup(temp string) error {
	if b.BackupExt == "" || strings.ContainsAny(b.BackupExt, "/\\") {
		return errors.New("invalid backup extension")
	}
	link := temp + ".bak"
	if err := os.Link(b.target, link); err != nil {
		return err
	}
	defer os.Remove(link)
	return os.Rename(link, b.target+b.BackupExt)
}
