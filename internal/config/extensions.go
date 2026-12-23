package config

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"mc-go/internal/panel"
)

// Command chooses the first matching group. Only local paths are absolute.
// Never probe an archive member as if it were a file in the working directory.
func (c Settings) Command(path, action string) string {
	return c.matchCommand(path, action, func() []byte {
		if !filepath.IsAbs(path) {
			return nil
		}
		out, _ := exec.Command("file", "-bzL", "--", path).Output()
		return out
	})
}

// VirtualCommand lets file(1) read the member without resolving its name
// against a local directory. Open it only if a Type rule needs a probe.
func (c Settings) VirtualCommand(p *panel.Panel, name, action string) string {
	return c.matchCommand(name, action, func() []byte {
		member := filepath.Join(p.Member, name)
		var file io.ReadCloser
		var err error
		if p.Archive != nil {
			file, err = p.Archive.OpenMember(member)
		} else {
			file, err = p.Remote.Open(member)
		}
		if err != nil {
			return nil
		}
		defer file.Close()
		cmd := exec.Command("file", "-bz", "-")
		cmd.Stdin = file
		out, _ := cmd.Output()
		return out
	})
}

// matchCommand evaluates rules in their original order. A name-only
// rule can select a handler without fetching a single byte.
func (c Settings) matchCommand(path, action string, probe func() []byte) string {
	name := filepath.Base(path)
	var description string
	var probed bool
	var match map[string]string
	for _, s := range c.Extensions {
		v := s.Values
		if s.Name == "mc.ext.ini" || s.Name == "Default" || strings.HasPrefix(s.Name, "Include/") || v["Directory"] != "" {
			continue
		}
		// Regex overrides Shell. A leading dot denotes a suffix, otherwise the
		// complete filename must match (e.g. Makefile, not MyMakefile).
		switch {
		case v["Regex"] != "":
			if !extensionPattern(v, "Regex", name) {
				continue
			}
		case v["Shell"] != "":
			pattern, file := v["Shell"], name
			if v["ShellIgnoreCase"] == "true" {
				pattern, file = strings.ToLower(pattern), strings.ToLower(file)
			}
			if pattern != file && !(strings.HasPrefix(pattern, ".") && strings.HasSuffix(file, pattern)) {
				continue
			}
		default:
			if !c.GuessType || v["Type"] == "" {
				continue
			}
		}
		// Combine a name filter with Type. Cache even a failed probe for this
		// lookup so a missing file utility does not start a process per group.
		if c.GuessType && v["Type"] != "" {
			if !probed {
				probed = true
				description = strings.TrimSpace(string(probe()))
			}
			if description == "" || !extensionPattern(v, "Type", description) {
				continue
			}
		}
		match = v
		break
	}
	// Include replaces the whole group. Only a missing action inherits the
	// default, since an explicit empty value deliberately disables it.
	if group := match["Include"]; group != "" {
		match = c.extensionGroup("Include/" + group)
	}
	if command, ok := match[action]; ok {
		return command
	}
	return c.extensionGroup("Default")[action]
}

// extensionGroup resolves references regardless of section order.
func (c Settings) extensionGroup(name string) map[string]string {
	for _, s := range c.Extensions {
		if s.Name == name {
			return s.Values
		}
	}
	return nil
}

