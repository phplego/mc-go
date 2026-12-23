package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/diff"
	"mc-go/internal/editor"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// DiffView scrolls aligned rows together. Swapping changes the display
// order only, keeping source indices and file identities stable.
type DiffView struct {
	*diff.Comparison
	config.DiffOptions
	Top, Left, Bias, Side int
	Full                  bool
	Found                 int // One-based aligned row, zero when no search has matched.
	Backups               diff.Backups
}

// Draw reserves a shared button bar and a status line above each frame.
func (d *DiffView) Draw(v View, first bool) {
	w, h := v.Size()
	d.Top = max(0, min(d.Top, len(d.Rows)-1))
	d.Left = max(0, d.Left)
	d.Bias = max(2-w/2, min(d.Bias, w-w/2-2))
	split := w/2 + d.Bias
	if d.Full {
		split = w
	}
	v.Fill(' ', v.Style("core._default_"))
	d.pane(v, d.Side, 0, split, h-2)
	if !d.Full {
		d.pane(v, 1-d.Side, split, w-split, h-2)
	}
	v.keyBar(w, h-1, []string{"Help", "Save", "", "Edit", "Merge", "", "Search", "", "Options", "Quit"})
	// The first frame ends on the button bar, subsequent ones on the
	// final row of the file area, immediately before the right border.
	if first {
		v.ShowCursor(w-1, h-1)
	} else {
		v.ShowCursor(w-1, h-3)
	}
}

// pane uses the skin's double outer frame and single gutter separator.
// Line numbers count source lines, while Top counts aligned display rows.
func (d *DiffView) pane(v View, side, x, w, bottom int) {
	frame := v.Style("core._default_")
	g := v.glyph
	bar := strings.Repeat(g("dhoriz", "─"), w-2)
	put(v, x, 1, frame, g("dlefttop", "┌")+bar+g("drighttop", "┐"))
	put(v, x, bottom, frame, g("dleftbottom", "└")+bar+g("drightbottom", "┘"))
	if w <= 2 {
		return
	}
	d.status(v, side, x, w)
	digits := 0
	if d.Numbers {
		digits = len(strconv.Itoa(max(len(d.Lines[0]), len(d.Lines[1]))))
	}
	gutter := digits
	if d.Symbols {
		gutter++
	}
	if gutter > 0 && gutter < w-2 {
		gutter++
		put(v, x+gutter, 1, frame, g("dtopmiddle", "┬"))
		put(v, x+gutter, bottom, frame, g("dbottommiddle", "┴"))
	} else {
		gutter = 0
	}
	for y := 2; y < bottom; y++ {
		put(v, x, y, frame, g("dvert", "│"))
		put(v, x+w-1, y, frame, g("dvert", "│"))
		if gutter > 0 {
			put(v, x+gutter, y, frame, g("vert", "│"))
		}
		i := d.Top + y - 2
		if i >= len(d.Rows) {
			// MC marks the end of the file in the middle of the empty gutter.
			if gutter > 0 {
				put(v, x+1+(gutter-1)/2, y, frame, "~")
			}
			continue
		}
		row := d.Rows[i]
		n, symbol := row.Line[side], row.Symbol(side)
		if gutter > 0 {
			if digits > 0 && n > 0 {
				put(v, x+1, y, frame, fmt.Sprintf("%*d", digits, n))
			}
			if d.Symbols {
				put(v, x+1+digits, y, frame, symbol)
			}
		}
		d.line(v, side, row, symbol, x+1+gutter, y, w-2-gutter)
	}
}

// status always associates Col with the original left file and Dif with
// the original right file, including when their screen positions swap.
func (d *DiffView) status(v View, side, x, w int) {
	label := d.Paths[side]
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(label, home+"/") {
		label = "~" + label[len(home):]
	}
	flag := "  "
	if d.Backups[side] != nil {
		flag = "* "
	}
	line, offset := d.Position(d.Top, side)
	title, value := "Col", d.Left
	if side == 1 {
		title, value = "Dif", d.Count
	}
	name := runewidth.FillRight(shortPath(label, max(8, w-24)), max(8, w-24))
	text := fmt.Sprintf("%s%s %6d+%-4d %s %-4d ", flag, name, line, offset, title, value)
	put(v, x, 0, v.Style("statusbar._default_"), runewidth.Truncate(text, w, ""))
}

// line paints the background through the end of the pane. In a replacement
// only differing bytes use changednew; padding has its own skin role.
func (d *DiffView) line(v View, side int, row diff.Row, symbol string, x, y, width int) {
	n, other := row.Line[side], row.Line[1-side]
	base := v.Style("core._default_")
	switch symbol {
	case "+":
		base = v.Style("diffviewer.added")
	case "-":
		base = v.Style("diffviewer.removed")
	case "*":
		base = v.Style("diffviewer.changedline")
		if n == 0 {
			base = v.Style("diffviewer.changed")
		} else if other == 0 {
			base = v.Style("diffviewer.changednew")
		}
	}
	found := d.Top+y-1 == d.Found && n != 0
	if found {
		base = v.Style("core.markselect")
	}
	if row.Changed || found {
		put(v, x, y, base, strings.Repeat(" ", width))
	}
	if n == 0 {
		return
	}
	text := diffText(d.Lines[side][n-1])
	var color func(int) tcell.Style
	if !found && row.Changed && other != 0 {
		changed := diff.Changes(text, diffText(d.Lines[1-side][other-1]))
		accent := v.Style("diffviewer.changednew")
		color = func(i int) tcell.Style {
			if changed[i] {
				return accent
			}
			return base
		}
	}
	v.textAt(x, y, d.Left, width, text, 0, 0, 0, base, base, color, editor.Options{TabSize: d.Tab})
}

// diffText renders a trailing carriage return as two highlighted cells.
// Keep original line endings in the comparison for merging and saving.
func diffText(line string) string {
	line = strings.TrimSuffix(line, "\n")
	if strings.HasSuffix(line, "\r") {
		return line[:len(line)-1] + "^M"
	}
	return line
}
