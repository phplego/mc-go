package app

import (
	"os"
	"path/filepath"

	"mc-go/internal/editor"
	"mc-go/internal/syntax"
	"mc-go/internal/ui"
)

// editCatalog keeps the original buffer alive, including unsaved changes.
// Seed a missing catalog in memory. Only an explicit save writes a copy.
func (a *session) editCatalog() error {
	path, err := syntax.UserCatalog()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := editor.Open(path)
	if err != nil {
		return err
	}
	if _, err = os.Stat(path); os.IsNotExist(err) {
		source, err := syntax.Source("Syntax")
		if err != nil {
			return err
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		b.Text = string(data)
	}
	b.Options = a.settings.Editing
	b.AskLock = a.askLock
	b.AskDetach = a.askDetach
	a.doc = &document{edit: b, parent: a.doc, catalog: true, first: true}
	if a.settings.Syntax {
		a.doc.loadSyntax()
	}
	return nil
}

// loadSyntax keeps malformed user rules from blocking access to the document.
func (d *document) loadSyntax() {
	b := d.edit
	h, err := syntax.Load(b.Path, b.Text, d.language)
	if err != nil {
		d.error(err)
		return
	}
	b.Syntax = h
}

// toggleSyntax applies immediately and lets Save setup persist the choice.
func (a *session) toggleSyntax() {
	a.settings.Syntax = !a.settings.Syntax
	if a.settings.Syntax {
		a.doc.loadSyntax()
	} else {
		a.doc.edit.Syntax = nil
	}
}

// chooseSyntax lists languages only when highlighting is enabled. MC keeps
// the Auto and Reload actions visible even when there are no definitions.
func (a *session) chooseSyntax() {
	d := a.doc
	var names []string
	if a.settings.Syntax {
		var err error
		names, err = syntax.Names()
		if err != nil {
			d.error(err)
			return
		}
	}
	current := d.language
	if d.edit.Syntax != nil {
		current = d.edit.Syntax.Name
	}
	d.picker = ui.NewSyntaxPicker(names, current)
}

// selectSyntax keeps the current detection mode when reloading edited rules.
func (d *document) selectSyntax(choice string) {
	switch choice {
	case ui.SyntaxAuto:
		d.language = ""
	case ui.SyntaxReload:
	default:
		d.language = choice
	}
	d.loadSyntax()
}
