package ui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"mc-go/internal/editor"
	"mc-go/internal/i18n"
	"mc-go/internal/panel"
	"mc-go/internal/vfs"
	"mc-go/internal/viewer"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// textRow clips by display cells while tracking byte offsets for highlighting.
func (v View) textRow(y, left, width int, text string, offset, start, end int, normal, marked tcell.Style) {
	v.textAt(0, y, left, width, text, offset, start, end, normal, marked, nil, editor.Options{})
}

// textAt positions a viewer row inside a pane without changing tab stops.
func (v View) textAt(origin, y, left, width int, text string, offset, start, end int, normal, marked tcell.Style, syntaxAt func(int) tcell.Style, opts editor.Options) {
	x := -left
	// The margin starts at a document column, independent of the gutter.
	// Paint the empty tail first, then apply the same style to text there.
	margin := width
	var beyond tcell.Style
	if opts.RightMargin {
		margin = min(width, max(0, opts.WrapLength-left))
		beyond = v.Style("editor.editrightmargin")
		put(v, origin+margin, y, beyond, strings.Repeat(" ", width-margin))
	}
	trailing := len(text)
	if opts.VisibleSpaces {
		trailing = len(strings.TrimRight(text, " \t"))
	}
	for i, r := range text {
		if x >= width {
			break
		}
		style := normal
		if start <= offset+i && offset+i < end {
			style = marked
		} else if syntaxAt != nil {
			style = syntaxAt(offset + i)
		}
		// Control bytes occupy two cells but retain one byte offset for
		// selection and cursor movement. Tabs have their own display below.
		if r < 32 && r != '\t' && r != '\n' {
			for _, ch := range [...]rune{'^', r + '@'} {
				if x >= 0 && x < width {
					v.SetContent(origin+x, y, ch, nil, v.Style("editor.editnonprintable"))
				}
				x++
			}
			continue
		}
		if r == '\t' {
			stop := x + opts.TabWidth() - (x+left)%opts.TabWidth()
			first := x
			for ; x < stop; x++ {
				if x >= 0 && x < width {
					ch := ' '
					if opts.VisibleTabs {
						ch = '-'
						if x == first {
							ch = '<'
						} else if x == stop-1 {
							ch = '>'
						}
						if style == normal {
							style = v.Style("editor.editwhitespace")
						}
					}
					if x >= margin {
						style = beyond
					}
					v.SetContent(origin+x, y, ch, nil, style)
				}
			}
			continue
		}
		if i >= trailing && r == ' ' {
			r = '.'
			if style == normal {
				style = v.Style("editor.editwhitespace")
			}
		}
		n := runewidth.RuneWidth(r)
		if n == 0 {
			continue
		}
		if x >= 0 && x+n <= width {
			if x >= margin {
				style = beyond
			}
			v.SetContent(origin+x, y, r, nil, style)
		}
		x += n
	}
}

// status fills the entire row, including the gap after short paths.
func (v View) status(text string, w int) {
	put(v, 0, 0, v.Style("statusbar._default_"), runewidth.FillRight(runewidth.Truncate(text, w, ""), w))
}

