package app

import (
	"slices"

	"mc-go/internal/ui"
)

// windows lists the editor stack from the back to the foreground, in the
// same order used by the Open files dialog and its numeric shortcuts.
func (d *document) windows() []*document {
	var files []*document
	for w := d; w != nil; w = w.parent {
		files = append(files, w)
	}
	slices.Reverse(files)
	return files
}

// windowCommand raises the oldest or the previous buffer. Display names
// are labels only, since different unsaved documents can have the same name.
func (a *session) windowCommand(command string) {
	files := a.doc.windows()
	switch command {
	case "Next":
		a.raise(files[0])
	case "Previous":
		if len(files) > 1 {
			a.raise(files[len(files)-2])
		}
	case "List...":
		labels := make([]string, len(files))
		for i, w := range files {
			name := w.edit.Path
			if name == "" {
				name = " [NoName]"
			}
			if w.edit.Modified() {
				labels[i] = "*" + name
			} else {
				labels[i] = " " + name
			}
		}
		a.doc.openFiles = ui.OpenFiles(labels)
	}
}

// raise unlinks a single buffer and moves it to the top. Reopening the
// file would discard in-memory edits, undo history and the cursor.
func (a *session) raise(target *document) {
	for w := a.doc; w.parent != nil; w = w.parent {
		if w.parent == target {
			w.parent = target.parent
			target.parent = a.doc
			target.menu = a.doc.menu
			a.doc = target
			return
		}
	}
}

// drawEditor paints only windows that may be visible behind the active
// one. A maximized buffer completely covers the earlier windows.
func (d *document) drawEditor(v ui.View, active bool) {
	if d.window.Framed {
		if d.parent != nil {
			d.parent.drawEditor(v, false)
		} else {
			v.EditorBackground()
		}
	}
	v.EditFile(d.edit, d.start, d.end, d.hits, d.first, d.recording != nil, &d.window, active && !d.menuVisible, d.spelling)
}
