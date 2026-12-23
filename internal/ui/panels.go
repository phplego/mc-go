package ui

import (
	"strconv"
	"strings"

	"mc-go/internal/i18n"
	"mc-go/internal/panel"

	"github.com/gdamore/tcell/v2"
)

// panelForm keeps edits local until the user confirms the dialog.
type panelForm struct {
	target                *panel.Panel
	order                 panel.Sorting
	sensitive, status     bool
	columns, custom, mini Field
}

// PanelSetup shares radio navigation, checkboxes and buttons with Options.
func PanelSetup(choice string, p *panel.Panel) *Setup {
	d := &panelForm{target: p, order: p.Sorting, sensitive: !p.FoldCase, status: p.UserStatus}
	s := &Setup{title: strings.TrimSuffix(choice, "..."), w: 48, h: 15, panelForm: d}
	if s.title == "Sort order" {
		s.w = 47
		i := int(p.Order)
		if i < 2 {
			i = 1 - i
		}
		s.rows = []setting{
			{x: 3, y: 2, choices: []string{"&Unsorted", "&Name", "&Version", "E&xtension", "&Size", "&Modify time", "&Access time", "C&hange time", "&Inode"}, cursor: i, selected: i},
			{x: 24, y: 2, label: "Executable &first", flag: &d.order.Executables},
			{x: 24, y: 3, label: "Cas&e sensitive", flag: &d.sensitive},
			{x: 24, y: 4, label: "&Reverse", flag: &d.order.Descending},
		}
		return s
	}
	s.h = 14
	s.rows = []setting{
		{x: 3, y: 2, choices: []string{"&Full file list", "&Brief file list:", "&Long file list", "&User defined:"}, cursor: p.Format, selected: p.Format},
		{x: 3, y: 8, label: "User &mini status", flag: &d.status},
	}
	d.columns = preset(strconv.Itoa(max(1, p.Columns)))
	d.custom = preset(p.Custom)
	d.mini = preset(p.StatusFormat)
	d.mini.initial = false
	return s
}

// ApplyPanel commits only the settings owned by this dialog.
func (s *Setup) ApplyPanel() bool {
	d := s.panelForm
	if d == nil {
		return false
	}
	i := s.rows[0].selected
	if s.title == "Sort order" {
		if i < 2 {
			i = 1 - i
		}
		d.order.Order = panel.Order(i)
		d.order.FoldCase = !d.sensitive
		d.target.ApplySort(d.order)
	} else {
		n, err := strconv.Atoi(d.columns.Value())
		if n < 1 {
			n = 2
		}
		if err != nil {
			n = d.target.Columns
		}
		d.target.Listing = panel.Listing{Format: i, Columns: max(1, min(n, 9)), Custom: d.custom.Value(), StatusFormat: d.mini.Value(), UserStatus: d.status}
		d.columns.remember()
		d.custom.remember()
		d.mini.remember()
	}
	return true
}

// editListing inserts enabled inputs into the normal Tab order.
func (s *Setup) editListing(e *tcell.EventKey) bool {
	if s.title != "Listing format" {
		return false
	}
	d := s.panelForm
	i := s.rows[0].selected
	next := e.Key() == tcell.KeyTab || e.Key() == tcell.KeyRight
	prev := e.Key() == tcell.KeyBacktab || e.Key() == tcell.KeyLeft
	if s.focus >= 4 {
		switch e.Key() {
		case tcell.KeyEsc, tcell.KeyF10, tcell.KeyEnter, tcell.KeyCtrlC:
			return false
		case tcell.KeyTab, tcell.KeyDown:
			s.focus -= 3
		case tcell.KeyBacktab, tcell.KeyUp:
			s.focus -= 4
		default:
			field := &d.custom
			if s.focus == 5 {
				field = &d.mini
			} else if i == panel.Brief {
				field = &d.columns
			}
			if e.Key() == tcell.KeyCtrlU {
				*field = Field{}
			} else {
				field.Edit(e)
			}
		}
		return true
	}
	if (i == panel.Brief || i == panel.User) && (s.focus == 0 && next || s.focus == 1 && prev) {
		s.focus = 4
		return true
	}
	if d.status && (s.focus == 1 && next || s.focus == 2 && prev) {
		s.focus = 5
		return true
	}
	return false
}

// drawListing keeps inactive formats visible when switching modes.
func (s *Setup) drawListing(f form) {
	d := s.panelForm
	i := s.rows[0].selected
	f.bind(&d.columns, "panel-brief-cols-input")
	f.bind(&d.custom, "user-fmt-input")
	f.bind(&d.mini, "mini_input")
	input := func(x, y, w, id int, value *Field, enabled bool) {
		style := f.Style("core.disabled")
		if enabled {
			style = f.Style("core.input")
			if value.initial {
				style = f.Style("core.inputunchanged")
			}
		}
		if !enabled {
			id = -1
		}
		f.drawField(id, x, y, w, style, value)
	}
	input(24, 3, 12, 4, &d.columns, i == panel.Brief)
	style := f.Style("core.disabled")
	if i == panel.Brief {
		style = f.base
	}
	f.text(37, 3, style, i18n.Translate("columns"))
	input(3, 6, 42, 4, &d.custom, i == panel.User)
	f.rule(7)
	input(3, 9, 42, 5, &d.mini, d.status)
}
