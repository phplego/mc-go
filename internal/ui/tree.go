package ui

import (
	"path/filepath"
	"slices"
	"strings"

	"mc-go/internal/panel"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// Tree stores only visited branches in display order. Each subtree occupies
// a contiguous range, so forgetting a directory never touches the filesystem.
type Tree struct {
	listArea
	shown            []string // Visible rows can skip whole subtrees in dynamic mode.
	paths            []string
	index, top, rows int
	touched, dynamic bool
	ownsKeys         bool
	restored         bool
	siblings         bool
	searching        bool
	prefix           string
}

// NewTree starts at the root without scanning the disk.
func NewTree() *Tree { return &Tree{paths: []string{"/"}} }

// RestoredTree starts with the directories already discovered while
// loading the opposite listing. No additional filesystem scan is needed.
func RestoredTree(p *panel.Panel, side int) *Tree {
	t := NewTree()
	t.restored = true
	// At startup MC focuses the left widget before applying current_is_left.
	t.ownsKeys = side == 0
	if p.Path != "/" {
		t.paths = append(t.paths, p.Path)
		t.index = 1
	}
	var names []string
	for _, e := range p.Rows {
		if e.Directory && e.Name != ".." && e.Target == "" {
			names = append(names, e.Name)
		}
	}
	slices.Sort(names)
	t.Expand(names)
	t.index = 0
	return t
}

// Reopen reuses the last scan but gives the picker its own selection.
func (t *Tree) Reopen() *Tree {
	if t == nil {
		return NewTree()
	}
	return &Tree{paths: slices.Clone(t.paths)}
}

// status shows the typed prefix while quick search owns the keyboard.
func (t *Tree) status() string {
	if t.searching {
		return "/" + t.prefix
	}
	return t.Path()
}

// search wraps once. Unmatched characters leave both prefix and selection intact.
func (t *Tree) search(prefix string, offset int) {
	for n := 0; n < len(t.paths); n++ {
		i := (t.index + n + offset) % len(t.paths)
		if strings.HasPrefix(filepath.Base(t.paths[i]), prefix) {
			t.index = i
			t.prefix = prefix
			return
		}
	}
}

// Path returns the unabridged selection, including when its label is clipped.
func (t *Tree) Path() string { return t.paths[t.index] }

// end skips descendants but not siblings whose names share the same prefix.
func (t *Tree) end(i int) int {
	prefix := strings.TrimSuffix(t.paths[i], "/") + "/"
	i++
	for i < len(t.paths) && strings.HasPrefix(t.paths[i], prefix) {
		i++
	}
	return i
}

// Expand merges a sorted directory listing with the known branches. Only
// immediate children are read. Retained children keep their own descendants.
func (t *Tree) Expand(names []string) {
	i := t.index + 1
	end := t.end(t.index)
	var next []string
	for _, name := range names {
		path := filepath.Join(t.Path(), name)
		for i < end && t.paths[i] < path {
			i = t.end(i)
		}
		if i < end && t.paths[i] == path {
			j := t.end(i)
			next = append(next, t.paths[i:j]...)
			i = j
		} else {
			next = append(next, path)
		}
	}
	t.paths = slices.Replace(t.paths, t.index+1, end, next...)
}

// Forget selects the following entry, or the last remaining entry at EOF.
func (t *Tree) Forget() {
	if t.index == 0 {
		return
	}
	t.paths = slices.Delete(t.paths, t.index, t.end(t.index))
	t.index = min(t.index, len(t.paths)-1)
}

// move walks the visible list in static mode and siblings in dynamic mode.
func (t *Tree) move(delta int) {
	if !t.dynamic {
		t.index = max(0, min(len(t.paths)-1, t.index+delta))
		return
	}
	if t.index == 0 {
		return
	}
	t.siblings = true
	parent := filepath.Dir(t.Path())
	step := 1
	if delta < 0 {
		step = -1
		delta = -delta
	}
	for i := t.index + step; i > 0 && i < len(t.paths) && delta > 0; i += step {
		if filepath.Dir(t.paths[i]) == parent {
			t.index = i
			delta--
		}
	}
}

// Key returns an action only when the caller needs to access a directory
// or hand control back to the panel. Static mode leaves left/right unused.
func (t *Tree) Key(e *tcell.EventKey) string {
	t.touched = true
	if t.searching {
		switch e.Key() {
		case tcell.KeyRune:
			t.search(t.prefix+string(e.Rune()), 0)
			return ""
		case tcell.KeyCtrlS:
			t.search(t.prefix, 1)
			return ""
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if r := []rune(t.prefix); len(r) > 0 {
				t.prefix = string(r[:len(r)-1])
			}
			return ""
		}
		t.searching = false
	}
	if e.Key() == tcell.KeyCtrlS {
		t.searching = true
		t.prefix = ""
		return ""
	}
	switch e.Key() {
	case tcell.KeyEnter:
		return "Choose"
	case tcell.KeyCtrlC, tcell.KeyF10, tcell.KeyEsc:
		return "Cancel"
	case tcell.KeyF2:
		return "Scan"
	case tcell.KeyF3:
		t.Forget()
	case tcell.KeyF4:
		t.dynamic = !t.dynamic
		t.siblings = false
	case tcell.KeyF5:
		return "Copy"
	case tcell.KeyF6:
		return "Move"
	case tcell.KeyF8:
		return "Delete"
	case tcell.KeyHome:
		t.index = 0
	case tcell.KeyEnd:
		t.index = len(t.paths) - 1
		t.top = max(0, t.index-t.rows+4)
	case tcell.KeyDown:
		t.move(1)
	case tcell.KeyUp:
		t.move(-1)
	case tcell.KeyPgDn:
		t.move(t.rows - 1)
	case tcell.KeyPgUp:
		t.move(1 - t.rows)
	case tcell.KeyLeft:
		if t.dynamic {
			t.siblings = false
			t.index = slices.Index(t.paths, filepath.Dir(t.Path()))
		}
	case tcell.KeyRight:
		if t.dynamic {
			return "Child"
		}
	default:
		return "Pass"
	}
	return ""
}

// Child enters the first subdirectory if the scan found one.
func (t *Tree) Child() {
	t.siblings = false
	if t.index+1 < t.end(t.index) {
		t.index++
	}
}

// label keeps a vertical guide where an ancestor has another sibling.
func (t *Tree) label(i int) string {
	if t.paths[i] == "/" {
		return "/"
	}
	depth := strings.Count(t.paths[i], "/")
	var parts []string
	for i >= 0 && t.paths[i] != "/" {
		path := t.paths[i]
		parent := filepath.Dir(path)
		j := t.end(i)
		more := j < len(t.paths) && filepath.Dir(t.paths[j]) == parent
		part := "   "
		if len(parts) == 0 {
			part = "└─ " + filepath.Base(path)
			if more {
				part = "├─ " + filepath.Base(path)
			}
		} else if more {
			part = "│  "
		}
		parts = append(parts, part)
		for i--; i >= 0 && t.paths[i] != parent; i-- {
		}
	}
	slices.Reverse(parts)
	// A restored branch can omit intermediate directories. The tree
	// still indents its first known entry to its absolute depth.
	return " " + strings.Repeat("   ", depth-len(parts)) + strings.Join(parts, "")
}

// list leaves three rows of context around the cursor like MC. At the end
// of the tree the empty rows below the last entry remain visible.
func (t *Tree) list(v View, x, y, w, h int, base, focus tcell.Style) {
	t.rows = max(1, h)
	// Dynamic navigation shows the route, siblings and direct children.
	// Horizontal movement restores the route, vertical movement browses siblings.
	if t.dynamic {
		var visible []string
		selected := t.Path()
		parent := filepath.Dir(selected)
		for _, path := range t.paths {
			// Root has no siblings. The first Right opens its children.
			if selected == "/" && path != "/" {
				continue
			}
			dir := filepath.Dir(path)
			sibling := path != "/" && dir == parent
			ancestor := !t.siblings && strings.HasPrefix(selected, strings.TrimSuffix(path, "/")+"/")
			if path == selected || dir == selected || sibling || ancestor {
				visible = append(visible, path)
			}
		}
		branch := Tree{paths: visible, index: slices.Index(visible, selected)}
		branch.list(v, x, y, w, h, base, focus)
		t.listArea, t.shown = branch.listArea, branch.shown
		return
	}
	margin := min(3, (t.rows-1)/2)
	t.top = max(0, max(t.index-t.rows+1+margin, min(t.top, t.index-margin)))
	t.setList(x, y, w, h, t.top)
	t.shown = t.paths[t.top:min(len(t.paths), t.top+h)]
	for i := t.top; i < min(len(t.paths), t.top+h); i++ {
		style := base
		if i == t.index {
			style = focus
		}
		put(v, x, y+i-t.top, style, runewidth.FillRight(shortName(t.label(i), w), w))
	}
}

// keys advertises the mode F4 would switch to, not the current mode.
func (t *Tree) keys(v View, w, y int, panel bool) {
	labels := []string{"Help", "Rescan", "Forget", "Dynamc", "Copy", "RenMov", "", "Rmdir", "", ""}
	if t.dynamic {
		labels[3] = "Static"
	}
	if panel {
		labels[8], labels[9] = "PullDn", "Quit"
	}
	v.keyBar(w, y, labels)
}

// The picker reserves four rows above and five below, including the key bar.
const treeTop = 4

// draw overlays the same picker on the file manager or Find File.
func (t *Tree) draw(v View) {
	w, h := v.Size()
	f := (&Dialog{title: "Directory tree"}).centered(v, w-20, h-9)
	f.y = treeTop
	f.frame()
	t.list(v, f.x+2, f.y+2, f.w-4, f.h-6, f.base, f.role("focus"))
	f.rule(f.h - 4)
	if t.searching {
		f.text(3, f.h-3, f.role("focus"), runewidth.FillRight(shortName(t.status(), f.w-5), f.w-5))
	} else {
		f.text(3, f.h-3, f.base, shortPath(t.Path(), f.w-6))
	}
	t.keys(v, w, h-1, false)
	v.ShowCursor(w-1, h-1)
	if t.touched {
		v.ShowCursor(f.x+f.w-2, f.y+f.h-3)
	}
}

// panel keeps the normal panel border and uses its mini-info row for the path.
func (t *Tree) panel(v View, x, y, w, b int, active bool) {
	base := v.Style("core._default_")
	focus := base
	if active {
		// MC installs the tree labels on first focus and leaves them on
		// the function bar when Tab returns to the other panel.
		t.ownsKeys = true
		focus = v.Style("core.selected")
	}
	line := strings.Repeat(v.glyph("dhoriz", "─"), w-2)
	put(v, x, y, base, "┌"+line+"┐")
	put(v, x+(w-16)/2, y, base, " Directory tree ")
	put(v, x, b, base, "└"+line+"┘")
	for row := y + 1; row < b; row++ {
		put(v, x, row, base, "│"+strings.Repeat(" ", w-2)+"│")
	}
	if v.MiniInfo {
		b -= 2
		put(v, x, b, base, "├"+line+"┤")
		put(v, x+1, b+1, base, shortPath(t.status(), w-2))
	}
	t.list(v, x+1, y+1, w-2, b-y-1, base, focus)
}

// ChooseRow resolves a double click against the last rendered branch.
// A single click only focuses the tree, and the wheel leaves it unchanged.
func (t *Tree) ChooseRow(e *tcell.EventMouse) bool {
	if !t.hit(e) {
		return false
	}
	_, y := e.Position()
	row := y - t.menuBox.Min.Y
	if row >= len(t.shown) {
		return false
	}
	t.index = slices.Index(t.paths, t.shown[row])
	return true
}
