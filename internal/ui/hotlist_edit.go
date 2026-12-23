package ui

import (
	"fmt"
	"slices"

	"mc-go/internal/config"
	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
)

// selected excludes the synthetic parent link from destructive operations.
func (h *hotlist) selected() *config.HotEntry {
	if len(h.items) == 0 || h.items[h.current] == h.group.Parent {
		return nil
	}
	return h.items[h.current]
}

// edit opens a form over the current list. The destination picker has its own
// cursor so cancelling a move restores the source position without a reload.
func (h *hotlist) edit(action rune) {
	switch action {
	case 'a':
		h.popup = &Dialog{title: "Add to hotlist", message: h.cwd, input: preset(h.cwd), controls: 3}
	case 'g':
		h.popup = &Dialog{title: "New hotlist group", input: preset(""), message: "Name of new group:", controls: 4}
	case 'e':
		h.popup = &Dialog{title: "New hotlist entry", message: "Directory label:", input: preset(h.cwd), mask: preset(h.cwd), controls: 5}
	case 'r':
		if h.selected() != nil {
			h.remove(h.confirm)
		}
	case 'm':
		if item := h.selected(); item != nil {
			dest := &hotlist{moving: true}
			dest.open(h.group)
			h.popup = &Dialog{title: fmt.Sprintf(i18n.Translate("Moving %s"), item.Name), hotlist: dest}
		}
	}
}

// remove asks separately before discarding the contents of a nonempty group.
// The optional first question respects the safe-delete default button.
func (h *hotlist) remove(confirm bool) {
	item := h.selected()
	name := shortName(item.Name, 30)
	if confirm || len(item.Children) > 0 {
		q := &Dialog{title: "Delete", centerQuery: true, controls: 2, recursive: !confirm, message: fmt.Sprintf(i18n.Translate("Group \"%s\" is not empty.\nRemove it?"), name)}
		if confirm {
			q.message = fmt.Sprintf(i18n.Translate(`Are you sure you want to remove entry "%s"?`), name)
			if h.safe {
				q.focus = 1
			}
		}
		h.popup = q
		return
	}
	h.unlink(item)
}

// unlink removes only the bookmark. The target directory is never touched.
func (h *hotlist) unlink(item *config.HotEntry) {
	i := slices.Index(h.group.Children, item)
	h.group.Children = slices.Delete(h.group.Children, i, i+1)
	current := h.current
	h.open(h.group)
	h.current = max(0, min(current, len(h.items)-1))
	h.dirty = true
}

// place translates the visible cursor into a file position. The parent row
// precedes all real entries. Add current always appends at the end.
func (h *hotlist) place(item *config.HotEntry, before, end bool) {
	children := h.group.Children
	pos := len(children)
	if !end && len(h.items) > 0 {
		pos = slices.Index(children, h.items[h.current])
		if !before || pos < 0 {
			pos++
		}
	}
	item.Parent = h.group
	h.group.Children = slices.Insert(children, pos, item)
	current := h.current
	h.open(h.group)
	h.current = current
	h.dirty = true
}

// move resolves the insertion point after unlinking, since source and target
// can share a slice. A group cannot become its own ancestor.
func (h *hotlist) move(dest *hotlist) {
	item := h.selected()
	if dest.selected() == item {
		return
	}
	for parent := dest.group; parent != nil; parent = parent.Parent {
		if parent == item {
			return
		}
	}
	h.unlink(item)
	dest.place(item, dest.insert, false)
	h.open(h.group)
}

// editKey commits only an accepted form. Enter while editing uses the first
// button. A move may also finish directly via Insert or Append.
func (h *hotlist) editKey(e *tcell.EventKey) {
	q := h.popup
	if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyF10 || e.Key() == tcell.KeyCtrlC {
		h.popup = nil
		return
	}
	if dest := q.hotlist; dest != nil {
		if q.hotlistKey(e) {
			h.popup = nil
			if dest.accepted {
				h.move(dest)
			}
		}
		return
	}
	if q.title == "Delete" {
		switch {
		case mnemonic("&No", e.Rune()):
			h.popup = nil
			return
		case mnemonic("&Yes", e.Rune()):
			q.focus = 0
		default:
			if e.Key() != tcell.KeyEnter {
				q.Key(e, nil)
				return
			}
		}
		h.popup = nil
		if q.focus == 0 {
			if !q.recursive {
				h.remove(false)
			} else {
				h.unlink(h.selected())
			}
		}
		return
	}
	// Accelerators are literal text until focus leaves the input fields.
	buttons := []string{"&Append", "&Insert", "&Cancel"}
	if q.title == "Add to hotlist" {
		buttons = []string{"&OK", "&Cancel"}
	}
	first := q.controls - len(buttons)
	if e.Key() != tcell.KeyEnter {
		key := -1
		for i, label := range buttons {
			if mnemonic(label, e.Rune()) {
				key = i
				break
			}
		}
		if q.focus < first || key < 0 {
			q.Key(e, nil)
			return
		}
		q.focus = first + key
	}
	h.popup = nil
	if q.focus == q.controls-1 || q.input.Empty() {
		return
	}
	item := &config.HotEntry{Name: q.input.Value()}
	switch q.title {
	case "Add to hotlist":
		item.Path = h.cwd
	case "New hotlist entry":
		if q.mask.Empty() {
			return
		}
		item.Path = q.mask.Value()
	}
	q.input.remember()
	q.mask.remember()
	h.place(item, q.focus == q.controls-2, q.title == "Add to hotlist")
}
