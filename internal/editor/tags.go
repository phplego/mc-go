package editor

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Target stores a line rather than a byte offset: TAGS files and mcedit's
// back/forward history both number lines from one.
type Target struct {
	Path string
	Line int
}

// Prefix returns the part of the identifier before the cursor. MC accepts
// a partial name, but never starts a lookup with a digit or a delimiter.
func (b *Buffer) Prefix() string {
	start := strings.LastIndexAny(b.Text[:b.Pos], wordDelimiters) + 1
	if start == b.Pos || b.Text[start] >= '0' && b.Text[start] <= '9' {
		return ""
	}
	return b.Text[start:b.Pos]
}

// Definitions searches only the nearest TAGS, starting in MC's working
// directory. Keep file order and read one record at a time on large projects.
func Definitions(dir, prefix string) ([]string, []Target) {
	if prefix == "" || !filepath.IsAbs(dir) || strings.Contains(dir, "://") {
		return nil, nil
	}
	for {
		file, err := os.Open(filepath.Join(dir, "TAGS"))
		if err == nil {
			defer file.Close()
			return readTags(bufio.NewScanner(file), dir, prefix)
		}
		parent := filepath.Dir(dir)
		if !os.IsNotExist(err) || parent == dir {
			return nil, nil
		}
		dir = parent
	}
}

// readTags handles both etags forms: a source fragment followed by DEL
// and a line number, or an explicit symbol between DEL and SOH.
func readTags(s *bufio.Scanner, dir, prefix string) (labels []string, targets []Target) {
	var file string
	for s.Scan() {
		record := s.Text()
		if record == "\f" {
			if !s.Scan() {
				break
			}
			file, _, _ = strings.Cut(s.Text(), ",")
			continue
		}
		from := strings.Index(record, prefix)
		if file == "" || from < 0 {
			continue
		}
		symbol, loc, named := strings.Cut(record[from:], "\x01")
		if named {
			_, short, ok := strings.Cut(symbol, "\x7f")
			if ok && short != "" {
				symbol = short
			}
		} else {
			symbol, loc, _ = strings.Cut(symbol, "\x7f")
		}
		number, _, _ := strings.Cut(loc, ",")
		line, err := strconv.Atoi(number)
		if err != nil || line < 1 {
			continue
		}
		path := file
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		labels = append(labels, symbol+" -> "+file+":"+number)
		targets = append(targets, Target{path, line})
	}
	return
}
