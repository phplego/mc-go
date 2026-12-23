package panel

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCompare distinguishes byte differences from size and timestamp changes.
func TestCompare(t *testing.T) {
	var panes [2]Panel
	for i, data := range []string{"one", "two"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "same")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1000, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		p, err := Read(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		p.SelectName("same")
		panes[i] = p
	}
	for _, method := range []string{"Quick", "Size only", "Thorough"} {
		if err := Compare(&panes[0], &panes[1], method); err != nil {
			t.Fatal(err)
		}
		for i := range panes {
			if panes[i].Current().Marked != (method == "Thorough") {
				t.Fatal(method, i)
			}
		}
	}
	if err := os.Remove(filepath.Join(panes[1].Path, "same")); err != nil {
		t.Fatal(err)
	}
	if Compare(&panes[0], &panes[1], "Thorough") == nil {
		t.Fatal("expected read error")
	}
	for i := range panes {
		if !panes[i].Current().Marked {
			t.Fatal("comparison lost marks")
		}
	}
}

// TestPanelFilter keeps directories navigable while filtering regular files.
func TestPanelFilter(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"note.TXT", "note.md", "note.txt~"} {
		if err := os.WriteFile(filepath.Join(sub, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Read(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.SetFilter(Filter{Pattern: "*.txt", FilesOnly: true, Shell: true}); err != nil {
		t.Fatal(err)
	}
	if len(p.Rows) != 2 || p.Rows[1].Name != "sub" {
		t.Fatal(p.Rows)
	}
	if err = p.Change("sub"); err != nil {
		t.Fatal(err)
	}
	if err = p.SetFilter(Filter{Pattern: "[", Shell: true}); err == nil {
		t.Fatal("invalid filter accepted")
	}
	if len(p.Rows) != 2 || p.Rows[1].Name != "note.TXT" {
		t.Fatal(p.Rows)
	}
	if err = p.SetFilter(Filter{}); err != nil {
		t.Fatal(err)
	}
	opts := p.Options
	opts.ShowBackups = false
	if err = p.Configure(opts, false); err != nil || len(p.Rows) != 3 {
		t.Fatal(err, p.Rows)
	}
}
