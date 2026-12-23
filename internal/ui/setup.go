package ui

import (
	"fmt"
	"strconv"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// Setup edits a private copy until OK. Each row is one Tab stop, including
// a radio group whose internal cursor moves independently with Up and Down.
type Setup struct {
	listArea
	clicks        clicks
	External      *PanelCommands
	extent        int
	panelForm     *panelForm
	Preview       *config.Skin
	tested        [38]bool
	Values        config.Settings
	title         string
	w, h, focus   int
	minWidth      int
	rows          []setting
	groups        []groupBox
	skins         []string
	selected, top int
}

// groupBox describes an inset frame in dialog coordinates.
type groupBox struct {
	x, y, w, h int
	label      string
}

// A nil binding represents an option whose backend is unavailable. It can
// receive focus but cannot silently change a preference that has no effect.
type setting struct {
	input            Field
	history          string
	width            int
	x, y             int
	label            string
	flag             *bool
	checked          bool
	choices          []string
	cursor, selected int
}

// NewSetup lists controls in the same order as keyboard traversal.
func NewSetup(menu string, values config.Settings) *Setup {
	s := &Setup{Values: values, title: strings.TrimSuffix(menu, "...")}
	c := &s.Values
	// Bind each checkbox beside its label. Moving a row changes only Tab order.
	column := func(x, y int, rows ...setting) {
		for i, r := range rows {
			r.x = x
			r.y = y + i
			s.rows = append(s.rows, r)
		}
	}
	// Each radio group uses one Tab stop regardless of the number of choices.
	radio := func(x, y, selected int, flag *bool, labels ...string) {
		s.rows = append(s.rows, setting{x: x, y: y, choices: labels, cursor: selected, selected: selected, flag: flag})
	}
	switch s.title {
	case "Diff Options":
		o := &c.Diff
		s.w, s.h = 56, 18
		s.groups = []groupBox{{3, 2, 50, 5, "Diff algorithm"}, {3, 7, 50, 7, "Diff extra options"}}
		radio(5, 3, o.Quality, nil, "No&rmal", "&Fastest (Assume large files)", "&Minimal (Find a smaller set of change)")
		column(5, 8, setting{label: "&Ignore case", flag: &o.IgnoreCase},
			setting{label: "Ignore tab &expansion", flag: &o.ExpandTabs},
			setting{label: "Ignore &space change", flag: &o.SpaceChange},
			setting{label: "Ignore all &whitespace", flag: &o.AllSpace},
			setting{label: "Strip &trailing carriage return", flag: &o.StripCR})
	case "General", "Save mode":
		s.editorRows()
	case "Learn keys":
		s.w, s.h, s.focus = 78, 23, 39
	case "Configuration":
		s.title = "Configure options"
		s.w, s.h = 61, 22
		s.groups = []groupBox{{3, 2, 27, 7, "File operations"}, {3, 9, 27, 4, "Esc key mode"}, {3, 13, 27, 5, "Pause after run"}, {31, 2, 27, 16, "Other options"}}
		column(5, 3,
			setting{label: "&Verbose operation", flag: &c.Verbose},
			setting{label: "Compute tota&ls", flag: &c.ComputeTotals},
			setting{label: "Classic pro&gressbar", flag: &c.Classic},
			setting{label: "Mkdi&r autoname", flag: &c.MkdirAutoname},
			setting{label: "&Preallocate space", flag: &c.Preallocate},
		)
		column(5, 10,
			setting{label: "S&ingle press", flag: &c.SingleEsc},
			setting{label: "Timeout: ", width: 14, history: "mc.esc.timeout", input: preset(strconv.Itoa(c.EscTimeout))},
		)
		radio(5, 14, c.PauseAfterRun, nil, "&Never", "On dum&b terminals", "Alwa&ys")
		column(33, 3,
			setting{label: "Use internal edi&t", flag: &c.Editor},
			setting{label: "Use internal vie&w", flag: &c.Viewer},
			setting{label: "A&sk new file name", flag: &c.AskFilename},
			setting{label: "Auto m&enus", flag: &c.AutoMenu},
			setting{label: "&Drop down menus", flag: &c.DropMenus},
			setting{label: "S&hell patterns", flag: &c.ShellPatterns},
			setting{label: "Co&mplete: show all", flag: &c.ShowCompletions},
			setting{label: "Rotating d&ash", flag: &c.RotatingDash},
			setting{label: "Cd follows lin&ks", flag: &c.FollowLinks},
			setting{label: "Sa&fe delete", flag: &c.SafeDelete},
			setting{label: "Safe overwrite", flag: &c.SafeOverwrite},
			setting{label: "A&uto save setup", flag: &c.AutoSave},
		)
	case "Layout":
		s.w, s.h = 59, 15
		s.groups = []groupBox{{3, 2, 26, 6, "Panel split"}, {3, 8, 26, 3, "Console output"}, {30, 2, 26, 9, "Other options"}}
		selected := 0
		if c.Horizontal {
			selected = 1
		}
		radio(5, 3, selected, &c.Horizontal, "&Vertical", "&Horizontal")
		column(5, 5,
			setting{label: "&Equal split", checked: *s.splitSize() == 0},
		)
		column(32, 3,
			setting{label: "&Menubar visible", flag: &c.MenuBar},
			setting{label: "Command &prompt", flag: &c.CommandPrompt},
			setting{label: "&Keybar visible", flag: &c.KeyBar},
			setting{label: "H&intbar visible", flag: &c.Hints},
			setting{label: "&XTerm window title", flag: &c.XTermTitle},
			setting{label: "&Show free space", flag: &c.FreeSpace},
		)
	case "Panel options":
		s.w, s.h = 67, 21
		s.groups = []groupBox{{3, 2, 30, 15, "Main options"}, {34, 2, 30, 6, "Navigation"}, {34, 8, 30, 4, "File highlight"}, {34, 12, 30, 5, "Quick search"}}
		column(5, 3,
			setting{label: "Show mi&ni-status", flag: &c.MiniInfo},
			setting{label: "Use SI si&ze units", flag: &c.SI},
			setting{label: "Mi&x all files", flag: &c.Mix},
			setting{label: "Show &backup files", flag: &c.ShowBackups},
			setting{label: "Show &hidden files", flag: &c.HideDotFiles},
			setting{label: "&Fast dir reload", flag: &c.FastReload},
			setting{label: "Ma&rk moves down", flag: &c.MarkMoves},
			setting{label: "Re&verse files only", flag: &c.ReverseFiles},
			setting{label: "Simple s&wap", flag: &c.SimpleSwap},
			setting{label: "A&uto save panels setup", flag: &c.AutoSavePanels},
		)
		column(36, 3,
			setting{label: "L&ynx-like motion", flag: &c.Navigate},
			setting{label: "Pa&ge scrolling", flag: &c.PageScroll},
			setting{label: "Center &scrolling", flag: &c.CenterScroll},
			setting{label: "&Mouse page scrolling", flag: &c.MousePages},
		)
		column(36, 9,
			setting{label: "File &types", flag: &c.FileTypes},
			setting{label: "&Permissions", flag: &c.PermissionMode},
		)
		radio(36, 13, c.QuickSearch, nil, "Case &insensitive", "Cas&e sensitive", "Use panel sort mo&de")
	case "Confirmation":
		s.w, s.h = 46, 12
		column(3, 2,
			setting{label: "Confirmation|&Delete", flag: &c.ConfirmDelete},
			setting{label: "Confirmation|O&verwrite", flag: &c.ConfirmOverwrite},
			setting{label: "Confirmation|&Execute", flag: &c.ConfirmExecute},
			setting{label: "Confirmation|E&xit", flag: &c.ConfirmExit},
			setting{label: "Confirmation|Di&rectory hotlist delete", flag: &c.ConfirmHotlist},
			setting{label: "Confirmation|&History cleanup", flag: &c.ConfirmHistory},
		)
	case "Appearance":
		s.w, s.h = 55, 9
		column(3, 2,
			setting{label: "Skin:"},
		)
		column(3, 4,
			setting{label: "&Shadows", flag: &c.Shadows},
		)
	case "Display bits":
		s.w, s.h = 57, 9
		column(3, 2,
			setting{label: "Input / display codepage:"},
		)
		column(3, 4,
			setting{label: "F&ull 8 bits input", checked: true},
		)
	case "Virtual FS":
		s.title = "Virtual File System Setting"
		s.w, s.h = 56, 15
		column(3, 2,
			setting{label: "Timeout for freeing VFSs (sec): ", width: 18, history: "input-timo-vfs", input: preset(strconv.Itoa(c.VFSTimeout))},
		)
		column(3, 4,
			setting{label: "FTP anonymous password: ", width: 26, history: "input-passwd", input: preset(c.FTP.AnonymousPassword)},
			setting{label: "FTP directory cache timeout (sec): ", width: 15, history: "input-timeout", input: preset(strconv.Itoa(c.FTPDirectoryTimeout))},
			setting{label: "&Always use ftp proxy:", flag: &c.FTP.AlwaysProxy},
			setting{width: 50, history: "input-ftp-proxy", input: preset(c.FTP.ProxyHost)},
		)
		column(3, 8,
			setting{label: "&Use ~/.netrc", flag: &c.FTP.UseNetrc},
			setting{label: "Use &passive mode", flag: &c.FTP.Passive},
			setting{label: "Use passive mode over pro&xy", flag: &c.FTP.PassiveProxy},
		)
	}
	s.minWidth = s.w
	s.fitColumns()
	return s
}

// fitColumns follows quick_dialog's equal groups. Relocate the second
// column once so drawing and mouse hit testing share the same coordinates.
func (s *Setup) fitColumns() {
	if len(s.groups) == 0 {
		for _, r := range s.rows {
			if r.width == 0 {
				name, _ := caption(r.label)
				s.w = max(s.w, 10+runewidth.StringWidth(name))
				for _, key := range r.choices {
					text, _ := caption(key)
					s.w = max(s.w, 10+runewidth.StringWidth(text))
				}
			}
		}
		return
	}
	old := (s.w - 7) / 2
	if s.groups[0].w != old {
		return
	}
	col := 0
	for _, r := range s.rows {
		if r.width > 0 {
			continue
		}
		for _, key := range append([]string{r.label}, r.choices...) {
			label, _ := caption(key)
			col = max(col, runewidth.StringWidth(label)+8)
		}
	}
	for _, g := range s.groups {
		col = max(col, runewidth.StringWidth(i18n.Translate(g.label))+4)
	}
	minimum := s.w
	if s.title == "Configure options" {
		minimum = 60
	}
	s.w = max(minimum, 2*col+7)
	col = (s.w - 7) / 2
	for i := range s.groups {
		g := &s.groups[i]
		if g.x > old {
			g.x += col - old
		}
		g.w = col
	}
	for i := range s.rows {
		r := &s.rows[i]
		if r.x > old {
			r.x += col - old
		}
		if r.width > 0 {
			r.width = max(1, col-4-runewidth.StringWidth(i18n.Translate(strings.TrimSpace(r.label)))-1)
		}
	}
}

// Fits prevents invisible acceptance while the terminal is too short.
func (s *Setup) Fits(v View) bool {
	w, h := v.Size()
	minimum := s.w
	if s.minWidth != 0 {
		minimum = s.minWidth
	}
	return w >= minimum && h >= s.h
}

// Key returns a terminal action or an explanation for an unavailable option.
func (s *Setup) Key(e *tcell.EventKey) string {
	if s.External != nil {
		return s.External.key(e)
	}
	if s.title == "Layout" && s.splitKey(e) {
		return ""
	}
	if s.panelForm != nil && s.editListing(e) {
		return ""
	}
	if s.title == "Learn keys" {
		return s.learnKey(e)
	}
	if s.skins != nil {
		s.skinKey(e)
		return ""
	}
	if s.title == "Appearance" && s.focus == 0 && e.Rune() == '/' {
		return "Skin path"
	}
	if s.editInput(e) {
		return ""
	}
	n := len(s.rows)
	switch e.Key() {
	case tcell.KeyF10, tcell.KeyCtrlC, tcell.KeyEsc:
		return "Cancel"
	case tcell.KeyTab, tcell.KeyDown, tcell.KeyRight, tcell.KeyBacktab, tcell.KeyUp, tcell.KeyLeft:
		delta := 1
		if e.Key() == tcell.KeyBacktab || e.Key() == tcell.KeyUp || e.Key() == tcell.KeyLeft {
			delta = -1
		}
		if s.focus < n && (e.Key() == tcell.KeyUp || e.Key() == tcell.KeyDown) {
			r := &s.rows[s.focus]
			if next := r.cursor + delta; next >= 0 && next < len(r.choices) {
				r.cursor = next
				return ""
			}
		}
		s.focus = (s.focus + delta + n + 2) % (n + 2)
		if s.inputDisabled(s.focus) {
			s.focus += delta
		}
		return ""
	case tcell.KeyEnter:
		if s.focus == n+1 {
			return "Cancel"
		}
		if s.focus >= n || !strings.HasSuffix(s.rows[s.focus].label, ":") {
			return "OK"
		}
	case tcell.KeyRune:
		if e.Rune() != ' ' {
			if mnemonic("&OK", e.Rune()) {
				return "OK"
			}
			if mnemonic("&Cancel", e.Rune()) {
				return "Cancel"
			}
			found := false
			for i, r := range s.rows {
				if mnemonic(r.label, e.Rune()) {
					s.focus = i
					found = true
					break
				}
				for j, name := range r.choices {
					if mnemonic(name, e.Rune()) {
						s.focus = i
						s.rows[i].cursor = j
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				return ""
			}
		}
	default:
		return ""
	}
	if s.focus >= n {
		return ""
	}
	r := &s.rows[s.focus]
	if r.label == "Skin:" {
		s.skins = config.SkinNames()
		s.selected, s.top = 0, 0
		for i, name := range s.skins {
			if s.Values.Skin == name {
				s.selected = i
			}
		}
		return ""
	}
	if len(r.choices) > 0 && (s.panelForm != nil || s.title == "Editor options" || s.title == "Edit Save Mode" || s.title == "Save As") {
		r.selected = r.cursor
		return ""
	}
	if len(r.choices) > 0 && s.title == "Diff Options" {
		r.selected = r.cursor
		s.Values.Diff.Quality = r.cursor
		return ""
	}
	if len(r.choices) > 0 && s.title == "Configure options" {
		r.selected = r.cursor
		s.Values.PauseAfterRun = r.cursor
		return ""
	}
	if len(r.choices) > 0 && s.title == "Panel options" {
		r.selected = r.cursor
		s.Values.QuickSearch = r.cursor
		return ""
	}
	if s.title == "Layout" && s.focus == 1 {
		size := s.splitSize()
		if *size == 0 {
			*size = s.extent / 2
		} else {
			*size = 0
		}
		r.checked = *size == 0
		return ""
	}
	if r.flag == nil {
		return "This option is not supported."
	}
	if len(r.choices) > 0 {
		r.selected = r.cursor
		*r.flag = r.selected == 1
		if s.title == "Layout" {
			s.rows[1].checked = *s.splitSize() == 0
		}
	} else {
		*r.flag = !*r.flag
	}
	return ""
}

// Draw follows the original group layout and keeps the buttons centered.
func (s *Setup) Draw(v View) {
	if s.External != nil {
		s.External.draw(v)
		return
	}
	d := &Dialog{title: s.title, focus: s.focus}
	d.clicks.targets = s.clicks.targets[:0]
	defer func() { s.clicks.targets = d.clicks.targets }()
	f := d.centered(v, s.w, s.h)
	if s.title == "Layout" || s.title == "Learn keys" {
		_, rows := v.Size()
		f.y = (rows - f.h) / 2
	}
	f.frame()
	if s.title == "Learn keys" {
		s.drawLearn(f)
		return
	}
	for _, box := range s.groups {
		if box.label == "Console output" {
			disabled := f
			disabled.base = f.Style("core.disabled")
			disabled.group(box.x, box.y, box.w, box.h, i18n.Translate(box.label))
			disabled.text(box.x+1, box.y, disabled.base, " "+i18n.Translate(box.label)+" ")
		} else {
			f.group(box.x, box.y, box.w, box.h, i18n.Translate(box.label))
		}
	}
	for i, r := range s.rows {
		if r.width > 0 {
			labelStyle := f.base
			style := f.Style("core.input")
			if r.input.initial {
				style = f.Style("core.inputunchanged")
			}
			id := i
			if s.inputDisabled(i) {
				style = f.Style("core.disabled")
				if s.title == "Configure options" {
					labelStyle = style
				}
				id = -1
			}
			label := i18n.Translate(strings.TrimRight(r.label, " "))
			f.text(r.x, r.y, labelStyle, label)
			offset := runewidth.StringWidth(label)
			if label != "" {
				offset++
			}
			v.bind(&s.rows[i].input, r.history)
			f.drawField(id, r.x+offset, r.y, min(r.width, max(1, f.w-3-r.x-offset)), style, &s.rows[i].input)
			continue
		}
		if len(r.choices) > 0 {
			width := 0
			for _, name := range r.choices {
				text, _ := caption(name)
				width = max(width, runewidth.StringWidth(text)+4)
			}
			for j, name := range r.choices {
				label, hot := caption(name)
				mark := "( ) "
				if r.selected == j {
					mark = "(*) "
				}
				id := -1
				if r.cursor == j {
					id = i
				}
				if hot >= 0 {
					hot += 4
				}
				f.paintControl(id, r.x, r.y+j, runewidth.FillRight(mark+label, width), hot)
				// Only the cursor row has the group focus color, but every row can be selected.
				item := &d.clicks.targets[len(d.clicks.targets)-1]
				item.id, item.cursor, item.choice = i, &s.rows[i].cursor, j
			}
			continue
		}
		if strings.HasSuffix(r.label, ":") && !strings.Contains(r.label, "&") {
			s.drawValue(f, i, r)
			continue
		}
		checked := r.checked
		if r.flag != nil {
			checked = *r.flag
			if r.flag == &s.Values.HideDotFiles {
				checked = !checked
			}
		}
		f.checkKey(i, r.x, r.y, r.label, checked)
	}
	switch s.title {
	case "Layout":
		s.extent, _ = v.Size()
		if s.Values.Horizontal {
			s.extent = v.bottom() + 1
			if v.MenuBar {
				s.extent--
			}
		}
		first := s.Values.Split(s.extent)
		dim := v.Style("core.disabled")
		style := dim
		if !s.rows[1].checked {
			style = f.base
		}
		f.text(5, 6, style, fmt.Sprintf("%03d[<] = [>]%03d", first, s.extent-first))
		if s.rows[1].checked {
			f.text(11, 6, f.base, " ")
			f.text(13, 6, f.base, " ")
		} else {
			f.control(len(s.rows)+2, 8, 6, "[<]", 1)
			f.control(len(s.rows)+3, 14, 6, "[>]", 1)
		}
		f.text(5, 9, dim, i18n.Text("Output lines:")+fmt.Sprintf("[+]%02d[-]", s.Values.OutputLines))
	case "Save As":
		f.text(3, 2, f.base, i18n.Translate("Enter file name:"))
		f.rule(4)
		f.text(3, 5, f.base, i18n.Translate("Change line breaks to:"))
	case "Edit Save Mode":
		f.rule(6)
	case "Display bits", "Appearance":
		f.rule(3)
	case "Virtual File System Setting":
		f.rule(3)
	}
	if s.title == "Listing format" {
		s.drawListing(f)
	}
	f.rule(f.h - 4)
	f.buttons(len(s.rows), false)
	if s.skins != nil {
		s.drawSkins(f)
	}
}

// drawValue places the current encoding or skin beside its selector.
func (s *Setup) drawValue(f form, i int, r setting) {
	f.text(r.x, r.y, f.base, i18n.Translate(r.label))
	x := 29
	label := "[ UTF-8 ]"

	if r.label == "Skin:" {
		x = 28
		label = fmt.Sprintf("[ %-20s ]", shortName(skinLabel(s.Values.Skin), 20))
	}
	style := f.base
	if s.focus == i {
		style = f.role("focus")
		f.ShowCursor(f.x+x+1, f.y+r.y)
	}
	f.text(x, r.y, style, label)
	f.clicks.targets = append(f.clicks.targets, target{left: f.x + x, right: f.x + x + len(label), row: f.y + r.y, id: i, key: tcell.KeyEnter})
}

// ApplyInputs updates numeric options only after OK. Disabled inputs retain
// their values, so toggling a checkbox does not reset the previous timeout.
func (s *Setup) ApplyInputs() {
	if s.title != "Configure options" && s.title != "Virtual File System Setting" {
		return
	}
	for i := range s.rows {
		s.rows[i].input.remember()
	}
	if s.title == "Configure options" {
		if n, err := strconv.Atoi(s.rows[6].input.Value()); err == nil && n >= 0 {
			s.Values.EscTimeout = n
		}
		return
	}
	if n, err := strconv.Atoi(s.rows[0].input.Value()); err == nil && n >= 0 {
		s.Values.VFSTimeout = n
	}
	s.Values.FTP.ProxyHost = s.rows[4].input.Value()
	s.Values.FTP.AnonymousPassword = s.rows[1].input.Value()
	if n, err := strconv.Atoi(s.rows[2].input.Value()); err == nil && n >= 0 {
		s.Values.FTPDirectoryTimeout = n
	}
}

// skinLabel uses MC's display name while keeping the file stem in settings.
func skinLabel(name string) string {
	if name == "default" {
		return "< Default >"
	}
	return name
}

// skinKey leaves the parent form intact when the list is dismissed.
func (s *Setup) skinKey(e *tcell.EventKey) {
	switch e.Key() {
	case tcell.KeyUp:
		s.selected--
	case tcell.KeyDown:
		s.selected++
	case tcell.KeyHome:
		s.selected = 0
	case tcell.KeyEnd:
		s.selected = len(s.skins) - 1
	case tcell.KeyPgDn:
		s.selected += 10
	case tcell.KeyPgUp:
		s.selected -= 10
	case tcell.KeyEnter:
		s.Values.Skin = s.skins[s.selected]
		if s.selected == 0 {
			s.Values.Skin = "default"
		}
		s.skins = nil
		return
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		s.skins = nil
		return
	}
	s.selected = max(0, min(s.selected, len(s.skins)-1))
}

// drawSkins anchors the scrolling list at the skin selector.
func (s *Setup) drawSkins(parent form) {
	_, rows := parent.Size()
	n := min(11, rows-4, len(s.skins))
	s.top = max(0, min(s.selected, max(s.top, s.selected-n+1)))
	labels := append([]string(nil), s.skins...)
	labels[0] = skinLabel(labels[0])
	list := ActionList("Skins", labels)
	list.focus = s.selected
	x, y := parent.x+27, max(0, min(rows-n-2, parent.y-2))
	list.drawList(parent.View, x, y, 24, n, s.top)
	s.listArea = list.listArea
	if len(s.skins) > n {
		if s.top > 0 {
			put(parent, x+23, y+1, parent.base, "^")
		}
		if s.top+n < len(s.skins) {
			put(parent, x+23, y+n, parent.base, "v")
		}
		put(parent, x+23, y+2+(n-3)*s.selected/(len(s.skins)-1), parent.base, "*")
	}
	parent.ShowCursor(x+24, y+n-1)
}

// splitSize keeps independent sizes for horizontal and vertical layouts.
func (s *Setup) splitSize() *int {
	if s.Values.Horizontal {
		return &s.Values.HorizontalSize
	}
	return &s.Values.VerticalSize
}

// splitKey adds the two resize buttons to the focus order only when
// equal split is disabled. Enter adjusts the size without closing Layout.
func (s *Setup) splitKey(e *tcell.EventKey) bool {
	if s.rows[1].checked {
		return false
	}
	left := len(s.rows) + 2
	switch e.Key() {
	case tcell.KeyTab, tcell.KeyRight, tcell.KeyDown:
		switch s.focus {
		case 1:
			s.focus = left
		case left:
			s.focus++
		case left + 1:
			s.focus = 2
		default:
			return false
		}
	case tcell.KeyBacktab, tcell.KeyLeft, tcell.KeyUp:
		switch s.focus {
		case 2:
			s.focus = left + 1
		case left + 1:
			s.focus--
		case left:
			s.focus = 1
		default:
			return false
		}
	default:
		if e.Rune() == '<' {
			s.focus = left
		} else if e.Rune() == '>' {
			s.focus = left + 1
		} else if s.focus < left || e.Key() != tcell.KeyEnter && e.Rune() != ' ' {
			return false
		}
		size := s.splitSize()
		*size = s.Values.Split(s.extent) + 2*(s.focus-left) - 1
		*size = s.Values.Split(s.extent)
	}
	return true
}

// KeySection follows the focused control instead of the dialog title.
func (s *Setup) KeySection() string {
	if s.skins != nil || s.External != nil && s.External.focus == 0 {
		return "listbox"
	}
	if s.focus >= 0 && s.focus < len(s.rows) && len(s.rows[s.focus].choices) > 0 {
		return "radio"
	}
	return "dialog"
}

// WarnFastReload limits the first-use warning to an accepted Panel options dialog.
func (s *Setup) WarnFastReload() bool {
	return s.title == "Panel options" && s.Values.FastReload && !s.Values.FastReloadShown
}
