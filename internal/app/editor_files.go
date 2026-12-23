package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/i18n"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"
)

// askLock runs before the triggering edit. Ignore and Esc both let the
// edit proceed while leaving the existing link in place for its owner.
func (a *session) askLock(file, owner string, pid int) bool {
	p := &ui.Prompt{Title: "File locked", Message: fmt.Sprintf(i18n.Translate("File \"%s\" is already being edited.\nUser: %s\nProcess ID: %d"), file, owner, pid),
		Buttons: []string{"Grab lock", "Ignore lock"}, Hotkeys: "gi"}
	d := a.doc
	previous := d.prompt
	d.prompt = p
	_, grab := waitPrompt(a.view, p, a.drawDocument)
	d.prompt = previous
	return grab
}

// askDetach distinguishes writing through the inode from cancelling the save.
func (a *session) askDetach() (bool, bool) {
	p := &ui.Prompt{Title: "Warning", Message: "File has hard-links. Detach before saving?", Buttons: []string{"Yes", "No", "Cancel"}, Hotkeys: "ync"}
	d := a.doc
	previous := d.prompt
	d.prompt = p
	defer func() { d.prompt = previous }()
	for {
		key := waitKey(a.view, p, a.drawDocument)
		if key == nil {
			return false, false
		}
		switch p.Key(key) {
		case "Yes":
			return true, true
		case "No":
			return false, true
		case "Cancel":
			return false, false
		}
	}
}

// unlockEditors also covers a terminal disconnect with suspended screens.
// Normal quits already release each file when its editor window closes.
func (a *session) unlockEditors() {
	release := func(d *document) {
		for ; d != nil; d = d.parent {
			if d.edit != nil {
				d.edit.Unlock()
			}
		}
	}
	release(a.doc)
	for _, s := range a.screens {
		release(s.doc)
	}
}

// editorPath resolves relative paths in the active panel, independently of
// the process working directory and the current document's location.
func (a *session) editorPath(name string) string {
	if strings.HasPrefix(name, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, name[2:])
		}
	}
	if vfs.RemotePath(name) {
		return "/" + strings.TrimPrefix(name, "/")
	}
	if strings.Contains(name, "://") {
		return name
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	p := &a.panels[a.active]
	if p.Archive != nil {
		return p.Archive.Base() + filepath.Join(p.Member, name)
	}
	return p.ChildPath(name)
}

// prepareSave keeps the destination open as an editor snapshot while the
// user decides whether to overwrite it. An empty name cancels the operation.
func (a *session) prepareSave(name string, mode int) {
	d := a.doc
	if name == "" {
		return
	}
	dst, err := a.editorBuffer(a.editorPath(name))
	if err != nil {
		d.error(err)
		return
	}
	d.destination, d.lineMode = dst, mode
	if dst.Exists() && dst.Path != d.edit.Path {
		d.prompt = &ui.Prompt{Title: "Warning", Message: "A file already exists with this name", Buttons: []string{"Overwrite", "Cancel"}}
		return
	}
	a.finishSave()
}

// finishSave changes syntax only after the new name has been published.
func (a *session) finishSave() {
	d := a.doc
	dst := d.destination
	d.destination = nil
	ending := [...]string{"", "\n", "\r\n", "\r"}[d.lineMode]
	if err := d.edit.SaveAs(dst, ending); err != nil {
		if err != editor.ErrSaveCancelled {
			d.error(err)
		}
		return
	}
	if a.settings.Syntax {
		d.loadSyntax()
	}
	if d.closeAfterSave {
		a.closeDocument()
	}
}

// openEditor stacks only successfully opened files. Returning to a previous
// editor must restore its unsaved text and undo history, not reread the disk.
func (a *session) openEditor(path string) {
	if !a.confirmEdit(path, false) {
		return
	}
	parent := a.doc
	if err := a.internalDocument(true, path); err != nil {
		parent.error(err)
		return
	}
	a.doc.parent = parent
	a.doc.menu = parent.menu
}

