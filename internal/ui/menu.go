package ui

import (
	"strings"
	"unicode/utf8"

	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// MenuBar keeps keyboard focus separate from the active directory panel.
type MenuBar struct {
	NoSpell    bool
	pressed    bool
	Horizontal bool
	Editor     bool
	Column     int
	rows       [7]int
	Open       bool
}

// An ampersand marks the mnemonic, a tab separates the shortcut and an
// empty row draws a separator. Both panel menus share the same entries.
// headings follows the split so both menu labels and shortcuts change together.
func (m *MenuBar) headings() []string {
	if m.Editor {
		return []string{"&File", "&Edit", "&Search", "&Command", "For&mat", "&Window", "&Options"}
	}
	if m.Horizontal {
		return []string{"&Above", "&File", "&Command", "&Options", "&Below"}
	}
	return []string{"&Left", "&File", "&Command", "&Options", "&Right"}
}

var panelMenu = []string{
	"File listin&g", "&Quick view\tC-x q", "&Info\tC-x i", "&Tree", "",
	"&Listing format...", "&Sort order...", "&Filter...", "&Encoding...\tM-e", "",
	"FT&P link...", "S&hell link...", "SFTP li&nk...", "Paneli&ze", "", "&Rescan\tC-r",
}
var menus = [][]string{
	panelMenu,
	{"&View\tF3", "Vie&w file...", "&Filtered view\tM-!", "&Edit\tF4", "&Copy\tF5",
		"C&hmod\tC-x c", "&Link\tC-x l", "&Symlink\tC-x s", "Relative symlin&k\tC-x v",
		"Edit s&ymlink\tC-x C-s", "Ch&own\tC-x o", "&Advanced chown", "Cha&ttr\tC-x e",
		"&Rename/Move\tF6", "&Mkdir\tF7", "&Delete\tF8", "&Quick cd\tM-c", "",
		"Select &group\t+", "U&nselect group\t-", "&Invert selection\t*", "", "E&xit\tF10"},
	{"&User menu\tF2", "&Directory tree", "&Find file\tM-?", "S&wap panels\tC-u", "Switch &panels on/off\tC-o",
		"&Compare directories\tC-x d", "C&ompare files\tC-x C-d", "E&xternal panelize\tC-x !", "Show directory s&izes\tC-Space", "",
		"Command &history\tM-h", "Viewed/edited files hi&story\tM-E", "Di&rectory hotlist\tC-\\", "&Active VFS list\tC-x a",
		"&Background jobs\tC-x j", "Screen lis&t\tM-\x60", "", "&Undelete files (ext2fs only)", "", "Edit &extension file", "Edit &menu file", "Edit hi&ghlighting group file"},
	{"&Configuration...", "&Layout...", "&Panel options...", "C&onfirmation...", "&Appearance...", "&Display bits...", "Learn &keys...", "&Virtual FS...", "", "&Save setup"},
	panelMenu,
}

// menuLabel translates only the caption. Shortcut names and the original
// command returned by Key are independent of the displayed language.
func menuLabel(item string) (string, int, string) {
	label, key, _ := strings.Cut(item, "\t")
	name, hot, _ := menuItem(i18n.Text(label))
	return name, hot, key
}

// menuItem returns a byte offset so callers can slice around the mnemonic.
func menuItem(item string) (string, int, string) {
	name, key, _ := strings.Cut(item, "\t")
	return strings.Replace(name, "&", "", 1), strings.IndexByte(name, '&'), key
}

// Editor menus share the panel menu's keyboard handling and rendering.
// The order follows the menu bar from left to right.
var editorMenus = [][]string{
	{"&Open file...", "&New\tC-n", "&Close", "&History...\tM-E", "", "&Save\tF2", "Save &as...\tF12", "", "&Insert file...\tF15", "Cop&y to file...\tC-f", "", "&User menu...\tF11", "", "A&bout...", "", "&Quit\tF10"},
	{"&Undo\tC-u", "&Redo\tM-r", "", "&Toggle ins/overw\tIns", "", "To&ggle mark\tF3", "&Mark columns\tF13", "Mark &all", "Unmar&k", "", "Cop&y\tF5", "Mo&ve\tF6", "&Delete\tF8", "", "Co&py to clipfile\tC-Ins", "&Cut to clipfile\tS-Del", "Pa&ste from clipfile\tS-Ins", "", "&Beginning\tC-Home", "&End\tC-End"},
	{"&Search...\tF7", "Search &again\tF17", "&Replace...\tF4", "", "&Toggle bookmark\tM-k", "&Next bookmark\tM-j", "&Prev bookmark\tM-i", "&Flush bookmarks\tM-o"},
	{"&Go to line...\tM-l", "&Toggle line state\tM-n", "Go to matching &bracket\tM-b", "Toggle s&yntax highlighting\tC-s", "", "&Find declaration\tM-Enter", "Back from &declaration\tM--", "For&ward to declaration\tM-+", "", "Encod&ing...\tM-e", "", "&Refresh screen\tC-l", "", "&Start/Stop record macro\tC-r", "Delete macr&o...", "Record/Repeat &actions", "", "S&pell check", "C&heck word\tC-p", "Change spelling &language...", "", "&Mail..."},
	{"Insert &literal...\tC-q", "Insert &date/time", "", "&Format paragraph\tM-p", "&Sort...\tM-t", "&Paste output of...\tM-u", "&External formatter"},
	{"&Move", "&Resize", "&Toggle fullscreen", "", "&Next", "&Previous", "&List..."},
	{"&General...", "Save &mode...", "Learn &keys...", "Syntax &highlighting...", "", "S&yntax file", "&Menu file", "", "&Save setup"},
}

// A disabled spelling group leaves the separator before Mail intact.
// Build this layout once rather than copying menus on every keypress.
var editorWithoutSpelling = func() [][]string {
	result := append([][]string(nil), editorMenus...)
	commands := result[3]
	first := len(commands) - 5 // Three spelling actions, a separator and Mail.
	result[3] = append(commands[:first:first], commands[len(commands)-1])
	return result
}()

// entries selects the command table for the foreground application.
func (m *MenuBar) entries() [][]string {
	if m.Editor {
		if m.NoSpell {
			return editorWithoutSpelling
		}
		return editorMenus
	}
	return menus
}

// Key skips separators in both directions and wraps within each menu.
func (m *MenuBar) Key(e *tcell.EventKey) string {
	items := m.entries()[m.Column]
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF9, tcell.KeyF10:
		return "Cancel"
	case tcell.KeyRight, tcell.KeyLeft:
		delta := 1
		if e.Key() == tcell.KeyLeft {
			delta = -1
		}
		m.Column = (m.Column + delta + len(m.entries())) % len(m.entries())

	case tcell.KeyDown, tcell.KeyUp:
		if !m.Open {
			m.Open = true
			break
		}
		delta := 1
		if e.Key() == tcell.KeyUp {
			delta = -1
		}
		for {
			m.rows[m.Column] = (m.rows[m.Column] + delta + len(items)) % len(items)
			if items[m.rows[m.Column]] != "" {
				break
			}
		}
	case tcell.KeyEnter:
		if m.Open {
			name, _, _ := menuItem(items[m.rows[m.Column]])
			return name
		}
		m.Open = true
	case tcell.KeyRune:
		if !m.Open {
			items = m.headings()
		}
		for i, item := range items {
			name, hot, _ := menuLabel(item)
			if hot < 0 {
				continue
			}
			r, _ := utf8.DecodeRuneInString(name[hot:])
			// MC compares menu mnemonics with g_ascii_tolower, even in UTF-8 locales.
			if r < utf8.RuneSelf && e.Rune() < utf8.RuneSelf && strings.EqualFold(string(r), string(e.Rune())) {
				if m.Open {
					m.rows[m.Column] = i
					command, _, _ := menuItem(item)
					return command
				}
				m.Column, m.Open = i, true
				break
			}
		}
	}
	return ""
}

