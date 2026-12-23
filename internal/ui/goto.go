package ui

import (
	"fmt"
	"github.com/gdamore/tcell/v2"
)

// Goto keeps the radio cursor separate from the unit accepted with Space.
// The four focus positions are the input, radio group, OK and Cancel.
type Goto struct {
	clicks     clicks
	input      Field
	focus, row int
	Unit       int
}

// NewGoto restores the unit independently of the address history.
func NewGoto(unit int) *Goto { return &Goto{input: preset(""), row: unit, Unit: unit} }

// Value returns the address exactly as entered for decimal or hex parsing.
func (g *Goto) Value() string { return string(g.input.text) }

// Key lets the radio group consume vertical motion before leaving the group.
func (g *Goto) Key(e *tcell.EventKey) string {
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return "Cancel"
	case tcell.KeyEnter:
		if g.focus == 3 {
			return "Cancel"
		}
		g.input.remember()
		return "OK"
	case tcell.KeyTab:
		g.focus = (g.focus + 1) % 4
	case tcell.KeyBacktab:
		g.focus = (g.focus + 3) % 4
	case tcell.KeyDown:
		if g.focus == 1 && g.row < 3 {
			g.row++
		} else {
			g.focus = (g.focus + 1) % 4
		}
	case tcell.KeyUp:
		if g.focus == 1 && g.row > 0 {
			g.row--
		} else {
			g.focus = (g.focus + 3) % 4
		}
	default:
		if g.focus == 0 {
			g.input.Edit(e)
		} else if g.focus == 1 && e.Rune() == ' ' {
			g.Unit = g.row
		} else if e.Key() == tcell.KeyLeft {
			g.focus--
		} else if e.Key() == tcell.KeyRight {
			g.focus = (g.focus + 1) % 4
		}
	}
	return ""
}

// Draw uses the viewer's fixed width so addresses stay aligned with the units.
func (g *Goto) Draw(v View) {
	f := (&Dialog{title: "Goto", focus: g.focus}).centered(v, 40, 11)
	f.clicks.targets = g.clicks.targets[:0]
	defer func() { g.clicks.targets = f.clicks.targets }()
	f.frame()
	f.field(0, 2, &g.input)
	for i, label := range []string{"Line number", "Percents", "Decimal offset", "Hexadecimal offset"} {
		mark := "( ) "
		if i == g.Unit {
			mark = "(*) "
		}
		id := -1
		if g.row == i {
			id = 1
		}
		f.control(id, 3, 3+i, fmt.Sprintf("%s%-18s", mark, label), []int{4, 6, 4, 6}[i])
		item := &f.clicks.targets[len(f.clicks.targets)-1]
		item.id, item.cursor, item.choice = 1, &g.row, i
	}
	f.rule(7)
	f.buttons(2, false)
}
