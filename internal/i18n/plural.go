package i18n

import (
	"strconv"
	"strings"
)

// Plural selects a catalog form by its GNU index, not by a CLDR category.
// A malformed rule or a missing form falls back to the English source.
func Plural(one, many string, n int) string {
	if forms := messages[one+"\x00"+many]; forms != "" {
		if i, ok := pluralIndex(messages[""], n); ok {
			parts := strings.Split(forms, "\x00")
			if i >= 0 && i < len(parts) && parts[i] != "" {
				return parts[i]
			}
		}
	}
	if n == 1 {
		return one
	}
	return many
}

// MC catalogs use integer comparisons, remainder, boolean operators and
// nested conditionals. Bound recursion and never evaluate arbitrary code.
type expression struct {
	text  string
	n     int
	valid bool
}

func pluralIndex(header string, n int) (int, bool) {
	for _, line := range strings.Split(header, "\n") {
		if !strings.HasPrefix(line, "Plural-Forms:") {
			continue
		}
		_, rule, ok := strings.Cut(line, "plural=")
		if !ok || len(rule) > 4096 {
			break
		}
		rule, _, _ = strings.Cut(rule, ";")
		p := expression{strings.Join(strings.Fields(rule), ""), n, true}
		i := p.parse(0, 0)
		return i, p.valid && p.text == ""
	}
	return 0, false
}

func (p *expression) take(token string) bool {
	if !strings.HasPrefix(p.text, token) {
		return false
	}
	p.text = p.text[len(token):]
	return true
}

func boolean(b bool) int {
	if b {
		return 1
	}
	return 0
}

// parse consumes operators in order of increasing binding strength.
func (p *expression) parse(minPrec, depth int) int {
	if !p.valid || depth > 64 {
		p.valid = false
		return 0
	}
	var x int
	switch {
	case p.take("("):
		x = p.parse(0, depth+1)
		if !p.take(")") {
			p.valid = false
		}
	case p.take("n"):
		x = p.n
	case p.take("!"):
		x = boolean(p.parse(6, depth+1) == 0)
	default:
		i := 0
		for i < len(p.text) && p.text[i] >= '0' && p.text[i] <= '9' {
			i++
		}
		var err error
		x, err = strconv.Atoi(p.text[:i])
		p.text = p.text[i:]
		if err != nil {
			p.valid = false
		}
	}
	for p.valid {
		if minPrec == 0 && p.take("?") {
			yes := p.parse(0, depth+1)
			if !p.take(":") {
				p.valid = false
				return 0
			}
			no := p.parse(0, depth+1)
			if x != 0 {
				return yes
			}
			return no
		}
		op := ""
		prec := 0
		for _, item := range []struct {
			op   string
			prec int
		}{{"||", 1}, {"&&", 2}, {"==", 3}, {"!=", 3}, {"<=", 4}, {">=", 4}, {"<", 4}, {">", 4}, {"%", 5}} {
			if item.prec >= minPrec && p.take(item.op) {
				op, prec = item.op, item.prec
				break
			}
		}
		if op == "" {
			break
		}
		y := p.parse(prec+1, depth+1)
		switch op {
		case "%":
			if y == 0 {
				p.valid = false
				return 0
			}
			x %= y
		case "<":
			x = boolean(x < y)
		case ">":
			x = boolean(x > y)
		case "<=":
			x = boolean(x <= y)
		case ">=":
			x = boolean(x >= y)
		case "==":
			x = boolean(x == y)
		case "!=":
			x = boolean(x != y)
		case "&&":
			x = boolean(x != 0 && y != 0)
		case "||":
			x = boolean(x != 0 || y != 0)
		}
	}
	return x
}
