package ui

import (
	"fmt"

	"mc-go/internal/search"

	"github.com/gdamore/tcell/v2"
)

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
	if e.Modifiers()&tcell.ModAlt == 0 || e.Rune() != 'w' {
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
	f := form{View: v, Dialog: &Dialog{title: title, focus: s.focus}, base: v.Style("dialog._default_"), w: 58, h: h, x: (cols - 58) / 2, y: max(0, (rows-h)/2-2)}
	f.clicks.targets = s.clicks.targets[:0]
	defer func() { s.clicks.targets = f.clicks.targets }()
	f.frame()
	f.text(3, 2, f.base, "Enter search string:")
	// Find File shares these entries but starts with a blank content filter.
	if s.Query.list == nil && s.Query.initial && s.Query.Empty() && v.Inputs != nil {
		s.Query = preset(v.Inputs.Last("mc.shared.search"))
	}
	v.bind(&s.Query, "mc.shared.search")
	f.inputField(0, 3, &s.Query)
	if s.Replacing {
		f.text(3, 4, f.base, "Enter replacement string:")
		v.bind(&s.Replacement, "replace")
		f.inputField(1, 5, &s.Replacement)
	}
	f.rule(y - 1)
	for i, name := range []string{"Normal", "Regular expression", "Hexadecimal", "Wildcard search"} {
		mark := "( ) "
		if int(s.Options.Mode) == i {
			mark = "(*) "
		}
		id := -1
		if s.radio == i {
			id = radio
		}
		f.control(id, 3, y+i, fmt.Sprintf("%-22s", mark+name), []int{6, 6, 6, 7}[i])
		item := &f.clicks.targets[len(f.clicks.targets)-1]
		item.id, item.cursor, item.choice = radio, &s.radio, i
	}
	for i, c := range checks {
		f.checkbox(radio+1+i, 29, y+i, c.hot, c.label, *c.on)
	}
	f.rule(h - 4)
	first := radio + 1 + len(checks)
	if s.Editing && !s.Replacing {
		f.control(first, 13, h-3, "[< OK >]", 3)
		f.control(first+1, 22, h-3, "[ Find all ]", 2)
		f.control(first+2, 35, h-3, "[ Cancel ]", 2)
	} else {
		f.buttons(first, false)
	}
}
