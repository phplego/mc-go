package editor

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDefinitions covers both explicit names and etags records where
// the matching part of the original source is the only available label.
func TestDefinitions(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := "\f\nsrc/a.c,40\nint foo(\x7ffoo\x012,12\nvoid food(\x7f5,56\nfoo\x7fbad\n"
	if err := os.WriteFile(filepath.Join(root, "TAGS"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	labels, targets := Definitions(dir, "fo")
	if len(labels) != 2 || labels[0] != "foo -> src/a.c:2" || labels[1] != "food( -> src/a.c:5" || targets[1] != (Target{filepath.Join(dir, "a.c"), 5}) {
		t.Fatal(labels, targets)
	}
	if err := os.WriteFile(filepath.Join(dir, "TAGS"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if rows, _ := Definitions(dir, "fo"); len(rows) != 0 {
		t.Fatal("searched above nearest TAGS")
	}
}
