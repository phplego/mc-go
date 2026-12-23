package syntax

import "strings"

// Escaped punctuation remains literal. MC uses four private byte values for
// operators so a literal asterisk and a wildcard never become ambiguous.
const (
	star byte = iota + 1
	plus
	bracket
	brace
)

// decode removes MC's quoting layer before regex or rule interpretation.
// Catalog expressions keep their own regex operators.
func decode(raw string, rule bool) string {
	var out strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' {
			i++
			if i == len(raw) {
				break
			}
			c = raw[i]
			switch c {
			case 's':
				c = ' '
			case 't':
				c = '\t'
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case '[', ']':
				if rule {
					c = bracket
				}
			case '{', '}':
				if rule {
					c = brace
				}
			}
		} else if rule {
			switch c {
			case '*':
				c = star
			case '+':
				c = plus
			}
		}
		out.WriteByte(c)
	}
	return out.String()
}

// pattern captures the word boundaries in force at its definition.
type pattern struct {
	text, left, right string
	start             bool
}

// input records the furthest byte consulted, including failed matches.
// MC treats both edges of the document as line breaks.
type input struct {
	text    string
	fold    bool
	through int
}

// at folds ASCII only. Lowercasing Unicode could change byte offsets.
func (s *input) at(i int) byte {
	s.through = max(s.through, i)
	if i < 0 || i >= len(s.text) {
		return '\n'
	}
	c := s.text[i]
	if s.fold && c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// match returns an exclusive byte offset, or -1 on mismatch. MC wildcards
// consume their following delimiter and do not perform regex backtracking.
func (p pattern) match(s *input, pos int) int {
	prev := s.at(pos - 1)
	if p.start && prev != '\n' || strings.IndexByte(p.left, prev) >= 0 {
		return -1
	}
	i := pos
	for j := 0; j < len(p.text); j++ {
		op := p.text[j]
		switch op {
		case star, plus:
			j++
			var stop byte
			if j < len(p.text) {
				stop = p.text[j]
			}
			// A star stops at the first delimiter. A plus remembers the last
			// delimiter within the word, except for paired forms such as @+@.
			last := -1
			for {
				c := s.at(i)
				boundary := p.right != "" && strings.IndexByte(p.right, c) < 0
				if op == star {
					// A trailing star consumes the word separator too.
					if stop == 0 && boundary || c == stop {
						i++
						break
					}
					if c == '\n' {
						return -1
					}
				} else {
					if c == stop {
						last = i
						if stop == p.text[0] && j+1 == len(p.text) {
							i++
							break
						}
					}
					if last >= 0 && j < len(p.text) && strings.IndexByte(p.text[j+1:], c) >= 0 {
						i++
						break
					}
					if boundary || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
						if stop == 0 {
							break
						}
						if last < 0 {
							return -1
						}
						i = last + 1
						break
					}
				}
				i++
			}
		case bracket, brace:
			// Braces match exactly one member. Brackets match a run, leaving
			// one byte for a following literal that also belongs to the set.
			end := strings.IndexByte(p.text[j+1:], op)
			if end < 0 {
				return -1
			}
			set := p.text[j+1 : j+1+end]
			j += end + 1
			if op == brace {
				if strings.IndexByte(set, s.at(i)) < 0 {
					return -1
				}
				i++
			} else {
				begin := i
				for strings.IndexByte(set, s.at(i)) >= 0 && i < len(s.text) {
					i++
				}
				if i > begin && j+1 < len(p.text) && p.text[j+1] == s.at(i-1) {
					i--
				}
			}
		default:
			if s.at(i) != op {
				return -1
			}
			i++
		}
	}
	if i == pos || p.right != "" && strings.IndexByte(p.right, s.at(i)) >= 0 {
		return -1
	}
	return i
}
