package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mc-go/internal/panel"
	"mc-go/internal/vfs"
)

// TestPanelProfile protects shared settings the port cannot edit. A path
// containing a literal backslash must survive GLib's string escaping.
func TestPanelProfile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := EditPath("panels.ini")
	if err != nil {
		t.Fatal(err)
	}
	const original = "# keep\n[New Left Panel]\ndisplay=tree\nsort_order=size\n[New Right Panel]\nuser_status2=perm\nfilter_value=*.txt\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "a\\b")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	var panels [2]panel.Panel
	panels[0].Path = other
	panels[1].Filter = panel.Filter{Pattern: "*.txt", Shell: true}
	panels[1].Listing = panel.Listing{Format: panel.Brief, Columns: 3, Custom: "name", StatusFormat: "size", UserStatus: true}
	panels[1].Sorting = panel.Sorting{Order: panel.ByExtension, FoldCase: true, Descending: true}
	if err := SavePanels(&panels, 1, [2]string{"tree", ""}); err != nil {
		t.Fatal(err)
	}
	p, err := LoadPanels()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(p.lines, ""), "# keep\n[New Left Panel]\ndisplay=tree\nsort_order=size\n") || p.sections[panelSections[1]]["user_status2"] != "perm" || p.sections[panelSections[1]]["filter_value"] != "*.txt" {
		t.Fatal(p.lines)
	}
	active, paths := p.Paths(nil)
	if p.Display[0] != "tree" || active != 1 || paths[0] != other || paths[1] != "." {
		t.Fatal(active, paths)
	}
	var restored panel.Panel
	p.Restore(1, &restored)
	if restored.Sorting != panels[1].Sorting || restored.Listing != panels[1].Listing {
		t.Fatal(restored.Sorting, restored.Listing)
	}
}

// TestPanelDisplays ensures a malformed pair of views never hides both
// listings and that returning to a listing replaces the old mode on disk.
func TestPanelDisplays(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := EditPath("panels.ini")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[New Left Panel]\ndisplay=tree\n[New Right Panel]\ndisplay=QuickView\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := LoadPanels()
	if err != nil || p.Display != [2]string{"", "quickview"} {
		t.Fatal(p.Display, err)
	}
	if err := SavePanels(&[2]panel.Panel{}, 0, [2]string{}); err != nil {
		t.Fatal(err)
	}
	p, err = LoadPanels()
	if err != nil || p.Display != [2]string{} {
		t.Fatal(p.Display, err)
	}
}

// TestVirtualOtherDir mirrors MC's startup rule: remember the address
// without contacting a server simply because the profile mentions it.
func TestVirtualOtherDir(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const address = "/sftp://user@example.org/docs"
	panels := [2]panel.Panel{{}, {Path: address, Remote: &vfs.Remote{}}}
	if err := SavePanels(&panels, 0, [2]string{}); err != nil {
		t.Fatal(err)
	}
	p, err := LoadPanels()
	if err != nil || p.sections["Dirs"]["other_dir"] != address {
		t.Fatal(p.sections, err)
	}
	if _, paths := p.Paths(nil); paths[1] != "." {
		t.Fatal(paths)
	}
	if _, paths := p.Paths([]string{".", address}); paths[1] != address {
		t.Fatal(paths)
	}
}
