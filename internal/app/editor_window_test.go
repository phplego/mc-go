package app

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestWindowOrder identifies unnamed documents by their content and checks
// that raising a middle window preserves the relative order of its siblings.
func TestWindowOrder(t *testing.T) {
	a := testSession(t)
	a.settings.Editor = true
	if err := a.documentFile(true, ""); err != nil {
		t.Fatal(err)
	}
	press := func(k tcell.Key, r rune) { a.documentKey(tcell.NewEventKey(k, r, 0)) }
	for _, r := range "abc" {
		if r != 'a' {
			a.openEditor("")
		}
		press(tcell.KeyRune, r)
	}
	check := func(want string) {
		t.Helper()
		got := ""
		for _, w := range a.doc.windows() {
			got += w.edit.Text
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	a.windowCommand("Previous")
	check("acb")
	a.windowCommand("Next")
	check("cba")
	a.windowCommand("List...")
	press(tcell.KeyRune, '1')
	check("cab")
	press(tcell.KeyCtrlU, 0)
	if a.doc.edit.Text != "" {
		t.Fatal("lost undo history")
	}
	a.requestClose(false)
	if a.doc.prompt != nil {
		press(tcell.KeyLeft, 0)
		press(tcell.KeyEnter, 0)
	}
	check("ac")
}

// TestWindowResize checks that Escape cancels a drag, while toggling
// fullscreen preserves the last size explicitly accepted with Enter.
func TestWindowResize(t *testing.T) {
	a := testSession(t)
	a.settings.Editor = true
	if err := a.documentFile(true, ""); err != nil {
		t.Fatal(err)
	}
	w := &a.doc.window
	w.Command("Toggle fullscreen", 80, 24)
	w.Command("Resize", 80, 24)
	w.Key(tcell.KeyUp, 80, 24)
	w.Key(tcell.KeyEsc, 80, 24)
	if w.TextHeight(24) != 20 {
		t.Fatal(w)
	}
	w.Command("Resize", 80, 24)
	w.Key(tcell.KeyUp, 80, 24)
	w.Key(tcell.KeyEnter, 80, 24)
	w.Command("Toggle fullscreen", 80, 24)
	w.Command("Toggle fullscreen", 80, 24)
	if w.TextHeight(24) != 19 {
		t.Fatal(w)
	}
}
