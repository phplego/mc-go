package ui

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"mc-go/internal/i18n"
	"mc-go/internal/operations"
	"mc-go/internal/panel"
	"mc-go/internal/vfs"

	"github.com/gdamore/tcell/v2"
)

// Dialog owns a temporary form. Dismissing it never submits a file operation.
type Dialog struct {
	IgnoreChmod bool // Ignore further refusals for this selection only.
	menuWidth   int
	listArea
	clicks          clicks
	fileHistory     bool
	warning         bool
	centerQuery     bool
	permissions     *permissions
	Attr            *Chattr
	hotlist         *hotlist
	filter          *panel.Panel
	selection       *int
	mark            bool
	Request         *operations.Request
	recursive       bool
	history         []string
	right           bool
	title, message  string
	focus, controls int
	input, mask     Field
	checked         [5]bool
	multiple        bool
}

// A prefilled field is replaced by the first typed character.
type Field struct {
	list       *inputList
	text       []rune
	pos        int
	anchor     int // One past the fixed end of a selection, zero when unmarked.
	initial    bool
	offset     int
	completion *completionState
}

// preset positions the cursor after a suggested value.
func preset(text string) Field {
	return Field{text: []rune(text), pos: utf8.RuneCountInString(text), initial: true}
}

// NewDialog derives its prompt from the marked group or the current entry.
func NewDialog(key tcell.Key, p *panel.Panel, dest string, safeDelete, autoname, preserve bool) *Dialog {
	item := p.Current()
	if item == nil {
		return nil
	}
	count, _ := p.Marks()
	if count == 1 {
		for i := range p.Rows {
			if p.Rows[i].Marked {
				item = &p.Rows[i]
				break
			}
		}
	}
	name := item.Name
	if key == tcell.KeyF7 {
		name = p.Current().Name
		if !autoname || name == ".." {
			name = ""
		}
		return &Dialog{title: "Create a new Directory", message: "Enter directory name:", input: preset(name), controls: 3}
	}
	if name == ".." && count == 0 {
		return Error(`Cannot operate on ".."!`)
	}
	kind := "file"
	if item.Directory {
		kind = "directory"
	}
	title := "Copy"
	if key == tcell.KeyF6 {
		title = "Move"
	} else if key == tcell.KeyF8 {
		title = "Delete"
	}
	format := "%o %f%n\"%s\"%m"
	if count > 1 {
		format = "%o %d %f%m"
		dirs := 0
		for _, row := range p.Rows {
			if row.Marked && row.Directory {
				dirs++
			}
		}
		kind = "files"
		if dirs == count {
			kind = "directories"
		} else if dirs != 0 {
			kind = "files/directories"
		}
	}
	sep, tail := " ", i18n.Text(" with source mask:")
	if key == tcell.KeyF8 {
		sep, tail = "\n", "?"
	}
	// Substitute once so percent signs in a filename remain literal.
	// A catalog may contain "% m" instead of "%m". Never let a malformed
	// operation marker turn into a printf directive or leak into the prompt.
	format = strings.ReplaceAll(i18n.Text(format), " % m", "%m")
	msg := strings.NewReplacer("%o", i18n.Text("FileOperation|"+title), "%f", i18n.Text(kind), "%n", sep, "%s", name, "%m", tail, "%d", strconv.Itoa(count)).Replace(format)
	if key == tcell.KeyF8 {
		d := &Dialog{title: "Delete", message: msg, controls: 2}
		if safeDelete {
			d.focus = 1
		}
		return d
	}
	if count <= 1 && !strings.HasSuffix(dest, "/") {
		dest += "/"
	}
	return &Dialog{title: title, message: msg, input: preset(dest), mask: preset("*"),
		controls: 10, checked: [5]bool{false, preserve, false, false, true}, multiple: count > 1}
}

// Error displays an operation failure without losing the current panel.
func Error(message string) *Dialog { return &Dialog{title: "Error", message: message, controls: 1} }