// ViewFile displays the end offset of the visible page, as in MC.
func (v View) ViewFile(doc *viewer.Viewer, start, end int, first bool) {
	w, h := v.Size()
	normal := v.Style("viewer._default_")
	v.Fill(' ', normal)
	doc.Layout(w, h-2)
	last, total := doc.Offset(doc.Top+h-2), doc.Size()
	percent := 100
	if total != 0 {
		percent = last * 100 / total
	}
	name := shortName(doc.Path, w-34)
	size := panel.FileSize(total, 5, doc.SI)
	status := fmt.Sprintf("  %9d/%s", last, size)
	status = fmt.Sprintf("%-30s%3d%%", status, percent)
	if doc.Hex {
		// MC puts the current hex offset after the filename and the percentage
		// at the right edge; the cursor, rather than the visible page end,
		// determines both values in hex mode.
		cursorPercent := 100
		if total > 1 {
			cursorPercent = doc.Cursor * 100 / (total - 1)
		}
		middle := max(0, w-(w-34)-2-10-4)
		status = fmt.Sprintf("  0x%08x%*s%3d%%", doc.Cursor, middle, "", cursorPercent)
	}
	v.status(runewidth.FillRight(name, w-34)+status, w)
	for y := 1; y < h-1; y++ {
		i := doc.Top + y - 1
		rowStart, rowEnd := start, end
		if doc.Hex && doc.Edit {
			rowStart, rowEnd = doc.Cursor, doc.Cursor+1
		}
		// A blank line inside the file still has a byte offset before EOF.
		if !doc.Hex && doc.EOFMarker != "" && doc.Offset(i) >= total {
			put(v, 0, y, normal, runewidth.Truncate(doc.EOFMarker, w, ""))
			continue
		}
		row := doc.Row(i)
		v.textRow(y, doc.Left, w, row, doc.Offset(i), rowStart, rowEnd, normal, v.Style("viewer.viewselected"))
		if doc.Hex && len(row) >= 9 {
			// Hex columns are terminal cells. A vertical group separator
			// occupies one cell but several UTF-8 bytes.
			cells := []rune(row)
			// MC draws the byte offset with the viewer's bold role.
			style := v.Style("viewer.viewbold")
			for x, r := range row[:9] {
				col := x - doc.Left
				if col >= 0 && col < w {
					v.SetContent(col, y, r, nil, style)
				}
			}
			for byteIndex := 0; byteIndex < doc.BytesPerLine(); byteIndex++ {
				offset := doc.Offset(i) + byteIndex
				if offset >= doc.Size() {
					break
				}
				changed, current := doc.Changed(offset), doc.Cursor == offset
				if !changed && !current {
					continue
				}
				hexStyle := v.Style("viewer.viewunderline")
				if current && doc.TextNavigation {
					hexStyle = v.Style("viewer.viewselected")
				}
				for _, col := range []int{doc.HexByteColumn(byteIndex), doc.HexByteColumn(byteIndex) + 1} {
					col -= doc.Left
					if col >= 0 && col < w {
						v.SetContent(col, y, cells[col+doc.Left], nil, hexStyle)
					}
				}
				col := doc.HexTextStart() + byteIndex - doc.Left
				if col >= 0 && col < w {
					style := hexStyle
					if current {
						style = v.Style("viewer.viewselected")
					}
					v.SetContent(col, y, cells[doc.HexTextStart()+byteIndex], nil, style)
				}
			}
		}
	}
	wrap, mode := "Wrap", "Hex"
	if doc.Wrap {
		wrap = "UnWrap"
	}
	if doc.Hex {
		mode = "Ascii"
	}
	parse, format := "Raw", "Format"
	if doc.Raw {
		parse = "Parse"
	}
	if doc.Format {
		format = "Unform"
	}
	keys := []string{"Help", wrap, "Quit", mode, "Goto", "", "Search", parse, format, "Quit"}
	if doc.Hex {
		if doc.Edit {
			keys[1], keys[5], keys[6] = "View", "Save", "HxSrch"
		} else if doc.CommandOutput {
			keys[1], keys[5], keys[6] = "", "Save", "HxSrch"
		} else if doc.Editable {
			keys[1], keys[5], keys[6] = "Edit", "Save", "HxSrch"
			// MC hides the label at EOF but still accepts F2.
			if total == 0 {
				keys[1] = ""
			}
		}
	}
	v.keyBar(w, h-1, keys)
	if doc.Hex {
		// Without a first byte MC leaves the cursor at the row origin.
		if total == 0 {
			v.ShowCursor(0, 1)
			return
		}
		row := doc.Cursor/doc.BytesPerLine() - doc.Top + 1
		col := doc.HexByteColumn(doc.Cursor%doc.BytesPerLine()) - doc.Left
		if doc.Edit && doc.LowNibble && !doc.TextNavigation {
			col++
		}
		if doc.TextNavigation {
			col = doc.HexTextStart() + doc.Cursor%doc.BytesPerLine() - doc.Left
		}
		v.ShowCursor(max(0, min(w-1, col)), max(1, min(h-2, row)))
	} else if first {
		v.ShowCursor(w-1, h-1)
	} else {
		v.ShowCursor(w-1, 0)
	}
}

// EditorBackground sits behind all frames. A maximized document underneath
// a smaller one supplies its own status line in place of this menu.
func (v View) EditorBackground() {
	v.Fill(' ', v.Style("editor._default_"))
	cols, _ := v.Size()
	MenuBar{Editor: true}.inactive(v, cols)
}

