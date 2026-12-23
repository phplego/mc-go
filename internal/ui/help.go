package ui

import (
	"os"
	"strings"
	"sync"
	"time"

	"mc-go/internal/i18n"
	"mc-go/internal/profile"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// The shared frame uses this title to select the help palette.
var helpTitle = i18n.Text("Help") + " ᵍᵒ"

// Help owns the manual only while the overlay is open. History stores the
// topic, scroll position and active link so F3 restores the previous view.
type Help struct {
	areas []target // Visible link spans, including spaces within a multiword link.
	pages map[string]string
	order []string
	helpPosition
	history        []helpPosition
	links          []helpLink
	height, offset int
	rows           []int
	more           bool
}

// helpPosition stores a source line, independent of the terminal width.
type helpPosition struct {
	topic         string
	top, selected int
}

// A link can span several words. Its destination is hidden in the help file.
type helpLink struct {
	row    int
	target string
}

// HelpTopic follows the frontmost panel dialog. Manual node names are
// stable across translations and are independent of the displayed captions.
func (v View) HelpTopic(d *Dialog) string {
	switch {
	case v.Screens != nil:
		return "Screen selector"
	case d != nil:
		switch d.title {
		case "Copy", "Move":
			return "Mask Copy/Rename"
		case "Filter":
			return "Filter..."
		case "Select", "Unselect":
			return "Select/Unselect Files"
		case "Directory hotlist":
			return "Hotlist"
		case "Chmod command":
			return "Chmod"
		case "Link", "Symbolic link":
			return "File Menu"
		case "Delete", "Error":
			return "QueryBox"
		}
		return "Input Line Keys"
	case v.Options != nil:
		if v.Options.Title == "Quick cd" {
			return "Quick cd"
		}
		return "QueryBox"
	case v.Setup != nil:
		if v.Setup.External != nil {
			return "External panelize"
		}
		switch v.Setup.title {
		case "Configure options":
			return "Configuration"
		case "Virtual File System Setting":
			return "Virtual FS"
		case "Listing format":
			return "Listing Format..."
		case "Sort order":
			return "Sort Order..."
		}
		return v.Setup.title
	case v.Tree != nil:
		return "Directory Tree"
	case v.Find != nil:
		return "Find File"
	}
	return "main"
}

// OpenHelp tries the full message locale, its two-letter language code
// and the untranslated manual, in the same order as load_mc_home_file.
func OpenHelp(topic string) *Help {
	return readHelp(topic, localizedFiles("/help/mc.hlp")...)
}

// Both help and hints are installed beside the skins, outside gettext.
func localizedFiles(file string) []string {
	locale := i18n.Locale()
	var paths []string
	base := profile.Share + file
	if len(locale) > 2 {
		paths = append(paths, base+"."+locale)
	}
	if len(locale) >= 2 {
		paths = append(paths, base+"."+locale[:2])
	}
	return append(paths, base)
}

var hints = sync.OnceValue(func() []string {
	for _, path := range localizedFiles("/hints/mc.hint") {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return strings.Split(strings.TrimSpace(string(data)), "\n\n")
		}
	}
	return []string{"Hint: Press F10 to quit."}
})

// Keep the same tip across redraws within a minute.
func hint() string {
	entries := hints()
	return strings.ReplaceAll(entries[(time.Now().Unix()/60)%int64(len(entries))], "\n", " ")
}

// readHelp tries installed manuals in search order before using basic hints.
func readHelp(topic string, paths ...string) *Help {
	h := &Help{pages: map[string]string{}}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// Ctrl-D delimits nodes. Only the selected node needs word wrapping.
		for _, node := range strings.Split(string(data), "\x04[")[1:] {
			name, text, ok := strings.Cut(node, "]\n")
			if ok {
				h.pages[name] = strings.TrimSuffix(text, "\x04")
				h.order = append(h.order, name)
			}
		}
		if h.pages[topic] != "" {
			break
		}
	}
	if h.pages[topic] == "" {
		h.pages[topic] = map[string]string{
			"main":                 "mc-go\n\nF3 View    F4 Edit    F5 Copy    F6 Move    F7 Mkdir    F8 Delete\nF9 Menu    F10 Quit",
			"Internal File Editor": "F2 Save    F3 Mark    F4 Replace    F5 Copy    F6 Move\nF7 Search    F8 Delete    F9 Menu    F10 Close",
			"Internal File Viewer": "F2 Wrap    F4 Hex    F5 Go to    F7 Search    F10 Close",
		}[topic]
	}
	h.topic = topic
	return h
}

