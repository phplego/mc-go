package config

import (
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"

	"mc-go/internal/profile"
)

// widgetKeys translates a user's binding to the original terminal event for
// that action. Keep the maps separate: F4 can mean Edit, HexMode or Mark.
func (c *Settings) widgetKeys(sections []Section) error {
	if len(sections) == 0 {
		return nil
	}
	defaults, err := readINI(profile.SystemConfig + "/mc.default.keymap")
	if err != nil {
		return err
	}
	for _, s := range sections {
		if s.Name == "panel" || s.Name == "filemanager" {
			continue
		}
		i := slices.IndexFunc(defaults, func(d Section) bool { return d.Name == s.Name })
		if i < 0 {
			continue
		}
		// Resolve in MC's action order. A new binding wins over an
		// unbound alias, but never overwrites a previous explicit assignment.
		prefix := s.Name + ":"
		for _, action := range defaults[i].order {
			names, changed := s.Values[action]
			if !changed {
				continue
			}
			var target *tcell.EventKey
			for _, alias := range strings.Split(defaults[i].Values[action], ";") {
				key := binding(alias)
				if key == nil {
					continue
				}
				name := prefix + eventName(key)
				if _, exists := c.Keys[name]; !exists {
					c.Keys[name] = nil
				}
				// Prefer navigation keys over printable aliases like j and k.
				if target == nil || key.Key() >= tcell.KeyUp && key.Key() <= tcell.KeyEnd {
					target = key
				}
			}
			if target == nil {
				continue
			}
			for _, alias := range strings.Split(names, ";") {
				if key := binding(alias); key != nil {
					name := prefix + eventName(key)
					if c.Keys[name] == nil {
						c.Keys[name] = target
					}
				}
			}
		}
	}
	return nil
}

// binding parses MC key names using tcell's own names for special keys.
// Keep punctuation symbolic in the file, including the Ctrl-X ! shortcut.
func binding(name string) *tcell.EventKey {
	name = strings.ToLower(strings.TrimSpace(name))
	var mod tcell.ModMask
	for {
		prefix, rest, ok := strings.Cut(name, "-")
		if !ok {
			break
		}
		switch prefix {
		case "ctrl":
			mod |= tcell.ModCtrl
		case "alt":
			mod |= tcell.ModAlt
		case "shift":
			mod |= tcell.ModShift
		default:
			return nil
		}
		name = rest
	}
	if ch, ok := map[string]string{"exclamation": "!", "question": "?", "space": " ", "slash": "/", "dot": ".", "minus": "-", "plus": "+", "prime": "'", "backslash": "\\", "lt": "<", "gt": ">"}[name]; ok {
		name = ch
	}
	if len(name) == 1 {
		if mod&tcell.ModCtrl != 0 && name[0] >= 'a' && name[0] <= 'z' {
			return tcell.NewEventKey(tcell.KeyCtrlA+tcell.Key(name[0]-'a'), 0, mod)
		}
		if mod&tcell.ModShift != 0 {
			name = strings.ToUpper(name)
			mod &^= tcell.ModShift
		}
		return tcell.NewEventKey(tcell.KeyRune, rune(name[0]), mod)
	}
	for key, label := range tcell.KeyNames {
		if strings.EqualFold(name, label) {
			return tcell.NewEventKey(key, 0, mod)
		}
	}
	return nil
}

// WidgetKey resolves one event only. Reprocessing the result would undo
// swapped bindings. An explicitly removed binding consumes the key.
func (c Settings) WidgetKey(section string, e *tcell.EventKey) *tcell.EventKey {
	name := eventName(e)
	if key, ok := c.Keys[section+":"+name]; ok {
		return key
	}
	// Unhandled widget shortcuts bubble up to the enclosing dialog.
	switch section {
	case "input", "listbox", "radio":
		if key, ok := c.Keys["dialog:"+name]; ok {
			return key
		}
	}
	return e
}