// EditFile keeps the insertion point visible and reports both character and
// byte coordinates. Tabs and wide characters occupy multiple terminal cells.
func (v View) EditFile(b *editor.Buffer, start, end int, hits [][2]int, first, recording bool, win *EditorWindow, active bool, spell *Spelling) {
	w, h := v.Size()
	normal := v.Style("editor._default_")
	cols, rows := w, h
	x, y0 := 0, 0
	if win.Framed {
		x, y0 = win.box.Min.X+1, win.box.Min.Y
		w, h = win.box.Dx()-2, win.box.Dy()
	} else {
		v.Fill(' ', normal)
	}
	row, col, gutter := editorPosition(b, w, h)
	// mcedit leaves one line below the current spelling match.
	if spell != nil && row-b.Top == h-3 {
		b.Top++
	}
	flags := []byte("----")
	if b.Modified() {
		flags[1] = 'M'
	}
	if recording {
		flags[2] = 'R'
	}
	if b.Overwrite {
		flags[3] = 'O'
	}
	highlight := v.Style("editor.editbold")
	var rect editor.Rectangle
	if b.Anchor >= 0 && start == end && len(hits) == 0 {
		highlight = v.Style("editor.editmarked")
		flags[0] = 'B'
		if b.Column {
			flags[0] = 'C'
			rect = b.Rectangle()
		}
		start, end = b.Block()
	}
	ch := "<EOF>     "
	if b.Pos < len(b.Text) {
		r, _ := utf8.DecodeRuneInString(b.Text[b.Pos:])
		ch = fmt.Sprintf("%04d 0x%03X", r, r)
	}
	lines := strings.Count(b.Text, "\n") + 1
	var info string
	if b.SimpleStatus {
		info = fmt.Sprintf("   %s %3d %5d/%d %6d/%d %s", flags, col, row+1, lines, b.Pos, len(b.Text), ch)
	} else {
		info = fmt.Sprintf("   [%s]%3d L:[%3d+%2d%4d/%3d] *(%-4d/%4db) %s ", flags, col, b.Top+1, row-b.Top, row+1, lines, b.Pos, len(b.Text), ch)
	}
	// mcedit refreshes the word highlight before the status line. Keep
	// the previous status until the user answers this question.
	if spell != nil {
		if spell.status == "" {
			spell.status = win.lastStatus
		}
		win.lastStatus, info = info, spell.status
	} else {
		win.lastStatus = info
	}
	buttons := "[" + v.glyph("window-state-char", "*") + "][" + v.glyph("window-close-char", "X") + "]"
	width := max(1, w-len(info)-runewidth.StringWidth(buttons))
	// MC omits the server from the status bar but identifies it in prompts.
	name := b.Path
	if vfs.ServerPath(name) {
		_, hostPath, _ := strings.Cut(name, "://")
		_, name, _ = strings.Cut(hostPath, "/")
	} else if i := strings.LastIndex(name, "://"); i >= 0 {
		// Nested archives add one separator for every enclosing filesystem.
		name = name[i+len("://"):]
	}
	if !b.FullFilename && name != "" {
		name = filepath.Base(name)
	}
	if win.Framed {
		win.frame(v, b, name, string(flags), buttons, row, col, active)
	} else {
		name = shortName(name, width)
		// MC reserves a minimum field for short names, including ExtFS members.
		name = runewidth.FillRight(name, max(runewidth.StringWidth(name), min(16, width)))
		v.status(runewidth.FillRight(name+info, w-runewidth.StringWidth(buttons))+buttons, w)
		// MC overlays the percentage just before the window buttons, even
		// if a long path has pushed the character code into those cells.
		if b.SimpleStatus && w > 30 {
			percent := 100 * b.Pos / max(1, len(b.Text))
			put(v, w-12, 0, v.Style("statusbar._default_"), fmt.Sprintf(" %3d%%", percent))
		}
	}
	// Resolve each color once per frame. Selection and bookmark backgrounds
	// take precedence over syntax, just as they do in mcedit.
	var syntaxAt func(int) tcell.Style
	// MC searches for the matching bracket after the first editor command.
	pair := -1
	if !first {
		pair = b.Bracket(10000)
	}
	if b.Syntax != nil || pair >= 0 {
		palette := map[[3]string]tcell.Style{{}: normal}
		syntaxAt = func(pos int) tcell.Style {
			if pos == pair {
				return v.Style("editor.editbold")
			}
			if b.Syntax == nil {
				return normal
			}
			c := b.Syntax.At(b.Text, pos)
			if style, ok := palette[c]; ok {
				return style
			}
			style := v.SyntaxStyle(c)
			palette[c] = style
			return style
		}
	}
	offset := 0
	for i := 0; i < b.Top; i++ {
		offset += strings.IndexByte(b.Text[offset:], '\n') + 1
	}
	for y := 1; y < h-1; y++ {
		// Below EOF only the gutter and margin continue, without line numbers.
		if offset > len(b.Text) {
			if b.LineNumbers {
				put(v, x, y+y0, v.Style("editor.editlinestate"), "        ")
			}
			if b.RightMargin {
				v.textAt(x+gutter, y+y0, b.Left, w-gutter, "", 0, 0, 0, normal, highlight, nil, b.Options)
			}
			continue
		}
		text, _, _ := strings.Cut(b.Text[offset:], "\n")
		// Find all marks complete lines, including the space beyond the text.
		style := normal
		lineNumber := b.Top + y
		mark := " "
		if b.Bookmarks[lineNumber-1] {
			style = v.Style("editor.bookmark")
			mark = "*"
		}
		if b.LineNumbers {
			put(v, x, y+y0, v.Style("editor.editlinestate"), fmt.Sprintf("%s%6d ", mark, lineNumber))
		}
		i := sort.Search(len(hits), func(i int) bool { return hits[i][1] > offset })
		if i < len(hits) && hits[i][0] <= offset+len(text) {
			style = v.Style("editor.bookmarkfound")
		}
		paint := syntaxAt
		if style != normal {
			paint = nil
			put(v, x+gutter, y+y0, style, strings.Repeat(" ", w-gutter))
		}
		if flags[0] == 'C' {
			start, end = rect.Span(b.Options, offset, text)
		}
		v.textAt(x+gutter, y+y0, b.Left, w-gutter, text, offset, start, end, style, highlight, paint, b.Options)
		offset += len(text) + 1
	}
	v.keyBar(cols, rows-1, []string{"Help", "Save", "Mark", "Replac", "Copy", "Move", "Search", "Delete", "PullDn", "Quit"})
	v.ShowCursor(x+gutter+col-b.Left, y0+row-b.Top+1)
}

