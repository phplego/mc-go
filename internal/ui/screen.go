// Package ui renders panels and dialogs on a cell grid.
package ui

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"mc-go/internal/config"
	"mc-go/internal/i18n"
	"mc-go/internal/panel"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// View keeps terminal-specific state out of the directory model.
type View struct {
	info             *previewState
	Dates            panel.Dates
	ConnectionStatus string
	Screens          *Dialog
	Help             *Help
	Inputs           *Inputs
	Recall           *FieldHistory
	Find             *FindFile
	Tree             *Tree
	TreePanel        *Tree
	TreeSide         int
	Work             *Work
	Preview          string
	PreviewFocus     bool
	PreviewKeys      bool
	Setup            *Setup
	Bar              *MenuBar
	Options          *Prompt
	tcell.Screen
	config.Skin
	config.Layout
	Prompt      Field
	ShellPrompt *string // nil selects the built-in prompt. Bash allows an empty PS1.
	HasCommands bool
}

// bottom reserves one terminal row for each visible bar below the panels.
func (v View) bottom() int {
	_, h := v.Size()
	for _, visible := range []bool{v.Hints, v.CommandPrompt, v.KeyBar} {
		if visible {
			h--
		}
	}
	return h - 1
}

// Bounds divides the available rectangle once for drawing and mouse input.
// The second panel receives the spare cell when the split is uneven.
func (v View) Bounds(index int) (x, top, w, bottom int) {
	w, _ = v.Size()
	if v.MenuBar {
		top = 1
	}
	bottom = v.bottom()
	if v.Horizontal {
		mid := top + v.Split(bottom-top+1)
		if index == 0 {
			bottom = mid - 1
		} else {
			top = mid
		}
	} else if index == 0 {
		w = v.Split(w)
	} else {
		x = v.Split(w)
		w -= x
	}
	return
}

// PanelBounds includes the overlap of full-width listings. The active
// panel is drawn last, so mouse hit testing must check it first.
func (v View) PanelBounds(index int, p *panel.Panel) (int, int, int, int) {
	x, y, w, b := v.Bounds(index)
	if p.Wide() {
		x = 0
		w, _ = v.Size()
	}
	return x, y, w, b
}

// Height excludes borders, the column headings and optional mini-info.
func (v View) Height(index int) int {
	_, top, _, bottom := v.Bounds(index)
	if v.MiniInfo {
		bottom -= 2
	}
	return max(1, bottom-top-2)
}

// FitsPanels keeps input and drawing in sync when a resize hides a prompt.
func (v View) FitsPanels() bool {
	w, h := v.Size()
	return (v.Tree == nil || h >= 17) && (v.Find == nil || h >= 19) && w >= 70 && h >= 10 && (!v.Horizontal || h >= 16) && (v.Setup == nil || v.Setup.Fits(v))
}

// glyph supplies the original single-line frame for skins without line overrides.
func (v View) glyph(key, fallback string) string {
	if value := v.Lines[key]; value != "" {
		return value
	}
	return fallback
}

// put advances in terminal columns. A wide character consumes two cells.
func put(s tcell.Screen, x, y int, style tcell.Style, text string) {
	previous := -1
	for _, r := range text {
		width := runewidth.RuneWidth(r)
		if r >= 0x300 && unicode.IsMark(r) {
			if previous >= 0 {
				base, comb, attr, _ := s.GetContent(previous, y)
				s.SetContent(previous, y, base, append(comb, r), attr)
			}
			continue
		}
		if width == 0 {
			continue
		}
		s.SetContent(x, y, r, nil, style)
		previous = x
		x += width
	}
}

// CommandPrefix leaves at least eight columns for input, as MC does.
// Painting and mouse placement must agree on the width of wide characters.
func (v View) CommandPrefix(width int) (string, int) {
	if v.ShellPrompt == nil {
		if os.Geteuid() == 0 {
			return "# ", 2
		}
		return "$ ", 2
	}
	text := runewidth.Truncate(*v.ShellPrompt, max(0, width-8), "")
	return text, runewidth.StringWidth(text)
}

