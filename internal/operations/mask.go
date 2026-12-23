package operations

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// names compiles the source mask once. Each shell wildcard captures a part
// of the basename for the corresponding destination wildcard or numbered group.
func (r Request) names() (func(string) (string, error), error) {
	pattern := r.MaskText
	if pattern == "" {
		pattern = "*"
	}
	if !r.Regex {
		var b strings.Builder
		b.WriteString("(?s)")
		for _, ch := range pattern {
			switch ch {
			case '*':
				b.WriteString("(.*)")
			case '?':
				b.WriteString("(.)")
			default:
				b.WriteString(regexp.QuoteMeta(string(ch)))
			}
		}
		pattern = b.String()
	}
	re, err := regexp.Compile("^(?:" + pattern + ")$")
	if err != nil {
		return nil, err
	}
	dir, tpl := filepath.Split(r.Target)
	if info, e := r.To.stat(r.Target); e == nil && info.IsDir() {
		dir, tpl = r.Target, ""
	} else if tpl == "" {
		return nil, fmt.Errorf("directory does not exist: %s", dir)
	}
	if len(r.Sources) > 1 && tpl != "" && !strings.ContainsAny(tpl, "*?\\") {
		return nil, fmt.Errorf("destination is not a directory: %s", r.Target)
	}
	return func(src string) (string, error) {
		base := filepath.Base(src)
		groups := re.FindStringSubmatch(base)
		if groups == nil {
			return "", nil
		}
		if tpl == "" {
			return filepath.Join(dir, base), nil
		}
		var out strings.Builder
		next := 1
		for i := 0; i < len(tpl); i++ {
			n := 0
			switch {
			case tpl[i] == '*' || tpl[i] == '?':
				n = next
				next++
			case tpl[i] == '\\' && i+1 < len(tpl) && tpl[i+1] >= '1' && tpl[i+1] <= '9':
				i++
				n = int(tpl[i] - '0')
			default:
				out.WriteByte(tpl[i])
				continue
			}
			if n >= len(groups) {
				return "", fmt.Errorf("missing capture %d in %s", n, r.MaskText)
			}
			out.WriteString(groups[n])
		}
		name := out.String()
		if name == "" || name == "." || name == ".." {
			return "", fmt.Errorf("invalid destination name %q", name)
		}
		return filepath.Join(dir, name), nil
	}, nil
}