// requestClose distinguishes File > Close from F10, which visits all buffers.
func (a *session) requestClose(all bool) {
	d := a.doc
	d.quitAll = all
	if d.edit == nil && d.read != nil && d.read.Modified() {
		d.prompt = &ui.Prompt{
			Title: "Quit", Message: "File was modified. Save with exit?",
			Buttons: []string{"Yes", "No", "Cancel quit"}, Focus: 2,
		}
		return
	}
	if d.edit == nil || !d.edit.Modified() {
		a.closeDocument()
		return
	}
	name := d.edit.Path
	if name == "" {
		name = i18n.Translate("[NoName]")
	}
	if a.closingScreens {
		d.prompt = &ui.Prompt{Title: "Quit", Message: fmt.Sprintf(i18n.Translate("Midnight Commander is being shut down.\nSave modified file %s?"), name), Buttons: []string{"Yes", "No"}}
		return
	}
	d.prompt = &ui.Prompt{Title: "Close file", Message: fmt.Sprintf(i18n.Translate("File %s was modified.\nSave before close?"), name), Buttons: []string{"Yes", "No", "Cancel"}, Hotkeys: "ync", Focus: 2}
}

// closeDocument runs only after the top document is safe to close. Stop at
// each modified parent so cancelling never discards its pending changes.
func (a *session) closeDocument() {
	d := a.doc
	if d.edit != nil {
		d.edit.Unlock()
	}
	if d.read != nil {
		if d.viewerPath != "" {
			offset := d.read.Offset(d.read.Top)
			if d.read.Hex {
				offset = d.read.Cursor
			}
			a.position(d.viewerPath, &location{line: -1, offset: offset})
		}
		d.closeViewer()
	}
	if d.edit != nil && d.edit.Path != "" && !d.catalog && !a.panels[a.active].Virtual() {
		a.filePosition(d.edit, true)
	}
	a.doc = d.parent
	// F4 in mcdiff suspends the comparison until the last editor closes.
	// Reload both files so saved edits immediately affect alignment.
	if a.doc == nil && a.returnToDiff != nil {
		a.doc, a.returnToDiff = a.returnToDiff, nil
		a.reloadDiff()
		return
	}
	if a.doc == nil {
		a.removeScreen()
		// Viewing an archive member leaves the cached directory intact.
		if d.read == nil || a.panels[a.active].Archive == nil {
			a.refresh(nil, false)
		}
		return
	}
	// Closing one editor selects the next window in MC's stacking order.
	// A syntax catalog is a modal child and must return to its caller.
	if !d.quitAll && !d.catalog {
		a.windowCommand("Next")
	}
	a.doc.menu = d.menu
	if a.settings.Syntax {
		a.doc.loadSyntax()
	} else {
		a.doc.edit.Syntax = nil
	}
	if d.quitAll {
		a.requestClose(!a.doc.catalog)
	}
}

// askBlockFile offers the same clipfile as the clipboard commands. Copy to
// file requires a mark, while Insert always accepts a path.
func (d *document) askBlockFile(write bool) {
	title := "Insert file"
	if write {
		if d.edit.Anchor < 0 {
			return
		}
		title = "Save block"
	}
	path, err := editor.ClipPath()
	if err != nil {
		d.error(err)
		return
	}
	d.prompt = ui.Ask(title, "Enter file name:", path)
}

// blockFile leaves the editor's file name and selection intact on export.
// The default clipfile needs its private directory even on a fresh profile.
func (d *document) blockFile(title, path string) {
	if title == "Insert file" {
		if err := d.edit.InsertFile(path); err != nil {
			d.prompt = &ui.Prompt{Title: "Error", Message: "Cannot insert file", Buttons: []string{"OK"}}
			return
		}
		d.hits = nil
		d.start, d.end = 0, 0
		return
	}
	if clip, err := editor.ClipPath(); err == nil && path == clip {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			d.error(err)
			return
		}
	}
	dst, err := editor.Open(path)
	if err == nil {
		dst.Options = d.edit.Options
		dst.Text = d.edit.Selected()
		err = dst.Save()
	}
	if err != nil {
		d.error(err)
	}
}
