package ui

import (
	"fmt"
	"strings"

	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// The key grid runs down each column before continuing to the right.
var keyNames = []string{"Completion/M-tab", "BackTab/S-tab", "Backspace", "Up arrow", "Down arrow", "Left arrow", "Right arrow", "Insert", "Delete", "Home", "End key", "Page Up", "Page Down", "/ on keypad", "* on keypad", "- on keypad", "+ on keypad"}

// keyName supplies the fixed-width labels used by the terminal diagnostic.
func keyName(i int) string {
	if i == 0 {
		return i18n.Translate("Escape")
	}
	if i <= 20 {
		return fmt.Sprintf(i18n.Translate("Function key %d"), i)
	}
	return i18n.Translate(keyNames[i-21])
}

// learnKey treats Escape and F10 as test input. Tab moves to the action
// buttons. Ctrl+C also allows leaving from any position in the grid.
func (s *Setup) learnKey(e *tcell.EventKey) string {
	switch e.Key() {
	case tcell.KeyCtrlC:
		return "Cancel"
	case tcell.KeyTab:
		if e.Modifiers()&tcell.ModAlt == 0 {
			s.focus = (s.focus + 1) % 40
			return ""
		}
	case tcell.KeyEnter:
		if s.focus >= 38 {
			return "Cancel"
		}
		return "Terminal sequence recording is not supported."
	case tcell.KeyRune:
		switch e.Rune() {
		case 'c', 's':
			return "Cancel"
		case ' ':
			if s.focus >= 38 {
				return "Cancel"
			}
			return "Terminal sequence recording is not supported."
		}
	}
	i := -1
	switch {
	case e.Key() == tcell.KeyEsc:
		i = 0
	case e.Key() >= tcell.KeyF1 && e.Key() <= tcell.KeyF20:
		i = int(e.Key()-tcell.KeyF1) + 1
	case e.Key() == tcell.KeyRune:
		if pos := strings.IndexRune("/*-+", e.Rune()); pos >= 0 {
			i = 34 + pos
		}
	case e.Key() == tcell.KeyBackspace2:
		i = 23
	default:
		for j, key := range []tcell.Key{tcell.KeyTab, tcell.KeyBacktab, tcell.KeyBackspace, tcell.KeyUp, tcell.KeyDown, tcell.KeyLeft, tcell.KeyRight, tcell.KeyInsert, tcell.KeyDelete, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn} {
			if key == e.Key() {
				i = 21 + j
				break
			}
		}
	}
	if i >= 0 {
		s.focus = i
		s.tested[i] = true
	}
	return ""
}

// drawLearn marks only keys actually received from the terminal.
func (s *Setup) drawLearn(f form) {
	for i, ok := range s.tested {
		x, y := 4+23*(i/13), 2+i%13
		style := f.base
		if i == s.focus {
			style = f.role("focus")
			f.ShowCursor(f.x+x, f.y+y)
		}
		f.text(x, y, style, "["+runewidth.FillRight(shortName(keyName(i), 16), 16)+"]")
		f.clicks.targets = append(f.clicks.targets, target{left: f.x + x, right: f.x + x + 18, row: f.y + y, id: i, key: tcell.KeyEnter})
		if ok {
			f.text(x+19, y, f.base, i18n.Translate("OK"))
		}
	}
	f.rule(15)
	for i, line := range []string{
		"Press all the keys mentioned here. After you have done it, check",
		"which keys are not marked with OK. Use Tab to move between keys.",
		"Select Cancel or press Ctrl+C to leave the keyboard test.",
	} {
		f.text(5, 16+i, f.base, line)
	}
	f.rule(19)
	f.control(38, 28, 20, "[< Save >]", 3)
	f.control(39, 39, 20, "[ Cancel ]", 3)
}
