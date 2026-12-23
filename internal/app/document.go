package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mc-go/internal/editor"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"
	"mc-go/internal/viewer"

	"github.com/gdamore/tcell/v2"
)

// document owns one full-screen tool and its modal prompt. An archive member
// is read before the caller removes its temporary file.
type document struct {
	languages        *ui.Dialog
	spelling         *ui.Spelling
	tags             declarations
	filter           func() (*viewer.Viewer, error) // Re-run an association when F8 returns to parsed mode.
	filterCopy       string                         // Private input kept until this viewer closes.
	viewerPath       string                         // Only local files have a stable key in the shared position history.
	diff             *ui.DiffView
	window           ui.EditorWindow
	openFiles        *ui.Dialog
	mail             *ui.Mail
	recording        []macroKey
	playing          bool
	literal          bool
	history          *ui.Dialog
	setup            *ui.Setup
	destination      *editor.Buffer
	lineMode         int
	closeAfterSave   bool
	catalog, quitAll bool
	marks            [10]int
	slot             int
	edit             *editor.Buffer
	shiftMark        bool
	language         string
	picker           *ui.SyntaxPicker
	parent           *document
	read             *viewer.Viewer
	prompt           *ui.Prompt
	first            bool
	menu             ui.MenuBar
	menuVisible      bool
	jump             *ui.Goto
	unit             int
	start, end       int
	searchState
}

// documentFile opens an ordinary file without a search location.
func (a *session) documentFile(edit bool, path string) error {
	return a.documentAt(edit, path, 0)
}

// documentAt applies the same program choice to panel actions, prompts
// and search hits. The external program receives a local path even on SFTP.
func (a *session) documentAt(edit bool, path string, line int) error {
	if edit && !a.settings.Editor || !edit && !a.settings.Viewer {
		if vfs.ServerPath(path) {
			f, err := a.readRemote(path, true)
			if err != nil {
				return err
			}
			if !edit && f.data == nil {
				return os.ErrNotExist
			}
			return a.externalCopy(filepath.Base(path), f, edit, line)
		}
		return a.external(edit, path, line)
	}
	if edit && !a.confirmEdit(path, false) {
		return nil
	}
	return a.internalDocument(edit, path)
}

// rawView bypasses extension commands and automatic decompression.
func (a *session) rawView(path string) error {
	if err := a.internalDocument(false, path); err != nil {
		return err
	}
	a.doc.read.SetRaw(true)
	a.doc.read.Hex, a.doc.read.Format = false, false
	return nil
}

// viewDocument copies the current wrap preference into each new viewer.
// F2 in one screen must not reflow an already open file in another screen.
func (a *session) viewDocument(v *viewer.Viewer) *document {
	v.Wrap = a.settings.ViewerWrap
	v.EOFMarker = a.settings.ViewerEOF
	return &document{first: true, read: v}
}

// internalDocument also handles forced raw viewing and editor windows,
// which must stay inside MC regardless of the panel preferences.
func (a *session) internalDocument(edit bool, path string) error {
	remote := vfs.ServerPath(path)
	if remote && !edit {
		f, err := a.readRemote(path, false)
		if err != nil {
			return err
		}
		a.doc = a.viewDocument(f.view)
		return nil
	}
	var d *document
	if edit {
		b, err := a.editorBuffer(path)
		if err != nil {
			return err
		}
		d = &document{first: true, edit: b}
		d.menu.NoSpell = a.settings.SpellLanguage == "" || a.settings.SpellLanguage == "NONE"
	} else {
		v, err := viewer.Open(path)
		if err != nil {
			return err
		}
		d = a.viewDocument(v)
	}
	if !remote && path != "" && a.panels[a.active].Archive == nil {
		a.files = append(a.files, path)
		if !edit && a.settings.ViewerPosition {
			d.viewerPath = path
			// A file can shrink between visits. Text starts at the beginning
			// of the line containing the remembered byte.
			offset := a.position(path, nil).offset
			if offset > 0 && d.read.Size() > 0 {
				d.read.Seek(d.read.LineStart(min(offset, d.read.Size()-1)))
			}
		}
	}
	a.doc = d
	if edit {
		d.edit.Options = a.settings.Editing
		d.edit.AskLock = a.askLock
		d.edit.AskDetach = a.askDetach
		if !remote && path != "" && a.panels[a.active].Archive == nil {
			a.filePosition(d.edit, false)
		}
		if a.settings.Syntax {
			d.loadSyntax()
		}
	}
	return nil
}

