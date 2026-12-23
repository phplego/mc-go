package ui

import (
	"strings"
	"unicode"

	"mc-go/internal/config"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// hotlist keeps the list selection independent of the button with keyboard focus.
type hotlist struct {
	group                           *config.HotEntry
	popup                           *Dialog
	cwd                             string
	confirm, safe, dirty            bool
	moving, insert, accepted        bool
	items                           []*config.HotEntry
	current, top, height, pathWidth int
	chosen                          string
}

// Hotlist opens the root even when the profile has no bookmarks.
func Hotlist(root *config.HotEntry, cwd string, confirm, safe bool) *Dialog {
	h := &hotlist{cwd: cwd, confirm: confirm, safe: safe}
	h.open(root)
	return &Dialog{title: "Directory hotlist", hotlist: h}
}

// open adds the parent row only to the displayed list, leaving the tree intact.
func (h *hotlist) open(group *config.HotEntry) {
	h.group, h.items = group, group.Bookmarks()
	if group.Parent != nil {
		h.items = append([]*config.HotEntry{group.Parent}, h.items...)
	}
	h.current, h.top = 0, 0
}

// hotlistKey handles navigation and returns a directory only on explicit selection.
func (d *Dialog) hotlistKey(e *tcell.EventKey) bool {
	h := d.hotlist
	n := len(h.items)
	if h.popup != nil {
		// Confirming deletion repaints the frame before opening the next query.
		if h.popup.title == "Delete" {
			h.pathWidth = 0
		}
		h.editKey(e)
		if h.popup == nil {
			d.focus = 0
		}
		return false
	}
	// Button accelerators in tab order. Zero is the list itself.
	keys := "ttaucgerm" // Both the list and Change to activate the selection.
	if h.moving {
		keys = "ttucip"
	}
	var action rune
	switch e.Key() {
	case tcell.KeyEscape, tcell.KeyF10, tcell.KeyCtrlC:
		return true
	case tcell.KeyTab:
		d.focus = (d.focus + 1) % len(keys)
	case tcell.KeyBacktab:
		d.focus = (d.focus + len(keys) - 1) % len(keys)
	case tcell.KeyUp:
		h.current = (h.current + n - 1) % max(1, n)
	case tcell.KeyDown:
		h.current = (h.current + 1) % max(1, n)
	case tcell.KeyHome:
		h.current = 0
	case tcell.KeyEnd:
		h.current = max(0, n-1)
	case tcell.KeyPgUp:
		h.current = max(0, h.current-h.height+1)
	case tcell.KeyPgDn:
		h.current = max(0, min(n-1, h.current+h.height-1))
	case tcell.KeyLeft:
		action = 'u'
	case tcell.KeyRight:
		if n > 0 && h.items[h.current].Path == "" {
			action = 't'
		}
	case tcell.KeyEnter:
		action = rune(keys[d.focus])
	case tcell.KeyRune:
		action = unicode.ToLower(e.Rune())
		if !strings.ContainsRune(keys, action) {
			return false
		}
	}
	switch action {
	case 't':
		if n == 0 {
			return true
		}
		item := h.items[h.current]
		if item.Path != "" {
			h.accepted = true
			h.chosen = item.Path
			return true
		}
		h.open(item)
	case 'u':
		group := h.group
		if group.Parent != nil {
			group = group.Parent
		}
		h.open(group)
	case 'c':
		return true
	case 'i', 'p':
		h.accepted = true
		h.insert = action == 'i'
		return true
	default:
		h.edit(action)
	}
	return false
}

// drawHotlist reserves the bottom rows for the selected path and both button rows.
func (d *Dialog) drawHotlist(v View) {
	cols, rows := v.Size()
	f := d.centered(v, cols-6, rows-2)
	h := d.hotlist
	if h.moving {
		f.h -= 4
		f.y += 2
	}
	f.frame()
	title := h.group.Name
	if h.group.Parent == nil {
		title = "Top level group"
	}
	width := f.w - 10
	// The destination list uses the three path rows for more bookmarks.
	h.height = f.h - 12
	if h.moving {
		h.height += 3
	} else {
		f.group(3, f.h-8, f.w-6, 3, "Directory path")
	}
	f.group(3, 2, f.w-6, h.height+2, runewidth.Truncate(title, width, ""))
	f.rule(f.h - 5)

	// Keep the selection visible after navigation and terminal resizes.

	n := len(h.items)
	h.top = max(0, min(h.top, n-h.height, h.current))
	h.top = max(h.top, h.current-h.height+1)
	d.setList(f.x+5, f.y+3, width, h.height, h.top)
	path := ""
	for row := 0; row < h.height; row++ {
		i := row + h.top
		label, detail := "", ""
		if i < n {
			item := h.items[i]
			label, detail = item.Name, item.Path
			if item == h.group.Parent {
				label, detail = "..", ".."
			} else if item.Path == "" {
				label = "->" + label
				detail = "Subgroup - press ENTER to see list"
			}
		}
		style := f.base
		if i == h.current {
			path = detail
			style = f.role("hotfocus")
			if d.focus != 0 {
				style = f.role("focus")
			}
		}
		f.text(5, 3+row, style, runewidth.FillRight(shortName(label, width), width))
	}
	if n > h.height {
		// Reserve the two ends of the scroll bar for overflow arrows.
		x := f.w - 4
		if h.top > 0 {
			f.text(x, 3, f.base, "^")
		}
		if h.top+h.height < n {
			f.text(x, h.height+2, f.base, "v")
		}
		if h.height > 2 {
			f.text(x, 4+h.current*(h.height-2)/n, f.base, "*")
		}
	}

	y := f.h - 4
	f.control(1, 3, y, "[< Change to >]", 10)
	if h.moving {
		f.control(2, 19, y, "[ Up ]", 2)
		f.control(3, f.w-13, y, "[ Cancel ]", 2)
		f.control(4, 3, y+1, "[ Insert ]", 2)
		f.control(5, 14, y+1, "[ Append ]", 3)
	} else {
		// MC clears the entire previous label when the next path is shorter.
		label := shortName(path, width+2)
		h.pathWidth = min(width+2, max(h.pathWidth, runewidth.StringWidth(label)))
		f.text(5, f.h-7, f.base, runewidth.FillRight(label, h.pathWidth))
		f.control(2, 19, y, "[ Add current ]", 2)
		f.control(3, 35, y, "[ Up ]", 2)
		f.control(4, f.w-13, y, "[ Cancel ]", 2)
		f.control(5, 3, y+1, "[ New group ]", 6)
		f.control(6, 17, y+1, "[ New entry ]", 6)
		f.control(7, 31, y+1, "[ Remove ]", 2)
		f.control(8, 42, y+1, "[ Move ]", 2)
	}
	if d.focus == 0 {
		v.ShowCursor(f.x+13, f.y+y)
	}
	if h.popup != nil {
		h.popup.draw(v)
	}
}
