package app

import (
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/ui"
)

// declarations belongs to one editor window. Following a new target
// after going back replaces the abandoned part of the trail.
type declarations struct {
	list           *ui.Dialog
	matches, trail []editor.Target
	index          int
}

// findDeclaration leaves the buffer alone when there is no matching index.
func (a *session) findDeclaration() {
	d := a.doc
	prefix := d.edit.Prefix()
	labels, matches := editor.Definitions(a.panels[a.active].Path, prefix)
	if len(labels) > 0 {
		d.tags.list = ui.Definitions(prefix, labels)
		d.tags.matches = matches
	}
}

// visitDeclaration moves within history or follows a new match (delta zero).
// Only commit the history change after opening the target successfully.
func (a *session) visitDeclaration(delta int, target editor.Target) {
	d := a.doc
	if d.edit.Modified() {
		p := &ui.Prompt{Title: "Warning", Message: "Current text was modified without a file save.\nContinue discards these changes.", Buttons: []string{"Continue", "Cancel"}, Hotkeys: "oc"}
		d.prompt = p
		_, ok := waitPrompt(a.view, p, a.drawDocument)
		d.prompt = nil
		if !ok {
			return
		}
	}
	t := &d.tags
	next := t.index + delta
	if delta != 0 {
		if next < 0 || next >= len(t.trail) {
			return
		}
		target = t.trail[next]
	} else if t.index+1 >= 50 {
		return
	} // MAX_HISTORY_MOVETO in mcedit.
	if err := a.openEditorAt(target.Path, target.Line); err != nil {
		d.error(err)
		return
	}
	if delta == 0 {
		origin := editor.Target{Path: d.edit.Path, Line: 1 + strings.Count(d.edit.Text[:d.edit.Pos], "\n")}
		t.trail = append(t.trail[:t.index], origin, target)
		next++
	}
	t.index = next
	d.edit.Unlock()
	a.doc.tags, a.doc.parent, a.doc.window, a.doc.menu = *t, d.parent, d.window, d.menu
}