// positions gives the first label cell of each heading. Sharing these
// coordinates keeps hit testing aligned with horizontal and editor menus.
func (m *MenuBar) positions(width int) []int {
	labels := m.headings()
	starts := make([]int, len(labels))
	spare := width - 2
	for i, item := range labels {
		name, _, _ := menuLabel(item)
		starts[i] = runewidth.StringWidth(name) + 2
		spare -= starts[i]
	}
	// Reserve one cell on either side of each label. MC shrinks only
	// the gaps between labels when translations need more space.
	gap := min(3, max(1, spare/(len(labels)-1)))
	x := 2
	for i, n := range starts {
		starts[i] = x
		x += n + gap
	}
	return starts
}

// inactive draws the same headings without mnemonic highlighting.
func (m MenuBar) inactive(v View, width int) {
	style := v.Style("menu.menuinactive")
	put(v, 0, 0, style, strings.Repeat(" ", width))
	starts := m.positions(width)
	for i, item := range m.headings() {
		name, _, _ := menuLabel(item)
		put(v, starts[i], 0, style, name)
	}
}

// bounds sizes the two columns independently, leaving room for the frame.
func (m *MenuBar) bounds(w int) (int, int, int) {
	text, keys := 0, 0
	for _, item := range m.entries()[m.Column] {
		name, _, key := menuLabel(item)
		text = max(text, runewidth.StringWidth(name))
		keys = max(keys, len(key))
	}
	width := text + 5
	if keys > 0 {
		width += keys
	}
	return max(0, min(m.positions(w)[m.Column]-2, w-width)), width, text + 3
}

