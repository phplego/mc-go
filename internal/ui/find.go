package ui

import (
	"mc-go/internal/i18n"
	"mc-go/internal/search"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// FindFile owns the pending form until OK. Results replace the form
// without changing the directory or selection behind the dialog.
type FindFile struct {
	clicks                       clicks
	invalidFocus                 int
	query                        search.FileQuery
	start, ignore, name, content Field
	focus                        int
	regex                        bool
	Results                      *FindResults
}

// Control numbers follow Tab order, starting at the filename.
const (
	findName = iota
	findText
	findRecursive
	findLinks
	findShell
	findCase
	findCharsets
	findHidden
	findWhole
	findRegex
	findTextCase
	findTextCharsets
	findFirst
	findOK
	findCancel
	findStart
	findTree
	findIgnore
	findExcluded
	findCount
)

// NewFind restores the last confirmed inputs for Again.
func NewFind(q search.FileQuery) *FindFile {
	return &FindFile{query: q, regex: q.Text.Mode == search.Regex,
		start: preset(q.Start), ignore: preset(q.Ignore), name: preset(q.Name), content: preset(q.Content)}
}

// Query snapshots the four editors so the worker never reads live widgets.
func (d *FindFile) Query() search.FileQuery {
	q := d.query
	q.Start, q.Ignore, q.Name, q.Content = d.start.Value(), d.ignore.Value(), d.name.Value(), d.content.Value()
	q.Text.Mode = search.Normal
	if d.regex {
		q.Text.Mode = search.Regex
	}
	return q
}

// findCheck binds a mnemonic and its position to the flag it edits.
type findCheck struct {
	id, x, y int
	label    string
	value    *bool
}

// checks lists each option once for both drawing and keyboard shortcuts.
func (d *FindFile) checks() []findCheck {
	q := &d.query
	return []findCheck{
		{findIgnore, 3, 4, "Ena&ble ignore directories:", &q.UseIgnore},
		{findRecursive, 3, 9, "&Find recursively", &q.Recursive},
		{findLinks, 3, 10, "Follow s&ymlinks", &q.Follow},
		{findShell, 3, 11, "&Using shell patterns", &q.Shell},
		{findCase, 3, 12, "Cas&e sensitive", &q.Sensitive},
		{findCharsets, 3, 13, "&All charsets", &q.Charsets},
		{findHidden, 3, 14, "S&kip hidden", &q.SkipHidden},
		{findWhole, 35, 9, "&Whole words", &q.Text.Whole},
		{findRegex, 35, 10, "Re&gular expression", &d.regex},
		{findTextCase, 35, 11, "Case sens&itive", &q.Text.Sensitive},
		{findTextCharsets, 35, 12, "A&ll charsets", &q.Text.Charsets},
		{findFirst, 35, 13, "Fir&st hit", &q.First},
	}
}

// enabled also governs focus traversal. A disabled setting keeps its value.
func (d *FindFile) enabled(id int) bool {
	switch {
	case id == findExcluded:
		return d.query.UseIgnore
	case id >= findShell && id <= findCharsets:
		return !d.name.Empty()
	case id >= findWhole && id <= findFirst:
		return !d.content.Empty()
	}
	return true
}

// Key lets text editors consume printable characters before mnemonics.
func (d *FindFile) Key(e *tcell.EventKey) string {
	if d.Results != nil {
		return d.Results.key(e)
	}
	field := map[int]*Field{findStart: &d.start, findExcluded: &d.ignore, findName: &d.name, findText: &d.content}[d.focus]
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyCtrlC, tcell.KeyF10:
		return "Quit"
	case tcell.KeyEnter:
		switch d.focus {
		case findCancel:
			return "Quit"
		case findTree:
			return "Tree"
		}
		d.start.remember()
		d.ignore.remember()
		d.name.remember()
		d.content.remember()
		return "Search"
	case tcell.KeyLeft, tcell.KeyRight:
		if field != nil {
			field.Edit(e)
			return ""
		}
		fallthrough
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyTab, tcell.KeyBacktab:
		delta := 1
		if e.Key() == tcell.KeyUp || e.Key() == tcell.KeyLeft || e.Key() == tcell.KeyBacktab {
			delta = -1
		}
		for {
			d.focus = (d.focus + delta + findCount) % findCount
			if d.enabled(d.focus) {
				return ""
			}
		}
	}
	if field != nil {
		if e.Key() == tcell.KeyCtrlU {
			*field = Field{}
		} else {
			field.Edit(e)
		}
		return ""
	}
	key := e.Rune()
	switch {
	case mnemonic("&OK", key):
		return "Search"
	case mnemonic("&Cancel", key):
		return "Quit"
	case mnemonic("&Tree", key):
		return "Tree"
	}
	for _, c := range d.checks() {
		if d.enabled(c.id) && (key == ' ' && d.focus == c.id || mnemonic(c.label, key)) {
			d.focus = c.id
			*c.value = !*c.value
			break
		}
	}
	return ""
}

