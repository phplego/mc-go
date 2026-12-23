package app

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestPanelClickTarget prevents a rapid change of target from opening the
// wrong file. Neither a drag nor a disabled double-click interval can open it.
func TestPanelClickTarget(t *testing.T) {
	var m mouseClick
	press := func(row int) { m.update(tcell.NewEventMouse(2, row, tcell.Button1, 0), 250) }
	release := func(row int) { m.update(tcell.NewEventMouse(2, row, tcell.ButtonNone, 0), 250) }
	press(4)
	release(4)
	press(5)
	if m.count != 1 {
		t.Fatal("different rows counted as a double click")
	}
	release(5)
	press(5)
	if m.count != 2 {
		t.Fatal("second press on same cell did not count")
	}
	press(6)
	release(5)
	if m.count != 0 {
		t.Fatal("drag back to original cell counted as a click")
	}
	press(5)
	release(5)
	m.update(tcell.NewEventMouse(2, 5, tcell.Button1, 0), 0)
	if m.count != 1 {
		t.Fatal("double click recognized with zero interval")
	}
}

// TestEditorMouseSelection checks logical boundaries without depending on
// how a terminal groups fast button events into double and triple clicks.
func TestEditorMouseSelection(t *testing.T) {
	a := testSession(t)
	a.settings.Editor = true
	if err := a.documentFile(true, ""); err != nil {
		t.Fatal(err)
	}
	b := a.doc.edit
	b.Text = "name тест\r\nnext"
	for clicks, want := range []string{"", "", "тест", "name тест"} {
		if clicks == 0 {
			continue
		}
		a.click = mouseClick{count: clicks}
		a.documentMouse(tcell.NewEventMouse(6, 1, tcell.Button1, 0), 80, 24)
		a.documentMouse(tcell.NewEventMouse(6, 1, tcell.ButtonNone, 0), 80, 24)
		if got := b.Selected(); got != want {
			t.Errorf("%d clicks: got %q, want %q", clicks, got, want)
		}
	}
}