// drawDocument keeps the editor and its modal dialogs in one frame.
func (a *session) drawDocument() {
	d, v := a.doc, a.view
	w, h := v.Size()
	if w < 70 || h < 14 || (d.form != nil && d.form.Replacing && h < 16) {
		v.Clear()
		v.HideCursor()
	} else {
		if d.diff != nil {
			d.diff.Draw(v, d.first)
		} else if d.edit != nil {
			d.drawEditor(v, true)
		} else {
			d.read.SI = a.settings.SI
			v.ViewFile(d.read, d.start, d.end, d.first)
			if err := d.read.TakeError(); err != nil {
				d.error(err)
			}
		}
		if d.mail != nil {
			d.mail.Draw(v)
		}
		if d.form != nil {
			d.form.Draw(v)
		}
		if d.jump != nil {
			d.jump.Draw(v)
		}
		if d.openFiles != nil {
			d.openFiles.DrawWindows(v)
		}
		if d.languages != nil {
			d.languages.DrawLanguages(v)
		}
		if d.spelling != nil {
			d.spelling.Draw(v, d.spellRow())
		}
		if d.tags.list != nil {
			d.tags.list.DrawDefinitions(v, d.edit, &d.window)
		}
		if d.history != nil {
			d.history.DrawOverlay(v)
		}
		if d.menuVisible {
			d.menu.Draw(v)
			if d.parent != nil {
				first := d.parent
				for first.parent != nil {
					first = first.parent
				}
				v.MenuCursor(first.edit)
			}
		}
		if d.setup != nil && d.setup.Fits(v) {
			d.setup.Draw(v)
		}
		if d.picker != nil {
			d.picker.Draw(v)
		}
		if d.literal {
			v.LiteralPrompt()
		}
		if d.prompt != nil {
			d.prompt.Draw(v)
		}
	}
	if a.items != nil && v.FitsDialog(a.dialog) {
		a.dialog.DrawOverlay(v)
	}
	v.Present()
}

// editorKeys maps menu labels to the editor's existing command handlers.
var editorKeys = map[string]tcell.Key{
	"User menu...": tcell.KeyF11, "Insert literal...": tcell.KeyCtrlQ, "Insert file...": tcell.KeyF15, "Copy to file...": tcell.KeyCtrlF,
	"Save as...": tcell.KeyF12, "Save": tcell.KeyF2, "Quit": tcell.KeyF10, "New": tcell.KeyCtrlN,
	"Undo": tcell.KeyCtrlU, "Toggle ins/overw": tcell.KeyInsert,
	"Toggle mark": tcell.KeyF3, "Mark columns": tcell.KeyF13, "Copy": tcell.KeyF5, "Move": tcell.KeyF6, "Delete": tcell.KeyF8,
	"Search...": tcell.KeyF7, "Search again": tcell.KeyF17, "Replace...": tcell.KeyF4, "Go to line...": tcell.KeyCtrlG,
}

