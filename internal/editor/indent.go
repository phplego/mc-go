package editor

import (
	"github.com/mattn/go-runewidth"
	"strings"
)

// Options travels with a buffer so drawing and editing share tab stops.
type Options struct {
	StopFormatChars                                                                    string
	ClipboardStore, ClipboardPaste                                                     string
	DropSelectionOnCopy                                                                bool
	LineNumbers, FullFilename, RightMargin, SimpleStatus                               bool
	ConfirmSave, CheckNewline, SavePosition, Persistent, CursorAfter, BeyondEOL        bool
	AutoParagraph, Typewriter                                                          bool
	WrapLength, SaveMode                                                               int
	BackupExt                                                                          string
	HalfTabs, GroupUndo, AutoIndent, FillTabs, ThroughTabs, VisibleTabs, VisibleSpaces bool
	TabSize                                                                            int
}

// TabWidth also gives directly constructed buffers the standard tab stop.
func (o Options) TabWidth() int {
	if o.TabSize <= 0 {
		return 8
	}
	return o.TabSize
}

// CellWidth counts control characters in caret notation and tabs relative
// to the current column. Selection and cursor movement must agree on both.
func (o Options) CellWidth(r rune, col int) int {
	if r == '\t' {
		return o.TabWidth() - col%o.TabWidth()
	}
	if r < 32 && r != '\n' {
		return 2
	}
	return runewidth.RuneWidth(r)
}

// Columns measures terminal cells rather than bytes or code points.
func (o Options) Columns(text string) int {
	col := 0
	for _, r := range text {
		col += o.CellWidth(r, col)
	}
	return col
}

// Step treats an aligned half-tab inside indentation as one editable unit.
// Ordinary spaces inside the line are always traversed individually.
func (b *Buffer) Step(direction int) int {
	if b.HalfTabs {
		start, _ := b.Line()
		half := b.TabWidth() / 2
		prefix := b.Text[start:b.Pos]
		if half > 0 && strings.Trim(prefix, " \t") == "" && b.Columns(prefix)%half == 0 {
			spaces := strings.Repeat(" ", half)
			if direction < 0 && strings.HasSuffix(prefix, spaces) {
				return b.Pos - half
			}
			if direction > 0 && strings.HasPrefix(b.Text[b.Pos:], spaces) {
				return b.Pos + half
			}
		}
	}
	return b.Next(direction)
}

// Tab combines two leading half-tabs into a real tab unless spaces are requested.
func (b *Buffer) Tab() {
	start, _ := b.Line()
	prefix := b.Text[start:b.Pos]
	width := b.TabWidth()
	n := width - b.Columns(prefix)%width
	if b.HalfTabs && width%2 == 0 && strings.Trim(prefix, " \t") == "" {
		half := width / 2
		if n > half {
			b.Insert(strings.Repeat(" ", n-half))
			return
		}
		if n == half && !b.FillTabs && strings.HasSuffix(prefix, strings.Repeat(" ", half)) {
			b.Replace(b.Pos-half, b.Pos, "\t")
			return
		}
	}
	if b.FillTabs {
		b.Insert(strings.Repeat(" ", n))
	} else {
		b.Insert("\t")
	}
}

// Backspace can turn a hard tab into spaces up to the previous column.
func (b *Buffer) Backspace() {
	if b.ThroughTabs && b.Pos > 0 && b.Text[b.Pos-1] == '\t' {
		start, _ := b.Line()
		b.Replace(b.Pos-1, b.Pos, strings.Repeat(" ", b.TabWidth()-1-b.Columns(b.Text[start:b.Pos-1])%b.TabWidth()))
		return
	}
	b.EditText(b.Step(-1), b.Pos, "")
}

// Arrow visits the visible CR and LF separately. Editing commands still use
// Step so a deletion at the start of a CRLF pair removes both bytes.
func (b *Buffer) Arrow(direction int) int {
	if direction > 0 && strings.HasPrefix(b.Text[b.Pos:], "\r\n") {
		return b.Pos + 1
	}
	if direction < 0 && strings.HasSuffix(b.Text[:b.Pos], "\r\n") {
		return b.Pos - 1
	}
	return b.Step(direction)
}
