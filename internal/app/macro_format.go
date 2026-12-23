package app

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"mc-go/internal/config"

	"github.com/gdamore/tcell/v2"
)

// name matches MC's shortcut names independently of the terminal's raw
// control byte. Keep unsupported shortcuts local to the current session.
func (k macroKey) name() string {
	// MC spells Alt as meta and stores control letters in uppercase.
	// Keep ambiguous Shift+special keys local instead of aliasing Alt.
	prefix := ""
	if k.mod&tcell.ModAlt != 0 {
		prefix = "meta-"
	}
	if k.mod & ^(tcell.ModAlt|tcell.ModCtrl) == 0 {
		label := tcell.KeyNames[k.key]
		if strings.HasPrefix(label, "Ctrl-") {
			return prefix + "ctrl-" + label[5:]
		}
		if k.mod&tcell.ModCtrl != 0 {
			prefix += "ctrl-"
		}
		switch k.key {
		case tcell.KeyRune:
			if name := macroPunctuation[k.char]; name != "" {
				return prefix + name
			}
			if k.char >= ' ' && k.char <= '~' {
				return prefix + string(k.char)
			}
		case tcell.KeyBackspace2:
			return prefix + "backspace"
		case tcell.KeyTab, tcell.KeyEnter, tcell.KeyInsert, tcell.KeyDelete,
			tcell.KeyUp, tcell.KeyDown, tcell.KeyLeft, tcell.KeyRight,
			tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
			// MC has several aliases for one key code. Its macOS build
			// writes these names when saving a shortcut in mc.macros.
			if runtime.GOOS == "darwin" {
				switch k.key {
				case tcell.KeyRight, tcell.KeyHome:
					return prefix + "kp" + strings.ToLower(label)
				case tcell.KeyPgUp:
					return prefix + "kpppage"
				case tcell.KeyPgDn:
					return prefix + "kpnpage"
				case tcell.KeyInsert:
					return prefix + "ins"
				case tcell.KeyDelete:
					return prefix + "del"
				}
			}
			return prefix + strings.ToLower(label)
		default:
			if k.key >= tcell.KeyF1 && k.key <= tcell.KeyF20 {
				return prefix + strings.ToLower(label)
			}
		}
	}
	return fmt.Sprintf("@%d:%d:%d", k.key, k.char, k.mod)
}

// MC names punctuation below 'A' so even '=' can be an INI key.
var macroPunctuation = map[rune]string{
	' ': "space", '!': "exclamation", '"': "quota", '#': "number", '$': "dollar",
	'%': "percent", '&': "ampersand", '\'': "apostrophe", '(': "lparenthesis", ')': "rparenthesis",
	'*': "asterisk", '+': "plus", ',': "comma", '-': "minus", '.': "dot", '/': "slash",
	':': "colon", ';': "semicolon", '<': "lt", '=': "equal", '>': "gt", '?': "question", '@': "at",
}

