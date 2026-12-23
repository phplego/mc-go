package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// Languages uses the same compact listbox as declaration lookup.
func Languages(names []string) *Dialog { return &Dialog{title: "Select language", history: names} }

// DrawLanguages reserves twelve visible rows on a full-size terminal.
func (d *Dialog) DrawLanguages(v View) {
	_, rows := v.Size()
	f := d.centered(v, 34, min(rows, 16))
	f.base = v.Style("popupmenu._default_")
	f.frame()
	d.drawChoices(f, true)
}

// Spelling separates button focus from the selected suggestion. The
// initial focus is Cancel, so Enter alone cannot change the document.
type Spelling struct {
	Dialog
	word, language string
	status         string
	list           Dialog
}

var spellButtons = []string{"Add word", "Replace", "Skip", "Cancel"}

// NewSpelling starts each question with the first suggestion highlighted.
func NewSpelling(word, language string, suggestions []string) *Spelling {
	return &Spelling{Dialog: Dialog{title: "Check word", focus: 4}, word: word, language: language, list: Dialog{history: suggestions}}
}

// Key keeps arrows inside the suggestion list until Tab moves to a button.
func (s *Spelling) Key(e *tcell.EventKey) (string, string) {
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyCtrlC, tcell.KeyF10:
		return "Cancel", ""
	case tcell.KeyEnter:
		if s.focus == 0 {
			return "Replace", s.list.history[s.list.focus]
		}
		return spellButtons[s.focus-1], s.list.history[s.list.focus]
	case tcell.KeyTab, tcell.KeyRight:
		s.focus = (s.focus + 1) % 5
	case tcell.KeyBacktab, tcell.KeyLeft:
		s.focus = (s.focus + 4) % 5
	case tcell.KeyRune:
		if i := strings.IndexRune("arsc", e.Rune()); i >= 0 {
			return spellButtons[i], s.list.history[s.list.focus]
		}
	default:
		if s.focus == 0 {
			s.list.WindowKey(e)
		} else if e.Key() == tcell.KeyDown {
			s.focus = (s.focus + 1) % 5
		} else if e.Key() == tcell.KeyUp {
			s.focus--
		}
	}
	return "", ""
}

// Pointer lets the list receive wheel and double clicks independently.
func (s *Spelling) Pointer(v *View, e Mouse) *tcell.EventKey {
	if s.list.captures(e) {
		return s.list.selectRow(e, &s.list.focus, len(s.list.history), &s.focus)
	}
	return s.Dialog.Pointer(v, e)
}

// Draw places the question above the current line if it would cover it.
// MC computes the horizontal origin before adding the button column.
func (s *Spelling) Draw(v View, row int) {
	cols, rows := v.Size()
	label := "Misspelled: " + s.word
	width := min(cols, max(41, runewidth.StringWidth(label)+6))
	y := (rows - 14) * 2 / 3
	if row >= y-1 && row <= y+13 {
		y -= 14
	}
	s.clicks.targets = s.clicks.targets[:0]
	f := form{View: v, Dialog: &s.Dialog, x: min((cols-29)/2, cols-width), y: max(0, y), w: width, h: 14, base: v.Style("dialog._default_")}
	f.border(0)
	f.text(2, 1, f.base, shortName("Language: "+s.language, width-4))
	f.text(2, 3, f.base, shortName(label, width-4))
	g := v.glyph
	f.text(2, 4, f.base, g("lefttop", "┌")+" Suggest "+strings.Repeat(g("horiz", "─"), 14)+g("righttop", "┐"))
	f.text(3, 4, f.role("title"), " Suggest ")
	f.text(2, 12, f.base, g("leftbottom", "└")+strings.Repeat(g("horiz", "─"), 23)+g("rightbottom", "┘"))
	l := &s.list
	top := max(0, l.focus-6, min(l.menuTop, l.focus, len(l.history)-7))
	l.setList(f.x+2, f.y+5, 24, 7, top)
	for i := 0; i < 7; i++ {
		style := f.base
		if top+i == l.focus {
			style = f.role("focus")
			if s.focus == 0 {
				style = f.role("hotfocus")
			}
		}
		f.text(2, 5+i, f.base, g("vert", "│"))
		f.text(26, 5+i, f.base, g("vert", "│"))
		if top+i < len(l.history) {
			f.text(3, 5+i, style, runewidth.FillRight(shortName(l.history[top+i], 22), 22))
		}
	}
	track := f
	track.w, track.y = 28, f.y+3
	track.scrollbar(top, l.focus, 7, len(l.history))
	v.ShowCursor(f.x+30, f.y+5)
	for i, label := range spellButtons {
		f.control(1+i, 28, 5+2*i, "[ "+label+" ]", 2)
	}
}
