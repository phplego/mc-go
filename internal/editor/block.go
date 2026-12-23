package editor

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"mc-go/internal/profile"
)

// ClipPath follows the shared mcedit clipboard location.
// A missing clipboard is normal before the first copy.
func ClipPath() (string, error) {
	root, err := profile.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "mcedit", "mcedit.clip"), nil
}

// Unmark ends both live and fixed selections.
func (b *Buffer) Unmark() { b.Anchor, b.MarkEnd, b.Column = -1, -1, false }

// SelectionText omits the clipfile header so external filters process
// only the visible rows, even when reversing their order.
func (b *Buffer) SelectionText() string {
	if b.Column && b.Anchor >= 0 {
		return b.columnText()
	}
	lo, hi := b.Block()
	return b.Text[lo:hi]
}

// Selected returns the bytes to copy, preserving the original line endings.
func (b *Buffer) Selected() string {
	if b.Column && b.Anchor >= 0 {
		return columnHeader + b.SelectionText()
	}
	return b.SelectionText()
}

// DeleteBlock removes the selection as one undoable action.
func (b *Buffer) DeleteBlock() {
	if b.Column && b.Anchor >= 0 {
		b.editColumns(true, "")
		return
	}
	lo, hi := b.Block()
	if lo < hi {
		b.Replace(lo, hi, "")
	}
}

// CopyClip publishes a private file before touching the selection. A failed
// write leaves the old clipboard and the selected text intact, even on Cut.
func (b *Buffer) CopyClip(cut bool) error {
	text := b.Selected()
	if text == "" {
		return nil
	}
	if err := StoreClip(text, b.ClipboardStore); err != nil {
		return err
	}
	if cut {
		b.DeleteBlock()
	}
	if cut || b.DropSelectionOnCopy {
		b.Unmark()
	}
	return nil
}

// StoreClip shares the clipfile and the configured export command between
// editor blocks, dialog input and the panel command line.
func StoreClip(text, command string) error {
	path, err := ClipPath()
	if err != nil {
		return err
	}
	if err := writeClip(path, []byte(text)); err != nil {
		return err
	}
	if command != "" {
		// Only the profile command is shell syntax. Pass the filename as a
		// single argument even when the data directory contains spaces.
		_ = exec.Command("/bin/sh", "-c", command+` "$1"`, "clipboard", path).Run()
	}
	return nil
}

// writeClip publishes complete bytes for both selection and external paste.
func writeClip(path string, text []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".clip-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// InsertFile handles both explicit file insertion and pasting. Do not let
// binary data from an external clipboard violate the UTF-8 buffer invariant.
func (b *Buffer) InsertFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("only regular files can be inserted")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return b.InsertOutput(string(data), false)
}

// InsertOutput validates the entire result before replacing any selection.
// A normal paste inserts at the cursor. Sort replaces only the marked block.
func (b *Buffer) InsertOutput(text string, replace bool) error {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return errors.New("cannot insert binary data")
	}
	if replace && b.Column && b.Anchor >= 0 {
		// Anchor the replacement on the first row even for a bottom-up mark.
		// sort terminates its final row with LF, unlike a stored rectangle.
		old := b.Pos
		b.Pos, _ = b.Block()
		count := len(b.undo)
		b.editColumns(true, strings.TrimSuffix(text, "\n"))
		if len(b.undo) > count {
			b.undo[count].from = old
		}
		return nil
	}
	if text == "" && (!replace || b.Anchor < 0) {
		return nil
	}
	if block, ok := strings.CutPrefix(text, columnHeader); ok && !replace {
		if block != "" {
			b.editColumns(false, block)
		}
		return nil
	}
	pos, end := b.Pos, b.Pos
	if replace {
		pos, end = b.Block()
		if pos == end && text == "" {
			return nil
		}
	}
	b.Replace(pos, end, text)
	if !b.CursorAfter {
		b.Pos = pos
		b.undo[len(b.undo)-1].to = pos
	}
	return nil
}

// Paste ignores an empty clipboard but reports actual read errors.
func (b *Buffer) Paste() error {
	path, err := ClipPath()
	if err != nil {
		return err
	}
	if b.ClipboardPaste != "" {
		// MC consumes stdout independently of the exit code. No output
		// leaves the current clipfile available for a local paste.
		data, _ := exec.Command("/bin/sh", "-c", b.ClipboardPaste).Output()
		if len(data) != 0 {
			if err := writeClip(path, data); err != nil {
				return err
			}
		}
	}
	err = b.InsertFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ApplyFormatter selects the replacement and restores the cursor, unlike a
// plain paste. Redo must return to the same valid boundary as the first edit.
func (b *Buffer) ApplyFormatter(text string) error {
	if text == "" {
		return nil
	}
	count := len(b.undo)
	// Preserve the cursor's byte position without splitting a UTF-8 character
	// if the replacement is shorter or contains multibyte text.
	pos := b.Pos
	lo, hi := b.Block()
	columns := b.Column
	if err := b.InsertOutput(text, hi > lo); err != nil {
		return err
	}
	if hi > lo && !columns {
		b.Anchor, b.MarkEnd = lo, lo+len(text)
	}
	b.Pos = min(pos, len(b.Text))
	for b.Pos > 0 && b.Pos < len(b.Text) && !utf8.RuneStart(b.Text[b.Pos]) {
		b.Pos--
	}
	if len(b.undo) > count {
		b.undo[count].to = b.Pos
	}
	return nil
}
