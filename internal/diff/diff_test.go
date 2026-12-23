package diff

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDiffAlias rejects a recursive helper before starting a child process.
func TestDiffAlias(t *testing.T) {
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(dir, "diff")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if _, err := Open(self, self); err == nil || err.Error() != "diff in PATH points to this executable" {
		t.Fatalf("unexpected diff error: %v", err)
	}
}

// TestAlignment checks numbering around leading gaps, replacements of
// unequal length, deletions, empty lines and a missing final newline.
func TestAlignment(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for name, text := range map[string]string{a: "same\nold\nmore\n\ndrop\nlast", b: "new\nsame\nother\n\nlast"} {
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Open(a, b)
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 0}, {4, 4}, {5, 0}, {6, 5}}
	if len(c.Rows) != len(want) || c.Count != 3 {
		t.Fatal(c.Rows)
	}
	for i, pair := range want {
		if c.Rows[i].Line != pair {
			t.Fatalf("row %d: %v", i, c.Rows[i])
		}
	}
	if n, gap := c.Position(3, 1); n != 3 || gap != 1 {
		t.Fatal(n, gap)
	}
	if c.Jump(0, 1) != 2 || c.Jump(5, -1) != 2 || c.Lines[0][5] != "last" {
		t.Fatal(c)
	}
}

// TestChanges keeps shared text between two independent edits unmarked.
func TestChanges(t *testing.T) {
	got := Changes("a OLD middle OLD z", "a NEW middle NEW z")
	for i, marked := range got {
		if marked != (i >= 2 && i < 5 || i >= 13 && i < 16) {
			t.Fatalf("unexpected highlight at byte %d: %v", i, got)
		}
	}
}
