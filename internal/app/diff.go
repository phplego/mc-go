package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"mc-go/internal/diff"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// compareFiles opens the same aligned document from the panels and mcdiff.
func (a *session) compareFiles(left, right string) error {
	c, err := diff.Open(left, right, a.settings.Diff.Args()...)
	if err != nil {
		return err
	}
	a.doc = &document{first: true, diff: &ui.DiffView{Comparison: c, DiffOptions: a.settings.Diff}}
	return nil
}

// diffKey moves both panes together. Home resets the column; Ctrl+Home
// resets the row. The viewport may scroll all the way to the last line.
func (a *session) diffKey(e *tcell.EventKey) {
	d := a.doc.diff
	_, h := a.view.Size()
	if a.doc.setup != nil || a.doc.prompt != nil {
		a.diffDialogKey(e)
		return
	}
	ctrl := e.Modifiers()&tcell.ModCtrl != 0
	step := 1
	if ctrl {
		step = 8
	}
	switch e.Key() {
	case tcell.KeyF10, tcell.KeyEsc:
		a.quitDiff()
	case tcell.KeyUp:
		d.Top--
	case tcell.KeyDown:
		d.Top++
	case tcell.KeyPgUp:
		d.Top -= h - 4
	case tcell.KeyPgDn:
		d.Top += h - 4
	case tcell.KeyHome:
		if ctrl {
			d.Top = 0
		} else {
			d.Left = 0
		}
	case tcell.KeyEnd:
		if ctrl {
			d.Top = len(d.Rows) - 1
		}
	case tcell.KeyLeft:
		d.Left -= step
	case tcell.KeyRight:
		d.Left += step
	case tcell.KeyCtrlU:
		d.Side = 1 - d.Side
	case tcell.KeyF2:
		if err := d.Backups.Finish(d.Comparison, true); err != nil {
			a.doc.error(err)
		}
	case tcell.KeyF5, tcell.KeyF15:
		dst := 0
		if e.Key() == tcell.KeyF15 || e.Modifiers()&tcell.ModShift != 0 {
			dst = 1
		}
		if err := d.Backups.Merge(d.Comparison, d.Top, dst); err != nil {
			a.doc.error(err)
			return
		}
		a.reloadDiff()
	case tcell.KeyF4, tcell.KeyF14:
		side := d.Side
		if e.Key() == tcell.KeyF14 || e.Modifiers()&tcell.ModShift != 0 {
			side = 1 - side
		}
		a.editDiff(side)
	case tcell.KeyCtrlR:
		a.reloadDiff()
	case tcell.KeyF7, tcell.KeyF17:
		if (e.Key() == tcell.KeyF17 || e.Modifiers()&tcell.ModShift != 0) && a.doc.pattern != nil {
			a.doc.findDiff(true)
		} else {
			a.doc.beginSearch(a.doc.options.Backward, false)
		}
	case tcell.KeyF9:
		s := a.settings
		s.Diff = d.DiffOptions
		a.doc.setup = ui.NewSetup("Diff Options", s)
	case tcell.KeyEnter:
		d.Top = d.Jump(d.Top, 1)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		d.Top = d.Jump(d.Top, -1)
	case tcell.KeyRune:
		switch e.Rune() {
		case 'q', 'Q':
			a.quitDiff()
		case 'g', 'G':
			a.doc.prompt = ui.Ask("Goto line (right)", "Enter line:", "")
		case 's':
			d.Symbols = !d.Symbols
		case 'l':
			d.Numbers = !d.Numbers
		case 'n', ' ':
			if e.Modifiers()&tcell.ModAlt != 0 {
				d.Numbers = !d.Numbers
			} else {
				d.Top = d.Jump(d.Top, 1)
			}
		case 'p':
			d.Top = d.Jump(d.Top, -1)
		case '2', '3', '4', '8':
			d.Tab = int(e.Rune() - '0')
		case 'f':
			d.Full = !d.Full
		case '<', '>', '=':
			if !d.Full {
				switch e.Rune() {
				case '<':
					d.Bias--
				case '>':
					d.Bias++
				case '=':
					d.Bias = 0
				}
			}
		}
	}
}

