package viewer

import (
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"mc-go/internal/search"
)

// Source is shared by local files and SFTP handles. A viewer owns its
// handle until Close, including when the path of a temporary file vanishes.
type Source interface {
	io.ReaderAt
	io.Closer
}

// Keep the byte cache and its per-row offsets independent of file size.
// A quarter-window of lookahead amortizes reads when scrolling over SFTP.
const windowSize = 256 << 10

// OpenSource takes ownership even on error. Small inputs retain the existing
// gzip and byte editor paths. Large files start with a single window.
func OpenSource(path string, file Source, size int64) (*Viewer, error) {
	if size < 0 || int64(int(size)) != size {
		file.Close()
		return nil, errors.New("file size exceeds addressable range")
	}
	if size <= windowSize {
		defer file.Close()
		data := make([]byte, size)
		if _, err := io.ReadFull(io.NewSectionReader(file, 0, size), data); err != nil {
			return nil, err
		}
		return FromBytes(path, data), nil
	}
	v := &Viewer{Path: path, Wrap: true, source: file, size: int(size)}
	v.load(0)
	if v.err != nil {
		v.Close()
		return nil, v.err
	}
	return v, nil
}

// Close releases a retained file when leaving F3 or losing the terminal.
func (v *Viewer) Close() {
	if v.source != nil {
		v.source.Close()
		v.source = nil
	}
}

// Size is the logical byte count, including bytes outside the cached window.
func (v *Viewer) Size() int {
	if v.source != nil {
		return v.size
	}
	return len(v.Data)
}

// TakeError reports short reads as well as transport errors. Keep the last good
// window intact until the user dismisses the error.
func (v *Viewer) TakeError() error { err := v.err; v.err = nil; return err }

// load centers a distant jump, retaining the old window near either end.
// Start on a UTF-8 boundary. The first partial line ends before the visible
// page unless the file contains a single exceptionally long line.
func (v *Viewer) load(pos int) {
	if v.source == nil || v.err != nil {
		return
	}
	base := max(0, min(pos-windowSize/2, v.size-windowSize))
	if base == v.base && len(v.Data) > 0 {
		return
	}
	buf := make([]byte, windowSize)
	if _, v.err = io.ReadFull(io.NewSectionReader(v.source, int64(base), windowSize), buf); v.err != nil {
		return
	}
	if base > 0 {
		for n := 0; n < utf8.UTFMax-1 && !utf8.RuneStart(buf[0]); n++ {
			base++
			buf = buf[1:]
		}
	}
	v.base, v.original = base, string(buf)
	for pos, value := range v.changes {
		if pos >= base && pos < base+len(buf) {
			buf[pos-base] = value
		}
	}
	v.Data = v.original
	if len(v.changes) > 0 {
		v.Data = string(buf)
	}
	v.width = 0
	v.starts = nil
}

// index builds only the current window's row offsets. Offset and Seek use
// absolute byte positions so bookmarks survive replacement of the window.
func (v *Viewer) index(width int) {
	v.width = width
	v.starts = append(v.starts[:0], v.base)
	// A long single-byte stream can span many windows without a newline.
	// Keep wrap boundaries aligned to file byte zero until the first LF.
	col := 0
	if width > 0 {
		col = v.base % width
	}
	for i, r := range v.Data {
		if r == '\n' {
			if i+1 < len(v.Data) {
				v.starts = append(v.starts, v.base+i+1)
			}
			col = 0
			continue
		}
		n := runewidth.RuneWidth(r)
		if r == '\t' {
			n = 8 - col%8
		} else if r < 32 {
			n = 1
		}
		if width > 0 && i > 0 && col > 0 && col+n > width {
			v.starts = append(v.starts, v.base+i)
			col = 0
		}
		col += n
	}
}

// span reads a bounded range without disturbing the page being displayed.
// Searching and counting lines can therefore fail without moving the cursor.
func (v *Viewer) span(start, end int) string {
	if start >= v.base && end <= v.base+len(v.Data) {
		return v.Data[start-v.base : end-v.base]
	}
	buf := make([]byte, end-start)
	if _, err := io.ReadFull(io.NewSectionReader(v.source, int64(start), int64(len(buf))), buf); err != nil {
		v.err = err
		return ""
	}
	for pos, value := range v.changes {
		if pos >= start && pos < end {
			buf[pos-start] = value
		}
	}
	return string(buf)
}

// LineOffset scans forward only for explicit line-number requests. Keeping
// an offset per physical line would make opening a large log linear in size.
func (v *Viewer) LineOffset(line int) int {
	pos := 0
	for line > 1 && pos < v.Size() {
		block := v.span(pos, min(pos+windowSize, v.Size()))
		if v.err != nil {
			return v.Offset(v.Top)
		}
		for i := 0; i < len(block); i++ {
			if block[i] == '\n' {
				line--
				if line == 1 {
					return pos + i + 1
				}
			}
		}
		pos += len(block)
	}
	return pos
}

// LineStart finds the physical line containing a byte address, scanning
// backwards so jumping to a percentage need not read the file prefix.
func (v *Viewer) LineStart(pos int) int {
	for pos > 0 {
		start := max(0, pos-windowSize)
		i := strings.LastIndexByte(v.span(start, pos), '\n')
		if v.err != nil {
			return v.Offset(v.Top)
		}
		if i >= 0 {
			return start + i + 1
		}
		pos = start
	}
	return 0
}

// Find searches in file order or reverse order without keeping prior blocks.
// Half-window overlap covers matches crossing a read boundary. Ignore hits
// in the trailing overlap until the next read has their full context.
func (v *Viewer) Find(p *search.Pattern, lo, hi int, back bool) (int, int) {
	if v.source == nil {
		return p.Find(v.Data, lo, hi, back)
	}
	const step = windowSize / 2
	for lo < hi {
		start, end := lo, min(hi, lo+windowSize)
		if back {
			start, end = max(lo, hi-windowSize), hi
		}
		text := v.span(max(0, start-1), min(v.Size(), end+1))
		if v.err != nil {
			break
		}
		base := max(0, start-1)
		a, b := p.Find(text, start-base, end-base, back)
		if a >= 0 && (back && (start == lo || base+b > hi-step) || !back && (end == hi || base+a < lo+step)) {
			return base + a, base + b
		}
		if start == lo && end == hi {
			break
		}
		if back {
			hi -= step
		} else {
			lo += step
		}
	}
	return -1, -1
}
