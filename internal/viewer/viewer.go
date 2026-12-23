// Package viewer maps file offsets to rows of text or hexadecimal data.
package viewer

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// Viewer retains byte offsets so changing display modes keeps the same region.
type Viewer struct {
	EOFMarker       string
	Path, Data      string
	source          Source
	base, size      int
	pageStart       int // Last visible byte offset to return to after a failed read.
	err             error
	pending         *int
	rawData, parsed string
	SI              bool
	Raw, Format     bool
	Wrap, Hex       bool
	Top, Left       int
	Cursor          int
	Editable, Edit  bool
	CommandOutput   bool // Hex display has search but no editable file behind it.
	TextNavigation  bool
	LowNibble       bool
	original        string
	changes         map[int]byte
	opened          os.FileInfo
	starts          []int
	width           int
	hexWidth        int
	bytesPerLine    int
}

// Open starts in hex mode for binary data. Devices and pipes can block forever.
func Open(path string) (*Viewer, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("only regular files can be viewed")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	v, err := OpenSource(path, file, info.Size())
	if err != nil {
		return nil, err
	}
	v.Editable = true
	if v.source == nil {
		v.original = v.rawData
	} else {
		v.opened = info
	}
	return v, nil
}

// FromBytes opens command output without creating a temporary file.
func FromBytes(path string, data []byte) *Viewer {
	s := string(data)
	v := &Viewer{Path: path, Wrap: true, rawData: s, parsed: s}
	// A small compressed input can expand to an unbounded stream. Keep the
	// raw bytes available if the decoded document exceeds the memory budget.
	if strings.HasPrefix(s, "\x1f\x8b") {
		if z, err := gzip.NewReader(strings.NewReader(s)); err == nil {
			const maxDecoded = 64 << 20
			plain, err := io.ReadAll(io.LimitReader(z, maxDecoded+1))
			z.Close()
			if err == nil && len(plain) <= maxDecoded {
				v.parsed = string(plain)
			}
		}
	}
	v.SetRaw(false)
	return v
}

// SetRaw switches representations without applying stale line offsets.
func (v *Viewer) SetRaw(raw bool) {
	v.Raw = raw
	if v.source != nil {
		return
	}
	text := v.parsed
	if raw {
		text = v.rawData
	}
	if v.Data == text {
		return
	}
	v.Data = text
	v.Hex = !utf8.ValidString(text) || strings.ContainsRune(text, 0)
	v.width, v.Left, v.Top = 0, 0, 0
	v.starts = nil
	v.Cursor, v.LowNibble = 0, false
}

// ToggleEdit enables the byte editor only for a real local file. Command
// output and archive members stay read-only because they have no save target.
func (v *Viewer) ToggleEdit() bool {
	if !v.Hex || !v.Editable {
		return false
	}
	v.Edit = !v.Edit
	v.LowNibble = false
	return true
}

// EditRune changes one nibble or one byte and advances like MC's hex editor.
// The original data remains available for a later save or conflict check.
func (v *Viewer) EditRune(r rune) bool {
	i := v.Cursor - v.base
	if !v.Edit || i < 0 || i >= len(v.Data) {
		return false
	}
	value := -1
	if r >= '0' && r <= '9' {
		value = int(r - '0')
	} else if r >= 'a' && r <= 'f' {
		value = int(r-'a') + 10
	} else if r >= 'A' && r <= 'F' {
		value = int(r-'A') + 10
	}
	data := []byte(v.Data)
	switch {
	case v.TextNavigation && r >= 32:
		data[i] = byte(r)
		v.moveRight()
	case value < 0:
		return false
	case v.LowNibble:
		data[i] = data[i]&0xf0 | byte(value)
		v.moveRight()
	default:
		data[i] = data[i]&0x0f | byte(value<<4)
		v.LowNibble = true
	}
	v.Data = string(data)
	// Keep only differences from disk when moving between windows.
	if v.source != nil {
		if v.changes == nil {
			v.changes = make(map[int]byte)
		}
		if data[i] == v.original[i] {
			delete(v.changes, v.base+i)
		} else {
			v.changes[v.base+i] = data[i]
		}
	}
	return true
}