// Draw reserves one row for the menu and two for the prompt and function keys.
// The right panel gets the spare column on odd-width terminals.
func (s View) Draw(panels *[2]panel.Panel, active int, dialog *Dialog) {
	w, h := s.Size()
	// A value receiver previews the split without committing it on Escape.
	if s.Setup != nil && s.Setup.title == "Layout" {
		s.Layout = s.Setup.Values.Layout
	}
	if s.Setup != nil && s.Setup.Preview != nil {
		s.Skin = *s.Setup.Preview
	}
	s.Clear()
	if !s.FitsPanels() || dialog != nil && !s.FitsDialog(dialog) {
		put(s, 0, 0, tcell.StyleDefault, "Enlarge the terminal to continue.")
		s.HideCursor()
		s.Present()
		return
	}
	if s.MenuBar {
		MenuBar{Horizontal: s.Horizontal}.inactive(s, w)
		// MC leaves the final menu cell untouched when printing VFS status.
		if s.ConnectionStatus != "" {
			put(s, 0, 0, s.Style("core._default_"), fmt.Sprintf("%-*s", w-1, i18n.Translate(s.ConnectionStatus)))
		}
	}
	bottom := s.bottom()
	if s.Hints {
		put(s, 0, bottom+1, tcell.StyleDefault, runewidth.Truncate(hint(), w, ""))
	}
	for _, i := range []int{1 - active, active} {
		x, top, width, b := s.PanelBounds(i, &panels[i])
		if s.TreePanel != nil && i == s.TreeSide {
			s.TreePanel.panel(s, x, top, width, b, active == i && s.Bar == nil)
			continue
		}
		if i != active && s.Preview != "" {
			s.preview(&panels[active], x, top, width, b)
			continue
		}
		s.drawPanel(&panels[i], x, top, width, b, active == i && !s.PreviewFocus && s.Bar == nil)
	}
	y := h - 1
	if s.KeyBar {
		if s.TreePanel != nil && s.TreePanel.ownsKeys {
			s.TreePanel.keys(s, w, y, true)
		} else if s.PreviewKeys {
			s.keyBar(w, y, []string{"Help", "UnWrap", "View", "Hex", "Goto", "", "Search", "Raw", "PullDn", "Quit"})
		} else {
			s.drawKeys(w, y)
		}
		y--
	}
	if s.CommandPrompt {
		prompt, left := s.CommandPrefix(w)
		put(s, 0, y, tcell.StyleDefault, prompt)
		s.Prompt.draw(s, left, y, w-left, tcell.StyleDefault, true)
		if s.HasCommands || s.TreePanel != nil && !s.TreePanel.restored {
			put(s, w-3, y, s.Style("core._default_"), s.Prompt.indicator())
		}
	} else {
		// Without a prompt MC parks the cursor on the active panel's right border.
		x, _, width, b := s.PanelBounds(active, &panels[active])
		s.ShowCursor(x+width-1, b-1)
	}
	if s.Bar != nil {
		s.Bar.Draw(s)
	}
	if s.Setup != nil {
		s.Setup.Draw(s)
	}
	if s.Find != nil {
		s.Find.draw(s, dialog != nil && dialog.title == "Error")
	}
	if s.Tree != nil {
		s.Tree.draw(s)
	}
	if s.Options != nil {
		s.Options.Draw(s)
	}
	if s.Work != nil {
		s.Work.Draw(s)
	}
	if dialog != nil {
		dialog.draw(s)
	}
	s.Present()
}