// documentKey routes input to the topmost modal screen before the panels.
func (a *session) documentKey(e *tcell.EventKey) {
	d := a.doc
	w, h := a.view.Size()
	if w < 70 || h < 14 || (d.form != nil && d.form.Replacing && h < 16) {
		return
	}
	if d.window.Key(e.Key(), w, h) {
		return
	}
	d.first = false
	if d.literal {
		d.literal = false
		d.insertLiteral(e)
		return
	}
	if d.mail != nil {
		args, done := d.mail.Key(e)
		if done {
			d.mail = nil
		}
		if args != nil {
			// Pipe the live buffer, including unsaved edits. No shell is involved.
			if strings.HasPrefix(args[len(args)-1], "-") {
				d.error(fmt.Errorf("Invalid mail recipient"))
				return
			}
			cmd := exec.Command("mail", args...)
			cmd.Stdin = strings.NewReader(d.edit.Text)
			if err := cmd.Run(); err != nil {
				d.error(err)
			}
		}
		return
	}
	if list := d.languages; list != nil {
		if index, done := list.WindowKey(e); done {
			if index >= 0 {
				a.settings.SpellLanguage = list.FileName()
			}
			d.languages = nil
		}
		return
	}
	if list := d.tags.list; list != nil {
		if i, done := list.WindowKey(e); done {
			matches := d.tags.matches
			if i >= 0 {
				a.visitDeclaration(0, matches[i])
			}
			a.doc.tags.list, a.doc.tags.matches = nil, nil
		}
		return
	}
	if list := d.openFiles; list != nil {
		if index, done := list.WindowKey(e); done {
			d.openFiles = nil
			if index >= 0 {
				a.raise(d.windows()[index])
			}
		}
		return
	}
	if list := d.history; list != nil {
		if list.Key(e, nil) {
			d.history = nil
			if e.Key() == tcell.KeyEnter {
				a.openEditor(list.FileName())
			}
		}
		return
	}
	if d.setup != nil && d.diff == nil {
		a.editorSetupKey(e)
		return
	}
	if d.picker != nil {
		if choice, done := d.picker.Key(e); done {
			d.picker = nil
			if a.settings.Syntax && choice != "" {
				d.selectSyntax(choice)
			}
		}
		return
	}
	if g := d.jump; g != nil {
		action := g.Key(e)
		if action == "" {
			return
		}
		a.view.CloseInput()
		d.jump = nil
		if action == "OK" {
			d.unit = g.Unit
			if g.Value() != "" {
				d.gotoAddress(g.Value(), g.Unit)
			}
		}
		return
	}
	if d.form != nil {
		d.searchKey(e)
		if d.form == nil {
			a.view.CloseInput()
		}
		return
	}
	if d.menuVisible {
		choice := d.menu.Key(e)
		// Window and Edit both have a Move command. Never dispatch a window
		// operation as a destructive block edit.
		if d.menu.Column == 5 && choice == "Move" {
			choice = "Window Move"
		}
		if choice == "" {
			return
		}
		d.menuVisible = false
		b := d.edit
		switch choice {
		case "Cancel":
			return
		case "Window Move", "Resize", "Toggle fullscreen":
			d.window.Command(choice, w, h)
			return
		case "Next", "Previous", "List...":
			a.windowCommand(choice)
			return
		case "Start/Stop record macro", "Record/Repeat actions":
			d.toggleRecording(choice == "Record/Repeat actions")
			return
		case "Change spelling language...":
			a.chooseLanguage()
			return
		case "Check word", "Spell check":
			a.checkSpelling(choice == "Spell check")
			return
		case "Find declaration":
			a.findDeclaration()
			return
		case "Back from declaration":
			a.visitDeclaration(-1, editor.Target{})
			return
		case "Forward to declaration":
			a.visitDeclaration(1, editor.Target{})
			return
		case "Mail...":
			d.mail = &ui.Mail{}
			return
		case "Delete macro...":
			d.prompt = &ui.Prompt{Title: "Delete macro", Message: "Press macro hotkey:"}
			return
		case "History...":
			d.editorHistory()
			return
		case "Open file...":
			d.prompt = ui.Ask("Load", "Enter file name:", "")
			return
		case "Close":
			a.requestClose(false)
			return
		case "Beginning":
			b.Pos = 0
			return
		case "End":
			b.Pos = len(b.Text)
			return
		case "Mark all":
			b.Column = false
			b.Anchor, b.MarkEnd = 0, len(b.Text)
			return
		case "Copy to clipfile", "Cut to clipfile", "Paste from clipfile":
			d.clipboard(choice)
			return
		case "Unmark":
			b.Unmark()
			return
		case "Sort...", "Paste output of...":
			d.askFilter(choice == "Sort...")
			return
		case "About...":
			d.prompt = &ui.Prompt{Title: "About", Buttons: []string{"OK"}}
			return
		case "External formatter":
			if err := a.externalFormatter(); err != nil {
				d.error(err)
			}
			return
		case "Insert date/time":
			// The C locale renders %c with a space-padded day of month.
			b.Replace(b.Pos, b.Pos, time.Now().Format(time.ANSIC))
			d.start, d.end, d.hits = 0, 0, nil
			return
		case "Format paragraph", "Go to matching bracket", "Toggle bookmark", "Next bookmark", "Prev bookmark", "Flush bookmarks", "Toggle line state":
			a.editorAction(choice)
			return
		case "General...", "Save mode...", "Learn keys...":
			d.setup = ui.NewSetup(choice, a.settings)
			return
		case "Save setup":
			a.saveEditorSetup()
			return
		case "Syntax highlighting...":
			a.chooseSyntax()
			return
		case "Syntax file":
			if !d.catalog {
				if err := a.editCatalog(); err != nil {
					d.error(err)
				}
			}
			return
		case "Menu file":
			d.prompt = &ui.Prompt{
				Title: "Menu edit", Message: "Which menu file do you want to edit?",
				Buttons: []string{"Local", "User"}, Focus: 1,
			}
			return
		case "Toggle syntax highlighting":
			a.toggleSyntax()
			return
		case "Refresh screen":
			a.view.Sync()
			return
		}
		// Reuse normal key dispatch so menu actions keep the same save prompts,
		// block semantics and undo history as their keyboard equivalents.
		if choice == "Redo" {
			e = tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModAlt)
		} else if key, ok := editorKeys[choice]; ok {
			e = tcell.NewEventKey(key, 0, 0)
		} else {
			d.error(fmt.Errorf("Unavailable command: %s", choice))
			return
		}
	}
	if d.prompt == nil && d.setup == nil && a.screenKey(e) {
		return
	}
	// Keep the open document in memory while the terminal belongs to the shell.
	// Dialogs and literal input retain their own key handling.
	if e.Key() == tcell.KeyCtrlO && d.prompt == nil && a.shellPath != "" {
		a.toggleShell(false)
		return
	}
	if d.diff != nil {
		a.diffKey(e)
		return
	}
	if d.edit != nil && !d.playing && a.macroKey(e) {
		return
	}
	if d.edit != nil && d.prompt == nil && e.Key() == tcell.KeyCtrlP {
		a.checkSpelling(false)
		return
	}
	if d.edit != nil && d.prompt == nil && e.Modifiers()&tcell.ModAlt != 0 {
		switch {
		case e.Key() == tcell.KeyEnter:
			a.findDeclaration()
			return
		case e.Rune() == '-':
			a.visitDeclaration(-1, editor.Target{})
			return
		case e.Rune() == '+':
			a.visitDeclaration(1, editor.Target{})
			return
		case e.Rune() == 'E':
			d.editorHistory()
			return
		}
	}
	if d.edit != nil && e.Modifiers()&tcell.ModAlt != 0 && e.Rune() == 'l' {
		e = tcell.NewEventKey(tcell.KeyCtrlG, 0, 0)
	}
	if d.prompt != nil {
		action := d.prompt.Key(e)
		if action == "" {
			return
		}
		p := d.prompt
		a.view.CloseInput()
		d.prompt = nil
		if p.Title == "Quit" && d.read != nil {
			if action == "Yes" {
				if err := d.read.Save(); err != nil {
					d.error(err)
					return
				}
			} else if action != "No" {
				return
			}
			a.closeDocument()
			return
		}
		if p.Title == "Repeat last commands" {
			keys := d.recording
			d.recording = nil
			if count, err := strconv.Atoi(p.Value()); action == "OK" && err == nil {
				a.playMacro(keys, count, true)
			}
			return
		}
		if p.Title == "Confirm replace" {
			d.replace(action)
			return
		}
		if p.Title == "Menu edit" {
			if action != "Cancel" {
				if err := a.editMenuFile(action); err != nil {
					d.error(err)
				}
			}
			return
		}
		if d.destination != nil {
			if action == "Overwrite" {
				a.finishSave()
			} else {
				d.destination = nil
			}
			return
		}
		if action == "Cancel" {
			return
		}
		switch p.Title {
		case "Save file", "Close file", "Quit", "Warning":
			closeFile := p.Title == "Quit" || p.Title == "Close file" || p.Title == "Warning" && d.closeAfterSave
			if action != "No" && !d.save(closeFile, p.Title) {
				return
			}
			if closeFile {
				a.closeDocument()
			}
		case "Insert file", "Save block":
			if p.Value() != "" {
				d.blockFile(p.Title, a.editorPath(p.Value()))
			}
		case "Run sort", "Paste output of external command":
			a.filterText(p.Title == "Run sort", p.Value())
		case "Load":
			if p.Value() != "" {
				a.openEditor(a.editorPath(p.Value()))
			}
		case "Goto line":
			if p.Value() != "" {
				d.gotoAddress(p.Value(), 0)
			}
		}
	} else {
		switch e.Key() {
		case tcell.KeyF11:
			if d.edit != nil {
				if err := a.menu(); err != nil {
					d.error(err)
				}
			}
		case tcell.KeyF10, tcell.KeyEsc:
			a.requestClose(!d.catalog)
		case tcell.KeyCtrlN:
			if d.edit != nil {
				a.openEditor("")
			} else {
				a.viewKey(e, h-2)
			}
		case tcell.KeyF7:
			if e.Modifiers()&tcell.ModShift != 0 {
				d.find(true, d.options.Backward)
			} else {
				d.beginSearch(d.options.Backward, false)
			}
		case tcell.KeyF17:
			d.find(true, d.options.Backward)
		case tcell.KeyCtrlG:
			d.prompt = ui.Ask("Goto line", "Enter line:", "")
		case tcell.KeyCtrlS:
			if d.edit != nil {
				a.toggleSyntax()
			} else {
				d.find(true, false)
			}
		default:
			if d.edit != nil {
				a.editKey(e, d.window.TextHeight(h))
			} else if a.viewKey(e, h-2) {
				a.requestClose(false)
			}
		}
	}
}

