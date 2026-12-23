package ui

import (
	"slices"
	"testing"
)

// TestTreeRescan separates identical prefixes and retains expanded descendants
// only for directories that still exist after a scan.
func TestTreeRescan(t *testing.T) {
	tree := NewTree()
	tree.Expand([]string{"a", "ab", "b"})
	tree.Child()
	tree.Expand([]string{"inner"})
	tree.index = 0
	tree.Expand([]string{"a", "ab", "other"})
	if !slices.Equal(tree.paths, []string{"/", "/a", "/a/inner", "/ab", "/other"}) {
		t.Fatal(tree.paths)
	}
	tree.Child()
	tree.Forget()
	if tree.Path() != "/ab" || len(tree.paths) != 3 {
		t.Fatal(tree.paths)
	}
	tree.index = 0
	tree.Forget()
	if tree.Path() != "/" {
		t.Fatal(tree.paths)
	}
}
