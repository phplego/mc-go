package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"mc-go/internal/i18n"
	"mc-go/internal/search"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// FindResults keeps selection separate from the running search. A directory
// heading is a selectable path but never counts as a file match.
type FindResults struct {
	listArea
	clicks                           clicks
	resumed                          bool
	Ignored                          int
	Title                            string
	Done, Paused                     bool
	rows                             []resultRow
	dir                              string
	count, index, top, focus, height int
	moved                            bool
}

// resultRow retains the original path even if its label has been clipped.
type resultRow struct {
	search.Hit
	heading bool
}

// Append groups consecutive hits and leaves the current selection intact.
func (r *FindResults) Append(hits []search.Hit) {
	for _, hit := range hits {
		dir := filepath.Dir(hit.Path)
		if dir != r.dir {
			r.dir = dir
			r.rows = append(r.rows, resultRow{search.Hit{Path: dir}, true})
		}
		r.rows = append(r.rows, resultRow{hit, false})
		r.count++
	}
}

// Selected returns a zero hit for an empty result set.
func (r *FindResults) Selected() (search.Hit, bool) {
	if len(r.rows) == 0 {
		return search.Hit{}, false
	}
	row := r.rows[r.index]
	return row.Hit, row.heading
}

// Paths collapses multiple matching lines of a file into one panel entry.
func (r *FindResults) Paths() []string {
	var paths []string
	for _, row := range r.rows {
		if !row.heading && (len(paths) == 0 || paths[len(paths)-1] != row.Path) {
			paths = append(paths, row.Path)
		}
	}
	return paths
}

// key keeps navigation inside the list until Tab moves to an action.
func (r *FindResults) key(e *tcell.EventKey) string {
	switch e.Key() {
	case tcell.KeyF10, tcell.KeyEsc, tcell.KeyCtrlC:
		return "Quit"
	case tcell.KeyF3, tcell.KeyF13:
		r.moved = false
		if e.Key() == tcell.KeyF13 || e.Modifiers()&tcell.ModShift != 0 {
			return "ViewRaw"
		}
		return "View"
	case tcell.KeyF4:
		r.moved = false
		return "Edit"
	case tcell.KeyTab, tcell.KeyRight:
		r.focus = (r.focus + 1) % 8
	case tcell.KeyBacktab, tcell.KeyLeft:
		r.focus = (r.focus + 7) % 8
	case tcell.KeyEnter:
		r.resumed = r.focus == 3 && r.Paused
		return [...]string{"Chdir", "Chdir", "Again", "Suspend", "Quit", "Panelize", "View", "Edit"}[r.focus]
	case tcell.KeyRune:
		// The mnemonic changes with the visible Suspend/Continue label.
		for i, key := range r.actionKeys() {
			if mnemonic(key, e.Rune()) {
				if i == 2 {
					r.resumed = r.Paused
					r.focus = 3
				}
				return []string{"Chdir", "Again", "Suspend", "Quit", "Panelize", "View", "Edit"}[i]
			}
		}
		return ""
	default:
		switch e.Key() {
		case tcell.KeyUp:
			r.index--
		case tcell.KeyDown:
			r.index++
		case tcell.KeyHome:
			r.index = 0
		case tcell.KeyEnd:
			r.index = len(r.rows) - 1
		case tcell.KeyPgUp:
			r.index -= r.height - 1
		case tcell.KeyPgDn:
			r.index += r.height - 1
		default:
			return ""
		}
		r.index = max(0, min(r.index, len(r.rows)-1))
	}
	r.resumed = false
	r.moved = true
	return ""
}

func (r *FindResults) actionKeys() []string {
	toggle := "S&uspend"
	if r.Paused {
		toggle = "Con&tinue"
	}
	return []string{"&Chdir", "&Again", toggle, "&Quit", "Pane&lize", "&View - F3", "&Edit - F4"}
}

// draw reserves the bottom eight rows for status, separators and actions.
func (r *FindResults) draw(v View) {
	w, h := v.Size()
	f := (&Dialog{title: shortName(r.Title, w-22), focus: r.focus}).centered(v, w-16, h-4)
	f.y = 2
	f.clicks.targets = r.clicks.targets[:0]
	defer func() { r.clicks.targets = f.clicks.targets }()
	f.frame()
	r.height = f.h - 10
	if len(r.rows) == 0 {
		f.text(3, 2, f.role("focus"), strings.Repeat(" ", f.w-6))
	}
	r.top = max(0, min(r.top, len(r.rows)-r.height))
	r.top = max(r.index-r.height+1, min(r.top, r.index))
	r.setList(f.x+3, f.y+2, f.w-6, r.height, r.top)
	for i := 0; i < r.height && i+r.top < len(r.rows); i++ {
		row := r.rows[i+r.top]
		var text string
		if row.heading {
			// Keep the directory name visible at the end of a long path.
			text = shortName(row.Path, f.w-6)
		} else {
			text = "    " + filepath.Base(row.Path)
			if row.Line > 0 {
				text = fmt.Sprintf("    %d:%s", row.Line, filepath.Base(row.Path))
			}
		}
		style := f.base
		if i+r.top == r.index {
			style = f.role("focus")
			if r.focus == 0 && r.moved {
				style = f.role("hotfocus")
			}
		}
		f.text(3, 2+i, style, runewidth.FillRight(runewidth.Truncate(text, f.w-6, ""), f.w-6))
	}
	f.scrollbar(r.top, r.index, r.height, len(r.rows))
	f.rule(f.h - 8)
	if r.count > 0 {
		f.text(4, f.h-7, f.base, fmt.Sprintf(i18n.Format("Found: %lu"), r.count))
	}
	status := "Searching"
	if r.Done {
		status = "Finished"
		if r.Ignored > 0 {
			format := i18n.Plural("Finished (ignored %zu directory)", "Finished (ignored %zu directories)", r.Ignored)
			status = fmt.Sprintf(strings.ReplaceAll(format, "%zu", "%d"), r.Ignored)
		}
	}
	if r.Paused {
		status = "Stopped"
	}
	f.text(4, f.h-6, f.base, i18n.Translate(status))
	f.rule(f.h - 5)
	keys := r.actionKeys()
	if r.focus == 3 && r.Done && !r.Paused && r.resumed {
		f.focus = -1
	}
	for row, buttons := range [][]string{keys[:4], keys[4:]} {
		width := -1
		for i, key := range buttons {
			width += manualWidth(key, row == 0 && i == 0) + 1
		}
		x, y := (f.w-width)/2, f.h-4+row
		for i, key := range buttons {
			id := 1 + row*4 + i
			cursor := f.drawButton(id, x, y, id == 1, key)
			if id == 1 && r.focus == 0 || id == 3 && f.focus == -1 {
				v.ShowCursor(f.x+cursor, f.y+y)
			}
			x += manualWidth(key, id == 1) + 1
		}
	}
}
