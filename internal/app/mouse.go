package app

import (
	"time"

	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// mouseClick distinguishes a held button from a second press. tcell reports
// both with the same button mask and sends ButtonNone on release.
type mouseClick struct {
	repeat                  *time.Timer
	button                  tcell.ButtonMask
	x, y, count             int
	when                    time.Time
	dragging, listing, mark bool
	selecting               bool
	start, end              int
}

// update counts consecutive left presses on the same cell. Moving with the
// button held cancels the click, including when the pointer returns to it.
func (m *mouseClick) update(e *tcell.EventMouse, interval int) {
	x, y := e.Position()
	button := e.Buttons()
	if button == tcell.ButtonNone {
		m.button = button
		if x != m.x || y != m.y || m.dragging {
			m.count = 0
		}
		return
	}
	if button == m.button && (button == tcell.Button1 || button == tcell.Button2) {
		m.dragging = true
		return
	}
	count := 0
	if button == tcell.Button1 {
		count = 1
		if x == m.x && y == m.y && e.When().Sub(m.when) < time.Duration(interval)*time.Millisecond {
			count = 1 + m.count%3
		}
	}
	*m = mouseClick{button: button, x: x, y: y, count: count, when: e.When()}
}

// pointer routes clicks to the frontmost control. Menus and the button bar
// dispatch the same keys as the keyboard, including exit confirmations.
func (a *session) pointer(e *tcell.EventMouse) bool {
	// Release, a new press or a drag ends the previous repeat sequence.
	if a.click.repeat != nil {
		a.click.repeat.Stop()
		a.click.repeat = nil
	}
	previous := a.click.button
	a.click.update(e, a.settings.DoubleClickMS)
	if e.Buttons() == tcell.ButtonNone && previous == tcell.ButtonNone {
		return false
	}
	x, y := e.Position()
	w, h := a.view.Size()
	// Help and the tree picker own the function bar even above a document.
	if a.view.Help != nil || (a.view.Tree != nil && a.dialog == nil && a.view.Options == nil) {
		if e.Buttons() != tcell.ButtonNone || a.click.dragging {
			return false
		}
		if y == h-1 && y == a.click.y && previous == tcell.Button1 && ui.FunctionKey(w, x) == ui.FunctionKey(w, a.click.x) {
			return a.key(tcell.NewEventKey(ui.FunctionKey(w, x), 0, 0))
		}
		if help := a.view.Help; help != nil {
			help.Click(x, y, h, previous == tcell.Button2)
		} else if a.click.count == 2 && a.view.Tree.ChooseRow(e) {
			return a.key(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
		}
		return false
	}
	var modal interface {
		Pointer(*ui.View, ui.Mouse) *tcell.EventKey
	}
	switch {
	case a.view.Screens != nil:
		modal = a.view.Screens
	case a.view.Recall != nil:
		modal = a.view.Recall
	case a.view.Work != nil:
		modal = a.view.Work
	case a.doc != nil && a.doc.prompt != nil:
		modal = a.doc.prompt
	case a.doc != nil && a.doc.openFiles != nil:
		modal = a.doc.openFiles
	case a.doc != nil && a.doc.languages != nil:
		modal = a.doc.languages
	case a.doc != nil && a.doc.tags.list != nil:
		modal = a.doc.tags.list
	case a.doc != nil && a.doc.mail != nil:
		modal = a.doc.mail
	case a.doc != nil && a.doc.history != nil:
		modal = a.doc.history
	case a.doc != nil && a.doc.picker != nil:
		modal = a.doc.picker
	case a.doc != nil && a.doc.setup != nil:
		modal = a.doc.setup
	case a.doc != nil && a.doc.form != nil:
		modal = a.doc.form
	case a.doc != nil && a.doc.jump != nil:
		modal = a.doc.jump
	case a.view.Options != nil:
		modal = a.view.Options
	case a.view.Find != nil && a.view.Tree == nil && a.dialog == nil && a.doc == nil:
		modal = a.view.Find
	case a.view.Setup != nil:
		modal = a.view.Setup
	case a.dialog != nil:
		modal = a.dialog
	}
	if modal != nil {
		var repeat bool
		event := ui.Mouse{EventMouse: e, Drag: a.click.dragging, Double: a.click.count == 2, StartX: a.click.x, StartY: a.click.y, Repeat: &repeat}
		if key := modal.Pointer(&a.view, event); key != nil {
			return a.key(key)
		}
		if repeat {
			a.repeatMouse(func() { modal.Pointer(&a.view, event) })
		}
		return false
	}
	down := e.Buttons() == tcell.Button1
	released := e.Buttons() == tcell.ButtonNone
	pressed := a.pressedKey
	a.pressedKey = 0
	menu := a.view.Bar
	header := a.view.MenuBar
	bar := a.view.KeyBar
	if d := a.doc; d != nil {
		if d.literal {
			return false
		}
		header, bar = d.edit != nil, true
		if d.menuVisible {
			menu = &d.menu
		}
	}
	// A press belongs to the topmost window under the pointer. Once a
	// drag starts, crossing another window or the button bar keeps it active.
	if menu == nil && a.doc != nil && a.doc.edit != nil && !a.click.selecting {
		if down && !a.click.dragging && y > 0 && y < h-1 {
			d := a.doc
			for d != nil && !d.window.Contains(x, y) {
				d = d.parent
			}
			if d == nil {
				return false
			}
			if d != a.doc {
				a.raise(d)
			}
		}
		if a.doc.window.Drag(e, w, h, a.click.dragging) {
			return false
		}
	}
	// The last six status cells belong to the fullscreen editor window.
	if menu == nil && !a.click.selecting && a.doc != nil && a.doc.edit != nil && !a.doc.window.Framed && y == 0 && x >= w-6 {
		if down && !a.click.dragging {
			if x < w-3 {
				a.doc.window.Command("Toggle fullscreen", w, h)
			} else {
				a.requestClose(false)
			}
		}
		return false
	}
	if menu == nil && header && y == 0 && down && !a.click.dragging {
		a.ctrlX = false
		if a.doc != nil {
			a.doc.menu.Editor, a.doc.menu.Open, a.doc.menuVisible = true, false, true
			menu = &a.doc.menu
		} else {
			a.view.ConnectionStatus = ""
			a.menus.Horizontal = a.view.Horizontal
			a.view.Bar = &a.menus
			menu = a.view.Bar
		}
	}
	if menu != nil {
		if down || released {
			if key := menu.Pointer(x, y, w, down); key != 0 {
				return a.key(tcell.NewEventKey(key, 0, 0))
			}
		}
		return false
	}
	// MC sends a click only if the pointer was never dragged. Crossing
	// the key bar while selecting files must not arm a function key.
	if bar && y == h-1 && !a.click.selecting && !a.click.dragging {
		key := ui.FunctionKey(w, x)
		if down {
			a.pressedKey = key
		}
		if released && key != 0 && key == pressed {
			return a.key(tcell.NewEventKey(key, 0, 0))
		}
		return false
	}
	if a.doc != nil {
		a.documentMouse(e, w, h)
	} else if !a.click.listing && a.view.CommandPointer(e, a.click.dragging) {
		if down && !a.click.dragging && a.view.HasCommands && x >= w-3 {
			a.command("Command history")
		}
		return false
	} else {
		a.panelMouse(e)
	}
	return false
}

// panelMouse uses the same bounds as the renderer. A blank listing cell has
// no action, even when a double click would otherwise open the current file.
func (a *session) panelMouse(e *tcell.EventMouse) {
	x, y := e.Position()
	for _, i := range []int{a.active, 1 - a.active} {
		p := &a.panels[i]
		left, top, width, _ := a.view.PanelBounds(i, p)
		height := a.view.Height(i)
		if a.click.dragging {
			if !a.click.listing || e.Buttons() == tcell.ButtonNone || i != a.active {
				return
			}
			// The original panel keeps the drag even outside its bounds.
			// Each motion past the top or bottom advances a single entry.
			if y < top+2 || y >= top+height+2 {
				step := 1
				if y < top+2 {
					step = -1
				}
				p.Move(step, height*p.Count())
				if row := p.Current(); e.Buttons() == tcell.Button2 && row != nil && row.Name != ".." {
					row.Marked = a.click.mark
				}
				return
			}
		}
		if x < left || x >= left+width || y < top || y >= top+height+2 {
			continue
		}
		if tree := a.view.TreePanel; tree != nil && a.view.TreeSide == i {
			if e.Buttons() == tcell.Button1 {
				a.active = i
			}
			if e.Buttons() == tcell.ButtonNone && a.click.count == 2 && tree.ChooseRow(e) {
				a.treeKey(tree, tcell.NewEventKey(tcell.KeyEnter, 0, 0))
			}
			return
		}
		x, y = x-left, y-top
		if e.Buttons() == tcell.WheelDown || e.Buttons() == tcell.WheelUp {
			if i != a.active {
				return
			}
			n := height * p.Count()
			dir := 1
			if e.Buttons() == tcell.WheelUp {
				dir = -1
			}
			// At either end MC moves one entry so the last page stays navigable.
			if a.settings.MousePages && ((dir < 0 && p.Top > 0) || (dir > 0 && p.Top+n < len(p.Rows))) {
				p.Page(dir, n)
			} else {
				p.Move(dir, n)
			}
			return
		}
		if y < 2 {
			if e.Buttons() != tcell.Button1 || a.click.dragging {
				return
			}
			switch {
			case y == 1:
				ui.SortHeader(p, x-1, width-2)
			case x == 1:
				a.report(p.Traverse(-1))
			case x == width-2:
				a.report(p.Traverse(1))
			case x == width-6:
				a.panelKey(tcell.NewEventKey(tcell.KeyRune, '.', tcell.ModAlt))
			case x >= width-5 && x <= width-3:
				a.dialog = ui.History(p, i == 1)
			}
			return
		}
		col := max(0, x-1) / max(1, (width-2)/p.Count())
		index := p.Top + y - 2 + col*height
		if index >= len(p.Rows) || col >= p.Count() {
			return
		}
		if e.Buttons() == tcell.ButtonNone {
			if i == a.active && a.click.count == 2 && p.Index == index {
				a.report(a.open("Open"))
			}
			return
		}
		if e.Buttons() != tcell.Button1 && e.Buttons() != tcell.Button2 {
			return
		}
		a.click.listing = true
		if i != a.active {
			a.view.SetPreview("")
			a.active = i
		}
		from := p.Index
		p.Index = index
		if e.Buttons() == tcell.Button2 {
			// The first entry sets the mark for the entire drag. Include any
			// intermediate rows skipped by a fast motion event.
			if !a.click.dragging {
				p.Mark()
				a.click.mark = p.Current().Marked
			} else {
				for j := min(from, index); j <= max(from, index); j++ {
					if p.Rows[j].Name != ".." {
						p.Rows[j].Marked = a.click.mark
					}
				}
			}
		}
		return
	}
}

// documentMouse scrolls the editor by two lines, keeping the cursor on its
// screen row while possible. The viewer uses its regular navigation keys.
func (a *session) documentMouse(e *tcell.EventMouse, w, h int) {
	d := a.doc
	b := d.edit
	if w < 70 || h < 14 {
		return
	}
	if d.diff != nil {
		switch e.Buttons() {
		case tcell.WheelUp:
			d.diff.Top -= 2
		case tcell.WheelDown:
			d.diff.Top += 2
		}
		d.first = false
		return
	}
	if b == nil {
		d.viewerMouse(e, w, h-2, a.click.dragging, a.settings.ViewerMousePages)
		if e.Buttons() == tcell.Button1 && !a.click.dragging && a.settings.MouseRepeatMS > 0 {
			a.repeatMouse(func() {
				w, h := a.view.Size()
				d.viewerMouse(e, w, h-2, false, a.settings.ViewerMousePages)
			})
		}
		return
	}
	if e.Buttons() == tcell.WheelUp || e.Buttons() == tcell.WheelDown {
		delta := 2
		if e.Buttons() == tcell.WheelUp {
			delta = -2
		}
		b.Move(delta)
		b.Top = max(0, b.Top+delta)
		d.first = false
		return
	}
	x, y := e.Position()
	box := d.window.TextBounds(w, h)
	m := &a.click
	if !m.selecting && d.window.Framed && y == box.Min.Y-1 && x >= box.Max.X-7 && x < box.Max.X-1 {
		if e.Buttons() == tcell.ButtonNone && m.count == 1 {
			if x < box.Max.X-4 {
				d.window.Command("Toggle fullscreen", w, h)
			} else {
				a.requestClose(false)
			}
		}
		return
	}
	if e.Buttons() == tcell.Button1 && !m.dragging {
		m.selecting = x >= box.Min.X && x < box.Max.X && y >= box.Min.Y && y < box.Max.Y
		if m.selecting {
			d.first, d.shiftMark = false, false
			d.start, d.end, d.hits = 0, 0, nil
			b.Unmark()
		}
	}
	if !m.selecting {
		return
	}
	// Convert from screen cells to a line and a display column. SetColumn
	// resolves tab stops and wide characters before producing a byte offset.
	column := x - box.Min.X + b.Left
	if b.LineNumbers {
		column -= 8
	}
	from := b.Pos
	b.Pos = lineOffset(b.Text, max(1, b.Top+y-box.Min.Y+1))
	b.Extra = 0
	b.ResetColumn()
	b.SetColumn(max(0, column))
	if e.Buttons() == tcell.Button1 && !m.dragging {
		b.RecordMove(from, 0)
		switch m.count {
		case 2:
			m.start, m.end = b.WordBounds()
		case 3:
			m.start, m.end = b.Line()
		default:
			m.start, m.end = b.Pos, b.Pos
		}
	}
	// Keep the initial selection when dragging backwards across the origin.
	b.Anchor, b.MarkEnd = min(m.start, b.Pos), max(m.end, b.Pos)
	if e.Buttons() == tcell.ButtonNone {
		m.selecting = false
		if b.Anchor == b.MarkEnd {
			b.Unmark()
		}
	}
}

// viewerMouse follows MC's scrolling zones. With wrapping enabled the top
// and bottom thirds move vertically. Without it the edge quarters pan.
func (d *document) viewerMouse(e *tcell.EventMouse, width, height int, drag, pages bool) {
	x, y := e.Position()
	delta := 2
	switch e.Buttons() {
	case tcell.WheelUp:
		delta = -2
	case tcell.WheelDown:
	case tcell.Button1, tcell.ButtonNone:
		if drag {
			return
		}
		if !d.read.Wrap {
			if x+1 < width/4 {
				d.read.Left = max(0, d.read.Left-1)
			} else if x+1 >= width*3/4 {
				d.read.Left++
			}
			return
		}
		delta = 1
		if pages {
			delta = height / 2
		}
		if y < height/3 {
			delta = -delta
		} else if y < height*2/3 {
			return
		}
	default:
		return
	}
	d.first = false
	d.start, d.end = 0, 0
	if d.read.Hex {
		d.read.Move(0, delta)
	} else {
		d.read.Top += delta
	}
}

// repeatMouse keeps one timer per gesture. Only the terminal loop touches
// the view. A new press, drag, key or release invalidates queued ticks.
func (a *session) repeatMouse(action func()) {
	if a.settings.MouseRepeatMS <= 0 {
		return
	}
	screen := a.view.Screen
	delay := time.Duration(a.settings.MouseRepeatMS) * time.Millisecond
	var timer *time.Timer
	tick := func() {
		if a.click.repeat != timer {
			return
		}
		action()
		timer.Reset(delay)
	}
	timer = time.AfterFunc(delay, func() { screen.PostEvent(tcell.NewEventInterrupt(tick)) })
	a.click.repeat = timer
}