// Prompt is shared by the file viewer and the editor. Focus follows Tab order.
type Prompt struct {
	Behind           *Dialog // Keep the submitted form visible beneath a question.
	clicks           clicks
	processed, total int
	Title, Message   string
	Secret           bool
	Buttons          []string
	Hotkeys          string // Optional ASCII mnemonic for each button, in order.
	Focus            int
	Input            Field
	Options          []string
	Checked          []bool
}

// Ask creates a text input with optional checkboxes and two action buttons.
func Ask(title, message, value string, options ...string) *Prompt {
	return &Prompt{Title: title, Message: message, Input: preset(value), Options: options, Checked: make([]bool, len(options))}
}

// Value returns the entered text without exposing the field's rune storage.
func (p *Prompt) Value() string { return string(p.Input.text) }

// Key returns an action label, or an empty string while the form stays open.
func (p *Prompt) Key(e *tcell.EventKey) string {
	if p.recursiveDelete() {
		switch e.Key() {
		case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
			p.Focus = 4
			return "Abort"
		case tcell.KeyRune:
			for i, key := range p.Buttons {
				if !mnemonic(buttonKey(key), e.Rune()) {
					continue
				}
				p.Focus = i
				return p.Buttons[i]
			}
		}
	}
	// Only explicit shortcuts may confirm a question without Enter.
	if p.Hotkeys != "" && e.Key() == tcell.KeyRune {
		for i, button := range p.Buttons {
			if i >= len(p.Hotkeys) {
				break
			}
			key := markedKey(button, strings.IndexByte(strings.ToLower(button), p.Hotkeys[i]))
			if !mnemonic(key, e.Rune()) {
				continue
			}
			p.Focus = i
			return p.Buttons[i]
		}
	}
	if p.Title == "About" && (mnemonic("&OK", e.Rune()) || e.Rune() == ' ') {
		return "OK"
	}
	count := len(p.Buttons)
	input := count == 0
	if input {
		count = 3 + len(p.Options)

	}
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return "Cancel"
	case tcell.KeyEnter:
		if !input {
			return p.Buttons[p.Focus]
		}
		if p.Focus == count-1 {
			return "Cancel"
		}
		p.Input.remember()
		return "OK"
	case tcell.KeyTab, tcell.KeyDown:
		p.Focus = (p.Focus + 1) % count
	case tcell.KeyBacktab, tcell.KeyUp:
		p.Focus = (p.Focus + count - 1) % count
	default:
		if p.Title == "Confirm replace" && e.Key() == tcell.KeyRune {
			for i, btn := range p.Buttons {
				if !mnemonic(buttonKey(btn), e.Rune()) {
					continue
				}
				return p.Buttons[i]
			}
		}
		if input && p.Focus == 0 {
			p.Input.Edit(e)
		} else if e.Key() == tcell.KeyLeft {
			p.Focus = (p.Focus + count - 1) % count
		} else if e.Key() == tcell.KeyRight {
			p.Focus = (p.Focus + 1) % count
		} else if e.Rune() == ' ' && p.Focus > 0 && p.Focus <= len(p.Options) {
			p.Checked[p.Focus-1] = !p.Checked[p.Focus-1]
		}
	}
	return ""
}