// Save writes the complete edited file only after all nibbles are settled.
// A temporary sibling makes an interrupted save leave the old file intact.
func (v *Viewer) Save() error {
	if !v.Editable || v.Path == "" {
		return errors.New("the viewer has no writable file")
	}
	if !v.Modified() {
		return nil
	}
	info, err := os.Stat(v.Path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(v.Path), ".mc-go-view-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	defer tmp.Close()
	if v.source == nil {
		_, err = tmp.WriteString(v.Data)
	} else {
		// Old offsets are unsafe after replacement or truncation. Stream into
		// the sibling file, then patch only edited bytes before publication.
		if !os.SameFile(info, v.opened) || info.Size() != int64(v.size) || !info.ModTime().Equal(v.opened.ModTime()) {
			return errors.New("file changed since opening")
		}
		_, err = io.CopyN(tmp, io.NewSectionReader(v.source, 0, int64(v.size)), int64(v.size))
		for pos, value := range v.changes {
			if err != nil {
				break
			}
			_, err = tmp.WriteAt([]byte{value}, int64(pos))
		}
	}
	if err != nil {
		return err
	}
	if err = tmp.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	// Open the completed file before replacing the original name. A second
	// save must read the first save's bytes, not the old, unlinked inode.
	if v.source != nil {
		next, err := os.Open(name)
		if err != nil {
			return err
		}
		saved, err := next.Stat()
		if err == nil {
			err = os.Rename(name, v.Path)
		}
		if err != nil {
			next.Close()
			return err
		}
		v.source.Close()
		v.source, v.opened = next, saved
		clear(v.changes)
	} else if err = os.Rename(name, v.Path); err != nil {
		return err
	}
	v.original = v.Data
	return nil
}

// moveRight advances the byte cursor and starts the next byte at its high nibble.
func (v *Viewer) moveRight() {
	if v.Cursor < v.Size()-1 {
		v.Cursor++
	}
	v.LowNibble = false
}

// Move changes the current byte without changing the file contents.
func (v *Viewer) Move(dx, dy int) {
	if !v.Hex || v.Size() == 0 {
		return
	}
	next := v.Cursor + dx + dy*v.BytesPerLine()
	if next < 0 || next >= v.Size() {
		return
	}
	v.Cursor = next
	v.LowNibble = false

}

// Changed reports whether an editable byte differs from the last saved data.
func (v *Viewer) Changed(offset int) bool {
	if v.source != nil {
		_, ok := v.changes[offset]
		return ok
	}
	return offset >= 0 && offset < len(v.Data) && offset < len(v.original) && v.Data[offset] != v.original[offset]
}

// Modified reports whether an editable viewer has unsaved bytes.
func (v *Viewer) Modified() bool {
	if v.source != nil {
		return len(v.changes) > 0
	}
	return v.Editable && v.Data != v.original
}

// BytesPerLine returns the MC-compatible number of bytes in one hex row.
func (v *Viewer) BytesPerLine() int {
	if v.bytesPerLine < 1 {
		return 16
	}
	return v.bytesPerLine
}

// HexTextStart returns the ASCII column for the current terminal width.
func (v *Viewer) HexTextStart() int {
	groups := v.BytesPerLine() / 4
	start := 8 + 13*groups
	if v.hexWidth == 80 {
		start += groups - 1
	} else if v.hexWidth > 80 {
		start += groups
	}
	return start
}

// HexByteColumn returns the first hex digit column for a byte in its row.
func (v *Viewer) HexByteColumn(index int) int {
	col := 9
	for i := 0; i < index; i++ {
		col += 3
		if i%4 == 3 {
			col++
			if v.hexWidth >= 80 {
				col++
			}
		}
	}
	return col
}

// Offset is the byte position at the start of a display row.
func (v *Viewer) Offset(row int) int {
	if v.Hex {
		return min(max(0, row)*v.BytesPerLine(), v.Size())
	}
	if row < 0 || len(v.starts) == 0 {
		return v.base
	}
	if row >= len(v.starts) {
		return v.base + len(v.Data)
	}
	return v.starts[row]
}

// Seek retains the requested byte even before the initial terminal layout.
func (v *Viewer) Seek(pos int) {
	pos = max(0, min(pos, v.Size()))
	if v.Hex {
		v.Top = pos / v.BytesPerLine()
		v.Cursor = min(pos, max(0, v.Size()-1))
		return
	}
	if len(v.starts) == 0 || pos < v.base || pos >= v.base+len(v.Data) {
		v.pending = &pos
		return
	}
	v.Top = max(0, sort.SearchInts(v.starts, pos+1)-1)
}

// Layout keeps a page on screen at EOF and rebuilds the text index only
// after a resize, a wrap change or a read outside the buffered region.
func (v *Viewer) Layout(width, height int) {
	rows := 0
	if v.Hex {
		v.hexWidth = max(1, width)
		if width <= 80 {
			v.bytesPerLine = max(4, 4*((width-9)/17))
		} else {
			v.bytesPerLine = max(4, 4*((width-9)/18))
		}
		rows = (v.Size() + v.BytesPerLine() - 1) / v.BytesPerLine()
		row := v.Cursor / v.BytesPerLine()
		v.Top = max(row-height+1, min(v.Top, row))
	} else {
		if !v.Wrap {
			width = -1
		}
		pos := v.Offset(v.Top)
		if v.pending != nil {
			pos = *v.pending
			v.pending = nil
		}
		if v.source != nil && (pos-v.base < windowSize/4 || v.base+len(v.Data)-pos < windowSize/4) {
			v.load(pos)
			// Keep the previous page on a failed jump. Otherwise dismissing
			// the error would trigger another read of the unreachable page.
			if v.err != nil {
				pos = v.pageStart
			}
		}
		if v.width != width {
			v.index(width)
		}
		v.Top = max(0, sort.SearchInts(v.starts, pos+1)-1)
		rows = len(v.starts)
	}
	v.Top = max(0, min(v.Top, rows-height))
	if v.Hex && v.source != nil {
		pos := v.Offset(v.Top)
		if pos < v.base || v.Offset(v.Top+height) > v.base+len(v.Data) {
			v.load(pos)
			// The hex cursor also determines which page the next redraw needs.
			if v.err != nil {
				v.Seek(v.pageStart)
			}
		}
	}
	v.pageStart = v.Offset(v.Top)
}

// Row formats just one visible line. Hex output includes printable ASCII.
func (v *Viewer) Row(i int) string {
	start, end := v.Offset(i), v.Offset(i+1)
	if start >= end {
		return ""
	}
	if start < v.base || end > v.base+len(v.Data) {
		return ""
	}
	text := v.Data[start-v.base : end-v.base]
	if !v.Hex {
		text = strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
		if v.Format && strings.ContainsRune(text, '\b') {
			// nroff prints over a previous character using a backspace.
			runes := []rune{}
			for _, r := range text {
				if r == '\b' {
					if len(runes) > 0 {
						runes = runes[:len(runes)-1]
					}
				} else {
					runes = append(runes, r)
				}
			}
			return string(runes)
		}
		if v.source != nil {
			text = strings.Map(func(r rune) rune {
				if r < 32 && r != '\t' {
					return '.'
				}
				return r
			}, text)
		}
		return text
	}
	// A complete four-byte group has a separator even at EOF unless
	// it reaches the ASCII column. Both columns use the same source byte.
	var grouped, ascii strings.Builder
	for i, c := range []byte(text) {
		fmt.Fprintf(&grouped, "%02X", c)
		if i+1 < v.BytesPerLine() {
			grouped.WriteByte(' ')
			if i%4 == 3 {
				if v.hexWidth >= 80 {
					grouped.WriteRune('│')
				}
				grouped.WriteByte(' ')
			}
		}
		if c < 32 || c > 126 {
			c = '.'
		}
		ascii.WriteByte(c)
	}
	return fmt.Sprintf("%08X %-*s%s", start, max(0, v.HexTextStart()-9), grouped.String(), ascii.String())
}
