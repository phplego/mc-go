package editor

import (
	"bytes"
	"strings"
)

// EditText wraps only interactive typing and deletion. Search replacements
// and copied blocks must keep the exact text supplied by their caller.
// Build one change for the edit and its reflow so undo restores both.
func (b *Buffer) EditText(start, end int, text string) {
	if start == end && text == "" {
		return
	}
	if b.newline == "" || b.WrapLength <= 0 || !b.AutoParagraph && !b.Typewriter || strings.ContainsAny(text+b.Text[start:end], "\r\n") {
		b.Replace(start, end, text)
		return
	}
	left, right := b.Line()
	if start < left || end > right {
		b.Replace(start, end, text)
		return
	}
	if b.Typewriter {
		prefix := b.Text[left:start] + text
		if text != "" && b.Columns(prefix) >= b.WrapLength {
			// MC splits after the last blank, keeping the blank on the first line.
			split := strings.LastIndexAny(prefix, " \t") + 1
			if split == 0 {
				split = len(prefix)
			}
			b.Replace(left, end, prefix[:split]+b.newline+prefix[split:])
		} else {
			b.Replace(start, end, text)
		}
		return
	}
	b.reflow(left, right, start, end, text, false)
}

// FormatParagraph applies the configured margin even if automatic wrapping
// is disabled. A blank line separates paragraphs and must never join them.
func (b *Buffer) FormatParagraph() {
	left, right := b.Line()
	if b.WrapLength <= 0 || b.newline == "" || strings.TrimSpace(b.Text[left:right]) == "" {
		return
	}
	b.reflow(left, right, b.Pos, b.Pos, "", true)
}

// paragraphBoundary tests adjacent lines for Alt+P. MC treats a leading
// dash or dot as a marker except for a horizontal rule or an ellipsis.
func (b *Buffer) paragraphBoundary(line string, manual bool) bool {
	line = strings.TrimLeft(line, " \t\r\n")
	if line == "" {
		return true
	}
	if !manual {
		return false
	}
	switch line[0] {
	case '-':
		return !strings.HasPrefix(line, "---")
	case '.':
		return !strings.HasPrefix(line, "...")
	}
	return strings.IndexByte(b.StopFormatChars, line[0]) >= 0
}

// reflow incorporates an optional edit before wrapping. Both paths use one
// undo entry and map the cursor through the same newline normalization.
func (b *Buffer) reflow(left, right, start, end int, text string, manual bool) {
	// Blank lines delimit a paragraph. Preserve separators byte-for-byte:
	// a soft line break replaces exactly one space, and can turn back into it.
	for left > 0 {
		prev := strings.LastIndexByte(b.Text[:left-1], '\n') + 1
		if b.paragraphBoundary(b.Text[prev:left], manual) {
			break
		}
		left = prev
	}
	for strings.HasPrefix(b.Text[right:], b.newline) {
		line, _, _ := strings.Cut(b.Text[right+len(b.newline):], "\n")
		line = strings.TrimSuffix(line, "\r")
		if b.paragraphBoundary(line, manual) {
			break
		}
		right += len(b.newline) + len(line)
	}
	paragraph := b.Text[left:start] + text + b.Text[end:right]
	// Automatic formatting leaves the entire paragraph alone if any line
	// starts with a configured marker. The user's edit still takes effect.
	if !manual {
		for rest := paragraph; rest != ""; {
			line, tail, _ := strings.Cut(rest, b.newline)
			rest = tail
			if len(line) > 0 && (strings.IndexByte(b.StopFormatChars, line[0]) >= 0 || line[0] == '\t') {
				b.Replace(start, end, text)
				return
			}
		}
	}
	cursor := start - left + len(text)
	// Measure the cursor in normalized bytes even in a CRLF document.
	cursor -= strings.Count(paragraph[:cursor], b.newline) * (len(b.newline) - 1)
	data := []byte(strings.ReplaceAll(paragraph, b.newline, " "))
	line := 0
	for i := 0; i < len(data); {
		if data[i] == ' ' || data[i] == '\t' {
			i++
			continue
		}
		stop := i + bytes.IndexAny(data[i:], " \t")
		if stop < i {
			stop = len(data)
		}
		if i > line && data[i-1] == ' ' && b.Columns(string(data[line:stop])) > b.WrapLength {
			data[i-1] = '\n'
			line = i
		}
		i = stop
	}
	cursor += strings.Count(string(data[:cursor]), "\n") * (len(b.newline) - 1)
	result := strings.ReplaceAll(string(data), "\n", b.newline)
	if result == b.Text[left:right] {
		return
	}
	b.Replace(left, right, result)
	b.Pos = left + cursor
	b.undo[len(b.undo)-1].to = b.Pos
}
