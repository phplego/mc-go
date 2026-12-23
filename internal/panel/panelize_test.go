package panel

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRestoreResults checks the absolute target, including after leaving
// the search root. A missing result must not select another file instead.
func TestRestoreResults(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dir")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "a file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Read(root, false)
	if err != nil {
		t.Fatal(err)
	}
	p.RememberResults([]string{"a file", "missing"})
	if err := p.Change(dir); err != nil {
		t.Fatal(err)
	}
	p.RestoreResults()
	p.Index = 1
	if got := p.Selected(); len(got) != 1 || got[0] != path {
		t.Fatal(got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := p.Reload(false); err != nil {
		t.Fatal(err)
	}
	if !p.Panelized || len(p.Rows) != 1 || p.Current().Name != ".." {
		t.Fatal(p.Rows)
	}
	if err := p.Change(".."); err != nil || p.Panelized || p.Path != dir {
		t.Fatal(p.Path, err)
	}
}

// TestVersionSort keeps directory order available after a natural sort.
func TestVersionSort(t *testing.T) {
	p := Panel{Rows: []Entry{{Name: "a10"}, {Name: "a2", position: 1}}}
	p.ApplySort(Sorting{Order: ByVersion})
	if p.Index != 1 || p.Current().Name != "a10" {
		t.Fatal(p.Rows)
	}
	p.ApplySort(Sorting{Order: Unsorted})
	if p.Index != 0 || p.Current().Name != "a10" {
		t.Fatal(p.Rows)
	}
}
