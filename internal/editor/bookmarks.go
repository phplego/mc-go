package editor

import "strings"

// ToggleBookmark marks the current physical line without changing the file.
func (b *Buffer) ToggleBookmark() {
	row := strings.Count(b.Text[:b.Pos], "\n")
	if b.Bookmarks[row] {
		delete(b.Bookmarks, row)
		return
	}
	if b.Bookmarks == nil {
		b.Bookmarks = make(map[int]bool)
	}
	b.Bookmarks[row] = true
}

// JumpBookmark stops at the closest marked line in the requested direction.
// Move preserves the column and clips it on a shorter line.
func (b *Buffer) JumpBookmark(direction int) {
	row := strings.Count(b.Text[:b.Pos], "\n")
	best := 0
	for mark := range b.Bookmarks {
		delta := (mark - row) * direction
		if delta > 0 && (best == 0 || delta < best) {
			best = delta
		}
	}
	if best != 0 {
		b.Move(best * direction)
	}
}

// shiftBookmarks follows line splits and joins through edits, undo and redo.
// Build a fresh set so a moved mark cannot overwrite one still to be moved.
func (b *Buffer) shiftBookmarks(c change) {
	if len(b.Bookmarks) == 0 {
		return
	}
	removed, added := strings.Count(c.before, "\n"), strings.Count(c.after, "\n")
	if removed == 0 && added == 0 {
		return
	}
	first := strings.Count(b.Text[:c.at], "\n")
	next := make(map[int]bool)
	for row := range b.Bookmarks {
		switch {
		case row <= first:
			next[row] = true
		case row > first+removed:
			next[row+added-removed] = true
		}
	}
	b.Bookmarks = next
}
