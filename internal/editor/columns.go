package editor

import "strings"

// MC prefixes column blocks with four SOH bytes and a newline. The same
// marker is used by clipfiles and by the Save block / Insert file commands.
const columnHeader = "\x01\x01\x01\x01\n"

// Rectangle uses byte offsets for line starts and display cells for columns.
// The last line is inclusive, the right column exclusive.
type Rectangle struct{ first, last, left, right int }

// Rectangle normalizes both drag directions without copying the selection.
func (b *Buffer) Rectangle() Rectangle {
	lo, hi := b.Block()
	first := strings.LastIndexByte(b.Text[:lo], '\n') + 1
	last := strings.LastIndexByte(b.Text[:hi], '\n') + 1
	x, y := b.Columns(b.Text[first:lo]), b.Columns(b.Text[last:hi])
	return Rectangle{first, last, min(x, y), max(x, y)}
}

// cellOffset returns the first character boundary at or past the column.
// A tab or wide character belongs to the column where it starts.
func (o Options) cellOffset(line string, col int) int {
	x := 0
	for i, r := range line {
		if x >= col {
			return i
		}
		x += o.CellWidth(r, x)
	}
	return len(line)
}

// Span clips the block to one physical line for painting and extraction.
func (r Rectangle) Span(o Options, offset int, line string) (int, int) {
	if offset < r.first || offset > r.last {
		return 0, 0
	}
	line = strings.TrimSuffix(line, "\r")
	return offset + o.cellOffset(line, r.left), offset + o.cellOffset(line, r.right)
}

// columnText keeps empty rows so a short line cannot shift the rest up.
func (b *Buffer) columnText() string {
	r := b.Rectangle()
	var out strings.Builder
	for pos := r.first; pos <= r.last; {
		line, _, _ := strings.Cut(b.Text[pos:], "\n")
		lo, hi := r.Span(b.Options, pos, line)
		if pos > r.first {
			out.WriteByte('\n')
		}
		out.WriteString(b.Text[lo:hi])
		pos += len(line) + 1
	}
	return out.String()
}

// editColumns changes only the affected lines. A move deletes the old
// rectangle first, then inserts at the adjusted target in one undo step.
func (b *Buffer) editColumns(remove bool, insert string) {
	target := strings.LastIndexByte(b.Text[:b.Pos], '\n') + 1
	col := b.Columns(b.Text[target:b.Pos]) + b.Extra
	start, last := target, target
	var r Rectangle
	if remove {
		r = b.Rectangle()
		if r.left == r.right {
			b.Unmark()
			return
		}
		start, last = min(start, r.first), max(last, r.last)
		if insert == "" {
			target, col = r.last, r.left
		}
		if target >= r.first && target <= r.last && col > r.left {
			col -= min(r.right, col) - r.left
		}
	}
	rows := strings.Split(insert, "\n")
	end := target
	for range rows[1:] {
		i := strings.IndexByte(b.Text[end:], '\n')
		if i < 0 {
			break
		}
		end += i + 1
	}
	end = max(end, last)
	line, _, _ := strings.Cut(b.Text[end:], "\n")
	end += len(line)
	lines := strings.Split(b.Text[start:end], "\n")
	row := strings.Count(b.Text[start:target], "\n")
	if remove {
		for pos, i := start, 0; i < len(lines); i++ {
			s := lines[i]
			if pos >= r.first && pos <= r.last {
				l, h := r.Span(b.Options, pos, s)
				lines[i] = s[:l-pos] + s[h-pos:]
			}
			pos += len(s) + 1
		}
	}
	for len(lines) < row+len(rows) {
		if b.newline == "\r\n" {
			lines[len(lines)-1] += "\r"
		}
		lines = append(lines, "")
	}
	var anchor, mark int
	for i, s := range rows {
		line := strings.TrimSuffix(lines[row+i], "\r")
		cr := lines[row+i][len(line):]
		at := b.cellOffset(line, col)
		if insert != "" && at == len(line) {
			line += strings.Repeat(" ", max(0, col-b.Columns(line)))
			at = len(line)
		}
		lines[row+i] = line[:at] + s + line[at:] + cr
		if i == 0 {
			anchor = at
		}
		mark = at + len(s)
	}
	// Convert local line positions back to absolute byte positions.
	for i := 0; i < row+len(rows)-1; i++ {
		if i < row {
			anchor += len(lines[i]) + 1
		}
		mark += len(lines[i]) + 1
	}
	b.Replace(start, end, strings.Join(lines, "\n"))
	b.Unmark()
	b.Pos = start + anchor
	if insert != "" {
		b.Anchor, b.MarkEnd, b.Column = b.Pos, start+mark, true
		if b.CursorAfter {
			b.Pos = b.MarkEnd
		}
	}
	if len(b.undo) > 0 {
		b.undo[len(b.undo)-1].to = b.Pos
	}
}
