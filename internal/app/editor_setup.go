package app

import (
	"fmt"
	"os"
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/i18n"
	"mc-go/internal/profile"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// editorSetupKey commits only editor preferences. Resizing a terminal below
// the dialog dimensions must not accept an invisible change.
func (a *session) editorSetupKey(e *tcell.EventKey) {
	d := a.doc
	s := d.setup
	if !s.Fits(a.view) && e.Key() != tcell.KeyEsc && e.Key() != tcell.KeyF10 {
		return
	}
	switch s.Key(e) {
	case "OK":
		if path, mode, ok := s.Destination(); ok {
			d.setup = nil
			a.prepareSave(path, mode)
			return
		}
		s.ApplyEditor()
		a.settings.Editing = s.Values.Editing
		d.edit.Options = a.settings.Editing
		if !d.edit.BeyondEOL {
			d.edit.Extra = 0
		}
		if a.settings.Syntax != s.Values.Syntax {
			a.toggleSyntax()
		}
	case "Cancel":
	default:
		return
	}
	d.setup = nil
}

// save preserves the original close request while asking about a missing
// final newline. Continue writes the exact buffer without adding a newline.
func (d *document) save(closeFile bool, stage string) bool {
	b := d.edit
	if b.Path == "" {
		d.closeAfterSave = closeFile
		d.setup = ui.SaveAs("", d.lineMode)
		return false
	}
	if stage != "Warning" && stage != "Save file" && b.CheckNewline && b.Text != "" && !strings.HasSuffix(b.Text, "\n") {
		d.closeAfterSave = closeFile
		d.prompt = &ui.Prompt{Title: "Warning", Message: "The file you are saving does not end with a newline.", Buttons: []string{"Continue", "Cancel"}}
		return false
	}
	if !closeFile && b.ConfirmSave && stage != "Save file" {
		d.prompt = &ui.Prompt{Title: "Save file", Message: fmt.Sprintf(i18n.Translate("Confirm save file: \"%s\""), b.Path), Buttons: []string{"Save", "Cancel"}}
		return false
	}
	if err := b.Save(); err != nil {
		if err != editor.ErrSaveCancelled {
			d.error(err)
		}
		return false
	}
	return true
}

// saveEditorSetup reports the shared profile directory after a successful save.
func (a *session) saveEditorSetup() {
	a.settings.HideDotFiles = a.panels[0].HideDotFiles
	if err := a.settings.Save(); err != nil {
		a.doc.error(err)
		return
	}
	a.doc.prompt = setupSaved()
}

// setupSaved reports the actual shared profile in both panels and the editor.
func setupSaved() *ui.Prompt {
	dir, _ := profile.ConfigDir()
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home+"/") {
		dir = "~" + dir[len(home):]
	}
	return &ui.Prompt{Title: "Setup", Message: fmt.Sprintf(i18n.Translate("Setup saved to %s"), dir), Buttons: []string{"OK"}}
}