// Key moves focus around the form or edits its active field.
func (d *Dialog) Key(e *tcell.EventKey, p *panel.Panel) bool {
	if d.hotlist != nil {
		// A failed write must leave a way to close the list even on read-only media.
		if popup := d.hotlist.popup; popup != nil && popup.title == "Error" {
			if e.Key() == tcell.KeyEnter {
				d.hotlist.popup = nil
			}
			return e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyF10 || e.Key() == tcell.KeyCtrlC
		}
		if !d.hotlistKey(e) {
			return false
		}
		// Escape closes the list but keeps edits already accepted in its subdialogs.
		if d.hotlist.dirty {
			if err := d.hotlist.group.SaveHotlist(); err != nil {
				d.hotlist.chosen = ""
				d.hotlist.popup = Error("Hotlist not saved: " + err.Error() + "\nEnter to return, Esc to discard changes")
				return false
			}
		}
		return true
	}
	if d.Attr != nil {
		return d.attrKey(e)
	}
	if d.permissions != nil {
		return d.permissionKey(e)
	}
	if d.history != nil {
		return d.historyKey(e)
	}
	if e.Key() == tcell.KeyRune && e.Rune() != ' ' {
		switch d.title {
		case "Delete":
			if p == nil {
				break
			}
			if mnemonic("&No", e.Rune()) {
				return true
			}
			if mnemonic("&Yes", e.Rune()) {
				d.focus = 0
				return d.accept(p)
			}
		case "Error":
			if mnemonic("&OK", e.Rune()) {
				return true
			}
		case "Copy", "Move", "Create a new Directory", "Select", "Unselect", "Filter":
			// Typing a name or mask must never submit a file operation.
			if d.focus == 0 || d.focus == 8 {
				break
			}
			var flags []string
			if d.controls == 10 {
				flags = transferKeys
			} else if d.controls == 4 {
				flags = selectionKeys
			}
			for i, key := range flags {
				if mnemonic(key, e.Rune()) {
					d.focus = i + 1
					if i == 4 {
						d.focus = 9
					}
					d.checked[i] = !d.checked[i]
					return false
				}
			}
			if d.controls != 4 {
				if mnemonic("&Cancel", e.Rune()) {
					return true
				}
				if mnemonic("&OK", e.Rune()) {
					d.focus = d.controls - 2
					if d.controls == 10 {
						d.focus = 5
					}
					e = tcell.NewEventKey(tcell.KeyEnter, 0, 0)
				}
			}
		}
	}
	switch e.Key() {
	case tcell.KeyEnter:
		if d.filter != nil {
			d.input.remember()
			err := d.filter.SetFilter(panel.Filter{Pattern: string(d.input.text), FilesOnly: d.checked[0], Shell: d.checked[1], Sensitive: d.checked[2]})
			if err != nil {
				*d = *Error(err.Error())
				return false
			}
			return true
		}
		if d.selection != nil {
			if d.input.Empty() {
				return true
			}
			if err := p.Select(string(d.input.text), d.mark, d.checked[0], d.checked[1], d.checked[2]); err != nil {
				*d = *Error(err.Error())
				return false
			}
			d.input.remember()
			// Commit the shared mask only after a valid, confirmed selection.
			*d.selection = 0
			for i, bit := range selectionBits {
				if d.checked[i] {
					*d.selection |= bit
				}
			}
			return true
		}
		if d.title == "Error" || d.cancelFocused() {
			return true
		}
		if done := d.accept(p); done {
			d.input.remember()
			d.mask.remember()
			return true
		}
		return false
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return true
	case tcell.KeyTab, tcell.KeyDown:
		d.focus = (d.focus + 1) % d.controls
	case tcell.KeyBacktab, tcell.KeyUp:
		d.focus = (d.focus + d.controls - 1) % d.controls
	default:
		switch {
		case d.focus == 0 && d.controls >= 3:
			d.input.Edit(e)
		case (d.title == "Symbolic link" || d.title == "New hotlist entry") && d.focus == 1:
			d.mask.Edit(e)
		case d.focus == 8:
			d.mask.Edit(e)
		case e.Key() == tcell.KeyLeft || e.Key() == tcell.KeyRight:
			delta := 1
			if e.Key() == tcell.KeyLeft {
				delta = -1
			}
			d.focus = (d.focus + d.controls + delta) % d.controls
		case e.Rune() == ' ' && (d.controls == 4 || d.controls == 10) && (d.focus <= 4 || d.focus == 9):
			i := d.focus - 1
			if d.focus == 9 {
				i = 4
			}
			d.checked[i] = !d.checked[i]
		}
	}
	return false
}

