package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"

	"mc-go/internal/config"
)

// TestHotlistMoveCycle keeps an invalid destination from detaching an entire
// subtree. Both the original parent and its children must stay reachable.
func TestHotlistMoveCycle(t *testing.T) {
	root := &config.HotEntry{}
	group := &config.HotEntry{Name: "Work", Parent: root}
	nested := &config.HotEntry{Name: "Docs", Parent: group}
	root.Children = []*config.HotEntry{group}
	group.Children = []*config.HotEntry{nested}
	var source, dest hotlist
	source.open(root)
	for _, target := range []*config.HotEntry{group, nested} {
		dest.open(target)
		source.move(&dest)
		if source.dirty || group.Parent != root || root.Children[0] != group || group.Children[0] != nested {
			t.Fatal("moving a group into its subtree changed the hotlist")
		}
	}
}

// TestHotlistSaveFailure blocks the profile directory with a regular file.
// Enter keeps the edited tree for retry, while Esc can still dismiss it.
func TestHotlistSaveFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, "mc"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	d := Hotlist(&config.HotEntry{}, dir, false, false)
	d.hotlist.place(&config.HotEntry{Name: "Work", Path: dir}, false, true)
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	esc := tcell.NewEventKey(tcell.KeyEsc, 0, 0)
	if d.Key(enter, nil) || d.hotlist.popup == nil || d.ChosenPath(enter) != "" {
		t.Fatal("failed save accepted a directory")
	}
	if d.Key(enter, nil) || !d.hotlist.dirty || d.hotlist.popup != nil {
		t.Fatal("failed save lost the edit")
	}
	if d.Key(esc, nil) || !d.Key(esc, nil) {
		t.Fatal("cannot close after a failed save")
	}
}
