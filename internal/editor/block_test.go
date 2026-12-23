package editor

import (
	"os"
	"path/filepath"
	"testing"
)

// TestClipFailure forces an unwritable destination even when tests run as root.
func TestClipFailure(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	path, err := ClipPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	b := Buffer{Text: "文!", Anchor: 0, MarkEnd: 3, Pos: 3}
	if b.CopyClip(true) == nil || b.Selected() != "文" || b.Text != "文!" {
		t.Fatal("failed cut changed document")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = b.CopyClip(true); err != nil || b.Text != "!" {
		t.Fatal(err, b.Text)
	}
	if err = b.Paste(); err != nil || b.Text != "文!" {
		t.Fatal(err, b.Text)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if err = b.InsertFile(filepath.Dir(path)); err == nil {
		t.Fatal("directory accepted")
	}
}

// TestColumns uses display coordinates across UTF-8, a short middle row
// and CRLF endings. Only the clipboard normalizes row separators to LF.
func TestColumns(t *testing.T) {
	const text = "a文b\r\nx\r\n12345\r\n"
	b := Buffer{Text: text, Column: true, Anchor: 1, MarkEnd: len("a文b\r\nx\r\n123"), newline: "\r\n"}
	if got := b.Selected(); got != "\x01\x01\x01\x01\n文\n\n23" {
		t.Fatalf("%q", got)
	}
	b.DeleteBlock()
	if b.Text != "ab\r\nx\r\n145\r\n" {
		t.Fatalf("%q", b.Text)
	}
	b.Undo(false)
	if b.Text != text {
		t.Fatal(b.Text)
	}
}

// TestMoveColumns checks a destination below and to the right of the source.
// Deletion shifts the insertion column on the overlapping row.
func TestMoveColumns(t *testing.T) {
	const text = "abcd\n12345\nxyz\n"
	b := Buffer{Text: text, Column: true, Anchor: 1, MarkEnd: 8, Pos: 10}
	b.Transfer(true)
	if b.Text != "ad\n145bc\nxyz23\n" || b.Selected() != columnHeader+"bc\n23" {
		t.Fatal(b.Text, b.Selected())
	}
	b.Undo(false)
	if b.Text != text {
		t.Fatal(b.Text)
	}
}

// TestFilterColumns checks that a filter never sees the clipfile header
// and that an invalid result cannot damage either the text or the mark.
func TestFilterColumns(t *testing.T) {
	const original = "abcd\n12345\nxyz\n"
	b := Buffer{Text: original, Anchor: 1, MarkEnd: 8, Pos: 8, Column: true, newline: "\n"}
	if got := b.SelectionText(); got != "bc\n23" {
		t.Fatalf("sort input %q", got)
	}
	if b.InsertOutput("\x00", true) == nil || b.Text != original || !b.Column {
		t.Fatal("invalid output changed selection")
	}
	if err := b.InsertOutput("23\nbc\n", true); err != nil || b.Text != "a23d\n1bc45\nxyz\n" {
		t.Fatalf("%q %v", b.Text, err)
	}
	b.Undo(false)
	if b.Text != original || b.Pos != 8 {
		t.Fatal("undo did not restore block")
	}
}

// TestFormatterCursor places the old cursor inside a new multibyte rune.
// Both the initial replacement and redo must leave it at a valid boundary.
func TestFormatterCursor(t *testing.T) {
	b := Buffer{Text: "abc", Anchor: 0, MarkEnd: 1, Pos: 1}
	if err := b.ApplyFormatter("文"); err != nil {
		t.Fatal(err)
	}
	if b.Pos != 0 || b.Selected() != "文" || b.Text != "文bc" {
		t.Fatal("wrong selection or cursor")
	}
	b.Undo(false)
	if b.Text != "abc" || b.Pos != 1 {
		t.Fatal("undo lost original cursor")
	}
	b.Undo(true)
	if b.Text != "文bc" || b.Pos != 0 {
		t.Fatal("redo split a rune")
	}
}