// drawPanel uses the same fixed size and date columns for every row. Only
// the name column grows. The last three rows hold the separator, status
// and disk space, even if the directory has more files than fit on screen.
func (s View) drawPanel(p *panel.Panel, x, first, w, bottom int, active bool) {
	g := s.glyph
	normal := s.Style("core._default_")
	outer := strings.Repeat(g("dhoriz", "─"), w-2)
	vert := g("dvert", "│")
	top := g("dlefttop", "┌") + g("history-prev-item-char", "<") + strings.Repeat(g("dhoriz", "─"), w-8)
	hidden := g("hiddenfiles-show-char", ".")
	if p.HideDotFiles {
		hidden = g("hiddenfiles-hide-char", ".")
	}
	top += hidden + "[" + g("history-show-list-char", "^") + "]" + g("history-next-item-char", ">") + g("drighttop", "┐")
	put(s, x, first, normal, top)
	titleStyle := normal
	if active {
		titleStyle = s.Style("core.reverse")
	}
	offset := 3
	if p.Panelized && w >= 22 {
		put(s, x+offset, first, normal, " Panelize ")
		offset += 10
	}
	put(s, x+offset, first, titleStyle, " "+shortPath(p.Title, max(1, w-offset-9))+" ")

	limit := bottom
	if s.MiniInfo {
		limit -= 2
	}
	for y := first + 1; y < limit; y++ {
		put(s, x, y, normal, vert)
		put(s, x+w-1, y, normal, vert)
	}
	s.drawListing(p, x+1, first+2, w-2, limit-first-2, active)
	if s.MiniInfo {
		put(s, x, bottom-2, normal, g("dleftmiddle", "├")+strings.Repeat(g("horiz", "─"), w-2)+g("drightmiddle", "┤"))
		if summary := p.Summary(); summary != "" {
			summary = shortName(summary, w-2)
			put(s, x+(w-runewidth.StringWidth(summary))/2, bottom-2, s.Style("core.marked"), summary)
		}
		style := normal
		if p.Searching {
			style = s.Style("core.input")
		}
		put(s, x, bottom-1, normal, vert)
		if e := p.Current(); e != nil && !p.Searching && e.Name != ".." && e.Target == "" && (p.Format != panel.Full || p.UserStatus) {
			s.drawFields(listingColumns(p, w-2, true), e, identities{}, x+1, bottom-1, w-2, style, false, false, p, "")
		} else {
			status := p.Status()
			if status == "UP--DIR" {
				status = i18n.Text(status)
			}
			put(s, x+1, bottom-1, style, runewidth.FillRight(shortName(status, w-2), w-2))
		}
		put(s, x+w-1, bottom-1, normal, vert)
	}
	put(s, x, bottom, normal, g("dleftbottom", "└")+outer+g("drightbottom", "┘"))
	if s.FreeSpace && len(p.Space) <= w-4 {
		put(s, x+w-2-len(p.Space), bottom, normal, p.Space)
	}
}

// shortName keeps the extension visible. For even widths the left side
// receives the spare column before the tilde.
func shortName(name string, width int) string {
	if runewidth.StringWidth(name) <= width {
		return name
	}
	return runewidth.Truncate(name, width/2, "") + "~" + runewidth.TruncateLeft(name, runewidth.StringWidth(name)-(width-1)/2, "")
}

// drawKeys divides each panel into five slots. Extra cells go to the last
// slots in each half so F6 always starts exactly at the right panel.
func (s View) drawKeys(w, y int) {
	s.keyBar(w, y, []string{"Help", "Menu", "View", "Edit", "Copy", "RenMov", "Mkdir", "Delete", "PullDn", "Quit"})
}

// keyWidth distributes the spare cells within each half of the bar.
func keyWidth(w, i int) int {
	half := w / 2
	if i >= 5 {
		half = w - half
	}
	width := half / 5
	if i%5 >= 5-half%5 {
		width++
	}
	return width
}

// FunctionKey maps the printed number and its label to one F-key.
func FunctionKey(w, x int) tcell.Key {
	for i := 0; i < 10; i++ {
		x -= keyWidth(w, i)
		if x < 0 {
			return tcell.KeyF1 + tcell.Key(i)
		}
	}
	return 0
}

// keyBar divides the bottom row between the active screen's ten actions.
func (s View) keyBar(w, y int, labels []string) {
	x := 0
	for i, label := range labels {
		width := keyWidth(w, i)
		put(s, x, y, s.Style("buttonbar.hotkey"), fmt.Sprintf("%2d", i+1))
		put(s, x+2, y, s.Style("buttonbar.button"), runewidth.FillRight(shortName(i18n.Text("ButtonBar|"+label), width-2), width-2))
		x += width
	}
}

// shortPath keeps the current directory at the visible end of a long path.
func shortPath(path string, width int) string {
	if extra := runewidth.StringWidth(path) - width; extra > 0 {
		return runewidth.TruncateLeft(path, extra+3, "...")
	}
	return path
}