// MC stores actions, not terminal escape sequences. A single canonical
// event for each action keeps recording and replay symmetric.
var macroCommands = map[string]macroKey{
	"Undo": {key: tcell.KeyCtrlU}, "Redo": {tcell.KeyRune, 'r', tcell.ModAlt},
	"Left": {key: tcell.KeyLeft}, "Right": {key: tcell.KeyRight}, "Up": {key: tcell.KeyUp}, "Down": {key: tcell.KeyDown},
	"Home": {key: tcell.KeyHome}, "End": {key: tcell.KeyEnd}, "PageUp": {key: tcell.KeyPgUp}, "PageDown": {key: tcell.KeyPgDn},
	"Enter": {key: tcell.KeyEnter}, "Tab": {key: tcell.KeyTab}, "BackSpace": {key: tcell.KeyBackspace2}, "Delete": {key: tcell.KeyDelete},
	"DeleteLine": {key: tcell.KeyCtrlY}, "DeleteToEnd": {key: tcell.KeyCtrlK}, "InsertOverwrite": {key: tcell.KeyInsert},
	"Mark": {key: tcell.KeyF3}, "MarkColumn": {key: tcell.KeyF13}, "Copy": {key: tcell.KeyF5}, "Move": {key: tcell.KeyF6}, "Remove": {key: tcell.KeyF8},
	"WordLeft":           {key: tcell.KeyLeft, mod: tcell.ModCtrl},
	"WordRight":          {key: tcell.KeyRight, mod: tcell.ModCtrl},
	"Top":                {key: tcell.KeyHome, mod: tcell.ModCtrl},
	"Bottom":             {key: tcell.KeyEnd, mod: tcell.ModCtrl},
	"MarkLeft":           {key: tcell.KeyLeft, mod: tcell.ModShift},
	"MarkRight":          {key: tcell.KeyRight, mod: tcell.ModShift},
	"MarkToHome":         {key: tcell.KeyHome, mod: tcell.ModShift},
	"MarkToEnd":          {key: tcell.KeyEnd, mod: tcell.ModShift},
	"MarkPageUp":         {key: tcell.KeyPgUp, mod: tcell.ModShift},
	"MarkPageDown":       {key: tcell.KeyPgDn, mod: tcell.ModShift},
	"MarkUp":             {key: tcell.KeyUp, mod: tcell.ModShift},
	"MarkDown":           {key: tcell.KeyDown, mod: tcell.ModShift},
	"MarkToWordBegin":    {key: tcell.KeyLeft, mod: tcell.ModCtrl | tcell.ModShift},
	"MarkToWordEnd":      {key: tcell.KeyRight, mod: tcell.ModCtrl | tcell.ModShift},
	"MarkToFileBegin":    {key: tcell.KeyHome, mod: tcell.ModCtrl | tcell.ModShift},
	"MarkToFileEnd":      {key: tcell.KeyEnd, mod: tcell.ModCtrl | tcell.ModShift},
	"MarkColumnLeft":     {key: tcell.KeyLeft, mod: tcell.ModAlt},
	"MarkColumnRight":    {key: tcell.KeyRight, mod: tcell.ModAlt},
	"MarkColumnPageUp":   {key: tcell.KeyPgUp, mod: tcell.ModAlt},
	"MarkColumnPageDown": {key: tcell.KeyPgDn, mod: tcell.ModAlt},
	"MarkColumnUp":       {key: tcell.KeyUp, mod: tcell.ModAlt},
	"MarkColumnDown":     {key: tcell.KeyDown, mod: tcell.ModAlt},
	"ParagraphFormat":    {tcell.KeyRune, 'p', tcell.ModAlt},
	"MatchBracket":       {tcell.KeyRune, 'b', tcell.ModAlt},
	"Bookmark":           {tcell.KeyRune, 'k', tcell.ModAlt},
	"BookmarkNext":       {tcell.KeyRune, 'j', tcell.ModAlt},
	"BookmarkPrev":       {tcell.KeyRune, 'i', tcell.ModAlt},
	"BookmarkFlush":      {tcell.KeyRune, 'o', tcell.ModAlt},
	"ShowNumbers":        {tcell.KeyRune, 'n', tcell.ModAlt},
}

// canonical collapses aliases and discards the raw terminal byte on
// control events. Only printable keys carry a meaningful rune.
func (k macroKey) canonical() macroKey {
	if k.key != tcell.KeyRune {
		k.char = 0
	}
	if k.key >= tcell.KeyCtrlA && k.key <= tcell.KeyCtrlZ {
		k.mod &^= tcell.ModCtrl
	}
	if k.mod == 0 {
		switch k.key {
		case tcell.KeyCtrlX:
			return macroCommands["WordRight"]
		case tcell.KeyCtrlZ:
			return macroCommands["WordLeft"]
		case tcell.KeyBackspace:
			return macroCommands["BackSpace"]
		}
	}
	return k
}

// encodeMacro rejects the whole sequence if any action lacks an MC name.
func encodeMacro(seq []macroKey) (string, bool) {
	var out strings.Builder
	for _, k := range seq {
		k = k.canonical()
		if k.key == tcell.KeyRune && k.mod == 0 {
			for _, b := range []byte(string(k.char)) {
				fmt.Fprintf(&out, "InsertChar:%d;", b)
			}
			continue
		}
		name := ""
		for action, key := range macroCommands {
			if key == k {
				name = action
				break
			}
		}
		if name == "" {
			return "", false
		}
		out.WriteString(name + ":-1;")
	}
	return out.String(), true
}

// decodeMacro collects adjacent InsertChar bytes before decoding UTF-8.
// Skipping just one unknown command could move an edit to the wrong place.
func decodeMacro(raw string) []macroKey {
	var keys []macroKey
	var pending []byte
	for _, item := range strings.Split(strings.TrimSuffix(raw, ";"), ";") {
		name, arg, _ := strings.Cut(item, ":")
		if name == "InsertChar" {
			b, err := strconv.ParseUint(arg, 10, 8)
			if err != nil || b < 32 || b == 127 {
				return nil
			}
			pending = append(pending, byte(b))
			if utf8.FullRune(pending) {
				if !utf8.Valid(pending) {
					return nil
				}
				r, _ := utf8.DecodeRune(pending)
				keys = append(keys, macroKey{key: tcell.KeyRune, char: r})
				pending = pending[:0]
			}
			continue
		}
		key, ok := macroCommands[name]
		if !ok || arg != "-1" || len(pending) != 0 {
			return nil
		}
		keys = append(keys, key)
	}
	if len(pending) != 0 {
		return nil
	}
	return keys
}

// bindMacro changes the active shortcut only after a successful disk write.
func (a *session) bindMacro(name string, seq []macroKey) error {
	if raw, ok := encodeMacro(seq); ok && !strings.HasPrefix(name, "@") {
		if err := config.SetEditorMacro(name, raw); err != nil {
			return err
		}
	}
	if len(seq) == 0 {
		delete(a.macros, name)
	} else {
		a.macros[name] = seq
	}
	return nil
}
