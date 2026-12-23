// Package config reads the sections of MC skins used by the file manager.
package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"mc-go/internal/profile"

	"github.com/gdamore/tcell/v2"
)

// Skin holds resolved styles and UTF-8 frame glyphs. Keys use section.name.
type Skin struct {
	Monochrome, Slow bool
	highlights       []highlight
	Styles           map[string]tcell.Style
	Lines            map[string]string
}

// skinDirs defines the same lookup priority for loading and listing skins.
func skinDirs() []string {
	return profile.ResourceDirs("skins", profile.Share+"/skins")
}

// SkinNames lists each installed name once, with the built-in default first.
func SkinNames() []string {
	names := []string{"default"}
	seen := map[string]bool{"default": true}
	for _, dir := range skinDirs() {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name, ok := strings.CutSuffix(entry.Name(), ".ini")
			if ok && !entry.IsDir() && !seen[name] {
				names = append(names, name)
				seen[name] = true
			}
		}
	}
	sort.Strings(names[1:])
	return names
}

// LoadSkin accepts a file path or an installed MC skin name.
func (c Settings) LoadSkin(name string) (Skin, error) {
	if !strings.ContainsRune(name, filepath.Separator) {
		file := strings.TrimSuffix(name, ".ini") + ".ini"
		for _, dir := range skinDirs() {
			path := filepath.Join(dir, file)
			if _, err := os.Stat(path); err == nil {
				name = path
				break
			}
		}
	}
	f, err := os.Open(name)
	if err != nil {
		if name == "default" && os.IsNotExist(err) {
			return c.parseSkin(bufio.NewScanner(strings.NewReader(defaultSkin)))
		}
		return Skin{}, err
	}
	defer f.Close()
	return c.parseSkin(bufio.NewScanner(f))
}

// parseSkin resolves aliases after reading the file. Empty color components
// inherit the section default, which in turn inherits core._default_.
func (c Settings) parseSkin(scanner *bufio.Scanner) (Skin, error) {
	values := map[string]string{}
	skin := Skin{Slow: c.Slow, Monochrome: c.Monochrome, Styles: map[string]tcell.Style{}, Lines: map[string]string{}}
	section := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[]")
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if section == "Lines" || section == "widget-panel" || section == "widget-editor" {
			skin.Lines[key] = val
			continue
		}
		values[section+"."+key] = val
	}
	if err := scanner.Err(); err != nil {
		return Skin{}, err
	}
	if _, ok := values["core._default_"]; !ok {
		return Skin{}, fmt.Errorf("missing [core] palette")
	}
	if c.Monochrome {
		values = monochrome()
	} else {
		applyColors(values, c.Colors)
	}
	core := style(values, "core._default_", tcell.StyleDefault)
	for _, group := range []string{"core", "dialog", "help", "error", "filehighlight", "menu", "buttonbar", "statusbar", "editor", "viewer", "diffviewer", "popupmenu"} {
		prefix := group + "."
		base := style(values, prefix+"_default_", core)
		skin.Styles[prefix+"_default_"] = base
		for key := range values {
			if strings.HasPrefix(key, prefix) {
				skin.Styles[key] = style(values, key, base)
			}
		}
	}
	// MC replaces both border sets after loading the skin. Slow mode
	// blanks the same cells even when ASCII frames were also requested.
	if c.Slow || c.StickChars {
		for name, glyph := range map[string]string{
			"vert": "|", "horiz": "-", "cross": "+",
			"lefttop": "+", "righttop": "+", "leftbottom": "+", "rightbottom": "+",
			"topmiddle": "-", "bottommiddle": "-", "leftmiddle": "|", "rightmiddle": "|",
		} {
			if c.Slow {
				glyph = " "
			}
			skin.Lines[name], skin.Lines["d"+name] = glyph, glyph
		}
	}
	skin.highlights = highlights()
	return skin, nil
}

// Style returns the section's colors when a skin omits a specific role.
func (s Skin) Style(key string) tcell.Style {
	if v, ok := s.Styles[key]; ok {
		return v
	}
	group, _, _ := strings.Cut(key, ".")
	return s.Styles[group+"._default_"]
}

// style interprets foreground;background;attributes, including alias chains.
func style(values map[string]string, key string, base tcell.Style) tcell.Style {
	return applyStyle(values, strings.Split(values[key], ";"), base)
}

