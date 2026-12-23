package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"mc-go/internal/operations"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// MC shows all known bits in the summary, but only user-modifiable bits
// have rows. lsattr versions differ in both flag count and column order.
const summaryFlags = "suSDiadAcBZXEjItTehCxFNPV"
const editableFlags = "suSDiadActTeFP"

var attrLabels = []string{
	"Secure deletion", "Undelete", "Synchronous updates", "Synchronous directory updates",
	"Immutable", "Append only", "No dump", "No update atime", "Compress", "No tail merging",
	"Top of directory hierarchies", "Inode uses extents", "Casefolded file", "Project hierarchy",
}

// Chattr keeps the marked mask separate from the displayed values.
// Only a confirmed action produces paths for the caller to update.
type Chattr struct {
	paths                  []string
	flags, marked          string
	top, rows, last, thumb int
	Apply                  []string
	Mask, Values           string
}

// NewChattr displays the first selected entry until Set advances the list.
func NewChattr(paths []string) *Dialog {
	flags, err := operations.Attributes(paths[0])
	if err != nil {
		return Error(err.Error())
	}
	n := len(editableFlags) + 2
	if len(paths) > 1 {
		n += 4
	}
	return &Dialog{title: "Chattr command", controls: n, Attr: &Chattr{paths: paths, flags: flags}}
}

// toggleFlag changes a single letter without depending on its lsattr offset.
func toggleFlag(flags, flag string) string {
	if strings.Contains(flags, flag) {
		return strings.Replace(flags, flag, "", 1)
	}
	return flags + flag
}

// attrKey handles list navigation before the surrounding dialog buttons.
func (d *Dialog) attrKey(e *tcell.EventKey) bool {
	a := d.Attr
	n := len(editableFlags)
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return true
	case tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn:
		// Page keys scroll the list while keeping the cursor on its row.
		// At the limit a second press selects the first or last entry.
		top := a.top
		if e.Key() == tcell.KeyHome || e.Key() == tcell.KeyPgUp {
			a.top = max(0, a.top-a.rows)
			d.focus -= top - a.top
			if e.Key() == tcell.KeyHome || a.top == top {
				a.top, d.focus = 0, 0
			}
		} else {
			a.top = min(n-a.rows, a.top+a.rows)
			d.focus += a.top - top
			if e.Key() == tcell.KeyEnd || a.top == top {
				a.top, d.focus = n-a.rows, n-1
			}
		}
		a.thumb = a.last + a.top - top
	case tcell.KeyLeft, tcell.KeyUp:
		d.focus = (d.focus + d.controls - 1) % d.controls
	case tcell.KeyRight, tcell.KeyDown:
		d.focus = (d.focus + 1) % d.controls
	case tcell.KeyTab:
		if d.focus < n {
			d.focus = n
		} else if d.focus == d.controls-1 {
			d.focus = a.last
		} else {
			d.focus++
		}
	case tcell.KeyBacktab:
		if d.focus < n {
			d.focus = d.controls - 1
		} else if d.focus == n {
			d.focus = a.last
		} else {
			d.focus--
		}
	case tcell.KeyInsert, tcell.KeyRune:
		keys := "sc"
		if len(a.paths) > 1 {
			keys = "amelsc"
		}
		if i := strings.IndexRune(keys, e.Rune()); i >= 0 {
			d.focus = n + i
			return d.attrKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
		}
		if d.focus >= n {
			return false
		}
		flag := string(editableFlags[d.focus])
		switch {
		case e.Rune() == ' ':
			a.flags = toggleFlag(a.flags, flag)
			if !strings.Contains(a.marked, flag) {
				a.marked += flag
			}
		case e.Key() == tcell.KeyInsert, e.Rune() == 't', e.Rune() == 'T':
			a.marked = toggleFlag(a.marked, flag)
			if e.Key() == tcell.KeyInsert {
				d.focus = min(n-1, d.focus+1)
			}
		}
	case tcell.KeyEnter:
		if d.focus == d.controls-1 {
			return true
		}
		a.Apply, a.Mask, a.Values = a.paths[:1], editableFlags, a.flags
		if d.focus >= n && d.focus < d.controls-2 {
			a.Apply = a.paths
			if d.focus != n {
				a.Mask = a.marked
			}
			switch d.focus - n {
			case 2:
				a.Values = editableFlags
			case 3:
				a.Values = ""
			}
		}
		return true
	}
	return false
}

// drawAttributes keeps the file summary and action buttons fixed while
// scrolling the attribute list on short terminals.
func (d *Dialog) drawAttributes(v View) {
	a := d.Attr
	_, height := v.Size()
	extra := 0
	if len(a.paths) > 1 {
		extra = 3
	}
	a.rows = min(len(editableFlags), height-11-extra)
	f := d.centered(v, 45, 9+extra+a.rows)
	f.y = (height - f.h) / 2
	f.frame()
	name := shortName(filepath.Base(a.paths[0]), 41)
	f.text((f.w-runewidth.StringWidth(name))/2, 2, f.base, name)
	for i, flag := range summaryFlags {
		style := f.base
		if !strings.ContainsRune(editableFlags, flag) {
			style = f.Style("core.disabled")
		}
		if !strings.ContainsRune(a.flags, flag) {
			flag = '-'
		}
		f.text(10+i, 3, style, string(flag))
	}
	f.rule(4)
	// MC repaints the scroll indicator when the list scrolls or loses focus.
	if d.focus < len(editableFlags) {
		a.last = d.focus
		top := max(a.last-a.rows+1, min(a.last, min(a.top, len(editableFlags)-a.rows)))
		if top != a.top {
			a.top, a.thumb = top, a.last
		}
	} else {
		a.thumb = a.last
	}
	for j := 0; j < a.rows; j++ {
		i := a.top + j
		flag := rune(editableFlags[i])
		check := " "
		if strings.ContainsRune(a.flags, flag) {
			check = "x"
		}
		if strings.ContainsRune(a.marked, flag) {
			f.text(2, 5+j, f.base, "*")
		}
		f.control(i, 3, 5+j, fmt.Sprintf("[%s] (%c) %s", check, flag, attrLabels[i]), -1)
	}
	track := f
	track.y += 3
	track.w--
	track.scrollbar(a.top, a.thumb, a.rows, len(editableFlags))
	f.rule(5 + a.rows)
	if extra != 0 {
		n := len(editableFlags)
		f.control(n, 12, f.h-6, "[ Set all ]", 6)
		f.control(n+1, 24, f.h-6, "[ Marked all ]", 2)
		f.control(n+2, 9, f.h-5, "[ Set marked ]", 3)
		f.control(n+3, 24, f.h-5, "[ Clear marked ]", 3)
		f.rule(f.h - 4)
	}
	f.control(d.controls-2, 14, f.h-3, "[< Set >]", 3)
	f.control(d.controls-1, 24, f.h-3, "[ Cancel ]", 2)
}

// Remaining advances past exactly the entries covered by the chosen action.
func (a *Chattr) Remaining() []string { return a.paths[len(a.Apply):] }
