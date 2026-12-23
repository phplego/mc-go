package ui

import "github.com/gdamore/tcell/v2"

// ClipboardKey shares the kill buffer between fields. Only Store also
// exports text to the clipfile. An empty region requests panel filenames.
func (v *View) ClipboardKey(e *tcell.EventKey, prompt bool, store func(string)) bool {
	if v.Inputs == nil {
		return false
	}
	f := v.Inputs.active
	if prompt {
		f = &v.Prompt
	}
	if f == nil {
		return false
	}
	// MC uses the start of the line when no mark has been set.
	mark := max(0, f.anchor-1)
	lo, hi := min(mark, f.pos), max(mark, f.pos)
	switch {
	case e.Key() == tcell.KeyCtrlK:
		v.Inputs.kill = string(f.text[f.pos:])
		f.text = f.text[:f.pos]
	case e.Key() == tcell.KeyCtrlW:
		f.text = append(f.text[:lo], f.text[hi:]...)
		f.pos = lo
	case e.Key() == tcell.KeyCtrlY:
		for _, r := range v.Inputs.kill {
			f.Edit(tcell.NewEventKey(tcell.KeyRune, r, 0))
		}
	case e.Modifiers()&tcell.ModAlt != 0 && e.Rune() == 'w':
		text := string(f.text[lo:hi])
		if text != "" {
			v.Inputs.kill = text
		}
		store(text)
	default:
		return false
	}
	f.anchor, f.initial, f.completion = 0, false, nil
	return true
}

// CloseInput releases the shared kill buffer when an input dialog closes.
// The exported clipfile survives the dialog.
func (v *View) CloseInput() {
	if v.Inputs != nil {
		v.Inputs.kill = ""
	}
}
