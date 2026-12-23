package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/editor"
	"mc-go/internal/profile"
	"mc-go/internal/ui"
)

// location follows MC's line;column;offset record. Viewers store -1 as
// the line number because they resume by byte offset, including in hex mode.
type location struct{ line, col, offset int }

// filePosition uses line and display column to survive edits that change
// the byte length of lines preceding the editor cursor.
func (a *session) filePosition(b *editor.Buffer, save bool) {
	if !b.SavePosition {
		return
	}
	if save {
		start, _ := b.Line()
		pos := location{1 + strings.Count(b.Text[:start], "\n"), b.Columns(b.Text[start:b.Pos]), b.Pos}
		a.position(b.Path, &pos)
	} else if pos := a.position(b.Path, nil); pos.line > 0 && pos.col >= 0 {
		b.Pos = lineOffset(b.Text, pos.line)
		b.SetColumn(pos.col)
	}
}

// position reads a record when next is nil. On save, merge with the latest
// file to preserve bookmarks and entries written by another session.
func (a *session) position(name string, next *location) (pos location) {
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return
	}
	path := positionPath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		// MC 4.8.33 merges positions from the previous file. With no
		// file to merge, the first close only creates an empty filepos.
		if next != nil && os.IsNotExist(err) {
			_ = config.WriteProfileFile(path, "")
		}
		return
	}
	key := name + " "
	var records []string
	var bookmarks string
	for _, record := range strings.Split(string(raw), "\n") {
		if value, ok := strings.CutPrefix(record, key); ok && !strings.Contains(value, " ") {
			if next == nil {
				fmt.Sscanf(value, "%d;%d;%d", &pos.line, &pos.col, &pos.offset)
				return
			}
			// MC stores editor bookmarks after the three cursor coordinates.
			// Leave that suffix intact even when the cursor moves to byte zero.
			if parts := strings.SplitN(value, ";", 4); len(parts) == 4 {
				bookmarks = ";" + parts[3]
			}
		} else if next != nil && record != "" {
			records = append(records, record)
		}
	}
	if next == nil {
		return
	}
	// Only a plain position at the start of the file can be dropped.
	if next.line == -1 || next.offset != 0 || bookmarks != "" {
		record := fmt.Sprintf("%s%d;%d;%d%s", key, next.line, next.col, next.offset, bookmarks)
		records = append([]string{record}, records...)
	}
	// Keep the newest entries first and honor the shared MC limit.
	if limit := a.settings.FilePositionLimit; limit > 0 && len(records) > limit {
		records = records[:limit]
	}
	data := strings.Join(records, "\n")
	if data != "" {
		data += "\n"
	}
	if data != string(raw) {
		// A read-only profile must not prevent closing a document.
		_ = config.WriteProfileFile(path, data)
	}
	return
}

// positionPath is shared by cursor restoration and the editor's History list.
func positionPath() string {
	root, err := profile.DataDir()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "filepos")
}

// editorHistory splits at the last space because paths can contain spaces.
// The position file already lists the most recently used document first.
func (d *document) editorHistory() {
	raw, _ := os.ReadFile(positionPath())
	var paths []string
	for _, line := range strings.Split(string(raw), "\n") {
		if i := strings.LastIndexByte(line, ' '); i > 0 {
			paths = append(paths, line[:i])
		}
	}
	if len(paths) > 0 {
		d.history = ui.FileHistory(paths)
	}
}
