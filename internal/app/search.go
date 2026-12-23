package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"mc-go/internal/i18n"
	"mc-go/internal/search"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// searchState stores byte ranges in the current document. A new search
// replaces the old pattern only after the query has compiled successfully.
type searchState struct {
	form               *ui.SearchForm
	pattern            *search.Pattern
	options            search.Options
	query, replacement string
	replacementText    string
	hits               [][2]int
	pending            [][2]int
}

// beginSearch shares the same options across repeat, search and replace.
func (d *document) beginSearch(backward, replace bool) {
	o := d.options
	o.Backward = backward
	d.form = ui.SearchDialog(d.query, d.replacement, o, d.edit != nil, replace)
}

// searchKey resolves the dialog before modifying the cursor or text.
func (d *document) searchKey(e *tcell.EventKey) {
	f := d.form
	action := f.Key(e)
	if action == "" {
		return
	}
	d.form = nil
	query, replacement := f.Value()
	if action == "Cancel" || query == "" {
		return
	}
	pattern, err := search.Compile(query, f.Options)
	if err != nil {
		d.error(err)
		return
	}
	if f.Replacing && pattern.Mode == search.Hex {
		replacement, err = search.DecodeHex(replacement)
		if err != nil || !utf8.ValidString(replacement) {
			d.error(errors.New("enter hexadecimal byte pairs encoding valid UTF-8"))
			return
		}
	}
	if pattern.Selection {
		lo, hi := d.edit.Block()
		if lo == hi {
			d.error(errors.New("no text selected"))
			return
		}
		if d.edit.MarkEnd < 0 {
			d.edit.MarkEnd = d.edit.Pos
		}
	}
	d.query, d.options, d.pattern = query, f.Options, pattern
	if d.diff != nil {
		d.findDiff(false)
		return
	}
	d.hits, d.pending = nil, nil
	d.start, d.end = 0, 0
	if !f.Replacing && action != "Find all" {
		d.find(false, pattern.Backward)
		return
	}
	lo, hi := d.limits()
	if f.Replacing && !pattern.Selection {
		if pattern.Backward {
			hi = d.edit.Pos
		} else {
			lo = d.edit.Pos
		}
	}
	text := d.text()
	matches := pattern.All(text, lo, hi)
	for _, hit := range matches {
		if !boundary(text, hit[0]) || !boundary(text, hit[1]) {
			d.error(errors.New("match splits a character"))
			return
		}
	}
	if len(matches) == 0 {
		d.error(errors.New("search string not found"))
		return
	}
	if !f.Replacing {
		// Drawing walks the ranges in file order even when searching backwards.
		d.hits = matches
		index := 0
		if pattern.Backward {
			index = len(matches) - 1
		}
		d.seek(matches[index][0])
		return
	}
	if pattern.Backward {
		slices.Reverse(matches)
	}
	// Retain hex notation in the field and use decoded bytes only for insertion.
	_, d.replacement = f.Value()
	d.replacementText = replacement
	d.pending = matches
	d.confirmNext()
}

// boundary protects the editor from byte searches that split a UTF-8 rune.
func boundary(text string, i int) bool { return i == len(text) || utf8.RuneStart(text[i]) }

// limits restricts searches to the fixed block when requested.
func (d *document) limits() (int, int) {
	if d.options.Selection && d.edit != nil {
		return d.edit.Block()
	}
	if d.read != nil {
		return 0, d.read.Size()
	}
	return 0, len(d.edit.Text)
}

// find uses the opposite direction for N without changing the saved choice.
func (d *document) find(again, backwards bool) {
	if d.pattern == nil {
		return
	}
	text := d.text()
	lo, hi := d.limits()
	pos := 0
	if d.edit != nil {
		pos = d.edit.Pos
	} else {
		pos = d.read.Offset(d.read.Top)
	}
	if again && d.end > d.start {
		if backwards {
			pos = d.start
		} else {
			pos = d.end
		}
	}
	if again || !d.options.Selection {
		if backwards {
			hi = min(pos, hi)
		} else {
			lo = max(pos, lo)
		}
	}
	var a, b int
	if d.read != nil {
		a, b = d.read.Find(d.pattern, lo, hi, backwards)
	} else {
		a, b = d.pattern.Find(text, lo, hi, backwards)
	}
	if a < 0 {
		d.error(errors.New("search string not found"))
		return
	}
	if d.edit != nil && (!boundary(text, a) || !boundary(text, b)) {
		d.error(errors.New("match splits a character"))
		return
	}
	d.start, d.end = a, b
	d.seek(a)
}

// confirmNext previews the actual replacement, including captured groups.
func (d *document) confirmNext() {
	if len(d.pending) == 0 {
		d.start, d.end = 0, 0
		return
	}
	d.start, d.end = d.pending[0][0], d.pending[0][1]
	old := d.edit.Text[d.start:d.end]
	next := d.pattern.Expand(old, d.replacementText)
	d.prompt = &ui.Prompt{Title: "Confirm replace", Message: fmt.Sprintf("%q\n%s\n%q", old, i18n.Translate("Replace with:"), next), Buttons: []string{"Replace", "All", "Skip", "Cancel"}}
}

// replace consumes only the original matches. All builds one contiguous
// change so that undo restores the whole remaining range in one step.
func (d *document) replace(action string) {
	d.seek(d.start)
	if action == "Cancel" {
		d.pending = nil
		return
	}
	if action == "Skip" {
		d.pending = d.pending[1:]
		d.confirmNext()
		return
	}
	n := 1
	if action == "All" {
		n = len(d.pending)
	}
	batch := d.pending[:n]
	if d.options.Backward {
		slices.Reverse(batch)
	}
	text := d.edit.Text
	start, last := batch[0][0], batch[0][0]
	var out strings.Builder
	for _, hit := range batch {
		out.WriteString(text[last:hit[0]])
		out.WriteString(d.pattern.Expand(text[hit[0]:hit[1]], d.replacementText))
		last = hit[1]
	}
	if !utf8.ValidString(out.String()) {
		d.error(errors.New("invalid UTF-8 replacement"))
		d.pending = nil
		return
	}
	d.edit.Replace(start, last, out.String())
	d.pending = d.pending[n:]
	if !d.options.Backward {
		delta := out.Len() - (last - start)
		for i := range d.pending {
			d.pending[i][0] += delta
			d.pending[i][1] += delta
		}
	}
	d.confirmNext()
}
