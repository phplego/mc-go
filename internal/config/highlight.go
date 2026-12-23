package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gdamore/tcell/v2"
	"mc-go/internal/panel"
	"mc-go/internal/profile"
)

// A section assigns one skin role to any of its matching filters.
type highlight struct {
	role, kind       string
	name, extensions *regexp.Regexp
}

// highlights reads a replacement file, preserving section order. Compile
// patterns once so scrolling never reparses the rules or touches the disk.
func highlights() []highlight {
	dirs := []string{profile.SystemConfig, profile.Share}
	if dir, err := profile.ConfigDir(); err == nil {
		dirs = append([]string{dir}, dirs...)
	}
	for _, dir := range dirs {
		f, err := os.Open(filepath.Join(dir, "filehighlight.ini"))
		if err != nil {
			continue
		}
		sections, err := parseINI(f)
		f.Close()
		if err == nil {
			return compileHighlights(sections)
		}
	}
	return nil
}

// compileHighlights keeps an empty file distinct from missing rules.
// MC uses the default palette for every entry in an empty profile.
func compileHighlights(sections []Section) []highlight {
	rules := make([]highlight, 0, len(sections))
	for _, section := range sections {
		v := section.Values
		rule := highlight{role: "filehighlight." + section.Name, kind: v["type"]}
		if pattern := v["regexp"]; pattern != "" {
			rule.name, _ = regexp.Compile(strings.ReplaceAll(pattern, `\\`, `\`))
		}
		// MC treats a list of suffixes as literals, including dots and plus signs.
		if list := strings.TrimSuffix(v["extensions"], ";"); list != "" {
			parts := strings.Split(list, ";")
			for i, part := range parts {
				parts[i] = regexp.QuoteMeta(part)
			}
			pattern := `\.(` + strings.Join(parts, "|") + `)$`
			if v["extensions_case"] != "true" {
				pattern = "(?i)" + pattern
			}
			rule.extensions, _ = regexp.Compile(pattern)
		}
		rules = append(rules, rule)
	}
	return rules
}

// FileStyle uses the first matching section. A partial user file replaces
// all system groups, including the usual directory and executable colors.
func (s Skin) FileStyle(e *panel.Entry) tcell.Style {
	if s.highlights == nil {
		return s.Style("filehighlight." + e.Kind)
	}
	for _, r := range s.highlights {
		if matchesType(r.kind, e) || r.name != nil && r.name.MatchString(e.Name) || r.extensions != nil && r.extensions.MatchString(e.Name) {
			return s.Style(r.role)
		}
	}
	return s.Style("filehighlight._default_")
}

// matchesType uses panel markers because archive entries may lack stat data.
// A link to a directory qualifies for both DIR and SYMLINK.
func matchesType(kind string, e *panel.Entry) bool {
	link := e.Marker == "~" || e.Marker == "@" || e.Marker == "!"
	switch kind {
	case "FILE":
		return e.Marker == " " || e.Marker == "*"
	case "FILE_EXE":
		return e.Marker == "*"
	case "DIR":
		return e.Directory
	case "LINK_DIR":
		return e.Marker == "~"
	case "LINK":
		return link || e.Stat.Nlink > 1
	case "HARDLINK":
		return e.Stat.Nlink > 1
	case "SYMLINK":
		return link
	case "STALE_LINK":
		return e.Marker == "!"
	case "DEVICE":
		return e.Marker == "+" || e.Marker == "-"
	case "DEVICE_CHAR":
		return e.Marker == "-"
	case "DEVICE_BLOCK":
		return e.Marker == "+"
	case "SPECIAL":
		return e.Marker == "|" || e.Marker == "="
	case "SPECIAL_SOCKET":
		return e.Marker == "="
	case "SPECIAL_FIFO":
		return e.Marker == "|"
	}
	return false
}
