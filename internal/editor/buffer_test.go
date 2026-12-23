package editor

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSaveConflict opens two independent editors and protects the first save.
func TestSaveConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc")
	if err := os.WriteFile(path, []byte("文\r\nabc"), 0640); err != nil {
		t.Fatal(err)
	}
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a.Pos = a.Next(1)
	a.Replace(a.Pos, a.Next(1), "")
	if a.Text != "文abc" {
		t.Fatal(a.Text)
	}
	a.Insert("\n")
	if a.Dirty() {
		t.Fatal("CRLF not preserved")
	}
	a.Insert("я")
	if err = a.Save(); err != nil {
		t.Fatal(err)
	}
	b.Insert("lost")
	if b.Save() == nil || !b.Dirty() {
		t.Fatal("overwrote another editor")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "文\r\nяabc" {
		t.Fatal(string(data), err)
	}
}

// TestBlock moves a UTF-8 block past the end of a shorter line in one undo step.
func TestBlock(t *testing.T) {
	b := Buffer{Text: "привет\nx", Anchor: -1, MarkEnd: -1}
	b.Mark()
	b.Pos = b.Next(1)
	b.Mark()
	b.Move(1)
	b.Transfer(true)
	if b.Text != "ривет\nxп" {
		t.Fatal(b.Text)
	}
	b.Undo(false)
	if b.Text != "привет\nx" {
		t.Fatal(b.Text)
	}
	b.Undo(true)
	if b.Text != "ривет\nxп" {
		t.Fatal(b.Text)
	}
}

// TestNewBuffer cannot overwrite a name created before the first save.
func TestNewBuffer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	b.Text = "edited"
	if err = os.WriteFile(path, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.Save() == nil {
		t.Fatal("unexpected overwrite")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "other" {
		t.Fatal(string(data), err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = b.Save(); err != nil {
		t.Fatal(err)
	}
	b.Text = "changed"
	if err = b.Save(); err != nil {
		t.Fatal(err)
	}
}

// TestBookmarkEdits checks that inserting lines above a marked line and
// undoing or redoing the edit preserves the target and its original column.
func TestBookmarkEdits(t *testing.T) {
	b := Buffer{Text: "one\ntwo\nthree", Pos: 5, Anchor: -1, MarkEnd: -1}
	b.ToggleBookmark()
	b.Replace(0, 0, "zero\n")
	if !b.Bookmarks[2] {
		t.Fatal(b.Bookmarks)
	}
	b.Undo(false)
	if !b.Bookmarks[1] {
		t.Fatal(b.Bookmarks)
	}
	b.Undo(true)
	b.Pos = 1
	b.JumpBookmark(1)
	if b.Text[b.Pos:] != "wo\nthree" {
		t.Fatal(b.Pos)
	}
}

// TestIndent checks the stored bytes separately from their visible markers.
func TestIndent(t *testing.T) {
	b := Buffer{Options: Options{HalfTabs: true, TabSize: 8, AutoIndent: true}, newline: "\r\n"}
	b.Tab()
	if b.Text != "    " {
		t.Fatal(b.Text)
	}
	b.Tab()
	b.Insert("abc")
	b.Insert("\n")
	if b.Text != "\tabc\r\n\t" {
		t.Fatalf("%q", b.Text)
	}
	b.Undo(false)
	if b.Text != "\tabc" {
		t.Fatal(b.Text)
	}
	b.FillTabs = true
	b.Tab()
	if b.Text != "\tabc     " {
		t.Fatal(b.Text)
	}
}

// TestSaveModes checks inode identity, old contents and stale-write protection.
func TestSaveModes(t *testing.T) {
	for mode := QuickSave; mode <= BackupSave; mode++ {
		path := filepath.Join(t.TempDir(), "data")
		if err := os.WriteFile(path, []byte("before"), 0640); err != nil {
			t.Fatal(err)
		}
		original, _ := os.Stat(path)
		b, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		b.SaveMode, b.BackupExt = mode, ".old"
		b.Text = "new"
		if err := b.Save(); err != nil {
			t.Fatal(err)
		}
		saved, _ := os.Stat(path)
		if os.SameFile(original, saved) != (mode == QuickSave) {
			t.Fatal(mode)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
			t.Fatal(mode, err)
		}
		if mode == BackupSave {
			if data, err := os.ReadFile(path + ".old"); err != nil || string(data) != "before" {
				t.Fatal(mode, err)
			}
		}
		b.Text = "stale"
		if err := os.WriteFile(path, []byte("external"), 0640); err != nil {
			t.Fatal(err)
		}
		if b.Save() == nil {
			t.Fatal("stale write", mode)
		}
	}
}

// TestReflow checks visual width, physical byte offsets and the paragraph
// boundary when one edit wraps a line and pulls up the following word.
func TestReflow(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		before := "文a bbbb" + nl + "cc dd" + nl + nl + "keep this paragraph"
		b := Buffer{Text: before, Pos: len("文a bbbb"), newline: nl, Options: Options{AutoParagraph: true, WrapLength: 8}}
		b.Insert("x")
		after := "文a" + nl + "bbbbx cc" + nl + "dd" + nl + nl + "keep this paragraph"
		pos := len("文a" + nl + "bbbbx")
		if b.Text != after || b.Pos != pos {
			t.Fatalf("%q at %d", b.Text, b.Pos)
		}
		b.Undo(false)
		if b.Text != before {
			t.Fatal(b.Text)
		}
		b.Undo(true)
		if b.Text != after || b.Pos != pos {
			t.Fatal(b.Text, b.Pos)
		}
	}
}

// TestWriteBack keeps the previous baseline on failure and advances it only
// after a successful retry. An unchanged buffer should not trigger an upload.
func TestWriteBack(t *testing.T) {
	var snapshots []string
	b, err := FromBytes("note", []byte("old"), func(original, text string, create bool) error {
		snapshots = append(snapshots, original)
		if len(snapshots) == 1 {
			return os.ErrPermission
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b.Text = "new"
	if b.Save() == nil || !b.Modified() {
		t.Fatal("failed save cleared changes")
	}
	if err = b.Save(); err != nil || b.Modified() {
		t.Fatal(err)
	}
	if err = b.Save(); err != nil {
		t.Fatal(err)
	}
	b.Text = "last"
	if err = b.Save(); err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 3 || snapshots[0] != "old" || snapshots[1] != "old" || snapshots[2] != "new" {
		t.Fatal(snapshots)
	}
}

// TestInsertAfterCR preserves the displayed cursor position on undo and
// keeps both bytes of the line ending intact on insertion and redo.
func TestInsertAfterCR(t *testing.T) {
	const original = "ab\r\ncd"
	for _, input := range []string{"x", "\n"} {
		b := Buffer{Text: original, Pos: 3, Anchor: -1, MarkEnd: -1, newline: "\r\n"}
		want := "abx\r\ncd"
		if input == "\n" {
			want = "ab\r\n\r\ncd"
		}
		b.Insert(input)
		if b.Text != want {
			t.Fatalf("insert %q: %q", input, b.Text)
		}
		b.Undo(false)
		if b.Text != original || b.Pos != 3 {
			t.Fatalf("undo %q: %q at %d", input, b.Text, b.Pos)
		}
		b.Undo(true)
		if b.Text != want {
			t.Fatalf("redo %q: %q", input, b.Text)
		}
	}
}
