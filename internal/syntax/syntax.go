package syntax

import "strings"

// Color contains MC foreground, background and attributes. Empty components
// inherit the editor's theme. The terminal resolves them only when drawing.
type Color [3]string

// keyword belongs to exactly one context and carries its resolved color.
type keyword struct {
	pattern
	color Color
}

// context has independent opening and closing patterns. An exclusive context
// colors only the text between its delimiters.
type context struct {
	open, close pattern
	exclusive   bool
	color       Color
	words       map[byte][]*keyword
}

// add indexes literals by first byte. A leading wildcard can start anywhere,
// so its position in each candidate list must respect declaration order.
func (c *context) add(k keyword) {
	if c.words == nil {
		c.words = make(map[byte][]*keyword)
	}
	first := k.text[0]
	if first <= brace {
		for i := 0; i < 256; i++ {
			c.words[byte(i)] = append(c.words[byte(i)], &k)
		}
		return
	}
	c.words[first] = append(c.words[first], &k)
}

// state describes the active color and any pending boundary transition.
// The end offset is shared: a keyword can cover a context delimiter.
type state struct {
	current, pending, end int
	closing               bool
	word                  *keyword
}

// checkpoint holds the state immediately before the next byte to scan.
type checkpoint struct {
	state
	next, through int
}

// Highlighter belongs to one open buffer. Only visited text is indexed.
type Highlighter struct {
	Name     string
	contexts []*context
	fold     bool
	cursor   checkpoint
	saved    []checkpoint
}

// Invalidate also drops states whose earlier patterns looked ahead across
// the edit, even if those patterns failed. Called for undo and redo as well.
func (h *Highlighter) Invalidate(at int) {
	for len(h.saved) > 0 && h.saved[len(h.saved)-1].through >= at {
		h.saved = h.saved[:len(h.saved)-1]
	}
	if h.cursor.through >= at {
		h.cursor = checkpoint{}
	}
}

// At returns the color of a byte. Sequential painting consumes each byte
// once. Backward scrolling resumes from a sparse checkpoint, as in mcedit.
func (h *Highlighter) At(text string, pos int) Color {
	const interval = 512
	block := min(pos/interval, len(h.saved))
	p := &h.cursor
	if p.next > pos || p.next < block*interval {
		*p = checkpoint{}
		if block > 0 {
			*p = h.saved[block-1]
		}
	}
	s := input{text, h.fold, p.through}
	for p.next <= pos {
		h.step(&s, p.next, &p.state)
		p.next++
		p.through = s.through
		if p.next == (len(h.saved)+1)*interval {
			h.saved = append(h.saved, *p)
		}
	}
	if p.word != nil {
		return p.word.color
	}
	return h.contexts[p.current].color
}

// keyword tries rules in file order. When a keyword and its enclosing
// context both end at a newline, leave that newline for the context.
func (h *Highlighter) keyword(s *input, i int, r *state) int {
	words := h.contexts[r.current].words[s.at(i)]
	for _, k := range words {
		end := k.match(s, i)
		if end < 0 {
			continue
		}
		if end > i+1 && r.pending != 0 && strings.HasSuffix(k.text, "\n") && strings.HasSuffix(h.contexts[r.pending].close.text, "\n") {
			end--
		}
		r.word, r.end = k, end
		return end
	}
	return 0
}

// step follows mcedit's precedence: finish a keyword, try the closing
// delimiter, then compare new keywords and opening delimiters. Rechecking
// after a transition allows an escape to start at the first byte inside it.
func (h *Highlighter) step(s *input, i int, r *state) {
	ch := s.at(i)
	boundary := i == r.end
	ended := boundary && r.word != nil
	if ended || r.word != nil && s.at(i-1) == '\n' {
		r.word = nil
	}
	if r.word != nil {
		return
	}
	closed, changed := false, false
	if r.current != 0 {
		c := h.contexts[r.current]
		if !r.closing && c.close.text[0] == ch {
			if end := c.close.match(s, i); end > i {
				r.end, r.closing, closed = end, true, true
				if c.exclusive {
					r.current = 0
				}
			}
		}
		if !closed && boundary && r.closing {
			r.closing = false
			if !ended {
				r.current = 0
			}
		}
	}
	end := h.keyword(s, i, r)
	if r.current != 0 {
		return
	}
	// Exclusive boundaries are painted in the default context. Activate
	// their interior only after all bytes of the opening delimiter.
	if boundary && !closed && r.pending != 0 {
		c := h.contexts[r.pending]
		if r.closing {
			r.pending = 0
			r.closing = false
			r.word = nil
			changed = true
		} else if c.exclusive {
			r.current, r.word, changed = r.pending, nil, true
			if c.close.text[0] == ch {
				if n := c.close.match(s, i); n >= end {
					r.end, r.closing, r.current, closed = n, true, 0, true
				}
			}
		}
	}
	if !closed {
		for j, c := range h.contexts[1:] {
			if c.open.text[0] != ch {
				continue
			}
			n := c.open.match(s, i)
			if n < end {
				continue
			}
			r.end, r.pending, r.closing = n, j+1, false
			if !c.exclusive && r.word == nil {
				r.current, changed = j+1, true
			}
			break
		}
	}
	if changed && r.word == nil {
		h.keyword(s, i, r)
	}
}
