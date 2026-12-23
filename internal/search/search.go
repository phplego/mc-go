// Package search finds byte ranges shared by the viewer and the UTF-8 editor.
package search

import (
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Mode follows the order of the radio buttons in both search dialogs.
type Mode int

const (
	Normal Mode = iota
	Regex
	Hex
	Wildcard
)

// Options holds the accepted search settings, independent of dialog focus.
type Options struct {
	Mode                                            Mode
	Sensitive, Backward, Selection, Whole, Charsets bool
}

// Pattern compiles an expression once for repeated searches. Exact byte
// needles also work in binary data that is not a valid Go UTF-8 string.
type Pattern struct {
	Options
	re      *regexp.Regexp
	needles []string
	prefix  string
}

// DecodeHex accepts spaced or contiguous byte pairs. An empty replacement deletes the match.
func DecodeHex(s string) (string, error) {
	data, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	return string(data), err
}

// ErrCharsets distinguishes an unsupported option pair from invalid syntax.
var ErrCharsets = errors.New("multiple charsets require a normal search")

// Compile translates shell wildcards and literal text into Go expressions.
// Additional single-byte encodings apply to literal searches only.
func Compile(query string, o Options) (*Pattern, error) {
	p := &Pattern{Options: o}
	if query == "" {
		return nil, errors.New("empty search string")
	}
	if o.Charsets && o.Mode != Normal {
		return nil, ErrCharsets
	}
	switch o.Mode {
	case Hex:
		data, err := DecodeHex(query)
		if err != nil || len(data) == 0 {
			return nil, errors.New("enter hexadecimal byte pairs")
		}
		p.needles = []string{data}
		return p, nil
	case Normal:
		if o.Charsets {
			seen := map[string]bool{query: true}
			for _, encoding := range charmap.All {
				value, err := encoding.NewEncoder().String(query)
				if err == nil && value != "" && !seen[value] {
					p.needles = append(p.needles, value)
					seen[value] = true
				}
			}
		}
		if !o.Sensitive {
			// Bound the work at each possible start, even for long repeated literals.
			p.prefix = query[:min(len(query), 8)]
		}
		query = regexp.QuoteMeta(query)
	case Wildcard:
		query = strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(regexp.QuoteMeta(query))
	}
	if !o.Sensitive {
		query = "(?i)" + query
	}
	re, err := regexp.Compile(query)
	if err != nil {
		return nil, err
	}
	p.re = re
	return p, nil
}

// word treats a Unicode letter, digit or underscore as part of a word.
func word(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// accepts checks word boundaries in the full text, even at selection edges.
func (p *Pattern) accepts(text string, x, y int) bool {
	if !p.Whole {
		return true
	}
	prev, _ := utf8.DecodeLastRuneInString(text[:x])
	next, _ := utf8.DecodeRuneInString(text[y:])
	return !word(prev) && !word(next)
}

// All returns non-overlapping ranges in document order. Regex anchors and
// word boundaries need the original input, not a suffix after each match.
func (p *Pattern) All(text string, lo, hi int) [][2]int {
	var result [][2]int
	if p.Mode == Regex {
		for _, hit := range p.re.FindAllStringIndex(text, -1) {
			x, y := hit[0], hit[1]
			if x >= lo && y <= hi && x < y && p.accepts(text, x, y) {
				result = append(result, [2]int{x, y})
			}
		}
		return result
	}
	for lo < hi {
		x, y := p.findSimple(text, lo, hi, false)
		if x < 0 {
			break
		}
		result = append(result, [2]int{x, y})
		lo = y
	}
	return result
}

// Find returns the first or last nonempty match within [lo,hi). Searching
// whole words checks neighbors in the original text, including outside a selection.
func (p *Pattern) Find(text string, lo, hi int, backward bool) (int, int) {
	if p.Mode == Regex {
		hits := p.All(text, lo, hi)
		if len(hits) == 0 {
			return -1, -1
		}
		i := 0
		if backward {
			i = len(hits) - 1
		}
		return hits[i][0], hits[i][1]
	}
	return p.findSimple(text, lo, hi, backward)
}

// literalStart skips impossible starts before the regexp engine runs.
// Stop at Unicode in either string: a fold can change the byte length.
// Setting the ASCII case bit also pairs some punctuation, which is safe
// because the original expression still checks the entire match.
func literalStart(text, prefix string) int {
next:
	for i := 0; i < len(text); i++ {
		for j := 0; j < len(prefix); j++ {
			if i+j == len(text) || text[i+j] >= utf8.RuneSelf || prefix[j] >= utf8.RuneSelf {
				return i
			}
			if text[i+j]|0x20 != prefix[j]|0x20 {
				continue next
			}
		}
		return i
	}
	return len(text)
}

// findSimple scans literal, wildcard and byte patterns without materializing all hits.
func (p *Pattern) findSimple(text string, lo, hi int, backward bool) (int, int) {
	lo = max(lo, 0)
	hi = min(hi, len(text))
	a, b := -1, -1
	for lo < hi {
		x, y := -1, -1
		if p.re != nil {
			start := lo
			if p.prefix != "" {
				start += literalStart(text[lo:hi], p.prefix)
			}
			if hit := p.re.FindStringIndex(text[start:hi]); hit != nil {
				x, y = start+hit[0], start+hit[1]
			}
		}
		for _, needle := range p.needles {
			if i := strings.Index(text[lo:hi], needle); i >= 0 && (x < 0 || lo+i < x) {
				x, y = lo+i, lo+i+len(needle)
			}
		}
		if x < 0 || x == hi {
			break
		}
		if x == y {
			_, n := utf8.DecodeRuneInString(text[x:])
			lo = x + n
			continue
		}
		lo = y
		if !p.accepts(text, x, y) {
			continue
		}
		a, b = x, y
		if !backward {
			break
		}
	}
	return a, b
}

// Expand substitutes captured groups only for regular expressions.
func (p *Pattern) Expand(match, replacement string) string {
	if p.Mode == Regex {
		return p.re.ReplaceAllString(match, replacement)
	}
	return replacement
}
