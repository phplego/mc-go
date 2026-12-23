package editor

import "strings"

// Exists distinguishes a new name from an existing empty file before overwrite.
func (b *Buffer) Exists() bool { return !b.newFile }

// SaveAs writes through the destination snapshot taken before the overwrite
// prompt. Keep the current name, selection and undo stack intact on failure.
func (b *Buffer) SaveAs(dst *Buffer, ending string) error {
	// Saving over the current file must still detect external changes
	// made since the original Open, even before this dialog appeared.
	if dst.Path == b.Path {
		dst.original, dst.newFile, dst.target = b.original, b.newFile, b.target
		dst.writeBack = b.writeBack
		dst.shared = b.shared
	}
	dst.Options, dst.Text = b.Options, b.Text
	if ending != "" {
		// Treat CRLF as one separator even in files with mixed line endings.
		lf := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(b.Text)
		dst.Text = strings.ReplaceAll(lf, "\n", ending)
	}
	dst.AskLock = b.AskLock
	dst.AskDetach = b.AskDetach
	if err := b.saveTo(dst); err != nil {
		return err
	}
	if dst.Text != b.Text {
		// Conversion changes byte offsets throughout the file. Like a reload,
		// it invalidates old cursor, bookmark and undo positions.
		*b = *dst
	} else {
		// F2 must use the new destination even when no text conversion
		// was needed and the original undo history can stay in place.
		b.Path, b.target, b.original = dst.Path, dst.target, dst.Text
		b.writeBack = dst.writeBack
		b.shared = dst.shared
		b.modified, b.newFile = false, false
	}
	if ending != "" {
		b.newline = ending
	}
	return nil
}