// Edit keeps a rune offset so editing a UTF-8 path cannot split a character.
func (f *Field) Edit(e *tcell.EventKey) {
	f.completion = nil
	// Typing replaces the marked runes. Delete and Backspace consume only
	// the selection, leaving the adjacent character untouched.
	if e.Modifiers()&tcell.ModShift != 0 && (e.Key() == tcell.KeyLeft || e.Key() == tcell.KeyRight || e.Key() == tcell.KeyHome || e.Key() == tcell.KeyEnd) {
		if f.anchor == 0 {
			f.anchor = f.pos + 1
		}
	} else if f.anchor != 0 {
		a, b := min(f.pos, f.anchor-1), max(f.pos, f.anchor-1)
		f.anchor = 0
		if a != b && (e.Key() == tcell.KeyRune || e.Key() == tcell.KeyDelete || e.Key() == tcell.KeyBackspace || e.Key() == tcell.KeyBackspace2) {
			f.text = append(f.text[:a], f.text[b:]...)
			f.pos = a
			if e.Key() != tcell.KeyRune {
				return
			}
		}
	}
	switch e.Key() {
	case tcell.KeyLeft:
		f.pos = max(0, f.pos-1)
	case tcell.KeyRight:
		f.pos = min(len(f.text), f.pos+1)
	case tcell.KeyHome:
		f.pos = 0
	case tcell.KeyEnd:
		f.pos = len(f.text)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if f.pos > 0 {
			f.text = append(f.text[:f.pos-1], f.text[f.pos:]...)
			f.pos--
		}
	case tcell.KeyDelete:
		if f.pos < len(f.text) {
			f.text = append(f.text[:f.pos], f.text[f.pos+1:]...)
		}
	case tcell.KeyRune:
		if f.initial {
			f.text = nil
			f.pos = 0
		}
		f.text = append(f.text, 0)
		copy(f.text[f.pos+1:], f.text[f.pos:])
		f.text[f.pos] = e.Rune()
		f.pos++
	}
	f.initial = false
}

// cancelFocused identifies Cancel in transfer and mkdir forms, and No in Delete.
func (d *Dialog) cancelFocused() bool {
	if d.controls == 10 {
		return d.focus == 7
	}
	return d.focus == d.controls-1
}

// MC stores case sensitivity before shell patterns, while the dialog
// orders the checkboxes as files only, shell patterns, case sensitivity.
var selectionBits = [...]int{1, 4, 2}

// SelectGroup shares preferences between Select and Unselect. Each dialog
// owns its pending changes and keeps its own mask history.
func SelectGroup(mark bool, flags *int) *Dialog {
	title := "Unselect"
	if mark {
		title = "Select"
	}
	d := &Dialog{title: title, controls: 4, input: preset(""), selection: flags, mark: mark}
	for i, bit := range selectionBits {
		d.checked[i] = *flags&bit != 0
	}
	return d
}

// Value returns the command as entered, including intentional whitespace.
func (f Field) Value() string { return string(f.text) }

