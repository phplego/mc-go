package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"mc-go/internal/ui"
)

// TestTreeActions drives the actual prompts and job queue against a private
// directory. No operation should use the hidden file panel as its source.
func TestTreeActions(t *testing.T) {
	a := testSession(t)
	tree := ui.NewTree()
	a.view.Tree = tree
	press := func(key tcell.Key) { a.key(tcell.NewEventKey(key, 0, 0)) }
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "item"), []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(source, "/"), "/") {
		tree.Expand([]string{part})
		tree.Child()
	}
	a.panels[0].Rows[1].Marked = true
	press(tcell.KeyF8)
	press(tcell.KeyEsc)
	if tree.Path() != source || a.dialog != nil {
		t.Fatal("cancelled removal changed the tree")
	}
	press(tcell.KeyF8)
	press(tcell.KeyEnter)
	if a.dialog == nil || tree.Path() != source {
		t.Fatal("nonempty directory was not protected")
	}
	press(tcell.KeyEnter)
	for _, key := range []tcell.Key{tcell.KeyF5, tcell.KeyF6} {
		target := filepath.Join(root, tcell.KeyNames[key])
		press(key)
		for _, r := range target {
			a.key(tcell.NewEventKey(tcell.KeyRune, r, 0))
		}
		press(tcell.KeyEnter)
		a.waitJob(t, false)
		data, err := os.ReadFile(filepath.Join(target, "item"))
		if err != nil || string(data) != "payload" || !a.panels[0].Rows[1].Marked {
			t.Fatalf("transfer %v: %q %v", key, data, err)
		}
	}
	if tree.Path() != root {
		t.Fatal("moved directory remains selected", tree.Path())
	}
}
