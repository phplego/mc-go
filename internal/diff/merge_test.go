package diff

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMerge compares actual bytes after applying a hunk and after rollback.
// Mixed endings and an unterminated last line must survive both operations.
func TestMerge(t *testing.T) {
	for _, pair := range [][2]string{{"a\nb\n", "b\n"}, {"", "abc"}, {"a\nb\n", "a\nc\nd\n"}, {"a\r\nb", "a\r\nc"}} {
		for dst := range 2 {
			dir := t.TempDir()
			paths := [2]string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}
			for i, p := range paths {
				if err := os.WriteFile(p, []byte(pair[i]), 0640); err != nil {
					t.Fatal(err)
				}
			}
			c, err := Open(paths[0], paths[1])
			if err != nil {
				t.Fatal(err)
			}
			var backups Backups
			if err := backups.Merge(c, len(c.Rows)-1, dst); err != nil {
				t.Fatal(err)
			}
			if !c.Rows[len(c.Rows)-1].Changed {
				if err := backups.Merge(c, 0, dst); err != nil {
					t.Fatal(err)
				}
			}
			c, err = Open(paths[0], paths[1])
			if err != nil || c.Count != 0 {
				t.Fatal(pair, dst, err)
			}
			if err := backups.Finish(c, false); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(paths[dst])
			if err != nil || string(got) != pair[dst] {
				t.Fatal(string(got), err)
			}
		}
	}
}

// TestMergeCollision leaves an existing recovery copy and target untouched.
func TestMergeCollision(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	files := map[string]string{a: "old", b: "new", a + "~~~": "previous"}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Open(a, b)
	if err != nil {
		t.Fatal(err)
	}
	var backups Backups
	if err := backups.Merge(c, 0, 0); !os.IsExist(err) {
		t.Fatal(err)
	}
	for path, text := range files {
		if data, err := os.ReadFile(path); err != nil || string(data) != text {
			t.Fatal(path, err)
		}
	}
}
