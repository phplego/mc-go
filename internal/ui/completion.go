package ui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// completionState keeps a repeated Alt+Tab on the same word predictable.
// Editing the field clears this state in Field.Edit before the next search.
type completionState struct {
	start, end int
	word       string
	candidates []string
}

// Complete inserts one shell-safe filename or command completion at the
// cursor. Ambiguous names grow to their common prefix first; a subsequent
// unchanged Alt+Tab is reported as a no-op so the caller can open a chooser.
// This deliberately completes only the current word, leaving the command
// line and any text after the cursor untouched.
func (f *Field) Complete(cwd string) bool {
	start := completionStart(f.text, f.pos)
	word := string(f.text[start:f.pos])
	state := f.completion
	if state == nil || state.start != start || state.end != f.pos || state.word != word {
		candidates := completionCandidates(word, cwd, commandPosition(f.text, start))
		if len(candidates) == 0 {
			return false
		}
		state = &completionState{start: start, end: f.pos, word: word, candidates: candidates}
		f.completion = state
	}

	replacement := commonPrefix(state.candidates)
	if len(state.candidates) == 1 {
		replacement = state.candidates[0]
	}
	if replacement == word {
		return false
	}

	f.text = append(append(append([]rune{}, f.text[:start]...), []rune(replacement)...), f.text[f.pos:]...)
	f.pos = start + len([]rune(replacement))
	state.start, state.end, state.word = start, f.pos, replacement
	return true
}

// CompletionChoices returns the ambiguous candidates from the last lookup.
// Returning a copy keeps the field's completion state private to the editor.
func (f *Field) CompletionChoices() []string {
	if f.completion == nil || len(f.completion.candidates) < 2 {
		return nil
	}
	return append([]string(nil), f.completion.candidates...)
}

// ApplyCompletion replaces the current completion word with a chosen entry.
// The popup uses this method after Enter, so the command line never needs to
// reconstruct shell quoting or infer the word boundary a second time.
func (f *Field) ApplyCompletion(candidate string) bool {
	if f.completion == nil || candidate == "" {
		return false
	}
	start := f.completion.start
	if start < 0 || start > len(f.text) {
		return false
	}
	f.text = append(append(append([]rune{}, f.text[:start]...), []rune(candidate)...), f.text[f.pos:]...)
	f.pos = start + len([]rune(candidate))
	f.completion = nil
	f.initial = false
	return true
}

// completionStart finds a shell word boundary while preserving quoted and
// backslash-escaped spaces in filenames such as `notes/my\\ file`.
func completionStart(text []rune, pos int) int {
	quote := rune(0)
	escaped := false
	start := 0
	for i := 0; i < pos; i++ {
		ch := text[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if unicode.IsSpace(ch) || strings.ContainsRune(";|<>", ch) {
			start = i + 1
		}
	}
	return start
}

// commandPosition identifies the first word after the shell command
// separators. PATH completion is preferred there, followed by local names.
func commandPosition(text []rune, start int) bool {
	prefix := strings.TrimSpace(string(text[:start]))
	if prefix == "" {
		return true
	}
	return strings.HasSuffix(prefix, ";") || strings.HasSuffix(prefix, "|") || strings.HasSuffix(prefix, "&")
}

// completionCandidates returns escaped names in stable display order. Local
// names are used for arguments, while executable PATH entries are commands.
func completionCandidates(word, cwd string, command bool) []string {
	if prefix, braced := environmentPrefix(word); prefix != "" {
		return environmentCandidates(prefix, braced)
	}
	base := word
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	base = strings.Trim(base, "'\"")
	base = strings.ReplaceAll(base, `\ `, " ")
	dirPart := ""
	if i := strings.LastIndex(word, "/"); i >= 0 {
		dirPart = word[:i+1]
	}
	dir := cwd
	if dirPart != "" {
		pathPart := strings.Trim(dirPart, "'\"")
		if strings.HasPrefix(pathPart, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				pathPart = filepath.Join(home, strings.TrimPrefix(pathPart, "~/"))
			}
		}
		if filepath.IsAbs(pathPart) {
			dir = pathPart
		} else {
			dir = filepath.Join(cwd, pathPart)
		}
	}
	var names []string
	if command && dirPart == "" {
		seen := map[string]bool{}
		for _, path := range filepath.SplitList(os.Getenv("PATH")) {
			entries, err := os.ReadDir(path)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if seen[entry.Name()] || !strings.HasPrefix(entry.Name(), base) || entry.IsDir() {
					continue
				}
				if info, err := entry.Info(); err == nil && info.Mode().Perm()&0111 != 0 {
					seen[entry.Name()] = true
					names = append(names, entry.Name())
				}
			}
		}
	}
	if len(names) == 0 {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), base) {
				continue
			}
			name := shellEscape(entry.Name())
			if entry.IsDir() {
				name += "/"
			}
			names = append(names, dirPart+name)
		}
	}
	sort.Strings(names)
	return names
}

// environmentPrefix recognises the two shell spellings that MC completes.
// A path separator ends variable completion because it starts a filename.
func environmentPrefix(word string) (string, bool) {
	if !strings.HasPrefix(word, "$") || strings.ContainsAny(word, "/\\") {
		return "", false
	}
	name := strings.TrimPrefix(word, "$")
	braced := strings.HasPrefix(name, "{")
	if braced {
		name = strings.TrimPrefix(name, "{")
	}
	return name, braced
}

// environmentCandidates lists names from the process environment without
// expanding values. Completion should only edit the command line; the shell
// remains responsible for interpreting the selected variable later.
func environmentCandidates(prefix string, braced bool) []string {
	names := make([]string, 0)
	seen := make(map[string]bool)
	for _, value := range os.Environ() {
		name, _, ok := strings.Cut(value, "=")
		if !ok || seen[name] || !strings.HasPrefix(name, prefix) {
			continue
		}
		seen[name] = true
		if braced {
			names = append(names, "${"+name+"}")
		} else {
			names = append(names, "$"+name)
		}
	}
	sort.Strings(names)
	return names
}

// shellEscape uses the same compact form users commonly type in MC. Existing
// quotes are left to the caller, while spaces and shell separators are escaped.
func shellEscape(name string) string {
	var b strings.Builder
	for _, ch := range name {
		if unicode.IsSpace(ch) || strings.ContainsRune("\\;|<>&()", ch) {
			b.WriteByte('\\')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// commonPrefix keeps the first completion keystroke useful for ambiguity.
func commonPrefix(values []string) string {
	if len(values) == 0 {
		return ""
	}
	prefix := []rune(values[0])
	for _, value := range values[1:] {
		runes := []rune(value)
		n := min(len(prefix), len(runes))
		i := 0
		for i < n && prefix[i] == runes[i] {
			i++
		}
		prefix = prefix[:i]
	}
	return string(prefix)
}
