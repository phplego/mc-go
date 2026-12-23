package ui

import (
	"slices"

	"mc-go/internal/config"

	"github.com/gdamore/tcell/v2"
)

// Inputs shares persistent values across dialogs. Only the focused input
// receives history shortcuts, using the same coordinates as its mouse button.
type Inputs struct {
	*config.InputHistory
	active *Field
	kill   string
	x, y   int
}

// BeginFrame forgets the previous dialog's keyboard target before drawing.
func (v *View) BeginFrame() {
	if v.Inputs != nil {
		v.Inputs.active = nil
	}
}

// inputSections maps displayed prompts to MC's on-disk identifiers.
// Generic input dialogs add "inp" to the name passed by the caller.
var inputSections = map[string]string{
	"Goto":                             "mc.view.goto",
	"New hotlist group":                "input",
	"New hotlist entry":                "input-lbl",
	"Symbolic link":                    "input-2",
	"Shell link to machine":            config.ShellLink,
	"FTP to machine":                   config.FTPLink,
	"SFTP to machine":                  config.SFTPLink,
	"Quick cd":                         "input",
	"Create a new Directory":           "inpmc.fm.mkdir",
	"Link":                             "inpmc.fm.link",
	"Edit symlink":                     "inpmc.fm.edit-link",
	"Add to hotlist":                   "inpmc.hotlist.add",
	"Select":                           ":select_cmd: Select ",
	"Unselect":                         ":select_cmd: Unselect ",
	"Filter":                           "mc.fm.panel-filter",
	"View file":                        "inpmc.fm.view-file",
	"Filtered view":                    "inpmc.fm.filtered-view",
	"Copy":                             "inpmc.fm.tree-copy",
	"Move":                             "inpmc.fm.tree-move",
	"Add to external panelize":         "inpmc.fm.panelize.add",
	"Edit file":                        "inpmc.edit.load",
	"Load":                             "inpmc.edit.load",
	"Insert file":                      "inpmc.edit.insert-file",
	"Save block":                       "inpmc.edit.save-block",
	"Goto line (right)":                "inpmc.ydiff.goto-line",
	"Goto line":                        "inpmc.edit.goto-line",
	"Run sort":                         "inpmc.edit.sort",
	"Paste output of external command": "inpmc.edit.paste-extcmd",
	"Repeat last commands":             "inpmc.edit.repeat-action",
}

// inputList belongs to a single edit. Browsing never commits a draft.
type inputList struct {
	store   *config.InputHistory
	name    string
	values  []string
	removed []string
	index   int
	draft   *Field
}

// bind attaches a field to its section once. A redraw must not reset a
// user's position in the list or replace text they have already edited.
func (v View) bind(field *Field, name string) {
	if v.Inputs == nil || name == "" || field.list != nil {
		return
	}
	values := v.Inputs.Values(name)
	// Only MC fields initialized with INPUT_LAST_TEXT adopt a saved
	// value automatically. Suggested filenames and paths take precedence.
	switch name {
	case "mail-dlg-input-3", "mail-dlg-input-2", "mail-dlg-input", "mc.fm.panel-filter", "mc.view.goto", ":select_cmd: Select ", ":select_cmd: Unselect ", "inpmc.edit.sort", "inpmc.edit.paste-extcmd":
		if field.Empty() && field.initial && len(values) > 0 {
			*field = preset(values[len(values)-1])
		}
	}
	field.list = &inputList{store: v.Inputs.InputHistory, name: name, values: values, index: len(values)}
}

// remember is called only on acceptance, before the operation starts.
func (field *Field) remember() {
	if h := field.list; h != nil {
		h.store.Remove(h.name, h.removed)
		h.removed = nil
		h.store.Add(h.name, field.Value())
	}
}

// hasHistory includes a blank last entry, which MC allows users to recall.
func (field *Field) hasHistory() bool {
	return field.list != nil && len(field.list.values) > 0
}

// indicator shows the remaining directions in MC's history traversal.
func (field *Field) indicator() string {
	if h := field.list; h != nil && h.draft != nil {
		if h.index == 0 {
			return "[v]"
		}
		return "[|]"
	}
	return "[^]"
}