// diffDialogKey keeps modal actions separate from file commands. A prompt
// must consume F5 or Enter without also dispatching a merge or navigation.
func (a *session) diffDialogKey(e *tcell.EventKey) {
	d := a.doc.diff
	if s := a.doc.setup; s != nil {
		if !s.Fits(a.view) && e.Key() != tcell.KeyEsc && e.Key() != tcell.KeyF10 {
			return
		}
		switch s.Key(e) {
		case "OK":
			d.DiffOptions = s.Values.Diff
			a.reloadDiff()
		case "Cancel":
		default:
			return
		}
		a.doc.setup = nil
		return
	}
	if p := a.doc.prompt; p != nil {
		action := p.Key(e)
		if p.Title == "Quit" {
			switch e.Rune() {
			case 'y', 'Y':
				action = "Yes"
			case 'n', 'N':
				action = "No"
			}
		}
		if action == "" {
			return
		}
		a.doc.prompt = nil
		if p.Title == "Quit" {
			// MC treats Escape as No in the two-button merge prompt.
			if err := d.Backups.Finish(d.Comparison, action == "Yes"); err != nil {
				a.doc.error(err)
				return
			}
			a.quitDiff()
			return
		}
		if p.Title == "Goto line (right)" && action == "OK" {
			if n, err := strconv.Atoi(p.Value()); err == nil && n >= 0 {
				d.Top = 0
				for n > 0 && d.Top < len(d.Rows) && d.Rows[d.Top].Line[1] != n {
					d.Top++
				}
			}
		}
		return
	}
}

// reloadDiff preserves the current viewport while rebuilding the alignment.
func (a *session) reloadDiff() {
	d := a.doc.diff
	c, err := diff.Open(d.Paths[0], d.Paths[1], d.Args()...)
	if err != nil {
		a.doc.error(err)
		return
	}
	d.Comparison = c
	d.Found = 0
}

// quitDiff saves only this viewer's preferences, then restores the panels.
func (a *session) quitDiff() {
	if a.doc.diff.Backups != (diff.Backups{}) {
		a.doc.prompt = &ui.Prompt{Title: "Quit", Message: "File(s) was modified. Save with exit?", Buttons: []string{"Yes", "No"}}
		return
	}
	if err := a.settings.SaveDiff(a.doc.diff.DiffOptions); err != nil {
		a.doc.error(err)
		return
	}
	a.closeDocument()
}

// findDiff scans the displayed left file, skipping alignment gaps. As in MC,
// a fresh search includes the first line and repeat advances past the match.
func (d *document) findDiff(again bool) {
	v := d.diff
	step := 1
	if d.pattern.Backward {
		step = -1
	}
	start := v.Top
	if again || start > 0 || step < 0 {
		start += step
	}
	v.Found = 0
	for i := start; i >= 0 && i < len(v.Rows); i += step {
		n := v.Rows[i].Line[v.Side]
		if n == 0 {
			continue
		}
		text := v.Lines[v.Side][n-1]
		if pos, _ := d.pattern.Find(text, 0, len(text), false); pos >= 0 {
			v.Top, v.Found = i, i+1
			return
		}
	}
	d.prompt = &ui.Prompt{Title: "Search", Message: "Search string not found", Buttons: []string{"Dismiss"}}
}

// editDiff opens the visible side at its source line, not the aligned row.
// An external editor returns synchronously; the internal one owns the input
// loop until its last window closes.
func (a *session) editDiff(side int) {
	parent := a.doc
	d := parent.diff
	line, _ := d.Position(d.Top, side)
	path, err := filepath.Abs(d.Paths[side])
	if err != nil {
		parent.error(err)
		return
	}
	if !a.settings.Editor {
		if err := a.external(true, path, line); err != nil {
			parent.error(err)
		}
		a.reloadDiff()
		return
	}
	if err := a.openEditorAt(path, line); err != nil {
		parent.error(err)
		return
	}
	a.returnToDiff = parent
	// Start at the selected line unless the remaining text cannot fill
	// the editor between its status line and button bar.
	_, h := a.view.Size()
	b := a.doc.edit
	b.Top = max(0, min(line-1, strings.Count(b.Text, "\n")+1-(h-2)))
}
