package ui

import (
	"github.com/gdamore/tcell/v2"
	"mc-go/internal/editor"
	"strconv"
)

// editorRows keeps each input next to its label and in keyboard order.
// The two columns share the same copy of the settings until OK.
func (s *Setup) editorRows() {
	o := &s.Values.Editing
	if s.title == "Save mode" {
		s.title = "Edit Save Mode"
		s.w, s.h = 46, 12
		s.rows = []setting{
			{x: 3, y: 2, choices: []string{"&Quick save", "&Safe save", "&Do backups with following extension:"}, selected: o.SaveMode, cursor: o.SaveMode},
			{x: 3, y: 5, width: 40, history: "edit-backup-ext", input: preset(o.BackupExt)},
			{x: 3, y: 7, label: "Check &POSIX new line", flag: &o.CheckNewline},
		}
		return
	}
	s.title = "Editor options"
	s.w, s.h = 77, 19
	s.groups = []groupBox{{3, 2, 35, 5, "Wrap mode"}, {3, 9, 35, 6, "Tabulation"}, {39, 2, 35, 13, "Other options"}}
	wrap := 0
	if o.AutoParagraph {
		wrap = 1
	} else if o.Typewriter {
		wrap = 2
	}
	s.rows = []setting{
		{x: 5, y: 3, choices: []string{"&None", "&Dynamic paragraphing", "Type &writer wrap"}, selected: wrap, cursor: wrap},
		{x: 5, y: 10, label: "&Fake half tabs", flag: &o.HalfTabs},
		{x: 5, y: 11, label: "&Backspace through tabs", flag: &o.ThroughTabs},
		{x: 5, y: 12, label: "Fill tabs with &spaces", flag: &o.FillTabs},
		{x: 5, y: 13, label: "Tab spacing: ", width: 18, history: "edit-tab-spacing", input: preset(strconv.Itoa(o.TabWidth()))},
		{x: 41, y: 3, label: "&Return does autoindent", flag: &o.AutoIndent},
		{x: 41, y: 4, label: "Confir&m before saving", flag: &o.ConfirmSave},
		{x: 41, y: 5, label: "Save file &position", flag: &o.SavePosition},
		{x: 41, y: 6, label: "&Visible trailing spaces", flag: &o.VisibleSpaces},
		{x: 41, y: 7, label: "Visible &tabs", flag: &o.VisibleTabs},
		{x: 41, y: 8, label: "Synta&x highlighting", flag: &s.Values.Syntax},
		{x: 41, y: 9, label: "C&ursor after inserted block", flag: &o.CursorAfter},
		{x: 41, y: 10, label: "Pers&istent selection", flag: &o.Persistent},
		{x: 41, y: 11, label: "Cursor be&yond end of line", flag: &o.BeyondEOL},
		{x: 41, y: 12, label: "&Group undo", flag: &o.GroupUndo},
		{x: 41, y: 13, label: "Word wrap line length: ", width: 8, history: "edit-word-wrap", input: preset(strconv.Itoa(o.WrapLength))},
	}
}

// inputDisabled keeps keyboard traversal and drawing in agreement for
// fields that depend on a checkbox or a save mode.
func (s *Setup) inputDisabled(i int) bool {
	if s.title == "Configure options" {
		return i == 6 && !s.Values.SingleEsc
	}
	if s.title == "Virtual File System Setting" {
		return i == 4 && !s.Values.FTP.AlwaysProxy
	}
	return s.title == "Edit Save Mode" && i == 1 && s.rows[0].selected != editor.BackupSave
}

// editInput lets arrows move within a field without changing dialog focus.
func (s *Setup) editInput(e *tcell.EventKey) bool {
	if s.focus >= len(s.rows) || s.rows[s.focus].width == 0 {
		return false
	}
	switch e.Key() {
	case tcell.KeyRune, tcell.KeyLeft, tcell.KeyRight, tcell.KeyHome, tcell.KeyEnd, tcell.KeyDelete, tcell.KeyBackspace, tcell.KeyBackspace2:
		s.rows[s.focus].input.Edit(e)
		return true
	}
	return false
}

// ApplyEditor parses numeric input once on acceptance, never on cancellation.
func (s *Setup) ApplyEditor() {
	for i := range s.rows {
		s.rows[i].input.remember()
	}
	o := &s.Values.Editing
	switch s.title {
	case "Editor options":
		o.AutoParagraph = s.rows[0].selected == 1
		o.Typewriter = s.rows[0].selected == 2
		if v := s.rows[4].input.Value(); v != "" {
			o.TabSize, _ = strconv.Atoi(v)
			if o.TabSize <= 0 || o.TabSize > 256 {
				o.TabSize = 8
			}
		}
		if v := s.rows[15].input.Value(); v != "" {
			o.WrapLength, _ = strconv.Atoi(v)
			if o.WrapLength <= 0 {
				o.WrapLength = 72
			}
		}
	case "Edit Save Mode":
		o.SaveMode = s.rows[0].selected
		o.BackupExt = s.rows[1].input.Value()
	}
}

// SaveAs uses the same field, radio group and button order as editor settings.
func SaveAs(path string, mode int) *Setup {
	return &Setup{title: "Save As", w: 64, h: 14, rows: []setting{
		{x: 3, y: 3, width: 58, history: "save-as", input: preset(path)},
		{x: 3, y: 6, choices: []string{"&Do not change", "&Unix format (LF)", "&Windows/DOS format (CR LF)", "&Macintosh format (CR)"}, cursor: mode, selected: mode},
	}}
}

// Destination returns the chosen name and line ending mode only for Save As.
func (s *Setup) Destination() (string, int, bool) {
	if s.title != "Save As" {
		return "", 0, false
	}
	s.rows[0].input.remember()
	return s.rows[0].input.Value(), s.rows[1].selected, true
}