// follow saves the current location only for a real destination.
func (h *Help) follow(topic string) {
	if _, ok := h.pages[topic]; !ok {
		return
	}
	h.history = append(h.history, h.helpPosition)
	h.helpPosition = helpPosition{topic: topic}
}

// Key handles navigation inside the overlay. Closing it consumes the key
// so F10 never reaches the document or panels underneath.
func (h *Help) Key(e *tcell.EventKey) bool {
	key := e.Key()
	if key == tcell.KeyRune {
		switch e.Rune() {
		case 'c':
			key = tcell.KeyF2
		case 'l':
			key = tcell.KeyF3
		case 'f', ' ':
			key = tcell.KeyPgDn
		case 'b':
			key = tcell.KeyPgUp
		case 'g':
			key = tcell.KeyHome
		case 'G':
			key = tcell.KeyEnd
		case 'd':
			h.scroll(h.height / 2)
		case 'u':
			h.scroll(-h.height / 2)
		case 'n', 'p':
			step := 1
			if e.Rune() == 'p' {
				step = -1
			}
			for i, name := range h.order {
				if name == h.topic && i+step >= 0 && i+step < len(h.order) {
					h.follow(h.order[i+step])
					break
				}
			}
		}
	}
	switch key {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return true
	case tcell.KeyF1:
		h.follow("How to use help")
	case tcell.KeyF2:
		h.follow("Contents")
	case tcell.KeyF3, tcell.KeyLeft:
		if n := len(h.history); n > 0 {
			h.helpPosition = h.history[n-1]
			h.history = h.history[:n-1]
		}
	case tcell.KeyRight, tcell.KeyEnter:
		if h.selected >= 0 && h.selected < len(h.links) {
			h.follow(h.links[h.selected].target)
		}
	case tcell.KeyHome:
		h.top, h.selected = 0, 0
	case tcell.KeyEnd:
		h.top = max(0, len(h.rows)-2)
	case tcell.KeyPgDn, tcell.KeyCtrlV:
		h.scroll(h.height - 1)
	case tcell.KeyPgUp, tcell.KeyBackspace, tcell.KeyBackspace2:
		h.scroll(1 - h.height)
	case tcell.KeyTab, tcell.KeyDown, tcell.KeyCtrlN, tcell.KeyBacktab, tcell.KeyUp, tcell.KeyCtrlP:
		step := 1
		if key == tcell.KeyBacktab || key == tcell.KeyUp || key == tcell.KeyCtrlP {
			step = -1
		}
		next := h.selected + step
		if h.visible(next) {
			h.selected = next
		} else if key == tcell.KeyTab || key == tcell.KeyBacktab {
			// Tab cycles within the current screen. Arrows also scroll the text.
			for h.visible(h.selected - step) {
				h.selected -= step
			}
		} else {
			h.scroll(step)
		}
	}
	return false
}

// scroll counts source lines rather than the screen rows occupied by
// long paragraphs. MC ignores forward jumps that would leave the topic.
func (h *Help) scroll(lines int) {
	if lines < 0 || (h.more && h.top+lines < len(h.rows)) {
		h.top = max(0, h.top+lines)
	}
}

// visible excludes targets outside the viewport and the no-selection value.
func (h *Help) visible(i int) bool {
	return i >= 0 && i < len(h.links) && h.links[i].row >= h.offset && h.links[i].row < h.offset+h.height
}

// helpWord keeps markup separate from the printable width and hit target.
type helpWord struct {
	x, y, link int
	text, role string
}