func (d *document) error(err error) {
	d.prompt = &ui.Prompt{Title: "Error", Message: err.Error(), Buttons: []string{"OK"}}
}

// text returns the active document without copying it.
func (d *document) text() string {
	if d.edit != nil {
		return d.edit.Text
	}
	return d.read.Data
}

// lineOffset converts a one-based physical line to an offset. A request
// past EOF stops at the end rather than counting wrapped screen rows.
func lineOffset(text string, line int) int {
	pos := 0
	for n := 1; n < line; n++ {
		delta := strings.IndexByte(text[pos:], '\n')
		if delta < 0 {
			return len(text)
		}
		pos += delta + 1
	}
	return pos
}

// gotoAddress interprets percentages and offsets in bytes. Text mode starts
// at the containing line, while hex mode keeps the requested byte address.
func (d *document) gotoAddress(value string, unit int) {
	base := 10
	if unit == 3 {
		base = 16
		value = strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X")
	}
	n, err := strconv.ParseInt(value, base, 0)
	if err != nil || n < 0 {
		d.error(errors.New("Invalid address"))
		return
	}
	if d.edit != nil {
		d.seek(lineOffset(d.edit.Text, int(n)))
		return
	}
	if unit == 0 {
		d.seek(d.read.LineOffset(int(n)))
		return
	}
	pos := min(int(n), d.read.Size())
	if unit == 1 {
		pos = int(min(n, 100) * int64(d.read.Size()) / 100)
	}
	if !d.read.Hex {
		pos = d.read.LineStart(pos)
	}
	d.seek(pos)
}

