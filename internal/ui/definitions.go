package ui

import (
	"github.com/mattn/go-runewidth"
	"mc-go/internal/editor"
)

// Definitions uses the normal listbox navigation even for a single match.
func Definitions(prefix string, labels []string) *Dialog {
	return &Dialog{title: prefix, history: labels}
}

// DrawDefinitions anchors the popup immediately below the editor cursor.
// Move it back inside the screen when the last row or column would overflow.
func (d *Dialog) DrawDefinitions(v View, b *editor.Buffer, w *EditorWindow) {
	cols, rows := v.Size()
	row, col, gutter := editorPosition(b, cols, rows)
	x, y := max(1, col-b.Left)+gutter, row-b.Top+2
	if w.Framed {
		x += w.box.Min.X + 1
		y += w.box.Min.Y
	}
	width := 0
	for _, s := range d.history {
		width = max(width, runewidth.StringWidth(s))
	}
	width = min(cols, width+4)
	height := min(len(d.history)+2, rows-2)
	f := form{View: v, Dialog: d, x: min(x, cols-width), y: min(y, rows-height-1), w: width, h: height, base: v.Style("dialog._default_")}
	f.border(0)
	d.drawChoices(f, false)
}

// drawChoices shares the compact list geometry with the dictionary picker.
func (d *Dialog) drawChoices(f form, popup bool) {
	selected := f.role("hotfocus")
	if popup {
		selected = f.Style("popupmenu.menusel")
		f.x++
		f.y++
		f.w -= 2
		f.h -= 2
	}
	n := f.h - 2
	top := max(0, d.focus-n+1, min(d.menuTop, d.focus, len(d.history)-n))
	d.setList(f.x+1, f.y+1, f.w-2, n, top)
	for i := top; i < min(top+n, len(d.history)); i++ {
		style := f.base
		if i == d.focus {
			style = selected
		}
		f.text(2, 1+i-top, style, runewidth.FillRight(shortName(d.history[i], f.w-4), f.w-4))
	}
	f.ShowCursor(f.x+f.w-2, f.y+n)
	if len(d.history) > n {
		f.x--
		f.y--
		f.w += 2
		f.scrollbar(top, d.focus, n, len(d.history))
		f.ShowCursor(f.x+f.w-1, f.y+n)
	}
}
