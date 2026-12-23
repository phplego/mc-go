package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"mc-go/internal/operations"

	"github.com/gdamore/tcell/v2"
)

// permissions distinguishes the displayed values from the bits marked for
// bulk operations. Set applies to the current file only.
type permissions struct {
	operations.Permissions
	paths   []string
	marked  uint32
	changed bool // Insert changes only the bulk mask, never the file mode.
}

// Permission rows follow descending Unix bits from setuid to other execute.
var permissionLabels = []string{
	"set &user ID on execution", "set &group ID on execution", "stick&y bit",
	"&read by owner", "&write by owner", "e&xecute/search by owner",
	"rea&d by group", "write by grou&p", "execu&te/search by group",
	"read &by others", "wr&ite by others", "execute/searc&h by others",
}

// Chmod snapshots the displayed entry and the original selection.
func Chmod(from operations.Endpoint, paths []string) *Dialog {
	if len(paths) == 0 {
		return Error("Select a file first.")
	}
	info, err := from.ReadPermissions(paths[0])
	if err != nil {
		return Error(err.Error())
	}
	d := &Dialog{title: "Chmod command", controls: 14, permissions: &permissions{Permissions: info, paths: paths}}
	if len(paths) > 1 {
		d.multiple = true
		d.controls += 4
	}
	return d
}

// permissionHeight reserves three extra rows for the batch buttons.
func (d *Dialog) permissionHeight() int {
	if len(d.permissions.paths) > 1 {
		return 23
	}
	return 20
}

// permissionKey handles per-file changes before producing a filesystem request.
func (d *Dialog) permissionKey(e *tcell.EventKey) bool {
	p := d.permissions
	// A button mnemonic submits the same request as Enter on that button.
	if e.Key() == tcell.KeyRune {
		buttons := "sc"
		if d.multiple {
			buttons = "amelsc"
		}
		if pos := strings.IndexRune(buttons, e.Rune()); pos >= 0 {
			// A mnemonic activates the button without moving the visible
			// focus behind a subsequent permission error.
			previous := d.focus
			defer func() { d.focus = previous }()
			d.focus = 12 + pos
			e = tcell.NewEventKey(tcell.KeyEnter, 0, 0)
		}
	}
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyCtrlC, tcell.KeyF10:
		return true
	case tcell.KeyUp, tcell.KeyBacktab, tcell.KeyLeft:
		d.focus = (d.focus + d.controls - 1) % d.controls
	case tcell.KeyDown, tcell.KeyTab, tcell.KeyRight:
		d.focus = (d.focus + 1) % d.controls
	case tcell.KeyInsert, tcell.KeyRune:
		if e.Key() == tcell.KeyRune && e.Rune() != ' ' {
			for i, label := range permissionLabels {
				_, hot, _ := menuItem(label)
				if rune(label[hot+1]) == e.Rune() {
					d.focus = i
					break
				}
				if i == 11 {
					return false
				}
			}
		}
		if d.focus < 12 {
			bit := uint32(04000) >> d.focus
			// Changing a checkbox toggles its mask just like Insert.
			p.marked ^= bit
			if e.Key() == tcell.KeyInsert {
				d.focus++
			} else {
				p.Mode ^= bit
				p.changed = true
			}
		}
	case tcell.KeyEnter:
		if d.cancelFocused() {
			return true
		}
		r := &operations.Request{Action: "Chmod", Sources: p.paths, Mode: p.Mode, Mask: 07777}
		if len(p.paths) > 1 && d.focus >= 12 && d.focus < 16 {
			switch d.focus {
			case 13:
				r.Mask = p.marked
			case 14:
				r.Mask, r.Mode = p.marked, 07777
			case 15:
				r.Mask, r.Mode = p.marked, 0
			}
		} else {
			r.Sources = p.paths[:1]
			// An untouched Set advances the selection without writing.
			if !p.changed {
				r.Mask = 0
			}
		}
		d.Request = r
		return true
	}
	return false
}

// NextFiles advances a multi-file dialog only after a successful single Set.
func (d *Dialog) NextFiles() []string {
	if d.permissions != nil && len(d.Request.Sources) == 1 {
		return d.permissions.paths[1:]
	}
	return nil
}

// NextChmod keeps the selected permission bits and the user's error
// policy for this group, while reading each file's own mode afresh.
func (d *Dialog) NextChmod(from operations.Endpoint) *Dialog {
	paths := d.NextFiles()
	if len(paths) == 0 {
		return nil
	}
	next := Chmod(from, paths)
	if next.permissions != nil {
		next.permissions.marked = d.permissions.marked
	}
	next.IgnoreChmod = d.IgnoreChmod
	return next
}

// group draws a titled frame inside a dialog without painting over neighbors.
func (f form) group(x, y, w, h int, title string) {
	g := f.glyph
	line := strings.Repeat(g("horiz", "─"), w-2)
	f.text(x, y, f.base, g("lefttop", "┌")+line+g("righttop", "┐"))
	if title != "" {
		f.text(x+1, y, f.role("title"), " "+title+" ")
	}
	for j := 1; j < h-1; j++ {
		f.text(x, y+j, f.base, g("vert", "│"))
		f.text(x+w-1, y+j, f.base, g("vert", "│"))
	}
	f.text(x, y+h-1, f.base, g("leftbottom", "└")+line+g("rightbottom", "┘"))
}

// centered applies MC's upward offset while preserving the upper margin.
func (d *Dialog) centered(v View, w, h int) form {
	cols, rows := v.Size()
	y := (rows - h) / 2
	if y > 2 {
		y = max(2, y-2)
	}
	return form{View: v, Dialog: d, w: w, h: h, x: (cols - w) / 2, y: y, base: v.Style("dialog._default_")}
}

// drawPermissions keeps type bits in the octal readout even though only the
// low twelve permission bits can be changed.
func (d *Dialog) drawPermissions(v View) {
	p := d.permissions
	f := d.centered(v, 64, d.permissionHeight())
	_, rows := v.Size()
	f.y = (rows - f.h) / 2
	f.frame()
	f.group(3, 2, 33, 14, "Permission")
	f.group(37, 2, 24, 14, "File")
	for i, label := range permissionLabels {
		name, hot, _ := menuItem(label)
		bit := uint32(04000) >> i
		f.checkbox(i, 5, 3+i, hot+4, name, p.Mode&bit != 0)
		if p.marked&bit != 0 {
			f.text(4, 3+i, f.base, "*")
		}
	}
	for i, s := range []string{"Name:", filepath.Base(p.paths[0]), "Permissions (octal):", fmt.Sprintf("%o", p.Mode), "Owner name:", p.Owner, "Group name:", p.Group} {
		f.text(39, i+3, f.base, shortName(s, 20))
	}
	f.rule(16)
	if len(p.paths) > 1 {
		f.control(12, 21, 17, "[ Set all ]", 6)
		f.control(13, 33, 17, "[ Marked all ]", 2)
		f.control(14, 18, 18, "[ Set marked ]", 3)
		f.control(15, 33, 18, "[ Clear marked ]", 3)
		f.rule(19)
	}
	f.control(d.controls-2, 23, f.h-3, "[< Set >]", 3)
	f.control(d.controls-1, 33, f.h-3, "[ Cancel ]", 2)
}
