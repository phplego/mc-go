// Package syntax reads mcedit's Syntax catalog and syntax definitions.
// Rules work on byte positions, independently of the terminal's cell widths.
package syntax

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mc-go/internal/profile"
)

// directories prefers the shared user catalog over system definitions.
func directories() []string {
	return profile.ResourceDirs("syntax", profile.Share+"/syntax")
}

// UserCatalog returns the user catalog edited by both programs.
func UserCatalog() (string, error) {
	data, err := profile.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(data, "syntax", "Syntax"), nil
}

// Source resolves the catalog and each include independently. A user can
// override one language without copying the system catalog.
func Source(name string) (string, error) {
	if filepath.IsAbs(name) {
		return name, nil
	}
	for _, dir := range directories() {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			return path, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("%s: %w", name, os.ErrNotExist)
}

// catalog scans in file order. A manual selection bypasses both expressions.
// Listing names does not load any of the individual language files.
func catalog(path, text, name string, list *[]string) (*Highlighter, error) {
	file, err := Source("Syntax")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	first, _, _ := strings.Cut(text[:min(255, len(text))], "\n")
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		a := strings.Fields(line)
		if len(a) < 3 || a[0] != "file" {
			continue
		}
		title := decode(a[2], false)
		if list != nil {
			*list = append(*list, title)
			continue
		}
		if name != "" {
			if title != name {
				continue
			}
		} else {
			// The catalog uses regexes after MC's own quoting layer is removed.
			match, err := regexp.MatchString(decode(a[1], false), path)
			if err == nil && !match && len(a) > 3 {
				match, err = regexp.MatchString(decode(a[3], false), first)
			}
			if err != nil {
				return nil, fmt.Errorf("%s:%d: %w", file, i+1, err)
			}
			if !match {
				continue
			}
		}
		h := &Highlighter{Name: title}
		const word = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789"
		p := parser{h: h, left: word, right: word, defs: make(map[string][]string)}
		if err := p.read(file, lines[i+1:], i+1); err != nil {
			return nil, err
		}
		if len(h.contexts) == 0 {
			return nil, fmt.Errorf("%s: missing default context", title)
		}
		return h, nil
	}
	return nil, nil
}

// Names rereads the catalog when the picker opens, including local edits.
func Names() ([]string, error) {
	var names []string
	_, err := catalog("", "", "", &names)
	slices.Sort(names)
	return names, err
}

// Load uses automatic detection for an empty name. No matching rules means
// plain text, which also keeps the editor usable without MC installed.
func Load(path, text, name string) (*Highlighter, error) { return catalog(path, text, name, nil) }

// parser holds directives that affect subsequent rules only.
type parser struct {
	h           *Highlighter
	left, right string
	defs        map[string][]string
	includes    []string
}

// read preserves context and definitions across includes. Reject recursion
// rather than letting a malformed personal rule exhaust the stack.
func (p *parser) read(file string, lines []string, offset int) error {
	if slices.Contains(p.includes, file) {
		return fmt.Errorf("recursive include: %s", file)
	}
	p.includes = append(p.includes, file)
	defer func() { p.includes = p.includes[:len(p.includes)-1] }()
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if p.h.fold {
			// Match the byte-oriented folding used for document text.
			b := []byte(line)
			for i, ch := range b {
				if ch >= 'A' && ch <= 'Z' {
					b[i] += 'a' - 'A'
				}
			}
			line = string(b)
		}
		a := strings.Fields(line)
		if a[0] == "file" {
			break
		}
		for i := range a {
			a[i] = decode(a[i], true)
		}
		if err := p.rule(a[0], a[1:]); err != nil {
			return fmt.Errorf("%s:%d: %w", file, offset+i+1, err)
		}
	}
	return nil
}

// take consumes an optional modifier only where MC permits it.
func take(a *[]string, s string) bool {
	if len(*a) == 0 || (*a)[0] != s {
		return false
	}
	*a = (*a)[1:]
	return true
}

// rule parses a single directive. Context boundaries share the whole-word
// sets but may have independent line-start requirements.
func (p *parser) rule(kind string, a []string) error {
	h := p.h
	bad := fmt.Errorf("invalid %s directive", kind)
	switch kind {
	case "include":
		if len(a) != 1 {
			return bad
		}
		file, err := Source(a[0])
		if err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		return p.read(file, strings.Split(string(data), "\n"), 0)
	case "define":
		if len(a) < 2 {
			return bad
		}
		p.defs[a[0]] = a[1:]
		return nil
	case "caseinsensitive":
		h.fold = true
		return nil
	case "spellcheck":
		return nil // Spelling does not change syntax colors.
	case "wholechars":
		switch {
		case len(a) == 1:
			p.left, p.right = a[0], a[0]
		case len(a) == 2 && a[0] == "left":
			p.left = a[1]
		case len(a) == 2 && a[0] == "right":
			p.right = a[1]
		default:
			return bad
		}
		return nil
	case "keyword", "context":
	default:
		return bad
	}
	var c *context
	if len(h.contexts) > 0 {
		c = h.contexts[len(h.contexts)-1]
	}
	if c == nil {
		if kind != "context" || !take(&a, "default") {
			return bad
		}
		c = &context{}
		h.contexts = append(h.contexts, c)
	} else {
		exclusive := kind == "context" && take(&a, "exclusive")
		var m pattern
		switch {
		case take(&a, "whole"):
			m.left, m.right = p.left, p.right
		case take(&a, "wholeleft"):
			m.left = p.left
		case take(&a, "wholeright"):
			m.right = p.right
		}
		m.start = take(&a, "linestart")
		if len(a) == 0 || a[0] == "" {
			return bad
		}
		m.text, a = a[0], a[1:]
		if kind == "keyword" {
			color, err := p.color(a, c.color)
			if err != nil {
				return err
			}
			c.add(keyword{m, color})
			return nil
		}
		c = &context{open: m, exclusive: exclusive}
		m.start = take(&a, "linestart")
		if len(a) == 0 || a[0] == "" {
			return bad
		}
		m.text, a = a[0], a[1:]
		c.close = m
		h.contexts = append(h.contexts, c)
	}
	var err error
	c.color, err = p.color(a, Color{})
	return err
}

// color inherits omitted keyword fields from the context. Explicit default
// requests the editor palette instead. A slash separates legacy color names.
func (p *parser) color(a []string, base Color) (Color, error) {
	i := 0
	for _, v := range a {
		fields := p.defs[v]
		if fields == nil {
			fields = []string{v}
		}
		for _, f := range fields {
			if i == len(base) {
				return base, errors.New("too many color fields")
			}
			f, _, _ = strings.Cut(f, "/")
			if f == "default" {
				f = ""
			}
			base[i] = strings.ReplaceAll(f, string(plus), "+")
			i++
		}
	}
	return base, nil
}
