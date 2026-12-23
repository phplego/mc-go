package editor

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSaveAs checks disk bytes as well as the new baseline used by F2.
func TestSaveAs(t *testing.T) {
	for _, ending := range []string{"", "\n", "\r\n", "\r"} {
		dir := t.TempDir()
		dst, err := Open(filepath.Join(dir, "new"))
		if err != nil {
			t.Fatal(err)
		}
		b := &Buffer{Text: "a\r\nb\nc\r", Path: "old"}
		want := b.Text
		if ending != "" {
			want = "a" + ending + "b" + ending + "c" + ending
		}
		if err = b.SaveAs(dst, ending); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(dst.Path)
		if err != nil || string(data) != want || b.Text != want || b.Modified() || b.Path != dst.Path {
			t.Fatalf("%q: %q %v", ending, data, err)
		}
	}
}

// TestSaveAsConflict simulates another writer during the overwrite question.
func TestSaveAsConflict(t *testing.T) {
	name := filepath.Join(t.TempDir(), "empty")
	dst, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = dst.Save(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	b := &Buffer{Path: "old", Text: "edited"}
	if b.SaveAs(dst, "") == nil || b.Path != "old" || !b.Modified() {
		t.Fatal("lost edits on conflict")
	}
	data, err := os.ReadFile(name)
	if err != nil || string(data) != "external" {
		t.Fatalf("unexpected destination %q: %v", data, err)
	}
}

// TestSaveAsWriteBack ensures a new empty file is published exactly once
// and F2 sends the next revision to that file, not the original server path.
func TestSaveAsWriteBack(t *testing.T) {
	src, err := FromBytes("first", []byte{}, func(string, string, bool) error { return os.ErrPermission })
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	dst, err := FromBytes("second", nil, func(old, text string, create bool) error {
		if create != (calls == 0) || old != "" {
			t.Fatal(old, create, calls)
		}
		calls++
		return nil
	})
	if err != nil || dst.Exists() || !src.Exists() {
		t.Fatal(err)
	}
	if err := src.SaveAs(dst, ""); err != nil {
		t.Fatal(err)
	}
	src.Text = "next"
	if err := src.Save(); err != nil || calls != 2 || !src.Exists() {
		t.Fatal(err, calls)
	}
}
