package ui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestFieldPointer checks that a scrolled field maps screen cells to runes.
// Drag backwards over a double-width character and replace the selection.
func TestFieldPointer(t *testing.T) {
	f := preset("аб界cd")
	hit := target{left: 10, right: 20, input: &f, start: 2}
	hit.place(13, false)
	if f.pos != 4 || f.initial {
		t.Fatal("expected cursor after c", f.pos)
	}
	hit.place(10, true)
	f.Edit(tcell.NewEventKey(tcell.KeyRune, 'x', 0))
	if f.Value() != "абxd" || f.pos != 3 {
		t.Fatal(f.Value(), f.pos)
	}
}

// TestNestedDeletePointer exercises the five-way confirmation without
// starting a filesystem operation. Only a matching release can choose Abort.
func TestNestedDeletePointer(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(96, 27)
	v := View{Screen: screen}
	p := RecursiveDelete("docs", 1, 1, true)
	p.Draw(v)
	if len(p.clicks.targets) != 5 {
		t.Fatal("missing recursive delete buttons")
	}
	button := p.clicks.targets[4]
	if key := p.Pointer(&v, Mouse{EventMouse: tcell.NewEventMouse(button.left, button.row, tcell.Button1, 0)}); key != nil {
		t.Fatal("press confirmed an action")
	}
	p.Draw(v)
	key := p.Pointer(&v, Mouse{EventMouse: tcell.NewEventMouse(button.left, button.row, tcell.ButtonNone, 0)})
	if key == nil || p.Key(key) != "Abort" {
		t.Fatal("release did not abort")
	}
}
