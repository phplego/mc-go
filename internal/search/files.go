package search

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// ErrContentPattern lets the dialog return focus to the offending field.
var ErrContentPattern = errors.New("Malformed regular expression")

// FileQuery separates the name filter from the optional line search.
// Both are compiled before the first directory is opened.
type FileQuery struct {
	Start, Ignore, Name, Content             string
	Recursive, Follow, SkipHidden, UseIgnore bool
	Shell, Sensitive, Charsets, First        bool
	Text                                     Options
}

// DefaultFiles matches the initial Find File checkboxes in MC.
func DefaultFiles() FileQuery {
	return FileQuery{Recursive: true, UseIgnore: true, Shell: true, Sensitive: true, Text: Options{Sensitive: true}}
}

// Hit identifies the actual target even when several hits share a filename.
// Line is one-based for content searches and zero for a name-only match.
type Hit struct {
	Path string
	Line int
}

// FileSearch belongs to a single worker. Only completed statistics are published.
type FileSearch struct {
	Ignored  int
	excluded []string
	FileQuery
	root           string
	names          *regexp.Regexp
	ContentPattern *Pattern
}

// Prepare resolves the starting directory relative to the active panel.
// Shell masks match the entire basename. Regular expressions may match a substring.
func (q FileQuery) Prepare(base string) (*FileSearch, error) {
	root := q.Start
	if root == "~" || strings.HasPrefix(root, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, strings.TrimPrefix(root, "~"))
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(base, root)
	}
	f := &FileSearch{FileQuery: q, root: filepath.Clean(root)}
	if q.UseIgnore {
		for _, part := range filepath.SplitList(q.Ignore) {
			if part != "" {
				f.excluded = append(f.excluded, filepath.Clean(part))
			}
		}
	}
	if f.Name == "" {
		if q.Shell {
			f.Name = "*"
		} else {
			f.Name = ".*"
		}
	}
	var err error
	if q.Shell {
		_, err = filepath.Match(f.Name, "")
	} else {
		pattern := f.Name
		if !q.Sensitive {
			pattern = "(?i)" + pattern
		}
		f.names, err = regexp.Compile(pattern)
	}
	if err != nil {
		return nil, errors.New("Malformed regular expression")
	}
	if q.Content != "" {
		f.ContentPattern, err = Compile(q.Content, q.Text)
		if err == ErrCharsets {
			return nil, err
		}
		if err != nil {
			return nil, ErrContentPattern
		}
	}
	return f, nil
}

// matches keeps shell wildcards and regular expressions independent.
func (f *FileSearch) matches(name string) bool {
	if f.Charsets && !utf8.ValidString(name) {
		for _, encoding := range charmap.All {
			if decoded, err := encoding.NewDecoder().String(name); err == nil && f.matchName(decoded) {
				return true
			}
		}
	}
	return f.matchName(name)
}

// matchName evaluates one decoded name with the selected case policy.
func (f *FileSearch) matchName(name string) bool {
	if f.names != nil {
		return f.names.MatchString(name)
	}
	mask := f.Name
	if !f.Sensitive {
		name, mask = strings.ToLower(name), strings.ToLower(mask)
	}
	ok, _ := filepath.Match(mask, name)
	return ok
}

// ignored treats an unqualified directory name as a path component,
// so ignoring "build" never excludes a directory named "builder".
func (f *FileSearch) ignored(path string) bool {
	for _, part := range f.excluded {
		if path == part || !filepath.IsAbs(part) && strings.HasSuffix(path, "/"+part) {
			return true
		}
	}
	return false
}

// Walk reads each directory in filesystem order before visiting children.
// Checkpoints also run on non-matches so an empty search can be cancelled.
// Only ancestors are tracked: two different links to one directory are valid.
func (f *FileSearch) Walk(proceed func() bool, emit func(Hit)) error {
	var visit func(string, []os.FileInfo) error
	visit = func(path string, parents []os.FileInfo) error {
		if !proceed() {
			return nil
		}
		dir, err := os.Open(path)
		if err != nil {
			return err
		}
		if f.Follow {
			info, err := dir.Stat()
			if err != nil {
				dir.Close()
				return err
			}
			for _, parent := range parents {
				if os.SameFile(parent, info) {
					dir.Close()
					return nil
				}
			}
			parents = append(parents, info)
		}
		entries, err := dir.ReadDir(-1)
		dir.Close()
		if err != nil {
			return err
		}
		var children []string
		for _, entry := range entries {
			if !proceed() {
				return nil
			}
			name := entry.Name()
			if f.SkipHidden && strings.HasPrefix(name, ".") {
				continue
			}
			target := filepath.Join(path, name)
			mode := entry.Type()
			// Follow controls directory traversal. A symlink to a regular
			// file can still be searched without descending into linked folders.
			link := mode&os.ModeSymlink != 0
			if link && (f.Follow || f.ContentPattern != nil) {
				if info, err := os.Stat(target); err == nil {
					mode = info.Mode()
				}
			}
			if mode.IsDir() && f.Recursive && (!link || f.Follow) {
				if f.ignored(target) {
					f.Ignored++
				} else {
					children = append(children, target)
				}
			}
			if !f.matches(name) {
				continue
			}
			if f.ContentPattern == nil {
				emit(Hit{Path: target})
			} else if mode.IsRegular() {
				f.lines(target, proceed, emit)
			}
		}
		// MC pushes subdirectories onto a stack while scanning the current level.
		for i := len(children) - 1; i >= 0; i-- {
			if !proceed() {
				break
			}
			_ = visit(children[i], parents)
		}
		return nil
	}
	// Reject non-directories before opening a user-supplied root. Opening
	// a FIFO for reading would otherwise wait for a writer indefinitely.
	info, err := os.Stat(f.root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Search root is not a directory")
	}
	return visit(f.root, nil)
}

// lines streams a regular file without a fixed maximum line length.
// Multiple matches on one line produce one navigable result.
func (f *FileSearch) lines(path string, proceed func() bool, emit func(Hit)) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	for number := 1; proceed(); number++ {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimSuffix(line, "\n")
			if start, _ := f.ContentPattern.Find(line, 0, len(line), false); start >= 0 {
				emit(Hit{path, number})
				if f.First {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}
