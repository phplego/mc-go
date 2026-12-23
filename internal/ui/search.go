package ui

import (
	"mc-go/internal/i18n"
	"mc-go/internal/search"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

var searchModes = []string{"No&rmal", "Re&gular expression", "He&xadecimal", "Wil&dcard search"}

// SearchForm keeps pending choices separate from the last accepted search.
type SearchForm struct {
	clicks             clicks
	Query, Replacement Field
	Options            search.Options
	Editing, Replacing bool
	focus, radio       int
}

// SearchDialog reuses the same form for both tools and the two-field replace action.
func SearchDialog(query, replacement string, options search.Options, editing, replacing bool) *SearchForm {
	return &SearchForm{
		Query: preset(query), Replacement: preset(replacement),
		Options: options, Editing: editing, Replacing: replacing, radio: int(options.Mode),
	}
}

// Value reads both fields without exposing mutable rune slices.
func (s *SearchForm) Value() (string, string) {
	return string(s.Query.text), string(s.Replacement.text)
}

// checks returns the visible flags in Tab order, with mnemonic offsets.
func (s *SearchForm) checks() []check {
	o := &s.Options
	items := []check{{"Case sensitive", 7, &o.Sensitive}, {"Backwards", 4, &o.Backward}}
	if s.Editing {
		items = append(items, check{"In selection", 9, &o.Selection})
	}
	return append(items, check{"Whole words", 4, &o.Whole}, check{"All charsets", 4, &o.Charsets})
}

// check binds a label directly to its pending value.
type check struct {
	label string
	hot   int
	on    *bool
}

// WholeWordsKey takes precedence over copying input with Alt+W.
// The replacement field adds one stop before the radio group.
func (s *SearchForm) WholeWordsKey(e *tcell.EventKey) bool {
	if e.Modifiers()&tcell.ModAlt == 0 || !mnemonic("&Whole words", e.Rune()) {
		return false
	}
	s.focus = len(s.checks())
	if s.Replacing {
		s.focus++
	}
	s.Options.Whole = !s.Options.Whole
	return true
}

// Key moves the radio cursor separately from the selected mode until Space.
func (s *SearchForm) Key(e *tcell.EventKey) string {
	radio := 1
	if s.Replacing {
		radio++
	}
	checks := s.checks()
	first := radio + 1 + len(checks)
	count := first + 2
	if s.Editing && !s.Replacing {
		count++
	}
	if e.Key() == tcell.KeyRune && e.Rune() != ' ' && (s.focus >= radio || e.Modifiers()&tcell.ModAlt != 0) {
		for i, c := range checks {
			if mnemonic(markedKey(c.label, c.hot-4), e.Rune()) {
				s.focus = radio + i + 1
				*c.on = !*c.on
				return ""
			}
		}
		for i, key := range searchModes {
			if mnemonic(key, e.Rune()) {
				s.focus = radio
				s.radio = i
				s.Options.Mode = search.Mode(i)
				return ""
			}
		}
		switch {
		case mnemonic("&Cancel", e.Rune()):
			return "Cancel"
		case mnemonic("&OK", e.Rune()):
			s.focus = first
		case count == first+3 && mnemonic("&Find all", e.Rune()):
			s.focus = first + 1
		default:
			return ""
		}
		e = tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	}
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return "Cancel"
	case tcell.KeyEnter:
		if s.focus == count-1 {
			return "Cancel"
		}
		s.Query.remember()
		if s.Replacing {
			s.Replacement.remember()
		}
		if s.focus == first+1 {
			return "Find all"
		}
		return "OK"
	case tcell.KeyTab:
		s.focus = (s.focus + 1) % count
	case tcell.KeyBacktab:
		s.focus = (s.focus + count - 1) % count
	default:
		if s.focus < radio {
			if s.focus == 0 {
				s.Query.Edit(e)
			} else {
				s.Replacement.Edit(e)
			}
		} else if e.Rune() == ' ' {
			if s.focus == radio {
				s.Options.Mode = search.Mode(s.radio)
			} else if s.focus < first {
				flag := checks[s.focus-radio-1].on
				*flag = !*flag
			}
		} else {
			switch e.Key() {
			case tcell.KeyUp:
				if s.focus == radio && s.radio > 0 {
					s.radio--
				} else {
					s.focus--
				}
			case tcell.KeyDown:
				if s.focus == radio && s.radio < 3 {
					s.radio++
				} else {
					s.focus = (s.focus + 1) % count
				}
			case tcell.KeyLeft:
				s.focus--
			case tcell.KeyRight:
				s.focus = (s.focus + 1) % count
			}
		}
	}
	return ""
}

// Draw follows MC's two-column layout. The viewer has no text selection.
func (s *SearchForm) Draw(v View) {
	cols, rows := v.Size()
	title := "Search"
	radio, y := 1, 5
	if s.Replacing {
		title = "Replace"
		radio++
		y += 2
	}
	checks := s.checks()
	h := y + len(checks) + 4
	width := quickWidth(58, searchModes...)
	for _, c := range checks {
		width = quickWidth(width, markedKey(c.label, c.hot-4))
	}
	f := form{View: v, Dialog: &Dialog{title: title, focus: s.focus}, base: v.Style("dialog._default_"), w: width, h: h, x: (cols - width) / 2, y: max(0, (rows-h)/2-2)}
	f.clicks.targets = s.clicks.targets[:0]
	defer func() { s.clicks.targets = f.clicks.targets }()
	f.frame()
	f.text(3, 2, f.base, i18n.Text("Enter search string:"))
	// Find File shares these entries but starts with a blank content filter.
	if s.Query.list == nil && s.Query.initial && s.Query.Empty() && v.Inputs != nil {
		s.Query = preset(v.Inputs.Last("mc.shared.search"))
	}
	v.bind(&s.Query, "mc.shared.search")
	f.inputField(0, 3, &s.Query)
	if s.Replacing {
		f.text(3, 4, f.base, i18n.Text("Enter replacement string:"))
		v.bind(&s.Replacement, "replace")
		f.inputField(1, 5, &s.Replacement)
	}
	f.rule(y - 1)
	radioWidth := 0
	for _, key := range searchModes {
		name, _ := caption(key)
		radioWidth = max(radioWidth, runewidth.StringWidth(name)+4)
	}
	for i, key := range searchModes {
		name, hot := caption(key)
		if hot >= 0 {
			hot += 4
		}
		mark := "( ) "
		if int(s.Options.Mode) == i {
			mark = "(*) "
		}
		id := -1
		if s.radio == i {
			id = radio
		}
		f.paintControl(id, 3, y+i, runewidth.FillRight(mark+name, radioWidth), hot)
		item := &f.clicks.targets[len(f.clicks.targets)-1]
		item.id, item.cursor, item.choice = radio, &s.radio, i
	}
	for i, c := range checks {
		f.checkbox(radio+1+i, (f.w+1)/2, y+i, c.hot, c.label, *c.on)
	}
	f.rule(h - 4)
	first := radio + 1 + len(checks)
	if s.Editing && !s.Replacing {
		f.buttonRow(first, h-3, true, 1, "OK", "Find all", "Cancel")
	} else {
		f.buttons(first, false)
	}
}
