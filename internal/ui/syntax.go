package ui

import (
	"slices"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// The first two rows act on the current document rather than naming languages.
const (
	SyntaxAuto   = "< Auto >"
	SyntaxReload = "< Reload Current Syntax >"
)

// SyntaxPicker retains the scroll position while the selection moves.
type SyntaxPicker struct {
	listArea
	names              []string
	index, top, height int
}

// NewSyntaxPicker selects the detected language even in automatic mode.
func NewSyntaxPicker(names []string, current string) *SyntaxPicker {
	names = append([]string{SyntaxAuto, SyntaxReload}, names...)
	return &SyntaxPicker{names: names, index: max(0, slices.Index(names, current))}
}

// Key returns an empty choice on cancellation, preserving the active rules.
func (p *SyntaxPicker) Key(e *tcell.EventKey) (string, bool) {
	switch e.Key() {
	case tcell.KeyEnter:
		return p.names[p.index], true
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return "", true
	case tcell.KeyHome:
		p.index = 0
	case tcell.KeyEnd:
		p.index = len(p.names) - 1
	case tcell.KeyUp:
		p.index = (p.index + len(p.names) - 1) % len(p.names)
	case tcell.KeyDown:
		p.index = (p.index + 1) % len(p.names)
	case tcell.KeyPgUp:
		p.index -= p.height - 1
	case tcell.KeyPgDn:
		p.index += p.height - 1
	case tcell.KeyRune:
		switch e.Rune() {
		case 'A':
			return SyntaxAuto, true
		case 'R':
			return SyntaxReload, true
		}
	}
	p.index = max(0, min(p.index, len(p.names)-1))
	return "", false
}

// Draw fits the standard fourteen visible entries into shorter terminals.
func (p *SyntaxPicker) Draw(v View) {
	_, rows := v.Size()
	p.height = min(14, rows-4)
	f := (&Dialog{title: "Choose syntax highlighting"}).centered(v, 44, p.height+4)
	f.base = v.Style("popupmenu._default_")
	f.frame()
	p.top = max(p.index-p.height+1, min(p.top, p.index))
	p.setList(f.x+3, f.y+2, f.w-6, p.height, p.top)
	for i := p.top; i < min(len(p.names), p.top+p.height); i++ {
		style := f.base
		if i == p.index {
			style = v.Style("popupmenu.menusel")
		}
		f.text(3, 2+i-p.top, style, runewidth.FillRight(shortName(p.names[i], f.w-6), f.w-6))
	}
	f.scrollbar(p.top, p.index, p.height, len(p.names))
	// MC leaves the cursor after the last cell it draws, either on
	// the scroll track or at the end of the last padded list row.
	if len(p.names) > p.height {
		v.ShowCursor(f.x+f.w-1, f.y+f.h-4)
	} else {
		v.ShowCursor(f.x+f.w-3, f.y+f.h-3)
	}
}