// Draw overlays a confirmation or editable prompt on the active document.
func (p *Prompt) Draw(v View) {
	if p.Behind != nil {
		p.Behind.draw(v)
	}
	w, h := v.Size()
	d := &Dialog{title: p.Title, focus: p.Focus}
	d.clicks.targets = p.clicks.targets[:0]
	defer func() { p.clicks.targets = d.clicks.targets }()
	f := form{View: v, Dialog: d, base: v.Style("dialog._default_")}
	message := i18n.Translate(p.Message)
	if p.Message == "search string not found" {
		if text := i18n.Translate("Search string not found"); text != "Search string not found" {
			message = text
		}
	}
	lines := strings.Split(message, "\n")
	if p.recursiveDelete() {
		p.drawRecursiveDelete(v, d)
		return
	}
	if p.Title == "Save macro" || p.Title == "Delete macro" {
		// The raw key field takes two cells. Cancel has no mnemonic:
		// every printable character is a possible binding.
		f.w, f.h = max(runewidth.StringWidth(message)+9, runewidth.StringWidth(i18n.Translate("Cancel"))+10), 7
		f.x, f.y = (w-f.w)/2, (h-f.h)/2-2
		f.frame()
		f.text(3, 2, f.base, message)
		f.text(f.w-5, 2, f.Style("core.inputunchanged"), "  ")
		f.rule(3)
		cancel := "[ " + i18n.Translate("Cancel") + " ]"
		width := runewidth.StringWidth(cancel)
		x := (f.w - width) / 2
		f.text(x, 4, f.role("focus"), cancel)
		f.clicks.targets = append(f.clicks.targets, target{left: f.x + x, right: f.x + x + width, row: f.y + 4, id: 0, key: tcell.KeyEsc})
		v.ShowCursor(f.x+x+1, f.y+4)
		return
	}
	if p.Title == "About" {
		// Match MCEdit's centered version, description and attribution rows.
		// Identify this port separately from the reference implementation.
		f = d.centered(v, 58, 12)
		f.frame()
		for y, line := range []string{"mc-go", "", "A user friendly text editor", "written for the Midnight Commander.", "", "Based on GNU Midnight Commander (MCEdit)"} {
			f.text((f.w-len(line))/2, 2+y, f.base, line)
		}
		f.rule(3)
		f.rule(8)
		f.control(0, (f.w-8)/2, 9, "[< OK >]", 3)
		return
	}
	if p.Title == "Confirm replace" {
		labels := []string{"Replace", "All", "Skip", "Cancel"}
		f.w, f.h = buttonWidth(labels, true, 1)+6, 9
		for _, line := range lines {
			f.w = min(w-1, max(f.w, runewidth.StringWidth(line)+6))
		}
		f.x, f.y = 1, max(0, h-f.h-3)
		f.frame()
		for i, line := range lines {
			f.text(3, 2+i, f.base, shortName(line, f.w-6))
		}
		f.rule(5)
		f.buttonRow(0, 6, true, 1, labels...)
		return
	}
	if len(p.Buttons) == 0 {
		f.w = min(w, 58)
		if p.Secret || p.Title == "Parameter" || p.Title == "Add to external panelize" || p.Title == "Repeat last commands" || p.Title == "FTP to machine" || p.Title == "SFTP to machine" || p.Title == "Shell link to machine" || p.Title == "Goto line" || p.Title == "Goto line (right)" || p.Title == "Copy" || p.Title == "Move" || p.Title == "Edit symlink" || p.Title == "View file" || p.Title == "Edit file" || p.Title == "Load" || p.Title == "Insert file" || p.Title == "Save block" || p.Title == "Run sort" || p.Title == "Paste output of external command" {
			f.w = min(w, max(w/2, runewidth.StringWidth(message)+6))
		}
		f.h = 8 + len(p.Options)
		f.x = (w - f.w) / 2
		f.y = max(0, (h-f.h)/2-2)
		f.frame()
		f.text(3, 2, f.base, shortName(message, f.w-6))
		if p.Secret {
			// Keep mouse targets attached to the editable field. Only the
			// mask reaches the renderer, and no history is bound.
			text := p.Input.text
			p.Input.initial = false
			p.Input.text = []rune(strings.Repeat("*", len(text)))
			p.Input.scroll(f.w-6, false)
			f.inputField(0, 3, &p.Input)
			p.Input.text = text
		} else {
			v.bind(&p.Input, inputSections[p.Title])
			p.Input.scroll(f.w-6, p.Input.hasHistory())
			f.inputField(0, 3, &p.Input)
		}
		for i, label := range p.Options {
			f.checkbox(i+1, 3, 4+i, 4, label, p.Checked[i])
		}
		f.rule(f.h - 4)
		f.buttons(1+len(p.Options), false)
		return
	}
	f.h = len(lines) + 6
	f.w = buttonWidth(p.Buttons, false, 2) + 8
	// Directory navigation uses MC's compact confirmation box.
	if p.Title == "Confirmation" {
		f.w = 0
	}
	for _, line := range lines {
		f.w = max(f.w, runewidth.StringWidth(line)+6)
	}
	// MC centers the complete editor prompt, even when its margins fall
	// outside the terminal. Other prompts shorten the displayed path.
	if p.Title != "Quit" && p.Title != "Close file" && p.Title != "Save file" && p.Title != "Warning" {
		f.w = min(w, f.w)
	}
	f.x = (w - f.w + 1) >> 1
	f.y = h/3 - (f.h-3)/2
	if p.Title == "Error" || p.Title == "Search" && len(p.Buttons) == 1 {
		// Diff search keeps the normal dialog palette and a Dismiss button.
		if p.Title == "Error" {
			f.base = v.Style("error._default_")
		}
		if len(lines) == 1 && len(p.Buttons) == 1 {
			f.w = min(w, max(runewidth.StringWidth(message)+6, buttonWidth(p.Buttons, false, 2)+8))
		}
		f.x = (w - f.w + 1) / 2
	}
	if p.Title == "History cleanup" {
		f.warning = true
		f.base = v.Style("error._default_")
		f.y = v.Recall.menuBox.Min.Y + 1
	}
	if p.Title == "Delete" {
		f.base = v.Style("error._default_")
		if v.Tree != nil {
			// MC places a nested query two rows below the parent window.
			f.y = treeTop + 2
		}
		f.w = max(buttonWidth(p.Buttons, false, 2)+8, runewidth.StringWidth(message)+6)
		f.w = min(f.w, w)
		f.x = (w - f.w + 1) / 2
	}
	f.frame()
	for i, line := range lines {
		line = shortName(line, f.w-6)
		f.text((f.w-runewidth.StringWidth(line))/2, i+2, f.base, line)
	}
	f.rule(f.h - 4)
	f.buttonRow(0, f.h-3, false, 2, p.Buttons...)
}

