package editor

import "strings"

// Bracket counts nested pairs of the same kind in either direction.
// Painting bounds the scan to avoid walking a large file on every key.
// An explicit jump passes zero to search the entire document.
func (b *Buffer) Bracket(limit int) int {
	if b.Pos >= len(b.Text) {
		return -1
	}
	const pairs = "()[]{}"
	ch := b.Text[b.Pos]
	i := strings.IndexByte(pairs, ch)
	if i < 0 {
		return -1
	}
	match, step := pairs[i^1], 1
	if i%2 != 0 {
		step = -1
	}
	depth := 1
	for at := b.Pos + step; at >= 0 && at < len(b.Text); at += step {
		if limit > 0 && (at-b.Pos)*step > limit {
			break
		}
		switch b.Text[at] {
		case ch:
			depth++
		case match:
			depth--
			if depth == 0 {
				return at
			}
		}
	}
	return -1
}

// wordGroups follows mcedit's overlapping character classes. Unlisted
// bytes (including UTF-8 and underscores) join either neighboring class.
var wordGroups = func() [256]uint32 {
	var groups [256]uint32
	for bit, chars := range []string{"=&|<>^~ !", ":;, ", "'", "`", ".?", "\"", "( ", ") ", "{ ", "} ", "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 ", "+-*/= |<> ", "[ ", "] ", "\\#", " "} {
		for i := range chars {
			groups[chars[i]] |= 1 << bit
		}
	}
	for i, g := range groups {
		if g == 0 {
			groups[i] = ^uint32(0)
		}
	}
	groups['\t'] = groups[' ']
	return groups
}()

// Word stops at the same boundary from either side. Whitespace belongs
// to the preceding word, but crossing a line ending takes a separate step.
func (b *Buffer) Word(direction int) {
	for {
		b.Pos = b.Next(direction)
		if b.Pos == 0 || b.Pos == len(b.Text) {
			return
		}
		a, z := b.Text[b.Pos-1], b.Text[b.Pos]
		if a == '\n' || z == '\n' || z == '\r' || wordGroups[a]&wordGroups[z] == 0 ||
			(a == ' ' || a == '\t') && z != ' ' && z != '\t' {
			return
		}
	}
}

const wordDelimiters = " \t\r\n\v\f{}[]()<>=|/\\!?~-+`'\",.;:#$%^&*"

// WordBounds selects the token under the pointer, or one delimiter. MC's
// delimiters are ASCII, so scanning bytes keeps multibyte letters intact.
func (b *Buffer) WordBounds() (int, int) {
	start, end := b.Pos, b.Pos
	if end < len(b.Text) && strings.IndexByte(wordDelimiters, b.Text[end]) >= 0 {
		return start, b.Next(1)
	}
	for start > 0 && strings.IndexByte(wordDelimiters, b.Text[start-1]) < 0 {
		start--
	}
	for end < len(b.Text) && strings.IndexByte(wordDelimiters, b.Text[end]) < 0 {
		end++
	}
	return start, end
}
