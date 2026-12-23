package config

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"mc-go/internal/panel"
	"mc-go/internal/profile"
)

// PanelProfile separates physical listing preferences from directory order.
// MC gives the first path to the active side, even when it is on the right.
type PanelProfile struct {
	Display  [2]string
	sections map[string]map[string]string
	path     string
	lines    []string
}

var panelSections = [...]string{"New Left Panel", "New Right Panel"}
var formats = []string{"full", "brief", "long", "user"}
var orders = []string{"name", "unsorted", "version", "extension", "size", "mtime", "atime", "ctime", "inode"}

// LoadPanels reads saved settings even when automatic saving is disabled.
func LoadPanels() (PanelProfile, error) {
	var p PanelProfile
	dir, err := profile.ConfigDir()
	if err != nil {
		return p, err
	}
	p.path = filepath.Join(dir, "panels.ini")
	raw, err := os.ReadFile(p.path)
	if err != nil && !os.IsNotExist(err) {
		return p, err
	}
	sections, err := parseINI(strings.NewReader(string(raw)))
	p.sections = make(map[string]map[string]string)
	for _, s := range sections {
		p.sections[s.Name] = s.Values
	}
	// MC always needs one listing as the source for the other view.
	for side, section := range panelSections {
		switch mode := strings.ToLower(p.sections[section]["display"]); mode {
		case "tree", "quickview", "info":
			p.Display[side] = mode
		}
	}
	if p.Display[1] != "" {
		p.Display[0] = ""
	}
	p.lines = strings.SplitAfter(string(raw), "\n")
	return p, err
}

// Paths prefers explicit paths over the saved passive directory. A missing
// folder must not block startup. Like MC, record virtual locations but
// only restore local directories automatically, without reconnecting.
func (p PanelProfile) Paths(args []string) (int, []string) {
	dirs := p.sections["Dirs"]
	active := 0
	if dirs["current_is_left"] == "false" {
		active = 1
	}
	paths := []string{".", "."}
	if len(args) > 0 {
		paths[active] = args[0]
	}
	if len(args) > 1 {
		paths[1-active] = args[1]
	} else if other := dirs["other_dir"]; other != "" && !strings.Contains(other, "://") {
		other = strings.ReplaceAll(other, "\\\\", "\\")
		if info, err := os.Stat(other); err == nil && info.IsDir() {
			paths[1-active] = other
		}
	}
	return active, paths
}

// Filter restores the three independent checkboxes even after the user
// clears the pattern. MC enables all three when filter_flags is absent.
func (p PanelProfile) Filter(side int) panel.Filter {
	v := p.sections[panelSections[side]]
	flags, err := strconv.Atoi(v["filter_flags"])
	if err != nil {
		flags = 7
	}
	return panel.Filter{
		Pattern:   strings.ReplaceAll(v["filter_value"], "\\\\", "\\"),
		FilesOnly: flags&1 != 0, Sensitive: flags&2 != 0, Shell: flags&4 != 0,
	}
}

// Restore applies the physical side's preferences after the directory loads.
func (p PanelProfile) Restore(side int, dst *panel.Panel) {
	section := panelSections[side]
	v := p.sections[section]
	if v == nil {
		return
	}
	format, ok := v["list_format"]
	if !ok {
		format = v["list_mode"]
	}
	dst.Format = max(0, slices.Index(formats, format))
	if n, err := strconv.Atoi(v["brief_cols"]); err == nil && n >= 1 && n <= 9 {
		dst.Columns = n
	}
	// A fresh panel leaves both editable formats empty until the user
	// supplies one. An empty saved value must also clear the old format.
	dst.Custom = v["user_format"]
	dst.UserStatus = v["user_mini_status"] == "true"
	dst.StatusFormat = v["user_status"+strconv.Itoa(dst.Format)]
	dst.ApplySort(panel.Sorting{
		Order:      panel.Order(max(0, slices.Index(orders, v["sort_order"]))),
		Descending: v["reverse"] == "true", FoldCase: v["case_sensitive"] == "false",
		Executables: v["exec_first"] == "true",
	})
}

// SavePanels updates the visible mode on each side. A tree or preview has
// no listing preferences of its own, so leave the hidden listing intact.
func SavePanels(panels *[2]panel.Panel, active int, display [2]string) error {
	p, err := LoadPanels()
	if err != nil {
		return err
	}
	for side, section := range panelSections {
		v := &panels[side]
		mode := display[side]
		if mode == "" {
			mode = "listing"
		}
		p.lines = (option{section, "display", mode}).update(p.lines)
		if v.Virtual() || mode != "listing" {
			continue
		}
		// An empty mask removes the key. GLib treats filter_value= as
		// an explicit pattern and can reject it on the next startup.
		f := v.Filter
		mask := option{section, "filter_value", strings.ReplaceAll(f.Pattern, "\\", "\\\\")}
		if !strings.ContainsAny(mask.value, "\r\n") {
			p.lines = mask.change(p.lines, mask.value == "")
		}
		flags := 0
		for i, enabled := range []bool{f.FilesOnly, f.Sensitive, f.Shell} {
			if enabled {
				flags |= 1 << i
			}
		}
		for _, o := range []option{
			{section, "filter_flags", strconv.Itoa(flags)},
			{section, "sort_order", orders[v.Order]},
			{section, "reverse", strconv.FormatBool(v.Descending)},
			{section, "case_sensitive", strconv.FormatBool(!v.FoldCase)},
			{section, "exec_first", strconv.FormatBool(v.Executables)},
			{section, "list_format", formats[v.Format]},
			{section, "brief_cols", strconv.Itoa(v.Columns)},
			{section, "user_format", v.Custom},
			{section, "user_mini_status", strconv.FormatBool(v.UserStatus)},
			{section, "user_status" + strconv.Itoa(v.Format), v.StatusFormat},
		} {
			if !strings.ContainsAny(o.value, "\r\n") {
				p.lines = o.update(p.lines)
			}
		}
	}
	p.lines = (option{"Dirs", "current_is_left", strconv.FormatBool(active == 0)}).update(p.lines)
	if other := panels[1-active].Location(); !strings.ContainsAny(other, "\r\n") {
		p.lines = (option{"Dirs", "other_dir", strings.ReplaceAll(other, "\\", "\\\\")}).update(p.lines)
	}
	return WriteProfileFile(p.path, strings.Join(p.lines, ""))
}
