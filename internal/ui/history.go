package ui

import (
	"image"
	"slices"
	"strings"
	"unicode/utf8"

	"mc-go/internal/panel"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// History shows the most recent directory first. The panel owns the paths.
func History(p *panel.Panel, right bool) *Dialog {
	return &Dialog{title: "History", history: p.History, right: right, focus: len(p.History) - 1 - p.HistoryIndex}
}

// historyKey keeps navigation local until Enter selects a directory.
func (d *Dialog) historyKey(e *tcell.EventKey) bool {
	switch e.Key() {
	case tcell.KeyUp:
		d.focus = max(0, d.focus-1)
	case tcell.KeyDown:
		d.focus = min(len(d.history)-1, d.focus+1)
	case tcell.KeyHome:
		d.focus = 0
	case tcell.KeyEnd:
		d.focus = len(d.history) - 1
	case tcell.KeyEnter, tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return true
	}
	return false
}

// ChosenPath distinguishes selecting a path from dismissing a popup.
func (d *Dialog) ChosenPath(e *tcell.EventKey) string {
	if d.hotlist != nil {
		return d.hotlist.chosen
	}
	if d.history == nil || e.Key() != tcell.KeyEnter {
		return ""
	}
	return d.history[len(d.history)-1-d.focus]
}

// drawHistory anchors the list under its panel's title bar.
func (d *Dialog) drawHistory(v View) {
	if d.title == "Completion" {
		d.drawCompletion(v)
		return
	}
	if d.title == "User menu" {
		d.drawUserMenu(v)
		return
	}
	cols, rows := v.Size()
	w := max(13, runewidth.StringWidth(d.title)+4)
	for _, path := range d.history {
		w = max(w, runewidth.StringWidth(path)+4)
	}
	w = min(w, cols)
	x := 0
	if d.right {
		x = min(cols/2, cols-w)
	}
	h := min(len(d.history), rows-5)
	top := max(0, d.focus-h+1)
	y := 2
	if d.fileHistory {
		y = 1
	}
	d.drawList(v, x, y, w, h, top)
}

// drawUserMenu shares the centered dialog frame with the editor window list.
// MC reserves two cells on each side of the list and one outer margin.
func (d *Dialog) drawUserMenu(v View) {
	cols, rows := v.Size()
	if cols < 10 || rows < 7 {
		d.menuBox = image.Rectangle{}
		return
	}
	n := min(len(d.history), rows-6)
	width := min(cols-6, max(d.menuWidth+2, len(d.title)+4))
	f := d.centered(v, width+4, n+4)
	f.base = v.Style("popupmenu._default_")
	f.frame()
	d.menuBox = image.Rect(f.x+2, f.y+2, f.x+2+width, f.y+2+n)
	// Scroll only when the next selection leaves the visible rows.
	d.menuTop = min(d.menuTop, d.focus, len(d.history)-n)
	d.menuTop = max(d.menuTop, d.focus-n+1)
	for i := 0; i < n; i++ {
		row := d.menuTop + i
		style := f.base
		if row == d.focus {
			style = v.Style("popupmenu.menusel")
		}
		label := runewidth.Truncate(d.history[row], width-2, "")
		f.text(3, i+2, style, runewidth.FillRight(label, width-2))
	}
	f.scrollbar(d.menuTop, d.focus, n, len(d.history))
	if n < len(d.history) {
		v.ShowCursor(f.x+f.w-1, f.y+n)
	} else {
		v.ShowCursor(f.x+f.w-3, f.y+n+1)
	}
}

// MenuKey maps a visible shortcut to Enter. A key belonging to a hidden
// command never reaches the shell. Arrows wrap, page keys stop at the ends.
func (d *Dialog) MenuKey(e *tcell.EventKey) *tcell.EventKey {
	n := len(d.history)
	switch e.Key() {
	case tcell.KeyRune:
		for i, label := range d.history {
			if hot, _ := utf8.DecodeRuneInString(label); hot == e.Rune() {
				d.focus = i
				return tcell.NewEventKey(tcell.KeyEnter, 0, 0)
			}
		}
	case tcell.KeyUp:
		d.focus = (d.focus + n - 1) % n
	case tcell.KeyDown:
		d.focus = (d.focus + 1) % n
	case tcell.KeyPgUp:
		d.focus = max(0, d.focus-max(1, d.menuBox.Dy()-1))
	case tcell.KeyPgDn:
		d.focus = min(n-1, d.focus+max(1, d.menuBox.Dy()-1))
	default:
		return e
	}
	return nil
}

// drawCompletion places the shell completion list above the command line.
// MC keeps this popup small, title-less and centered near the command cursor,
// rather than using the full-width history list used by ordinary dialogs.
func (d *Dialog) drawCompletion(v View) {
	cols, rows := v.Size()
	w := 5
	for _, item := range d.history {
		w = max(w, runewidth.StringWidth(item)+4)
	}
	w = min(w, cols)
	h := min(len(d.history), max(1, rows-5))
	x := min(5, max(0, cols-w))
	y := max(0, rows-h-4)
	d.drawCompletionList(v, x, y, w, h)
}

// drawCompletionList paints the compact, title-less list used by Alt+Tab.
func (d *Dialog) drawCompletionList(v View, x, y, w, h int) {
	d.setList(x+2, y+1, w-4, h, 0)
	v.shadow(x, y, w, h+2)
	normal := v.Style("dialog._default_")
	g := v.glyph
	rule := strings.Repeat(g("dhoriz", "─"), w-2)
	put(v, x, y, normal, g("dlefttop", "┌")+rule+g("drighttop", "┐"))
	for i := 0; i < h; i++ {
		style := normal
		if i == d.focus {
			style = v.Style("dialog.dhotfocus")
		}
		line := shortName(d.history[i], w-4)
		put(v, x, y+1+i, normal, g("dvert", "│")+" ")
		put(v, x+2, y+1+i, style, runewidth.FillRight(line, w-4))
		put(v, x+w-2, y+1+i, normal, " "+g("dvert", "│"))
	}
	put(v, x, y+h+1, normal, g("dleftbottom", "└")+rule+g("drightbottom", "┘"))
	// Keep the cursor at the list's lower inner edge, as MC's shared listbox
	// does while the completion popup is active.
	v.ShowCursor(x+w-2, y+h)
}

// drawList paints a bounded popup anchored by its calling dialog.
func (d *Dialog) drawList(v View, x, y, w, h, top int) {
	d.setList(x+2, y+1, w-4, h, top)
	v.shadow(x, y, w, h+2)
	normal := v.Style("dialog._default_")
	g := v.glyph
	rule := strings.Repeat(g("dhoriz", "─"), w-2)
	put(v, x, y, normal, g("dlefttop", "┌")+rule+g("drighttop", "┐"))
	title := " " + d.title + " "
	put(v, x+(w-len(title))/2, y, v.Style("dialog.dtitle"), title)
	for i := 0; i < h; i++ {
		style := normal
		if top+i == d.focus {
			style = v.Style("dialog.dhotfocus")
		}
		index := top + i
		if d.title == "History" && !d.fileHistory {
			index = len(d.history) - 1 - index
		}
		line := ""
		if index >= 0 && index < len(d.history) {
			line = shortName(d.history[index], w-4)
		}
		put(v, x, y+1+i, normal, g("dvert", "│")+" ")
		put(v, x+2, y+1+i, style, runewidth.FillRight(line, w-4))
		put(v, x+w-2, y+1+i, normal, " "+g("dvert", "│"))
	}
	put(v, x, y+h+1, normal, g("dleftbottom", "└")+rule+g("drightbottom", "┘"))
	v.ShowCursor(x+w-2, y+h)
}

// MenuWithFocus keeps MC's default conditional entry selected on open.
func MenuWithFocus(labels []string, focus, width int) *Dialog {
	d := ActionList("User menu", labels)
	d.menuWidth = width
	if focus >= 0 && focus < len(labels) {
		d.focus = focus
	}
	return d
}

// ActionList uses a shared listbox for application and editor actions.
func ActionList(title string, labels []string) *Dialog { return &Dialog{title: title, history: labels} }

// CompletionList opens the compact chooser used after an ambiguous Alt+Tab.
func CompletionList(labels []string) *Dialog { return ActionList("Completion", labels) }

// Index returns the focused row of a list dialog.
func (d *Dialog) Index() int { return d.focus }

// DrawOverlay draws a dialog over an already rendered document.
func (d *Dialog) DrawOverlay(v View) { d.draw(v) }

// FileHistory anchors the editor popup directly below its status line.
func FileHistory(names []string) *Dialog {
	return &Dialog{title: "History", history: names, fileHistory: true}
}

// FileName returns the selected row in on-disk history order.
func (d *Dialog) FileName() string { return d.history[d.focus] }

// FieldHistory shows accepted values without modifying the draft
// until the popup is confirmed. It shares the regular history list renderer.
type FieldHistory struct {
	initial, width int
	confirm        bool
	question       *Prompt
	Dialog
	field *Field
	x, y  int
}

// draw leaves the input visible and scrolls only when the list overflows.
func (h *FieldHistory) draw(v View) {
	cols, rows := v.Size()
	width := 13
	for _, text := range h.history {
		width = max(width, runewidth.StringWidth(text)+4)
	}
	h.width = max(h.width, width)
	width = min(cols, h.width)
	y, n := h.y+1, min(h.initial, rows-h.y-3)
	if h.fileHistory {
		n = min(h.initial, h.y-3)
		y = h.y - n - 2
	}
	if n > 0 {
		x := min(max(0, h.x-2), cols-width)
		h.menuTop = max(0, min(h.menuTop, h.focus, len(h.history)-n), h.focus-n+1)
		h.drawList(v, x, y, width, n, h.menuTop)
		if h.question != nil {
			h.question.Draw(v)
			return
		}
		if n < len(h.history) {
			// The compact list has one border cell instead of two.
			f := form{View: v, x: x, y: y - 1, w: width + 1, base: v.Style("dialog._default_")}
			f.scrollbar(h.menuTop, h.focus, n, len(h.history))
			v.ShowCursor(x+width, y+n-1)
		}
	}
}

// Pointer keeps the confirmation above its parent list.
func (h *FieldHistory) Pointer(v *View, e Mouse) *tcell.EventKey {
	if h.question != nil {
		return h.question.Pointer(v, e)
	}
	if len(h.history) == 0 {
		return nil
	}
	return h.Dialog.Pointer(v, e)
}

// remove stages edits on the input until its enclosing dialog is accepted.
// A command line has no enclosing dialog and commits its edits directly.
func (h *FieldHistory) remove(start, end int) {
	list := h.field.list
	deleted := h.history[start:end]
	if list.name == "cmdline" {
		list.store.Remove(list.name, deleted)
	} else {
		list.removed = append(list.removed, deleted...)
	}
	h.history = slices.Delete(h.history, start, end)

	h.focus = max(0, min(h.focus, len(h.history)-1))
}

// Accept returns focus to the field and leaves the cursor after recalled text.
func (h *FieldHistory) Accept(e *tcell.EventKey) (closed bool) {
	// Keep the input indicator stable while its popup is visible.
	defer func() {
		if closed && len(h.history) != h.initial {
			list := h.field.list
			list.values, list.index, list.draft = h.history, len(h.history), nil
		}
	}()
	n := len(h.history)
	if h.question != nil {
		action := h.question.Key(e)
		if action == "Yes" {
			h.remove(0, n)
		}
		if action != "" {
			h.question = nil
		}
		return false
	}
	if n == 0 {
		return e.Key() == tcell.KeyEnter || e.Key() == tcell.KeyEsc || e.Key() == tcell.KeyF10 || e.Key() == tcell.KeyCtrlC
	}
	if e.Rune() == 'D' || e.Key() == tcell.KeyDelete && e.Modifiers()&tcell.ModShift != 0 {
		// MC disables the bulk action when confirmations are off.
		if h.confirm {
			h.question = &Prompt{Title: "History cleanup", Message: "Do you want clean this history?", Buttons: []string{"Yes", "No"}, Hotkeys: "yn"}
		}
		return false
	}
	if e.Rune() == 'd' || e.Key() == tcell.KeyDelete {
		i := h.focus
		if !h.fileHistory {
			i = n - 1 - i
		}
		h.remove(i, i+1)
		return false
	}
	switch e.Key() {
	case tcell.KeyUp:
		h.focus = (h.focus + n - 1) % n
		return false
	case tcell.KeyDown:
		h.focus = (h.focus + 1) % n
		return false
	case tcell.KeyPgUp:
		h.focus = max(0, h.focus-max(1, h.menuBox.Dy()-1))
		return false
	case tcell.KeyPgDn:
		h.focus = min(n-1, h.focus+max(1, h.menuBox.Dy()-1))
		return false
	}
	if !h.historyKey(e) {
		return false
	}
	if e.Key() == tcell.KeyEnter {
		index := h.focus
		if !h.fileHistory {
			index = len(h.history) - 1 - index
		}
		h.field.replaceFromHistory(h.history[index])
		h.field.list.draft = nil
	}
	return true
}
