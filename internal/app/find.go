package app

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"mc-go/internal/i18n"
	"mc-go/internal/search"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// fileWalk controls one search. Only the event loop writes the dialog.
type fileWalk struct {
	pattern *search.Pattern
	cancel  context.CancelFunc
	pauseGate
}

// openFind starts with the last confirmed search, relative to this panel.
func (a *session) openFind() {
	q := search.DefaultFiles()
	if a.lastFind != nil {
		q = *a.lastFind
	} else {
		q.Start = a.history.Last("start")
		q.Name = a.history.Last("name")
	}
	a.view.Find = ui.NewFind(q)
}

// startFind compiles both filters before replacing the form. Invalid input
// remains available for correction when the error dialog closes.
func (a *session) startFind() {
	d := a.view.Find
	q := d.Query()
	f, err := q.Prepare(a.panels[a.active].Path)
	if err != nil {
		d.Invalid(err == search.ErrContentPattern || err == search.ErrCharsets)
		a.report(err)
		return
	}
	if q.Start == "" {
		q.Start = "."
	}
	a.lastFind = &q
	title := fmt.Sprintf(i18n.Translate("Find File: \"%s\""), f.Name)
	if f.Content != "" {
		title = fmt.Sprintf(i18n.Translate("Find File: \"%s\". Content: \"%s\""), f.Name, f.Content)
	}
	d.Results = &ui.FindResults{Title: title}
	ctx, cancel := context.WithCancel(context.Background())
	run := &fileWalk{pattern: f.ContentPattern, cancel: cancel, pauseGate: pauseGate{wake: make(chan struct{}, 1)}}
	a.walk = run
	screen := a.view.Screen
	// Publish batches, not one terminal redraw per file. A superseded walk
	// cannot append to a new result list even if its event was already queued.
	go func() {
		var hits []search.Hit
		next := time.Now().Add(100 * time.Millisecond)
		post := func(done bool, err error) {
			ignored := f.Ignored
			batch := hits
			hits = nil
			screen.PostEventWait(tcell.NewEventInterrupt(func() {
				if a.walk != run {
					return
				}
				d.Results.Append(batch)
				d.Results.Ignored = ignored
				d.Results.Done = done
				if err != nil {
					a.report(err)
				}
			}))
		}
		proceed := func() bool {
			if run.wait(ctx) != nil {
				return false
			}
			if len(hits) > 0 && time.Now().After(next) {
				post(false, nil)
				next = time.Now().Add(100 * time.Millisecond)
			}
			return true
		}
		err := f.Walk(proceed, func(hit search.Hit) { hits = append(hits, hit) })
		if ctx.Err() == nil {
			post(true, err)
		}
	}()
}

// findKey dispatches actions against the original path, never the displayed
// label, which can include a line number or be truncated to the window.
func (a *session) findKey(e *tcell.EventKey) {
	d := a.view.Find
	if !a.view.FitsPanels() && e.Key() != tcell.KeyEsc && e.Key() != tcell.KeyF10 && e.Key() != tcell.KeyCtrlC {
		return
	}
	p := &a.panels[a.active]
	action := d.Key(e)
	r := d.Results
	switch action {
	case "":
		return
	case "Tree":
		a.view.Tree = a.lastTree.Reopen()
		return
	case "Search":
		a.startFind()
		return
	case "Suspend":
		r.Paused = !r.Paused
		a.walk.pause(r.Paused)
		return
	case "View", "ViewRaw", "Edit":
		hit, heading := r.Selected()
		if !heading && hit.Path != "" {
			a.openHit(action, hit)
		}
		return
	}
	if a.walk != nil {
		a.walk.cancel()
		a.walk = nil
	}
	a.view.Find = nil
	switch action {
	case "Again":
		a.openFind()
	case "Panelize":
		if paths := r.Paths(); len(paths) > 0 {
			p.RememberResults(paths)
			p.RestoreResults()
		}
	case "Chdir":
		hit, heading := r.Selected()
		if hit.Path == "" {
			return
		}
		if heading {
			a.report(p.Change(hit.Path))
			return
		}
		if err := p.Change(filepath.Dir(hit.Path)); err != nil {
			a.report(err)
			return
		}
		p.SelectName(filepath.Base(hit.Path))
	}
}

// openHit passes the line to external programs or seeks the built-in tool.
// A file may have changed since scanning, so stop at the last known line.
func (a *session) openHit(action string, hit search.Hit) {
	edit := action == "Edit"
	var err error
	if action == "ViewRaw" {
		err = a.rawView(hit.Path)
	} else {
		err = a.documentAt(edit, hit.Path, hit.Line)
	}
	if err != nil {
		a.report(err)
		return
	}
	if a.doc == nil || hit.Line == 0 {
		return
	}
	if edit {
		a.doc.seek(lineOffset(a.doc.edit.Text, hit.Line))
		return
	}
	v := a.doc.read
	pos := v.LineOffset(hit.Line)
	if a.walk.pattern != nil {
		a.doc.pattern = a.walk.pattern
		a.doc.query, a.doc.options = a.lastFind.Content, a.lastFind.Text
		if x, y := v.Find(a.doc.pattern, pos, v.LineOffset(hit.Line+1), false); x >= 0 {
			a.doc.start, a.doc.end = x, y
		}
	}
	a.doc.seek(pos)
}