// layout interprets MC's single-byte style and link delimiters. Keep an
// entire word together when wrapping, including spaces inside a styled link.
func (h *Help) layout(width int) []helpWord {
	h.links = h.links[:0]
	h.rows = append(h.rows[:0], 0)
	var words []helpWord
	var word strings.Builder
	x, y, link := 0, 0, -1
	role := "_default_"
	flush := func() {
		if word.Len() == 0 {
			return
		}
		text := word.String()
		n := runewidth.StringWidth(text)
		if x+n >= width {
			x = 0
			y++
		}
		words = append(words, helpWord{x, y, link, text, role})
		x += n
		word.Reset()
	}
	// The main page uses the terminal's alternate line-drawing alphabet.
	const acs = "lqwkxtunvmj"
	glyphs := []rune("┌─┬┐│├┤┼┴└┘")
	graphics := false
	text := h.pages[h.topic]
	for len(text) > 0 {
		c := text[0]
		text = text[1:]
		switch c {
		case 1:
			link = len(h.links)
			h.links = append(h.links, helpLink{row: y})
		case 2:
			target, rest, ok := strings.Cut(text, "\x03")
			if ok && link >= 0 {
				h.links[link].target = target
				text = rest
			}
			flush()
			link = -1
		case 5, 6:
			flush()
			graphics = c == 5
		case 7:
			word.WriteString("4.8.33") // Reference manual version, not the port's build.
		case 8:
			role = "helpbold"
		case 20:
			role = "helpitalic"
		case 11:
			flush()
			role = "_default_"
		case '\n':
			flush()
			x = 0
			y++
			if len(text) > 0 {
				h.rows = append(h.rows, y)
			}
		case '\t':
			flush()
			x = (x/8 + 1) * 8
		case ' ':
			flush()
			if x >= width-1 {
				x = 0
				y++
			} else {
				if link >= 0 || role != "_default_" {
					words = append(words, helpWord{x, y, link, " ", role})
				}
				x++
			}
		default:
			if i := strings.IndexByte(acs, c); graphics && i >= 0 {
				word.WriteRune(glyphs[i])
			} else {
				word.WriteByte(c)
			}
		}
	}
	flush()
	h.offset = h.rows[h.top]
	h.more = y >= h.offset+h.height
	return words
}

// Present draws help last, then flushes once so changing pages never
// briefly reveals a frame of the underlying editor or file manager.
func (v View) Present() {
	if v.Screens != nil {
		v.Screens.DrawWindows(v)
	}
	if v.Recall != nil {
		v.Recall.draw(v)
	}
	if h := v.Help; h != nil {
		w, rows := v.Size()
		width := min(80, w-16)
		h.height = min(rows-4, max(2*rows/3, 18))
		if width > 0 && h.height > 0 {
			f := (&Dialog{title: helpTitle}).centered(v, width+4, h.height+4)
			f.base = v.Style("help._default_")
			f.frame()
			words := h.layout(width)
			h.areas = h.areas[:0]

			if !h.visible(h.selected) {
				h.selected = -1
				for i := range h.links {
					if h.visible(i) {
						h.selected = i
						break
					}
				}
			}
			for _, word := range words {
				if word.y < h.offset || word.y >= h.offset+h.height {
					continue
				}
				role := word.role
				if word.link >= 0 {
					x := f.x + 2 + word.x
					h.areas = append(h.areas, target{left: x, right: x + runewidth.StringWidth(word.text), row: f.y + 2 + word.y - h.offset, id: word.link})
					role = "helplink"
					if word.link == h.selected {
						role = "helpslink"
					}
				}
				f.text(2+word.x, 2+word.y-h.offset, v.Style("help."+role), runewidth.Truncate(word.text, width-word.x, ""))
			}
			v.keyBar(w, rows-1, []string{"Help", "Index", "Prev", "", "", "", "", "", "", "Quit"})
			v.ShowCursor(w-1, rows-1)
		}
	}
	v.Show()
}

// Click follows the visible link under the pointer. In the surrounding
// text MC scrolls one source line toward the clicked half of the page.
func (h *Help) Click(x, y, rows int, back bool) {
	if back {
		h.Key(tcell.NewEventKey(tcell.KeyF3, 0, 0))
		return
	}
	for _, a := range h.areas {
		if y == a.row && x >= a.left && x < a.right {
			h.selected = a.id
			h.follow(h.links[a.id].target)
			return
		}
	}
	if y < rows/2 {
		h.scroll(-1)
	} else {
		h.scroll(1)
	}
}