// extensionPattern decodes the INI backslash layer before matching.
func extensionPattern(v map[string]string, key, text string) bool {
	pattern := strings.ReplaceAll(v[key], `\\`, `\`)
	if v[key+"IgnoreCase"] == "true" {
		pattern = "(?i)" + pattern
	}
	ok, _ := regexp.MatchString(pattern, text)
	return ok
}

// MenuItem associates one visible shortcut and label with its script. MC's
// optional conditions are kept with the item until the active panels are
// known, because the same menu file can produce different visible entries.
type MenuItem struct {
	Width             int
	Label, Script     string
	Addition, Default string
	patterns          string
}

// ReadMenu attaches visibility and default rules to the next command.
// Indented lines belong to its script, including shell conditionals.
func ReadMenu(path string) ([]MenuItem, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var items []MenuItem
	addition, defaulting, patterns := "", "", ""
	width := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		// MC sizes the popup from the entire file, including script lines.
		col := 0
		for _, ch := range line {
			if ch == '\t' {
				col += 8 - col%8
			} else {
				col++
			}
		}
		width = max(width, min(60, col))
		text := strings.TrimSpace(line)
		if strings.HasPrefix(line, "shell_patterns=") {
			patterns = strings.TrimSpace(strings.TrimPrefix(line, "shell_patterns="))
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if len(items) == 0 {
				if text == "" || strings.HasPrefix(text, "#") {
					continue
				}
				return nil, fmt.Errorf("menu command without a label")
			}
			// MC removes the menu indentation. Keep indented comments
			// and here-document delimiters as part of the shell input.
			items[len(items)-1].Script += strings.TrimLeft(line, " \t") + "\n"
			continue
		}
		if add, def, ok := menuCondition(text); ok {
			if add != "" {
				addition = add
			}
			if def != "" {
				defaulting = def
			}
			continue
		}
		if strings.ContainsRune("+=|&", rune(line[0])) {
			return nil, fmt.Errorf("unsupported menu entry: %s", text)
		}
		items = append(items, MenuItem{Label: text, Addition: addition, Default: defaulting, patterns: patterns})
		addition, defaulting = "", ""
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("empty user menu")
	}
	for i := range items {
		items[i].Width = width
	}
	return items, scanner.Err()
}

// menuCondition splits MC's addition (+) and default (=) prefixes. Combined
// += and =+ forms use one expression for both purposes; debug '?' is ignored
// because this port has no interactive condition trace window.
func menuCondition(text string) (addition, defaulting string, ok bool) {
	if text == "" || (text[0] != '+' && text[0] != '=') {
		return "", "", false
	}
	i := 0
	for i < len(text) && (text[i] == '+' || text[i] == '=') {
		i++
	}
	if i == 0 || i == len(text) {
		return "", "", false
	}
	expr := strings.TrimSpace(text[i:])
	if strings.HasPrefix(expr, "?") {
		expr = strings.TrimSpace(expr[1:])
	}
	if expr == "" {
		return "", "", false
	}
	switch text[:i] {
	case "+":
		return expr, "", true
	case "=":
		return "", expr, true
	default:
		return expr, expr, true
	}
}

// MenuContext describes the two panels at the time a menu is opened.
// In the editor, File and Syntax describe the buffer even when another
// entry is selected on the panel behind it.
type MenuContext struct {
	Current, Other *panel.Panel
	File, Syntax   string
	ShellPatterns  bool
}

// VisibleMenu evaluates addition/default conditions in the same left-to-right
// order documented by MC. The returned index is the first matching default.
func (m MenuContext) VisibleMenu(items []MenuItem) ([]MenuItem, int) {
	visible := make([]MenuItem, 0, len(items))
	defaultIndex := -1
	for _, item := range items {
		// A menu can select regular expressions independently of panel masks.
		if item.patterns != "" {
			m.ShellPatterns = item.patterns == "1"
		}
		if item.Addition != "" && !m.menuExpression(item.Addition) {
			continue
		}
		if defaultIndex < 0 && item.Default != "" && m.menuExpression(item.Default) {
			defaultIndex = len(visible)
		}
		visible = append(visible, item)
	}
	return visible, defaultIndex
}

// menuExpression evaluates subconditions separated by | and & without
// precedence, matching MC's documented left-to-right behavior.
func (m MenuContext) menuExpression(expr string) bool {
	fields := strings.Fields(expr)
	value, next, ok := m.menuTerm(fields, 0)
	if !ok {
		return false
	}
	for next < len(fields) {
		op := fields[next]
		if op != "|" && op != "&" {
			return false
		}
		next++
		right, after, ok := m.menuTerm(fields, next)
		if !ok {
			return false
		}
		if op == "|" {
			value = value || right
		} else {
			value = value && right
		}
		next = after
	}
	return value
}

// menuTerm resolves one MC subcondition. Unsupported predicates fail closed
// so an unsafe assumption cannot expose a command unexpectedly.
func (m MenuContext) menuTerm(fields []string, start int) (bool, int, bool) {
	negate := false
	if start < len(fields) && fields[start] == "!" {
		negate, start = true, start+1
	}
	if start+1 >= len(fields) || len(fields[start]) != 1 {
		return false, start, false
	}
	which, pattern := fields[start][0], fields[start+1]
	// A backslash escapes spaces in syntax names such as Shell\ Script.
	end := start + 2
	for end < len(fields) && strings.HasSuffix(pattern, `\`) {
		pattern = strings.TrimSuffix(pattern, `\`) + " " + fields[end]
		end++
	}
	side := m.Current
	if which == 'F' || which == 'D' || which == 'T' {
		side = m.Other
	}
	if side == nil {
		return false, start, false
	}
	entry := side.Current()
	var value bool
	switch which {
	case 'f', 'F':
		if m.Syntax != "" {
			value = menuMatch(m.File, pattern, m.ShellPatterns)
		} else {
			value = entry != nil && menuMatch(entry.Name, pattern, m.ShellPatterns)
		}
	case 'y':
		// Syntax names use literal text search regardless of shell_patterns.
		value = strings.Contains(m.Syntax, pattern)
	case 'd', 'D':
		value = menuMatch(side.Path, pattern, m.ShellPatterns)
	case 't', 'T':
		value = entryType(side, pattern)
	case 'x':
		// MC tests the operand, which can be an absolute executable path.
		if !filepath.IsAbs(pattern) {
			if side.Virtual() {
				return false, start, false
			}
			pattern = filepath.Join(side.Path, pattern)
		}
		info, err := os.Stat(pattern)
		value = err == nil && info.Mode()&0111 != 0
	default:
		return false, start, false
	}
	if negate {
		value = !value
	}
	return value, end, true
}

// menuMatch follows MC's shell-pattern switch while keeping malformed rules
// false rather than turning a user menu into an accidental wildcard.
func menuMatch(name, pattern string, shellPatterns bool) bool {
	if shellPatterns {
		matched, err := filepath.Match(pattern, name)
		return err == nil && matched
	}
	matched, err := regexp.MatchString(pattern, name)
	return err == nil && matched
}

// entryType checks the link's own mode, even for links to directories.
// The t flag describes the entire panel and can match with the cursor elsewhere.
func entryType(side *panel.Panel, types string) bool {
	entry := side.Current()
	if entry == nil {
		return false
	}
	mode := entry.Stat.Mode
	kind := mode & syscall.S_IFMT
	for _, flag := range types {
		switch flag {
		case 't':
			for _, row := range side.Rows {
				if row.Marked {
					return true
				}
			}
		case 'x':
			if mode&0111 != 0 {
				return true
			}
		case 'n':
			if kind != syscall.S_IFDIR {
				return true
			}
		default:
			if want := map[rune]uint32{'r': syscall.S_IFREG, 'd': syscall.S_IFDIR, 'l': syscall.S_IFLNK, 'c': syscall.S_IFCHR, 'b': syscall.S_IFBLK, 'f': syscall.S_IFIFO, 's': syscall.S_IFSOCK}[flag]; want != 0 && uint32(kind) == want {
				return true
			}
		}
	}
	return false
}