// CommandField places the cursor after a recalled command for further editing.
func CommandField(text string) Field { f := preset(text); f.initial = false; return f }

// Empty reports whether panel shortcuts can take precedence over editing.
func (f Field) Empty() bool { return len(f.text) == 0 }

// SkipDelete skips only the first question. A nonempty directory still
// requires confirmation, and an invalid selection keeps its error dialog.
func (d *Dialog) SkipDelete(p *panel.Panel) bool {
	return d != nil && d.title == "Delete" && d.accept(p)
}

// accept validates the visible transfer options before handing a job to
// the application. Unsupported options must never be silently ignored.
func (d *Dialog) accept(p *panel.Panel) bool {
	r := operations.Request{Action: d.title, Sources: p.Selected(), Target: string(d.input.text)}
	if d.title == "Symbolic link" || d.title == "Link" {
		if d.title == "Symbolic link" {
			r.Sources = []string{r.Target}
			r.Target = string(d.mask.text)
		} else {
			r.Sources = []string{p.ChildPath(p.Current().Name)}
		}
		if r.Target == "" || r.Sources[0] == "" {
			return true
		}
		if !filepath.IsAbs(r.Target) && !vfs.RemotePath(r.Target) {
			r.Target = p.ChildPath(r.Target)
		}
		d.Request = &r
		return true
	}
	if d.title == "Delete" {
		if !p.Virtual() && !d.recursive && operations.HasNonemptyDir(r.Sources) {
			d.message = "Delete nonempty directories and all contents?"
			d.recursive = true
			d.focus = 1
			return false
		}
		r.Recursive = d.recursive
	} else {
		if r.Target == "" {
			return true
		}
		if !filepath.IsAbs(r.Target) && !p.Virtual() && !vfs.RemotePath(r.Target) {
			r.Target = filepath.Join(p.Path, r.Target)
		}
		if d.controls == 3 {
			r.Action = "Mkdir"
		} else {
			r.MaskText = string(d.mask.text)
			r.Follow, r.Dive, r.Stable, r.Regex = d.checked[0], d.checked[2], d.checked[3], !d.checked[4]
			r.Preserve = d.checked[1]
			r.Background = d.focus == 6

		}
	}
	d.Request = &r
	return true
}

// Link keeps the stored symlink target separate from the destination filename.
// Relative targets are interpreted from the directory containing the new link.
func Link(action string, p, other *panel.Panel, name string) *Dialog {
	if action == "Link" {
		return &Dialog{title: "Link", input: preset(""), message: strings.Replace(i18n.Translate("Link %s to:"), "%s", name, 1), controls: 3}
	}
	source := p.ChildPath(name)
	// A relative link needs a common filesystem. Across hosts MC keeps
	// the address visible so the user can choose a different destination.
	same := p.Remote == nil && other.Remote == nil || p.Remote != nil && other.Remote != nil && p.Remote.Base == other.Remote.Base
	if action == "Relative symlink" && same {
		var err error
		source, err = filepath.Rel(other.Path, source)
		if err != nil {
			return Error(err.Error())
		}
	}
	return &Dialog{title: "Symbolic link", input: preset(source), mask: preset(other.ChildPath(name)), controls: 4}
}

// FilterDialog targets the panel chosen from the menu, even if it is inactive.
func FilterDialog(p *panel.Panel) *Dialog {
	f := p.Filter
	return &Dialog{title: "Filter", controls: 4, input: preset(""), filter: p, checked: [5]bool{f.FilesOnly, f.Shell, f.Sensitive}}
}

// Draft converts the panel's rune index to Readline's byte offset.
func (f Field) Draft() (string, int) {
	return string(f.text), len(string(f.text[:f.pos]))
}

// SetDraft restores the insertion point after a round trip through the shell.
func (f *Field) SetDraft(text string, point int) {
	*f = CommandField(text)
	f.pos = utf8.RuneCountInString(text[:min(len(text), max(0, point))])
}
