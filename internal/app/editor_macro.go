package app

import (
	"mc-go/internal/config"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// macroKey omits the event timestamp so two presses of the same key match.
type macroKey struct {
	key  tcell.Key
	char rune
	mod  tcell.ModMask
}

// toggleRecording keeps the recording active while the final dialog is
// visible. A non-nil empty recording can remove an existing assignment.
func (d *document) toggleRecording(repeat bool) {
	if d.recording == nil {
		d.recording = []macroKey{}
	} else if repeat {
		d.prompt = ui.Ask("Repeat last commands", "Repeat times:", "")
	} else {
		d.prompt = &ui.Prompt{Title: "Save macro", Message: "Press the macro's new hotkey:"}
	}
}

// macroKey handles only editor commands and the two raw hotkey dialogs.
// Search, input fields and the viewer keep their own keyboard bindings.
func (a *session) macroKey(e *tcell.EventKey) bool {
	d := a.doc
	k := macroKey{e.Key(), e.Rune(), e.Modifiers()}
	if d.prompt != nil {
		title := d.prompt.Title
		if title != "Delete macro" && title != "Save macro" {
			return false
		}
		d.prompt = nil
		seq := d.recording
		if title == "Save macro" {
			d.recording = nil
			if k.key == tcell.KeyCtrlR {
				return true
			}
		} else {
			seq = nil
		}
		if k.key != tcell.KeyEsc {
			if err := a.bindMacro(k.name(), seq); err != nil {
				d.error(err)
			}
		}
		return true
	}
	// Read once, on the first editor command. Panel and viewer sessions
	// have no reason to open the user's macro file.
	if a.macros == nil {
		a.macros = make(map[string][]macroKey)
		values, err := config.EditorMacros()
		if err != nil {
			d.error(err)
			return true
		}
		for name, raw := range values {
			if seq := decodeMacro(raw); len(seq) > 0 {
				a.macros[name] = seq
			}
		}
	}
	if k.key == tcell.KeyCtrlR {
		d.toggleRecording(false)
		return true
	}
	if d.recording != nil {
		// Record commands chosen from a menu, not the keystrokes used to
		// navigate the menu or to finish the recording.
		if k.key != tcell.KeyF9 {
			d.recording = append(d.recording, k)
		}
	} else if seq := a.macros[k.name()]; len(seq) > 0 {
		a.playMacro(seq, 1, false)
		return true
	}
	return false
}

// playMacro runs each command once through normal editor dispatch. Never
// feed recorded keys into a different document or an unexpected dialog.
func (a *session) playMacro(keys []macroKey, count int, repeat bool) {
	d := a.doc
	if len(keys) == 0 {
		return
	}
	d.playing = true
	defer func() { d.playing = false }()
	d.edit.Replay(repeat, func() {
		for ; count > 0; count-- {
			for _, k := range keys {
				a.documentKey(tcell.NewEventKey(k.key, k.char, k.mod))
				if a.doc != d || a.items != nil || d.prompt != nil || d.form != nil || d.setup != nil || d.picker != nil || d.languages != nil || d.mail != nil || d.tags.list != nil || d.history != nil || d.menuVisible {
					return
				}
			}
		}
	})
}