// draw uses the same 68 by 19 cell grid for the name and content columns.
func (d *FindFile) draw(v View, validating bool) {

	if d.Results != nil {
		d.Results.draw(v)
		return
	}
	focus := d.focus
	if validating {
		focus = findOK
	}
	_, h := v.Size()
	// find.c measures the translated strings including the mnemonic marker.
	cw := runewidth.StringWidth(i18n.Translate("Sea&rch for content")) + 4
	for _, c := range d.checks() {
		if c.id != findIgnore {
			cw = max(cw, runewidth.StringWidth(i18n.Translate(c.label))+4)
		}
	}
	f := (&Dialog{title: "Find File", focus: focus}).centered(v, max(68, cw*2+7), 19)
	right := f.w/2 + 1
	cw = (f.w - 7) / 2
	f.y = (h - f.h) / 2
	f.clicks.targets = d.clicks.targets[:0]
	defer func() { d.clicks.targets = f.clicks.targets }()
	f.frame()
	f.text(3, 2, f.base, i18n.Translate("Start at:"))
	treeX := f.w - 3 - manualWidth("&Tree", false)
	f.control(findTree, treeX, 3, "[ Tree ]", 2)
	f.rule(6)
	f.text(3, 7, f.base, i18n.Translate("File name:"))
	f.text(right, 7, f.base, i18n.Translate("Content:"))
	f.rule(15)
	ok := manualWidth("&OK", true)
	x := (f.w - ok - manualWidth("&Cancel", false) - 1) / 2
	f.drawButton(findOK, x, f.h-3, true, "&OK")
	f.drawButton(findCancel, x+ok+1, f.h-3, false, "&Cancel")
	if validating {
		f.focus = d.invalidFocus
	}
	input := func(id, x, y, w int, value *Field, section string) {
		v.bind(value, section)
		style := v.Style("core.input")
		if value.initial {
			style = v.Style("core.inputunchanged")
		}
		if !d.enabled(id) {
			style = v.Style("core.disabled")
		}
		if !d.enabled(id) {
			id = -1
		}
		f.drawField(id, x, y, w, style, value)
	}
	input(findStart, 3, 3, treeX-4, &d.start, "start")
	input(findExcluded, 3, 5, f.w-6, &d.ignore, "ignoredirs")
	input(findName, 3, 8, cw, &d.name, "name")
	input(findText, right, 8, cw, &d.content, "mc.shared.search")
	for _, c := range d.checks() {
		if c.x == 35 {
			c.x = right
		}
		label, hot, _ := menuItem(c.label)
		if !d.enabled(c.id) {
			mark := "[ ] "
			if *c.value {
				mark = "[x] "
			}
			name, _ := caption(c.label)
			f.text(c.x, c.y, v.Style("core.disabled"), mark+name)
		} else {
			f.checkbox(c.id, c.x, c.y, 4+hot, label, *c.value)
		}
	}
}

// SetStart changes only the pending search root, leaving the panel in place.
func (d *FindFile) SetStart(path string) { d.start = preset(path); d.focus = findName }

// Invalid restores the editor that needs correction once the message closes.
func (d *FindFile) Invalid(content bool) {
	d.invalidFocus = d.focus
	d.focus = findName
	if content {
		d.focus = findText
	}
}
