package app

import "github.com/gdamore/tcell/v2"

// In application mode the terminal sends ESC O followed by a keypad code.
// tcell reports unrecognised sequences as Alt+O and a separate rune.
// Resolve them before dispatch so dialogs and panels see the same keys.
func keypad(prefix rune, e *tcell.EventKey) *tcell.EventKey {
	if e.Key() != tcell.KeyRune {
		return e
	}
	// Some terminals encode the center key as CSI E instead of SS3 E.
	if prefix == '[' && e.Rune() != 'E' {
		return e
	}
	var key tcell.Key
	switch r := e.Rune(); r {
	case 'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y':
		key = [...]tcell.Key{tcell.KeyInsert, tcell.KeyEnd, tcell.KeyDown, tcell.KeyPgDn, tcell.KeyLeft, tcell.KeyClear, tcell.KeyRight, tcell.KeyHome, tcell.KeyUp, tcell.KeyPgUp}[r-'p']
	case 'M':
		key = tcell.KeyEnter
	case 'n':
		key = tcell.KeyDelete
	case 'E', 'l':
		return nil
	case 'j', 'k', 'm', 'o':
		op := map[rune]rune{'j': '*', 'k': '+', 'm': '-', 'o': '/'}[r]
		return tcell.NewEventKey(tcell.KeyRune, op, 0)
	default:
		return e
	}
	return tcell.NewEventKey(key, 0, 0)
}