// seek positions the editor cursor or the first visible viewer row.
func (d *document) seek(pos int) {
	if d.edit != nil {
		d.edit.Pos = pos
	} else {
		d.read.Seek(pos)
	}
}

// hexMotion keeps Home and End on the current byte row. Page and arrow
// movement follow the same cursor in both viewing and editing modes.
func hexMotion(v *viewer.Viewer, key tcell.Key, height int) bool {
	n := v.BytesPerLine()
	switch key {
	case tcell.KeyHome:
		v.Cursor -= v.Cursor % n
	case tcell.KeyEnd:
		v.Cursor = max(0, min(v.Size()-1, v.Cursor-v.Cursor%n+n-1))
	case tcell.KeyUp:
		v.Move(0, -1)
	case tcell.KeyDown:
		v.Move(0, 1)
	case tcell.KeyPgUp:
		v.Move(0, -height)
	case tcell.KeyPgDn:
		v.Move(0, height)
	default:
		return false
	}
	v.LowNibble = false
	return true
}

// viewKey preserves the current byte offset when switching to hex display.
func (a *session) viewKey(e *tcell.EventKey, height int) bool {
	d := a.doc
	v := d.read
	// Explicit navigation starts the next search at the new viewport.
	// Repeating the search itself must retain the previous match bounds.
	switch e.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyInsert, tcell.KeyDelete, tcell.KeyEnter, tcell.KeyCtrlP, tcell.KeyCtrlN, tcell.KeyCtrlV, tcell.KeyBackspace, tcell.KeyBackspace2:
		d.start, d.end = 0, 0
	case tcell.KeyRune:
		if strings.ContainsRune("jkey fbdugGr", e.Rune()) {
			d.start, d.end = 0, 0
		}
	}
	if v.Hex && hexMotion(v, e.Key(), height) {
		return false
	}
	if v.Hex && v.Edit {
		switch e.Key() {
		case tcell.KeyF2:
			v.ToggleEdit()
		case tcell.KeyF6:
			if err := v.Save(); err != nil {
				d.error(err)
			}
		case tcell.KeyTab:
			v.TextNavigation = !v.TextNavigation
		case tcell.KeyLeft:
			v.Move(-1, 0)
		case tcell.KeyRight:
			v.Move(1, 0)
		case tcell.KeyRune:
			v.EditRune(e.Rune())
		}
		return false
	}
	switch e.Key() {
	case tcell.KeyF3:
		return true
	case tcell.KeyF2:
		if v.Hex {
			v.ToggleEdit()
		} else {
			v.Wrap = !v.Wrap
			a.settings.ViewerWrap = v.Wrap
			v.Left = 0
		}
	case tcell.KeyF4:
		pos := v.Offset(v.Top)
		if v.Hex {
			pos = v.Cursor
		}
		v.Hex = !v.Hex
		v.Left = 0
		v.Seek(pos)
	case tcell.KeyF8:
		if d.filter != nil {
			// Keep the current view intact if opening the alternative fails.
			var next *viewer.Viewer
			var err error
			if v.Raw {
				next, err = d.filter()
			} else {
				path := v.Path
				if d.filterCopy != "" {
					path = d.filterCopy
				}
				next, err = viewer.Open(path)
				if err == nil && d.filterCopy != "" {
					next.Path, next.Editable = v.Path, false
				}
				if err == nil {
					next.SetRaw(true)
				}
			}
			if err != nil {
				d.error(err)
				return false
			}
			next.Wrap, next.Hex, next.Format, next.EOFMarker = v.Wrap, v.Hex, v.Format, v.EOFMarker
			v.Close()
			d.read = next
		} else {
			v.SetRaw(!v.Raw)
		}
		d.start, d.end = 0, 0
	case tcell.KeyF9:
		v.Format = !v.Format
	case tcell.KeyF5:
		d.jump = ui.NewGoto(d.unit)
	case tcell.KeyUp, tcell.KeyInsert, tcell.KeyCtrlP:
		v.Top--
	case tcell.KeyDown, tcell.KeyEnter, tcell.KeyDelete, tcell.KeyCtrlN:
		v.Top++
	case tcell.KeyPgUp, tcell.KeyBackspace, tcell.KeyBackspace2:
		v.Top -= height
	case tcell.KeyPgDn, tcell.KeyCtrlV:
		v.Top += height
	case tcell.KeyHome:
		v.Seek(0)
	case tcell.KeyEnd:
		v.Seek(v.Size())
	case tcell.KeyLeft:
		if v.Hex {
			v.Move(-1, 0)
		} else {
			v.Left = max(0, v.Left-1)
		}
	case tcell.KeyRight:
		if v.Hex {
			v.Move(1, 0)
		} else if !v.Wrap {
			v.Left++
		}
	case tcell.KeyCtrlR:
		d.find(true, true)
	case tcell.KeyRune:
		switch e.Rune() {
		case 'q':
			return true
		case ' ', 'f':
			v.Top += height
		case 'b':
			v.Top -= height
		case 'd':
			v.Top += (height + 1) / 2
		case 'u':
			v.Top -= (height + 1) / 2
		case 'g':
			v.Seek(0)
		case 'G':
			v.Seek(v.Size())
		case 'j', 'e':
			v.Top++
		case 'k', 'y':
			v.Top--
		case 'h':
			if v.Hex {
				v.Move(-1, 0)
			} else {
				v.Left = max(0, v.Left-1)
			}
		case 'l':
			if v.Hex {
				v.Move(1, 0)
			} else if !v.Wrap {
				v.Left++
			}
		// Bookmarks store byte offsets so changing wrap width does not invalidate them.
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			d.slot = int(e.Rune() - '0')
		case 'm':
			d.marks[d.slot] = v.Offset(v.Top)
		case 'r':
			v.Seek(d.marks[d.slot])
		case 'n':
			d.find(true, d.options.Backward)
		case 'N':
			d.find(true, !d.options.Backward)
		case '/', '?':
			d.beginSearch(e.Rune() == '?', false)
		}
	}
	return false
}

