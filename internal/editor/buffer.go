// Package editor manages a UTF-8 document independently of the terminal.
package editor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"mc-go/internal/syntax"
)

// Buffer stores byte offsets at rune boundaries. The original bytes also
// serve as a baseline for detecting edits made by another program.
type Buffer struct {
	// AskLock enables MC file locks for an interactive editor. Return true
	// to take over a live lock or false to keep editing without ownership.
	AskLock func(file, owner string, pid int) bool
	// AskDetach decides whether quick save should break a hard link.
	AskDetach func() (detach, proceed bool)
	shared    os.FileInfo
	locked    os.FileInfo
	writeBack func(original, text string, create bool) error
	Column    bool
	Extra     int // Virtual cells beyond the physical end of the line.
	Options
	desired                   int
	modified                  bool
	Syntax                    *syntax.Highlighter
	Bookmarks                 map[int]bool
	MarkEnd                   int
	Path, Text                string
	original, target, newline string
	Pos, Top, Left            int
	Overwrite                 bool
	newFile                   bool
	Anchor                    int
	undo, redo                []change
	replay, boundary          bool
}

// change retains only the replaced region for undo and redo.
type change struct {
	at            int
	before, after string
	from, to      int
	group         int
	joined        bool // Undo continues through this change to the previous key.
}

// Open refuses binary input and resolves a symbolic link once so that a save
// replaces its target and leaves the link itself intact.
func Open(path string) (*Buffer, error) {
	if path == "" {
		return &Buffer{newFile: true, newline: "\n", Anchor: -1, MarkEnd: -1}, nil
	}
	// A new name remains absent until Save publishes the finished buffer.
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		parent, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		return &Buffer{Path: path, target: filepath.Join(parent, filepath.Base(path)), newFile: true, newline: "\n", Anchor: -1, MarkEnd: -1}, nil
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("only regular files can be edited")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	b, err := FromBytes(path, data, nil)
	if err == nil {
		b.target = target
	}
	return b, err
}

// FromBytes shares text validation and newline detection with local files.
// A nil slice denotes a missing file. An existing empty file has a
// non-nil, zero-length slice and must still be checked before replacement.
func FromBytes(path string, data []byte, writeBack func(original, text string, create bool) error) (*Buffer, error) {
	text := string(data)
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, errors.New("binary data: use F3 to view this file")
	}
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	return &Buffer{Path: path, newFile: data == nil, writeBack: writeBack, Text: text, original: text, newline: nl, Anchor: -1, MarkEnd: -1}, nil
}

// Modified drives the status bar and exit prompt even after typing and
// deleting the same character. A clean save clears this editing flag.
func (b *Buffer) Modified() bool { return b.modified || b.Dirty() }

// Dirty compares actual bytes to avoid replacing an unchanged file.
func (b *Buffer) Dirty() bool { return b.Text != b.original }

// Save refuses stale data and hard links because
// replacing one link would unexpectedly split a shared file.
func (b *Buffer) Save() error { return b.saveTo(b) }

