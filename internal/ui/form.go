package ui

import (
	"strings"

	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

var transferKeys = []string{"Follow &links", "Preserve &attributes", "Di&ve into subdir if exists", "&Stable symlinks", "&Using shell patterns"}
var selectionKeys = []string{"&Files only", "&Using shell patterns", "&Case sensitive"}

// A form translates dialog-local coordinates and color roles to the screen.
type form struct {
	View
	*Dialog
	x, y, w, h int
	base       tcell.Style
}

// FitsDialog prevents dispatch to a form whose buttons are off screen.
func (v View) FitsDialog(d *Dialog) bool {
	w, h := v.Size()
	if d.hotlist != nil {
		return w >= 70 && h >= 15
	}
	if d.Attr != nil {
		return w >= 70 && h >= 17
	}
	if d.permissions != nil {
		return w >= 70 && h >= d.permissionHeight()
	}
	if d.title == "Symbolic link" && h < 11 {
		return false
	}
	return w >= 70 && h >= 10 && (d.controls != 10 || h >= 14)
}

// draw places the frame above the screen center. Deletion prompts use
// MC's shorter query layout at one third of the terminal height.
func (d *Dialog) draw(v View) {
	d.clicks.targets = d.clicks.targets[:0]
	if d.hotlist != nil {
		d.drawHotlist(v)
		return
	}
	if d.Attr != nil {
		d.drawAttributes(v)
		return
	}
	cols, rows := v.Size()
	if d.permissions != nil {
		d.drawPermissions(v)
		return
	}
	if d.history != nil {
		d.drawHistory(v)
		return
	}
	f := form{View: v, Dialog: d, w: cols / 2, h: 8, base: v.Style("dialog._default_")}
	message := d.message
	if d.title != "Copy" && d.title != "Move" && d.title != "Delete" && d.title != "Add to hotlist" {
		message = i18n.Translate(message)
		if d.title == "Create a new Directory" {
			message = strings.TrimSpace(message)
		}
	}
	lines := strings.Split(message, "\n")
	switch d.title {
	case "Add to hotlist":
		// MC grows the half-screen input dialog to fit the path label.
		// Leave three columns on either side and ten outside the dialog.
		format := i18n.Translate(`Label for "%s":`)
		label := strings.Replace(format, "%s", "", 1)
		lines[0] = strings.Replace(format, "%s", shortName(d.message, max(1, cols-16-runewidth.StringWidth(label))), 1)
		f.w = max(f.w, runewidth.StringWidth(lines[0])+6)
	case "New hotlist group":
		f.w = 64
	case "Symbolic link", "New hotlist entry":
		f.w, f.h = 64, 11
	case "Select", "Unselect", "Filter":
		f.w, f.h = quickWidth(50, selectionKeys...), 7
	case "Copy", "Move":
		f.h = 14
		f.w = max(68, runewidth.StringWidth(d.message)+8)
		if d.multiple {
			f.w = max(68, cols*2/3)
		}
		f.w = quickWidth(f.w, transferKeys...)
	case "Create a new Directory":
		f.w = max(f.w, runewidth.StringWidth(message)+6, buttonWidth([]string{"OK", "Cancel"}, true, 1)+6)
	case "Delete", "Error":
		f.base = v.Style("error._default_")
		f.h = len(lines) + 6
		f.w = buttonWidth([]string{"Yes", "No"}, false, 2) + 8
		if d.title == "Error" {
			f.w = buttonWidth([]string{"OK"}, false, 2) + 8
		}
		for _, line := range lines {
			f.w = max(f.w, runewidth.StringWidth(line)+6)
		}
	}
	if d.controls != 10 {
		f.w = min(f.w, cols-2)
	}
	f.x = (cols - f.w) / 2
	f.y = (rows - f.h) / 2
	if f.y > 2 {
		f.y = max(2, f.y-2)
	}
	// Hotlist confirmations are centered over the list. File operations use the upper third.
	if d.title == "Delete" && !d.centerQuery || d.title == "Error" {
		f.x = (cols - f.w + 1) / 2
		f.y = rows/3 - (f.h-3)/2
		// A validation error overlaps the input form by two rows.
		if v.Find != nil {
			f.y = (rows-19)/2 + 2
			if f.y+f.h < rows/2 {
				f.y = (rows - f.h) / 2
			}
		}
	}
	if rows < f.h {
		v.HideCursor()
		return
	}
	f.frame()
	switch d.title {
	case "New hotlist group", "New hotlist entry":
		f.text(3, 2, f.base, message)
		f.field(0, 3, &d.input)
		if d.title == "New hotlist entry" {
			f.text(3, 5, f.base, i18n.Translate("Directory path:"))
			f.field(1, 6, &d.mask)
		}
		f.rule(f.h - 4)
		first := d.controls - 3
		f.buttonRow(first, f.h-3, false, 1, "Append", "Insert", "Cancel")
	case "Symbolic link":
		f.text(3, 2, f.base, i18n.Translate("Existing filename (filename symlink will point to):"))
		f.field(0, 3, &d.input)
		f.text(3, 5, f.base, i18n.Translate("Symbolic link filename:"))
		f.field(1, 6, &d.mask)
		f.rule(7)
		f.buttons(2, false)
	case "Select", "Unselect", "Filter":
		f.field(0, 2, &d.input)
		for i, key := range selectionKeys {
			x, y := 3, 3+i
			if i == 2 {
				x, y = (f.w+1)/2, 3
			}
			f.checkKey(i+1, x, y, key, d.checked[i])
		}
	case "Copy", "Move":
		f.transfer()
	case "Delete", "Error":
		// Center the multiline label as a block, then center each line inside it.
		width := 0
		for _, line := range lines {
			width = max(width, runewidth.StringWidth(line))
		}
		width = min(width, f.w-6)
		for i, line := range lines {
			line = shortName(line, f.w-6)
			f.text((f.w-width)/2+(width-runewidth.StringWidth(line))/2, 2+i, f.base, line)
		}
		f.rule(f.h - 4)
		if d.title == "Delete" {
			f.buttonRow(0, f.h-3, false, 2, "Yes", "No")
		} else {
			f.buttonRow(0, f.h-3, false, 2, "OK")
		}
	default:
		f.text(3, 2, f.base, lines[0])
		f.field(0, 3, &d.input)
		f.rule(4)
		f.buttons(1, false)
	}
}

// text draws a string relative to the outer dialog margin.
func (f form) text(x, y int, style tcell.Style, value string) {
	put(f.Screen, f.x+x, f.y+y, style, value)
}

// role selects the matching color from the dialog or error section.
func (f form) role(name string) tcell.Style {
	if f.title == helpTitle {
		return f.Style("help.help" + name)
	}
	if f.title == "Select language" || f.title == "Choose syntax highlighting" || f.title == "Open files" || f.title == "Screens" || f.title == "User menu" {
		return f.Style("popupmenu.menutitle")
	}
	if f.warning || (f.title == "Delete" && f.base == f.Style("error._default_")) || f.title == "Error" {
		return f.Style("error.errd" + name)
	}
	return f.Style("dialog.d" + name)
}

// shadow recolors the underlying cells without replacing their characters.
func (v View) shadow(x, y, w, h int) {
	if !v.Shadows || v.Monochrome {
		return
	}
	for row := y + 1; row <= y+h; row++ {
		for col := x + 2; col < x+w+2; col++ {
			ch, comb, _, width := v.GetContent(col, row)
			v.SetContent(col, row, ch, comb, v.Style("core.shadow"))
			// Preserve the shadow color if a menu covers the leading cell later.
			if width == 2 {
				v.SetContent(col+1, row, ' ', nil, v.Style("core.shadow"))
			}
			if width == 2 {
				col++
			}
		}
	}
}

// frame paints an inset border with a centered title.
func (f form) frame() { f.border(1) }

// border draws either the inset quick-dialog frame or a compact list
// with its border on the outermost cells.
func (f form) border(inset int) {
	f.shadow(f.x, f.y, f.w, f.h)
	g := f.glyph
	for y := 0; y < f.h; y++ {
		// A wide glyph cannot straddle the left edge of a dialog.
		if _, _, style, width := f.GetContent(f.x-1, f.y+y); width == 2 {
			f.SetContent(f.x-1, f.y+y, ' ', nil, style)
		}
		// A glyph crossing the right edge leaves a blank continuation
		// cell with the original background, not the terminal default.
		if _, _, style, width := f.GetContent(f.x+f.w-1, f.y+y); width == 2 {
			f.SetContent(f.x+f.w, f.y+y, ' ', nil, style)
		}
		f.text(0, y, f.base, strings.Repeat(" ", f.w))
		if y > inset && y < f.h-inset-1 {
			f.text(inset, y, f.base, g("dvert", "│"))
			f.text(f.w-inset-1, y, f.base, g("dvert", "│"))
		}
	}
	line := strings.Repeat(g("dhoriz", "─"), f.w-2*inset-2)
	f.text(inset, inset, f.base, g("dlefttop", "┌")+line+g("drighttop", "┐"))
	f.text(inset, f.h-inset-1, f.base, g("dleftbottom", "└")+line+g("drightbottom", "┘"))
	title := " " + shortName(strings.TrimSpace(dialogTitle(f.title)), f.w-2*inset-4) + " "
	f.text((f.w-runewidth.StringWidth(title))/2, inset, f.role("title"), title)
}

// rule separates fields from actions using the skin's single-line border.
func (f form) rule(y int) {
	f.text(1, y, f.base, f.glyph("dleftmiddle", "├")+strings.Repeat(f.glyph("horiz", "─"), f.w-4)+f.glyph("drightmiddle", "┤"))
}

// field chooses the MC section for a standard one- or two-field dialog.
func (f form) field(id, y int, value *Field) {
	name := inputSections[f.title]
	if id == 1 && f.title == "Symbolic link" {
		name = "input-1"
	}
	f.bind(value, name)
	f.inputField(id, y, value)
}

// inputField reserves the button width only when there are suggestions.
func (f form) inputField(id, y int, value *Field) {
	style := f.Style("core.input")
	if value.initial {
		style = f.Style("core.inputunchanged")
	}
	f.drawField(id, 3, y, f.w-6, style, value)
}

// scroll moves the cursor one third of the way into the field when it
// leaves the viewport. The history button narrows the viewport, but MC
// computes the new offset from the original field width.
func (value *Field) scroll(width int, history bool) {
	visible := width
	if history {
		visible -= 3
	}
	pos := runewidth.StringWidth(string(value.text[:value.pos]))
	if pos < value.offset || pos >= value.offset+visible {
		value.offset = max(0, pos-width/3)
	}
}

// drawField records the exact visible span, excluding any history button.
func (f form) drawField(id, x, y, width int, style tcell.Style, value *Field) {
	v := f.View
	// Disabled inputs still display the history marker but cannot open it.
	if value.hasHistory() {
		value.scroll(width, true)
		width -= 3
		color := style
		if id >= 0 {
			color = f.Style("core.inputhistory")
			f.historyButton(id, x, y, width, value)
		}
		f.text(x+width, y, color, value.indicator())
	}
	x, y = f.x+x, f.y+y
	if f.focus == id && v.Inputs != nil {
		v.Inputs.active = nil
		if value.list != nil {
			v.Inputs.active, v.Inputs.x, v.Inputs.y = value, x, y
		}
	}
	start := value.draw(v, x, y, width, style, f.focus == id)
	f.clicks.targets = append(f.clicks.targets, target{left: x, right: x + width, row: y, id: id, input: value, start: start})
}

// draw returns the first visible column for mouse hit testing.
func (value Field) draw(v View, x, y, width int, style tcell.Style, focused bool) int {
	pos := runewidth.StringWidth(string(value.text[:value.pos]))
	start := max(value.offset, pos-width+1)
	// MC initially shows the last third of an overlong preset path so
	// there is room to append a suffix before the next horizontal scroll.
	if start > 0 && value.initial && width > 0 && value.offset == 0 {
		start = pos - width/3
	}
	text := string(value.text)
	if start > 0 {
		text = runewidth.TruncateLeft(text, start, "")
	}
	put(v, x, y, style, runewidth.FillRight(runewidth.Truncate(text, width, ""), width))
	if value.anchor > 0 && value.anchor <= len(value.text)+1 {
		a, b := min(value.pos, value.anchor-1), max(value.pos, value.anchor-1)
		left := runewidth.StringWidth(string(value.text[:a])) - start
		marked := string(value.text[a:b])
		if left < 0 {
			marked = runewidth.TruncateLeft(marked, -left, "")
			left = 0
		}
		if left < width {
			mark := v.Style("core.inputmark")
			if style == tcell.StyleDefault {
				mark = v.Style("core.commandlinemark")
			}
			put(v, x+left, y, mark, runewidth.Truncate(marked, width-left, ""))
		}
	}
	if focused {
		v.ShowCursor(x+pos-start, y)
	}
	return start
}

// control draws a button or checkbox, including its mnemonic and cursor.
func (f form) control(id, x, y int, label string, hot int) {
	if len(label) > 4 && (label[2] == ']' || label[0] == '(') {
		name := strings.TrimRight(label[4:], " ")
		text, offset := caption(markedKey(name, hot-4))
		if offset >= 0 {
			offset += 4
		}
		width := runewidth.StringWidth(label)
		label = label[:4] + text
		if width > 4+runewidth.StringWidth(name) && runewidth.StringWidth(label) < width {
			label = runewidth.FillRight(label, width)
		}
		hot = offset
	} else if strings.HasPrefix(label, "[ ") || strings.HasPrefix(label, "[< ") {
		start := 2
		if label[1] == '<' {
			start = 3
		}
		name, offset := caption(markedKey(label[start:len(label)-start], hot-start))
		label = label[:start] + name + label[len(label)-start:]
		hot = offset
		if hot >= 0 {
			hot += start
		}
	}
	f.paintControl(id, x, y, label, hot)
}

func (f form) paintControl(id, x, y int, label string, hot int) {
	key := tcell.KeyEnter
	if label[2] == ']' || label[0] == '(' {
		key = tcell.KeyRune
	}
	f.clicks.targets = append(f.clicks.targets, target{left: f.x + x, right: f.x + x + runewidth.StringWidth(label), row: f.y + y, id: id, key: key})
	style, accent := f.base, f.role("hotnormal")
	if f.focus == id {
		style, accent = f.role("focus"), f.role("hotfocus")
		cursor := 1
		if hot >= 0 {
			cursor = runewidth.StringWidth(label[:hot])
		}
		if label[1] == 'x' || label[2] == ']' || label[0] == '(' {
			cursor = 1
		}
		f.ShowCursor(f.x+x+cursor, f.y+y)
	}
	f.text(x, y, style, label)
	if hot >= 0 {
		// Keep combining marks attached when recoloring the mnemonic.
		col := f.x + x + runewidth.StringWidth(label[:hot])
		ch, comb, _, _ := f.GetContent(col, f.y+y)
		f.SetContent(col, f.y+y, ch, comb, accent)
	}
}

// buttons centers the action row, with Background only for copy and move.
func (f form) buttons(first int, background bool) {
	if background {
		f.buttonRow(first, f.h-3, true, 1, "OK", "Background", "Cancel")
	} else {
		f.buttonRow(first, f.h-3, true, 1, "OK", "Cancel")
	}
}

// transfer lays out the source mask, destination and the two option columns.
// Control numbers follow Tab order, starting at the destination.
func (f form) transfer() {
	f.text(3, 2, f.base, shortName(f.message, f.w-6))
	f.bind(&f.mask, "input-def")
	f.bind(&f.input, "input2")
	f.mask.scroll(f.w-6, f.mask.hasHistory())
	f.inputField(8, 3, &f.mask)
	f.text(3, 5, f.base, i18n.Text("to:"))
	f.input.scroll(f.w-6, f.input.hasHistory())
	f.inputField(0, 6, &f.input)
	f.rule(7)
	f.rule(10)
	for i, key := range transferKeys {
		id, x, y := i+1, 3, 8+i%2
		if i >= 2 {
			x = (f.w + 1) / 2
		}
		if i == 4 {
			id, y = 9, 4
		}
		f.checkKey(id, x, y, key, f.checked[i])
	}
	f.buttons(5, true)
}

// checkbox uses the same focus and mnemonic colors as a button.
func (f form) checkbox(id, x, y, hot int, label string, on bool) {
	f.checkKey(id, x, y, markedKey(label, hot-4), on)
}

func (f form) checkKey(id, x, y int, key string, on bool) {
	label, hot := caption(key)
	if hot >= 0 {
		hot += 4
	}
	mark := "[ ] "
	if on {
		mark = "[x] "
	}
	f.paintControl(id, x, y, mark+label, hot)
}

// scrollbar reserves the endpoints for arrows and scales the selected row
// across the remaining cells. Both lists begin two rows below the frame.
func (f form) scrollbar(top, index, height, count int) {
	if !f.Skin.Slow && height >= 3 && count > height {
		track := []byte(strings.Repeat(" ", height))
		if top > 0 {
			track[0] = '^'
		}
		if top+height < count {
			track[len(track)-1] = 'v'
		}
		track[1+index*(height-2)/count] = '*'
		for i, ch := range track {
			glyph := string(ch)
			if ch == ' ' {
				glyph = f.glyph("vert", "│")
			}
			f.text(f.w-2, 2+i, f.base, glyph)
		}
	}
}

// historyButton anchors a three-cell arrow to its input rather than to the
// dialog, since the same row can contain multiple independent fields.
func (f form) historyButton(id, x, y, width int, value *Field) {
	left := f.x + x + width
	f.clicks.targets = append(f.clicks.targets, target{left: left, right: left + 3, row: f.y + y, id: id, input: value, start: f.x + x, history: true})
}