// recall skips a prefilled latest value on the first Alt+P. Alt+N
// returns to the exact draft and cursor after passing the newest entry.
func (field *Field) recall(older bool) {
	h := field.list
	if h.draft == nil {
		if !older {
			return
		}
		saved := *field
		h.draft = &saved
		// MC includes a pending draft in the list while browsing, even
		// when it is empty. It is never written to the persistent store.
		h.values = h.store.Values(h.name)
		if len(h.values) == 0 || field.Value() != h.store.Last(h.name) {
			h.values = append(h.values[:len(h.values):len(h.values)], field.Value())
		}
		h.index = len(h.values) - 1
	}
	if older {
		h.index = max(0, h.index-1)
	} else {
		h.index++
	}
	if h.index == len(h.values)-1 {
		// MC keeps the viewport when returning to a long draft. The next
		// draw scrolls only if the restored cursor is outside it.
		offset := field.offset
		*field = *h.draft
		field.offset = offset
		field.initial = false
		h.draft = nil
		return
	}
	field.replaceFromHistory(h.values[h.index])
}

// replaceFromHistory retains the history binding and horizontal viewport.
func (field *Field) replaceFromHistory(text string) {
	h, offset := field.list, field.offset
	*field = CommandField(text)
	field.list, field.offset = h, offset
}

// HistoryKey handles the same list for keyboard and pointer activation.
func (v *View) HistoryKey(e *tcell.EventKey) bool {
	if v.Inputs == nil || v.Inputs.active == nil || e.Modifiers()&tcell.ModAlt == 0 {
		return false
	}
	f := v.Inputs.active
	switch e.Rune() {
	case 'p', 'n':
		f.initial = false
		if f.hasHistory() {
			f.recall(e.Rune() == 'p')
		} else if e.Rune() == 'n' && f.list.store.Enabled() {
			// MC makes the current draft available locally, even on an empty list.
			f.list.values = []string{f.Value()}
		}
	case 'h':
		if f.hasHistory() {
			v.openHistory(f, v.Inputs.x, v.Inputs.y)
		}
	default:
		return false
	}
	return true
}

// openHistory anchors the newest entry next to the input. When the
// popup would not fit above, MC reverses the list and opens it below.
func (v *View) openHistory(field *Field, x, y int) {
	values := slices.Clone(field.list.values)
	_, rows := v.Size()
	above := len(values)+2 <= y || y > rows-6
	focus := 0
	if above {
		focus = len(values) - 1
	}
	v.Recall = &FieldHistory{initial: len(values), confirm: v.ConfirmHistory, Dialog: Dialog{title: "History", history: values, fileHistory: above, focus: focus}, field: field, x: x, y: y}
}

// CommandHistoryKey runs after dialogs and menus have declined the key.
// Avoid passing Alt+P and Alt+N to a different input behind a popup.
func (v *View) CommandHistoryKey(e *tcell.EventKey) bool {
	if e.Modifiers()&tcell.ModAlt == 0 || !v.CommandPrompt || v.Inputs == nil {
		return false
	}
	switch e.Rune() {
	case 'h':
		v.ShowCommandHistory()
	case 'p', 'n':
		v.bind(&v.Prompt, "cmdline")
		if v.Prompt.hasHistory() {
			v.Prompt.recall(e.Rune() == 'p')
		}
	default:
		return false
	}
	return true
}

// ShowCommandHistory opens the same popup for Alt+H and a mouse click.
// Accepting an item edits the command line without executing it.
func (v *View) ShowCommandHistory() {
	v.bind(&v.Prompt, "cmdline")
	if !v.Prompt.hasHistory() {
		return
	}
	w, h := v.Size()
	_, left := v.CommandPrefix(w)
	if v.KeyBar {
		h--
	}
	v.openHistory(&v.Prompt, left, h-1)
}

// InputFocused reports whether the current frame has a focused text field.
func (v View) InputFocused() bool { return v.Inputs != nil && v.Inputs.active != nil }

// BindPrompt distinguishes identical titles with different MC histories.
func (v View) BindPrompt(p *Prompt, section string) { v.bind(&p.Input, section) }