// write publishes the bytes only after checking the original snapshot.
// Advisory locks cannot prevent changes made by non-cooperating writers.
func (b *Buffer) write() error {
	if b.Path == "" {
		return errors.New("missing file name")
	}
	if !b.newFile && !b.Dirty() {
		b.modified = false
		return nil
	}
	if b.writeBack != nil {
		if err := b.writeBack(b.original, b.Text, b.newFile); err != nil {
			return err
		}
		b.original, b.modified, b.newFile = b.Text, false, false
		return nil
	}
	var info os.FileInfo
	var err error
	if !b.newFile {
		info, err = os.Lstat(b.target)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("cannot replace a special file")
		}
		quick := b.SaveMode == QuickSave
		if quick && info.Sys().(*syscall.Stat_t).Nlink > 1 && (b.shared == nil || !os.SameFile(info, b.shared)) {
			if b.AskDetach == nil {
				return errors.New("hard link requires a save decision")
			}
			detach, ok := b.AskDetach()
			if !ok {
				return ErrSaveCancelled
			}
			quick = !detach
		}
		if quick {
			if err := b.quickSave(info); err != nil {
				return err
			}
			if info.Sys().(*syscall.Stat_t).Nlink > 1 {
				b.shared = info
			} else {
				b.shared = nil
			}
			b.original, b.modified = b.Text, false
			return nil
		}
	}
	f, err := os.CreateTemp(filepath.Dir(b.target), ".mc-go-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(b.Text)
	if err == nil && !b.newFile {
		err = f.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if b.newFile {
		// Link fails if another program created the name while we were editing.
		if err = os.Link(f.Name(), b.target); err != nil {
			return err
		}
		b.newFile = false
		b.original = b.Text
		b.modified = false
		return nil
	}
	if current, err := os.Lstat(b.target); err != nil || !os.SameFile(info, current) {
		return errors.New("file replaced during save")
	}
	if err := b.checkOriginal(); err != nil {
		return err
	}
	if b.SaveMode == BackupSave {
		if err := b.backup(f.Name()); err != nil {
			return err
		}
	}
	if err = os.Rename(f.Name(), b.target); err != nil {
		return err
	}
	b.original = b.Text
	b.modified = false
	return nil
}

// DisplayLine includes the visible ^M in a DOS line. End and vertical
// cursor movement stop at LF, after both cells of the marker.
func (b *Buffer) DisplayLine() (int, int) {
	start := strings.LastIndexByte(b.Text[:b.Pos], '\n') + 1
	if i := strings.IndexByte(b.Text[b.Pos:], '\n'); i >= 0 {
		return start, b.Pos + i
	}
	return start, len(b.Text)
}

// Line excludes the entire terminator for formatting. Never return an end
// before the cursor when it is already between the two bytes of CRLF.
func (b *Buffer) Line() (int, int) {
	start, end := b.DisplayLine()
	if end > b.Pos && end < len(b.Text) && b.Text[end-1] == '\r' {
		end--
	}
	return start, end
}

// Next moves by one character, treating CRLF as one editing unit.
func (b *Buffer) Next(direction int) int {
	if direction < 0 {
		if strings.HasSuffix(b.Text[:b.Pos], "\r\n") {
			return b.Pos - 2
		}
		_, n := utf8.DecodeLastRuneInString(b.Text[:b.Pos])
		return b.Pos - n
	}
	if strings.HasPrefix(b.Text[b.Pos:], "\r\n") {
		return b.Pos + 2
	}
	_, n := utf8.DecodeRuneInString(b.Text[b.Pos:])
	return b.Pos + n
}

// Move traverses complete lines, stopping at the shorter line's end.
func (b *Buffer) Move(lines int) {
	start, end := b.Line()
	column := b.Columns(b.Text[start:b.Pos]) + b.Extra
	b.Extra = 0
	if b.desired > 0 {
		column = b.desired
	}
	b.desired = column
	for lines != 0 {
		if lines < 0 {
			if start == 0 {
				break
			}
			b.Pos = start
			b.Pos = b.Next(-1)
			lines++
		} else {
			if end == len(b.Text) {
				break
			}
			b.Pos = end
			b.Pos = b.Next(1)
			lines--
		}
		start, end = b.Line()
	}
	b.Pos = start
	b.SetColumn(column)
}

// SetColumn seeks a display column without splitting a wide character or tab.
func (b *Buffer) SetColumn(column int) {
	start, end := b.DisplayLine()
	b.Pos = start
	for col := 0; b.Pos < end; {
		_, size := utf8.DecodeRuneInString(b.Text[b.Pos:end])
		next := b.Pos + size
		n := b.Columns(b.Text[b.Pos:next])
		if b.Text[b.Pos] == '\t' {
			n = b.TabWidth() - col%b.TabWidth()
		}
		if col+n > column {
			break
		}
		col += n
		b.Pos = next
	}
	if b.BeyondEOL && b.Pos == end {
		b.Extra = max(0, column-b.Columns(b.Text[start:end]))
	}
	// Round down if the target column lies inside leading half-tabs.
	if b.HalfTabs && b.TabWidth() > 1 && strings.Trim(b.Text[start:b.Pos], " \t") == "" {
		half := b.TabWidth() / 2
		group := b.Pos - b.Columns(b.Text[start:b.Pos])%half
		if group >= start && strings.HasPrefix(b.Text[group:], strings.Repeat(" ", half)) {
			b.Pos = group
		}
	}
}

// ResetColumn ends a series of vertical moves through shorter lines.
func (b *Buffer) ResetColumn() { b.desired = 0 }

// Insert replaces one character in overwrite mode without consuming newlines.
func (b *Buffer) Insert(text string) {
	end := b.Pos
	_, stop := b.Line()
	if text == "\n" {
		text = b.newline
		if b.AutoIndent {
			start, _ := b.Line()
			prefix := b.Text[start:b.Pos]
			text += prefix[:len(prefix)-len(strings.TrimLeft(prefix, " \t"))]
		}
	} else if b.Overwrite && end < stop {
		end = b.Next(1)
	}
	if b.Extra > 0 && !strings.HasPrefix(text, b.newline) {
		text = strings.Repeat(" ", b.Extra) + text
	}
	at := b.Pos
	lo, hi := b.Block()
	if !b.Column && !b.Persistent && hi > lo && b.MarkEnd >= 0 {
		at, end = lo, hi
	} else if at == end && at > 0 && strings.HasPrefix(b.Text[at-1:], "\r\n") {
		// Navigation can stop after the visible ^M. Insert before the
		// pair so typing at End never separates CR from LF.
		at--
		end--
	}
	b.EditText(at, end, text)
	// A space or line break separates runs of typed characters.
	if at == end && !b.Typewriter && !b.AutoParagraph && utf8.RuneCountInString(text) == 1 && !strings.ContainsAny(text, " \r\n\t") {
		b.undo[len(b.undo)-1].group = 1
	}
}

// Replace records a single user operation, including block edits.
func (b *Buffer) Replace(start, end int, text string) {
	if start == end && text == "" {
		return
	}
	c := change{at: start, before: b.Text[start:end], after: text, from: b.Pos, to: start + len(text)}
	b.record(c)
	b.redo = nil
	b.apply(c)
}

// apply updates the cursor to the end of the inserted text.
func (b *Buffer) apply(c change) {
	// Prompt before the first edit reaches the screen, including undo and
	// block operations. New names have no existing document to protect.
	if !b.modified && !b.newFile {
		b.lock()
	}
	if b.Syntax != nil {
		b.Syntax.Invalidate(c.at)
	}
	b.Extra = 0
	b.modified = true
	b.ResetColumn()
	b.shiftBookmarks(c)
	b.Text = b.Text[:c.at] + c.after + b.Text[c.at+len(c.before):]
	b.Pos = c.at + len(c.after)
	if b.Persistent && b.Anchor >= 0 && c.before == "" {
		// The block expands only for insertion strictly inside its bounds.
		if b.Anchor > c.at {
			b.Anchor += len(c.after)
		}
		if b.MarkEnd > c.at {
			b.MarkEnd += len(c.after)
		}
	} else {
		b.Unmark()
	}
}

// Replay runs a bound macro under the preceding key press. The Repeat
// dialog, unlike a bound macro, supplies its own initial boundary.
func (b *Buffer) Replay(repeat bool, run func()) {
	b.replay = true
	b.boundary = b.boundary || repeat
	defer func() { b.replay = false }()
	run()
}

// record mirrors mcedit's KEY_PRESS marker without storing empty changes.
// A macro invoked before any key has no marker to undo back to.
func (b *Buffer) record(c change) {
	c.joined = b.replay && !b.boundary
	b.boundary = false
	b.undo = append(b.undo, c)
}

// RecordMove remembers a stationary Home or End as a boundary too. It can
// start a subsequent macro without inserting an empty step into undo.
func (b *Buffer) RecordMove(from, kind int) {
	if b.Pos != from {
		b.record(change{from: from, to: b.Pos, group: kind})
		b.redo = nil
	} else if !b.replay {
		b.boundary = true
	}
}

// redoStep replays one character of a macro deletion. DeleteLine works
// to the right of the cursor first, then backspaces to the line start.
// Keep the remaining spans in the redo stack without expanding a long
// line into one change per character.
func (b *Buffer) redoStep(c change) change {
	at := c.from - c.at
	if c.after != "" || at < 0 || at > len(c.before) || c.before == "" {
		return c
	}
	rest := c
	if at == len(c.before) {
		_, n := utf8.DecodeLastRuneInString(c.before)
		rest.before = c.before[:at-n]
		rest.from -= n
		c.at, c.to, c.before = rest.from, rest.from, c.before[at-n:]
	} else {
		_, n := utf8.DecodeRuneInString(c.before[at:])
		rest.before = c.before[:at] + c.before[at+n:]
		c.at, c.to, c.before = c.from, c.from, c.before[at:at+n]
	}
	if rest.before != "" {
		b.redo = append(b.redo, rest)
	}
	return c
}

// Undo always follows a macro back to its key boundary. Group undo can
// extend that boundary across consecutive edits of the same kind.
func (b *Buffer) Undo(redo bool) {
	if redo {
		i := len(b.redo) - 1
		if i < 0 {
			return
		}
		c := b.redo[i]
		b.redo = b.redo[:i]
		if b.replay || c.joined {
			c = b.redoStep(c)
		}
		b.record(c)
		b.restore(c)
		return
	}
	for len(b.undo) > 0 {
		start := len(b.undo) - 1
		for start >= 0 && b.undo[start].joined {
			start--
		}
		if start < 0 {
			return
		} // No preceding key press in this document.
		group := b.undo[start].group
		for len(b.undo) > start {
			i := len(b.undo) - 1
			c := b.undo[i]
			b.undo = b.undo[:i]
			b.redo = append(b.redo, c)
			c.before, c.after = c.after, c.before
			c.to = c.from
			b.restore(c)
		}
		if !b.GroupUndo || group == 0 || start == 0 || b.undo[start-1].group != group {
			return
		}
	}
}

// restore also handles movement-only records without changing the text.
func (b *Buffer) restore(c change) {
	if c.before != "" || c.after != "" {
		b.apply(c)
	}
	b.Pos = c.to
}

// Block returns either the live selection or the range fixed by a second F3.
func (b *Buffer) Block() (int, int) {
	if b.Anchor < 0 {
		return 0, 0
	}
	end := b.MarkEnd
	if end < 0 {
		end = b.Pos
	}
	return min(b.Anchor, end), max(b.Anchor, end)
}

// Mark starts, fixes or clears a selection without moving the cursor.
func (b *Buffer) Mark() {
	switch {
	case b.Anchor < 0:
		b.Anchor = b.Pos
	case b.MarkEnd < 0:
		b.MarkEnd = b.Pos
	default:
		b.Unmark()
	}
}

// Transfer inserts a copy at the cursor. Moving rotates the intervening
// range so that the entire operation is undone as one change.
func (b *Buffer) Transfer(move bool) {
	if b.Column && b.Anchor >= 0 {
		b.editColumns(move, b.columnText())
		return
	}
	lo, hi := b.Block()
	if lo == hi {
		return
	}
	text := b.Text[lo:hi]
	if !move {
		pos := b.Pos
		b.Replace(pos, pos, text)
		if !b.CursorAfter {
			b.Pos = pos
		}
		b.undo[len(b.undo)-1].to = b.Pos
		return
	}
	if b.Pos < lo {
		pos := b.Pos
		b.Replace(pos, hi, text+b.Text[pos:lo])
		b.Pos = pos + len(text)
	} else if b.Pos > hi {
		b.Replace(lo, b.Pos, b.Text[hi:b.Pos]+text)
	}
}