// editorAction shares non-editing actions between the menu and Alt shortcuts.
func (a *session) editorAction(action string) {
	d := a.doc
	b := d.edit
	switch action {
	case "Format paragraph":
		b.FormatParagraph()
		d.start, d.end, d.hits = 0, 0, nil
	case "Go to matching bracket":
		if pos := b.Bracket(0); pos >= 0 {
			b.Pos = pos
		}
	case "Toggle bookmark":
		b.ToggleBookmark()
	case "Next bookmark":
		b.JumpBookmark(1)
	case "Prev bookmark":
		b.JumpBookmark(-1)
	case "Flush bookmarks":
		clear(b.Bookmarks)
	case "Toggle line state":
		b.LineNumbers = !b.LineNumbers
		// Alt+N also sets the gutter for files opened later in this profile.
		a.settings.Editing.LineNumbers = b.LineNumbers
	}
}

// editKey uses byte offsets only at UTF-8 boundaries. Block operations
// consume a marked interval rather than relying on the system clipboard.
func (a *session) editKey(e *tcell.EventKey, height int) {
	d := a.doc
	b := d.edit
	if e.Key() == tcell.KeyF4 {
		d.beginSearch(d.options.Backward, true)
		return
	}
	// Shift extends a live block. The next unmodified key fixes its end,
	// while an F3 block remains live until the second F3.
	column := e.Modifiers()&tcell.ModAlt != 0
	shift := column || e.Modifiers()&tcell.ModShift != 0
	ctrl := e.Modifiers()&tcell.ModCtrl != 0
	switch e.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn:
	default:
		if !ctrl || (e.Key() != tcell.KeyHome && e.Key() != tcell.KeyEnd) {
			b.ResetColumn()
		}
	}
	switch e.Key() {
	case tcell.KeyLeft, tcell.KeyRight, tcell.KeyUp, tcell.KeyDown, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn:
		defer b.RecordMove(b.Pos, int(e.Key()))
	default:
		shift = false
	}
	if shift && (!d.shiftMark || column != b.Column) {
		b.Column = column
		b.Anchor, b.MarkEnd = b.Pos, -1
	}
	if !shift && d.shiftMark {
		b.MarkEnd = b.Pos
		if b.Anchor == b.Pos {
			b.Unmark()
		}
	}
	if !shift && !b.Persistent && b.MarkEnd >= 0 && !(e.Key() == tcell.KeyDelete && e.Modifiers()&tcell.ModShift != 0) {
		switch e.Key() {
		case tcell.KeyLeft, tcell.KeyRight, tcell.KeyUp, tcell.KeyDown, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn:
			b.Unmark()
		case tcell.KeyDelete, tcell.KeyBackspace, tcell.KeyBackspace2:
			lo, hi := b.Block()
			if hi > lo {
				b.DeleteBlock()
				d.shiftMark = false
				d.hits = nil
				return
			}
		}
	}
	d.shiftMark = shift
	before := b.Text
	d.start, d.end = 0, 0
	switch e.Key() {
	case tcell.KeyF9:
		d.menu.Editor, d.menu.Open, d.menuVisible = true, false, true
	case tcell.KeyCtrlQ:
		d.literal = true
	case tcell.KeyF15, tcell.KeyCtrlF:
		d.askBlockFile(e.Key() == tcell.KeyCtrlF)
	case tcell.KeyF12:
		d.closeAfterSave = false
		d.setup = ui.SaveAs(b.Path, d.lineMode)
	case tcell.KeyF2:
		d.save(false, "")
	case tcell.KeyF3, tcell.KeyF13:
		if b.Anchor < 0 {
			b.Column = e.Key() == tcell.KeyF13 || e.Modifiers()&tcell.ModShift != 0
		}
		b.Mark()
	case tcell.KeyF5, tcell.KeyF6:
		if e.Key() == tcell.KeyF5 && e.Modifiers()&tcell.ModShift != 0 {
			d.askBlockFile(false)
			return
		}
		b.Transfer(e.Key() == tcell.KeyF6)
	case tcell.KeyF8:
		b.DeleteBlock()
	case tcell.KeyLeft:
		if b.Extra > 0 {
			b.Extra--
		} else if ctrl {
			b.Word(-1)
		} else {
			b.Pos = b.Arrow(-1)
		}
	case tcell.KeyRight:
		if _, end := b.DisplayLine(); b.BeyondEOL && b.Pos == end {
			b.Extra++
		} else if ctrl {
			b.Word(1)
		} else {
			b.Pos = b.Arrow(1)
		}
	case tcell.KeyUp:
		b.Move(-1)
	case tcell.KeyDown:
		b.Move(1)
	case tcell.KeyPgUp, tcell.KeyPgDn:
		// Fullscreen pages overlap by one line. In a window TextHeight
		// already excludes both borders, so advance by every visible row.
		step := height
		if !d.window.Framed {
			step--
		}
		if e.Key() == tcell.KeyPgUp {
			step = -step
		}
		b.Move(step)
		b.Top = max(0, min(strings.Count(b.Text, "\n")-height+1, b.Top+step))
	case tcell.KeyHome:
		if ctrl {
			b.Move(-len(b.Text))
		} else {
			b.Extra = 0
			b.Pos, _ = b.Line()
		}
	case tcell.KeyEnd:
		if ctrl {
			b.Move(len(b.Text))
		} else {
			b.Extra = 0
			// MC displays CR as ^M. End stops after that marker, so
			// Right crosses LF and lands at the start of the next line.
			_, b.Pos = b.DisplayLine()
		}
	case tcell.KeyInsert:
		switch e.Modifiers() {
		case tcell.ModCtrl:
			d.clipboard("Copy to clipfile")
		case tcell.ModShift:
			d.clipboard("Paste from clipfile")
		default:
			b.Overwrite = !b.Overwrite
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if b.Extra > 0 {
			b.Extra--
		} else {
			b.Backspace()
		}
	case tcell.KeyDelete:
		if e.Modifiers()&tcell.ModShift != 0 {
			d.clipboard("Cut to clipfile")
			return
		}
		b.EditText(b.Pos, b.Step(1), "")
	case tcell.KeyEnter:
		b.Insert("\n")
	case tcell.KeyTab:
		b.Tab()
	case tcell.KeyCtrlZ:
		b.Word(-1)
	case tcell.KeyCtrlX:
		b.Word(1)
	case tcell.KeyCtrlU:
		b.Undo(false)
	case tcell.KeyCtrlK, tcell.KeyCtrlY:
		// DeleteToEnd stops before LF. DeleteLine includes LF when
		// present and starts at the beginning even on the final line.
		start, end := b.DisplayLine()
		if e.Key() == tcell.KeyCtrlY {
			end = min(end+1, len(b.Text))
		} else {
			start = b.Pos
		}
		b.Replace(start, end, "")
	case tcell.KeyRune:
		if e.Modifiers()&tcell.ModAlt != 0 {
			if e.Rune() == 't' || e.Rune() == 'u' {
				d.askFilter(e.Rune() == 't')
				return
			}
			if e.Rune() == 'r' {
				b.Undo(true)
				break
			}
			a.editorAction(map[rune]string{'p': "Format paragraph", 'b': "Go to matching bracket", 'k': "Toggle bookmark", 'j': "Next bookmark", 'i': "Prev bookmark", 'o': "Flush bookmarks", 'n': "Toggle line state"}[e.Rune()])
		} else if utf8.ValidRune(e.Rune()) {
			b.Insert(string(e.Rune()))
		}
	}
	// Navigation preserves Find all. Edits invalidate all stored byte offsets.
	if b.Text != before {
		d.hits = nil
	}
}

// clipboard shares selection handling between shortcuts and menu actions.
func (d *document) clipboard(action string) {
	var err error
	if action == "Paste from clipfile" {
		err = d.edit.Paste()
	} else {
		err = d.edit.CopyClip(action == "Cut to clipfile")
	}
	if err != nil {
		d.error(err)
		return
	}
	d.hits = nil
	d.start, d.end = 0, 0
}

// insertLiteral consumes the next key before shortcuts can run. Letters
// represent ASCII control codes. Never store NUL in a UTF-8 text document.
func (d *document) insertLiteral(e *tcell.EventKey) {
	r := e.Rune()
	switch {
	case e.Key() == tcell.KeyEnter:
		r = '\n'
	case e.Key() > 0 && e.Key() < 32:
		r = rune(e.Key())
	case e.Key() != tcell.KeyRune:
		return
	case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		r &= 31
	}
	if r != 0 && utf8.ValidRune(r) {
		d.edit.Replace(d.edit.Pos, d.edit.Pos, string(r))
		d.start, d.end, d.hits = 0, 0, nil
	}
}