// editorPosition keeps the cursor in view, including the optional line gutter.
func editorPosition(b *editor.Buffer, w, h int) (row, col, gutter int) {
	line, _ := b.Line()
	row = strings.Count(b.Text[:line], "\n")
	col = b.Columns(b.Text[line:b.Pos]) + b.Extra
	b.Top = max(0, max(row-h+3, min(row, b.Top)))
	// The line-state gutter occupies eight cells outside the scrollable text.

	if b.LineNumbers {
		gutter = 8
	}
	b.Left = max(0, max(col-w+gutter+1, min(col, b.Left)))

	return
}

// MenuCursor follows the underlying window while the menu owns keyboard focus.
func (v View) MenuCursor(b *editor.Buffer) {
	w, h := v.Size()
	row, col, gutter := editorPosition(b, w, h)
	v.ShowCursor(gutter+col-b.Left, row-b.Top+1)
}

// LiteralPrompt waits for one raw key with the cursor just after the label.
func (v View) LiteralPrompt() {
	f := (&Dialog{title: "Insert literal"}).centered(v, 23, 5)
	f.frame()
	f.text(3, 2, f.base, i18n.Translate("Press any key:"))
	f.text(18, 2, v.Style("core.inputunchanged"), "  ")
	v.ShowCursor(f.x+18, f.y+2)
}