// Pointer highlights a row on press and accepts it only on release.
// The caller dispatches Enter or Escape through the normal menu actions.
func (m *MenuBar) Pointer(x, y, width int, down bool) tcell.Key {
	if !down {
		defer func() { m.pressed = false }()
	}
	if y == 0 {
		if down {
			m.pressed = false
			m.Column = 0
			for i, start := range m.positions(width) {
				if x >= start-1 {
					m.Column = i
				}
			}
			m.Open = true
		}
		return 0
	}
	left, w, _ := m.bounds(width)
	items := m.entries()[m.Column]
	row := y - 2
	if !m.Open || x < left || x >= left+w || row < -1 || row > len(items) {
		if down {
			return tcell.KeyEsc
		}
		return 0
	}
	if row >= 0 && row < len(items) && items[row] != "" {
		if down {
			m.rows[m.Column] = row
			m.pressed = true
		} else if m.pressed && m.rows[m.Column] == row {
			return tcell.KeyEnter
		}
	}
	return 0
}

// Draw aligns key names in a separate column and clips the menu at the terminal edge.
func (m *MenuBar) Draw(v View) {
	w, h := v.Size()
	normal := v.Style("menu._default_")
	put(v, 0, 0, normal, strings.Repeat(" ", w))
	positions := m.positions(w)
	for i, item := range m.headings() {
		name, _, _ := menuLabel(item)
		m.label(v, positions[i]-1, 0, runewidth.StringWidth(name)+2, 0, item, i == m.Column)
	}
	if !m.Open {
		return
	}
	items := m.entries()[m.Column]
	x, width, shortcut := m.bounds(w)
	v.shadow(x, 1, width, min(h-1, len(items)+2))
	// Drop-down menus use the skin's dialog border.
	g := func(key, fallback string) string { return v.glyph("d"+key, fallback) }
	rule := strings.Repeat(g("horiz", "─"), width-2)
	put(v, x, 1, normal, g("lefttop", "┌")+rule+g("righttop", "┐"))
	for i, item := range items {
		y := i + 2
		if y >= h {
			return
		}
		if item == "" {
			put(v, x, y, normal, g("leftmiddle", "├")+strings.Repeat(v.glyph("horiz", "─"), width-2)+g("rightmiddle", "┤"))
			continue
		}
		put(v, x, y, normal, g("vert", "│"))
		m.label(v, x+1, y, width-2, shortcut, item, i == m.rows[m.Column])
		put(v, x+width-1, y, normal, g("vert", "│"))
	}
	if len(items)+2 < h {
		put(v, x, len(items)+2, normal, g("leftbottom", "└")+rule+g("rightbottom", "┘"))
	}
}

// label highlights exactly the letter accepted by Key.
func (m *MenuBar) label(v View, x, y, width, column int, item string, selected bool) {
	base, hot := "menu._default_", "menu.menuhot"
	if selected {
		base, hot = "menu.menusel", "menu.menuhotsel"
	}
	name, i, key := menuLabel(item)
	put(v, x, y, v.Style(base), runewidth.FillRight(" "+name, width))
	if i >= 0 && i < len(name) {
		_, n := utf8.DecodeRuneInString(name[i:])
		put(v, x+1+runewidth.StringWidth(name[:i]), y, v.Style(hot), name[i:i+n])
	}
	if key != "" {
		put(v, x+column, y, v.Style(base), key)
	}
}
