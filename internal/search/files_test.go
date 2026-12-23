package search

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestFileSearch checks line numbers and directory rules without depending
// on the order a filesystem returns sibling entries.
func TestFileSearch(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"docs", "build", "builder"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		"Top.TXT":          "cat cat\nscatter\nCAT\n",
		"docs/sub.txt":     strings.Repeat(" ", 100000) + "cat",
		".hidden.txt":      "cat",
		"build/skip.txt":   "cat",
		"builder/keep.txt": "cat",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("..", filepath.Join(root, "docs", "loop")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Top.TXT", filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	q := DefaultFiles()
	q.Name, q.Content, q.Ignore = "*.txt", "cat", "build"
	q.SkipHidden, q.Follow, q.Sensitive = true, true, false
	q.Text.Whole, q.Text.Sensitive = true, false
	run := func(want []Hit) {
		t.Helper()
		f, err := q.Prepare(root)
		if err != nil {
			t.Fatal(err)
		}
		var got []Hit
		err = f.Walk(func() bool { return true }, func(hit Hit) {
			hit.Path, _ = filepath.Rel(root, hit.Path)
			got = append(got, hit)
		})
		if err != nil || len(got) != len(want) {
			t.Fatalf("got %v, want %v: %v", got, want, err)
		}
		for _, hit := range want {
			if !slices.Contains(got, hit) {
				t.Fatalf("missing %v in %v", hit, got)
			}
		}
	}
	run([]Hit{{"Top.TXT", 1}, {"Top.TXT", 3}, {"link.txt", 1}, {"link.txt", 3}, {"docs/sub.txt", 1}, {"builder/keep.txt", 1}})
	q.First, q.Recursive, q.Follow = true, false, false
	run([]Hit{{"Top.TXT", 1}, {"link.txt", 1}})
	q.Name, q.Shell, q.Content = "^top[.]txt$", false, ""
	run([]Hit{{"Top.TXT", 0}})
	q.Start, q.Name, q.Recursive = "docs", "sub", true
	run([]Hit{{"docs/sub.txt", 0}})
}

// TestFileCancellation ensures the walker polls even when nothing matches.
func TestFileCancellation(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	q := DefaultFiles()
	q.Name = "missing"
	f, err := q.Prepare(root)
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	err = f.Walk(func() bool { checks++; return checks < 3 }, func(hit Hit) { t.Fatal(hit) })
	if err != nil || checks != 3 {
		t.Fatal(checks, err)
	}
}

// TestFilePatternErrors keeps unsupported options distinct from bad syntax.
func TestFilePatternErrors(t *testing.T) {
	q := DefaultFiles()
	q.Content, q.Text.Mode, q.Text.Charsets = "word", Regex, true
	if _, err := q.Prepare("."); err != ErrCharsets {
		t.Fatal(err)
	}
	q.Content, q.Text.Charsets = "[", false
	if _, err := q.Prepare("."); err != ErrContentPattern {
		t.Fatal(err)
	}
}