// SyntaxStyle resolves a language color against the editor's palette.
// Syntax definitions supply literal colors, not skin alias names.
func (s Skin) SyntaxStyle(fields [3]string) tcell.Style {
	if s.Monochrome {
		return s.Style("editor._default_")
	}
	return applyStyle(nil, fields[:], s.Style("editor._default_"))
}

// applyStyle keeps terminal color names and attributes identical for both sources.
func applyStyle(values map[string]string, fields []string, base tcell.Style) tcell.Style {
	for i, field := range fields {
		field = strings.TrimSpace(field)
		// A cycle cannot visit more unique names than there are settings.
		for n := 0; n < len(values) && values["aliases."+field] != ""; n++ {
			field = values["aliases."+field]
		}
		if field == "" {
			continue
		}
		switch i {
		case 0:
			base = base.Foreground(color(field))
		case 1:
			base = base.Background(color(field))
		case 2:
			for _, a := range strings.Split(field, "+") {
				switch a {
				case "bold":
					base = base.Bold(true)
				case "underline":
					base = base.Underline(true)
				case "blink":
					base = base.Blink(true)
				case "italic":
					base = base.Italic(true)
				case "reverse", "inverse":
					base = base.Reverse(true)
				}
			}
		}
	}
	return base
}

// color converts MC's indexed palette, 6x6x6 color cube, grayscale and RGB.
func color(name string) tcell.Color {
	for index, n := range []string{"black", "red", "green", "brown", "blue", "magenta", "cyan", "lightgray", "gray", "brightred", "brightgreen", "yellow", "brightblue", "brightmagenta", "brightcyan", "white"} {
		if name == n {
			return tcell.PaletteColor(index)
		}
	}
	if strings.HasPrefix(name, "color") {
		i, _ := strconv.Atoi(name[5:])
		return tcell.PaletteColor(i)
	}
	if strings.HasPrefix(name, "gray") {
		i, _ := strconv.Atoi(name[4:])
		return tcell.PaletteColor(232 + i)
	}
	if strings.HasPrefix(name, "rgb") && len(name) == 6 {
		i, _ := strconv.ParseInt(name[3:], 6, 32)
		return tcell.PaletteColor(16 + int(i))
	}
	if strings.HasPrefix(name, "#") {
		if len(name) == 4 {
			name = fmt.Sprintf("#%c%c%c%c%c%c", name[1], name[1], name[2], name[2], name[3], name[3])
		}
		return tcell.GetColor(name)
	}
	return tcell.ColorDefault
}

// defaultSkin keeps the binary usable when no MC data files are installed.
const defaultSkin = `[core]
gauge=white;black
_default_=lightgray;blue
selected=black;cyan
marked=yellow;blue
markselect=yellow;cyan
input=black;cyan
inputunchanged=gray;cyan
reverse=black;lightgray
header=yellow;blue
shadow=gray;black
[filehighlight]
directory=white
executable=brightgreen
stalelink=brightred
special=black
temp=gray
archive=brightmagenta
doc=brown
source=cyan
media=green
graph=brightcyan
database=brightred
[viewer]
_default_=lightgray;blue
viewbold=yellow;blue
viewunderline=brightred;blue
viewselected=yellow;cyan
[editor]
_default_=lightgray;blue
editbold=yellow;green
editframeactive=white;blue
editframedrag=green;blue
editwhitespace=brightblue;blue
editrightmargin=brightblue;black
bookmarkfound=black;green
bookmark=white;red
editlinestate=white;cyan
editmarked=black;cyan
[diffviewer]
added=white;green
changedline=blue;cyan
changednew=red;cyan
changed=white;cyan
removed=white;red
[statusbar]
_default_=black;cyan
[menu]
_default_=white;cyan
menusel=white;black
menuhot=yellow;cyan
menuhotsel=yellow;black
menuinactive=black;cyan
[popupmenu]
_default_=white;cyan
menusel=yellow;black
menutitle=yellow;cyan
[buttonbar]
hotkey=white;black
button=black;cyan
[dialog]
_default_=black;lightgray
dfocus=black;cyan
dhotnormal=blue;lightgray
dhotfocus=blue;cyan
dtitle=blue;lightgray
[error]
_default_=white;red
errdfocus=black;lightgray
errdhotnormal=yellow;red
errdhotfocus=yellow;lightgray
errdtitle=yellow;red`
