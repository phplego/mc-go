package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// OpenFiles initially selects the frontmost editor at the end of the list.
func OpenFiles(labels []string) *Dialog {
	return &Dialog{title: "Open files", history: labels, focus: len(labels) - 1}
}

// Screens shares MC's listbox geometry with the editor window list.
func Screens(labels []string, focus int) *Dialog {
	return &Dialog{title: "Screens", history: labels, focus: focus}
}

// WindowKey returns a row, or -1 on dismissal. The original listbox assigns
// digits to its first ten items and letters to subsequent windows.
func (d *Dialog) WindowKey(e *tcell.EventKey) (int, bool) {
	n := len(d.history)
	switch e.Key() {
	case tcell.KeyRune:
		if i := strings.IndexRune("0123456789abcdefghijklmnopqrstuvwxyz", e.Rune()); i >= 0 && i < n {
			// Screen shortcuts count from the most recently opened tool.
			if d.title == "Screens" {
				i = n - 1 - i
			}
			return i, true
		}
	case tcell.KeyUp:
		d.focus = (d.focus + n - 1) % n
	case tcell.KeyDown:
		d.focus = (d.focus + 1) % n
	case tcell.KeyPgUp:
		d.focus = max(0, d.focus-d.menuBox.Dy()+1)
	case tcell.KeyPgDn:
		d.focus = min(n-1, d.focus+d.menuBox.Dy()-1)
	case tcell.KeyEnter:
		return d.focus, true
	default:
		return -1, d.historyKey(e)
	}
	return -1, false
}

// DrawWindows leaves the final row for the listbox cursor. On a narrow
// screen keep the end of each filename visible next to the modified marker.
func (d *Dialog) DrawWindows(v View) {
	cols, rows := v.Size()
	n := min(len(d.history), rows*2/3)
	// Only the editor's Open files popup reserves a blank cursor row.
	height := n + 5
	if d.title == "Screens" {
		height--
	}
	f := d.centered(v, cols*2/3+4, height)
	f.base = v.Style("popupmenu._default_")
	f.frame()
	// Preserve the viewport until the selection crosses its edge. A page
	// moves by one less than its height, keeping one row in common.
	first := max(0, d.focus-n+1, min(d.menuTop, d.focus, len(d.history)-n))
	width := f.w - 6
	d.setList(f.x+3, f.y+2, width, n, first)
	for i := 0; i < n; i++ {
		label := d.history[first+i]
		style := f.base
		if first+i == d.focus {
			style = v.Style("popupmenu.menusel")
		}
		if d.title == "Screens" {
			label = shortName(label, width)
		} else if runewidth.StringWidth(label) > width {
			label = runewidth.TruncateLeft(label, runewidth.StringWidth(label)-width+3, "...")
		}
		f.text(3, 2+i, style, runewidth.FillRight(label, width))
	}
	f.scrollbar(first, d.focus, n, len(d.history))
	if len(d.history) > n {
		// When present, MC draws the scrollbar after the labels.
		v.ShowCursor(f.x+f.w-1, f.y+n)
	} else {
		v.ShowCursor(f.x+f.w-3, f.y+height-3)
	}
}
