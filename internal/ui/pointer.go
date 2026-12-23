package ui

import (
	"image"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// Mouse carries the gesture state shared by all controls. A held button
// and a new press have the same terminal mask, but only a press arms a button.
type Mouse struct {
	*tcell.EventMouse
	Drag, Double   bool
	StartX, StartY int
	Repeat         *bool
}

// target describes a control in absolute screen cells. Recording its span
// while drawing keeps hit testing aligned with the current size and layout.
type target struct {
	left, right, row int
	id, choice       int
	cursor           *int
	input            *Field
	start            int
	history          bool
	key              tcell.Key
}

// clicks belongs to a single dialog. A release in a newly opened dialog
// cannot activate a button that happened to replace the pressed one.
type clicks struct {
	targets []target
	pressed target
}

// key moves focus on press. Only a release on the same control dispatches
// its usual keyboard action, so dragging away cancels the click.
func (c *clicks) key(v *View, e Mouse, focus *int) *tcell.EventKey {
	x, y := e.Position()
	pressed := c.pressed
	c.pressed = target{}
	// Keep dragging in the original field even when the mouse crosses
	// another control. Convert display cells to rune indices before editing.
	if e.Drag {
		if pressed.input != nil && e.Buttons() == tcell.Button1 {
			c.pressed = pressed
			pressed.place(x, true)
		}
		return nil
	}
	for _, t := range c.targets {
		if y != t.row || x < t.left || x >= t.right || t.id < 0 {
			continue
		}
		switch e.Buttons() {
		case tcell.Button1:
			*focus = t.id
			if t.history {
				v.openHistory(t.input, t.start, t.row)
				return nil
			}
			c.pressed = t
			if t.cursor != nil {
				*t.cursor = t.choice
			}
			if t.input != nil {
				t.place(x, false)
			}
		case tcell.ButtonNone:
			if t.input == nil && pressed == t && *focus == t.id {
				if t.key == tcell.KeyRune {
					return tcell.NewEventKey(t.key, ' ', 0)
				}
				return tcell.NewEventKey(t.key, 0, 0)
			}
		}
		break
	}
	return nil
}

// Pointer routes file-operation buttons through the dialog's normal validation.
func (d *Dialog) Pointer(v *View, e Mouse) *tcell.EventKey {
	if h := d.hotlist; h != nil {
		if h.popup != nil {
			return h.popup.Pointer(v, e)
		}
		if d.captures(e) {
			return d.selectRow(e, &h.current, len(h.items), &d.focus)
		}
	} else if d.history != nil {
		return d.selectRow(e, &d.focus, len(d.history), nil)
	}
	return d.clicks.key(v, e, &d.focus)
}

// Pointer selects the drawn settings row unless another list covers it.
func (s *Setup) Pointer(v *View, e Mouse) *tcell.EventKey {
	if s.skins != nil {
		return s.selectRow(e, &s.selected, len(s.skins), nil)
	}
	if d := s.External; d != nil {
		if !d.captures(e) {
			return d.clicks.key(v, e, &d.focus)
		}
		old := d.index
		key := d.selectRow(e, &d.index, len(d.items), &d.focus)
		if d.index != old {
			d.input = Field{text: []rune(d.items[d.index].line)}
		}
		return key
	}
	return s.clicks.key(v, e, &s.focus)
}

// Pointer keeps editor and panel confirmations on the same key path.
func (p *Prompt) Pointer(v *View, e Mouse) *tcell.EventKey {
	return p.clicks.key(v, e, &p.Focus)
}

// place uses the same horizontal offset as the renderer. A click beyond
// the last visible character places the cursor at the end of the value.
func (t target) place(x int, drag bool) {
	f := t.input
	if !drag {
		f.anchor = 0
		f.initial = false
		f.completion = nil
	} else if f.anchor == 0 {
		f.anchor = f.pos + 1
	}
	col := max(0, t.start+x-t.left)
	f.pos = 0
	for _, r := range f.text {
		col -= runewidth.RuneWidth(r)
		if col < 0 {
			break
		}
		f.pos++
	}
	f.offset = t.start
	f.scroll(t.right-t.left, false)
}

// Pointer lets search modes and checkboxes use the same actions as Space.
func (s *SearchForm) Pointer(v *View, e Mouse) *tcell.EventKey {
	return s.clicks.key(v, e, &s.focus)
}

// Pointer selects a unit or edits the destination address.
func (g *Goto) Pointer(v *View, e Mouse) *tcell.EventKey {
	return g.clicks.key(v, e, &g.focus)
}

// Pointer dispatches only controls that were enabled when drawn.
func (d *FindFile) Pointer(v *View, e Mouse) *tcell.EventKey {
	if r := d.Results; r != nil {
		if !r.captures(e) {
			return r.clicks.key(v, e, &r.focus)
		}
		old := r.index
		key := r.selectRow(e, &r.index, len(r.rows), &r.focus)
		if old != r.index {
			r.moved = true
		}
		return key
	}
	return d.clicks.key(v, e, &d.focus)
}

// CommandPointer excludes the shell prompt and the optional button bar.
func (v *View) CommandPointer(e *tcell.EventMouse, held bool) bool {
	x, y := e.Position()
	w, h := v.Size()
	if v.KeyBar {
		h--
	}
	_, left := v.CommandPrefix(w)
	if !v.CommandPrompt || y != h-1 || x < left {
		return false
	}
	if e.Buttons() == tcell.Button1 && !(v.HasCommands && x >= w-3) {
		f := &v.Prompt
		t := target{input: f, left: left, right: w, start: max(f.offset, runewidth.StringWidth(string(f.text[:f.pos]))-(w-left)+1)}
		t.place(x, held)
	}
	return true
}

// listArea stores only visible geometry. The caller owns the selection,
// so the wheel and keyboard always continue from the same row.
type listArea struct {
	menuBox image.Rectangle
	menuTop int
}

// setList excludes borders, padding and the scrollbar from row selection.
func (l *listArea) setList(x, y, width, height, top int) {
	l.menuBox = image.Rect(x, y, x+width, y+height)
	l.menuTop = top
}

// hit distinguishes the list from neighboring buttons in the same dialog.
func (l listArea) hit(e *tcell.EventMouse) bool {
	return image.Pt(e.Position()).In(l.menuBox)
}

// captures keeps a list drag active across its top and bottom edges.
// A press outside the list must never turn into a selection.
func (l listArea) captures(e Mouse) bool {
	if e.Drag && e.Buttons() == tcell.Button1 {
		return image.Pt(e.StartX, e.StartY).In(l.menuBox)
	}
	return l.hit(e.EventMouse)
}

// selectRow clamps wheel motion at both ends. Only a second release may
// accept a row. Embedded lists occupy the first focus slot in their form.
func (l listArea) selectRow(e Mouse, index *int, count int, focus *int) *tcell.EventKey {
	if count == 0 || !l.captures(e) {
		return nil
	}
	_, y := e.Position()
	row := max(0, min(count-1, l.menuTop+y-l.menuBox.Min.Y))
	if e.Drag && e.Buttons() == tcell.Button1 && e.Repeat != nil && (y < l.menuBox.Min.Y || y >= l.menuBox.Max.Y) {
		*e.Repeat = true
	}
	switch e.Buttons() {
	case tcell.Button1:
		if focus != nil {
			*focus = 0
		}
		*index = row
	case tcell.WheelUp:
		*index = max(0, *index-1)
	case tcell.WheelDown:
		*index = min(count-1, *index+1)
	case tcell.ButtonNone:
		if e.Double && row == *index {
			return tcell.NewEventKey(tcell.KeyEnter, 0, 0)
		}
	}
	return nil
}

// Pointer uses the displayed syntax order including the two special entries.
func (p *SyntaxPicker) Pointer(v *View, e Mouse) *tcell.EventKey {
	return p.selectRow(e, &p.index, len(p.names), nil)
}

// Pointer keeps job selection separate from the four job action buttons.
// A click on a transfer or conflict button follows its keyboard decision.
func (w *Work) Pointer(v *View, e Mouse) *tcell.EventKey {
	if w.List && w.captures(e) {
		if e.Buttons() == tcell.Button1 {
			w.Focus = 4
		}
		return w.selectRow(e, &w.Index, len(w.Labels), nil)
	}
	return w.clicks.key(v, e, &w.Focus)
}
