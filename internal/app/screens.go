package app

import (
	"fmt"
	"os"
	"os/user"
	"slices"
	"strings"

	"mc-go/internal/i18n"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// A screen owns an entire editor window stack, viewer or comparison.
// Slot zero represents the panels. Switching never reopens a document.
type screen struct {
	doc, returnToDiff *document
	remote            *vfs.Remote
}

// rememberScreen records the current top window only when switching.
// Until then a document can open and close without allocating a slot.
func (a *session) rememberScreen() {
	if a.doc == nil {
		return
	}
	if a.currentScreen == 0 {
		a.currentScreen = len(a.screens)
		s := screen{remote: a.panels[a.active].Remote}
		// The panel can disconnect while a viewer still reads the remote file.
		if s.remote != nil {
			s.remote.Retain()
		}
		a.screens = append(a.screens, s)
	}
	s := &a.screens[a.currentScreen]
	s.doc, s.returnToDiff = a.doc, a.returnToDiff
}

// switchScreen restores the whole tool, including F4's return to a diff.
func (a *session) switchScreen(index int) {
	if index == a.currentScreen {
		return
	}
	a.currentScreen = index
	s := a.screens[index]
	a.doc, a.returnToDiff = s.doc, s.returnToDiff
	if a.doc != nil && a.doc.edit == nil {
		a.doc.first = true
	}
	if a.doc == nil {
		a.refresh(nil, false)
	}
}

// removeScreen runs after the last editor window or viewer has closed.
func (a *session) removeScreen() {
	i := a.currentScreen
	if i == 0 {
		return
	}
	if r := a.screens[i].remote; r != nil {
		r.Close()
	}
	a.screens = slices.Delete(a.screens, i, i+1)
	a.currentScreen = 0
}

// screenKey handles MC's global dialog shortcuts. MC cycles newest first
// even though the list displays panels first and new screens at the bottom.
func (a *session) screenKey(e *tcell.EventKey) bool {
	if e.Key() != tcell.KeyRune || e.Modifiers() != tcell.ModAlt {
		return false
	}
	switch e.Rune() {
	case '`':
		a.listScreens()
	case '{', '}':
		if len(a.screens) == 0 {
			return true
		}
		a.rememberScreen()
		delta := 1
		if e.Rune() == '}' {
			delta = -1
		}
		n := len(a.screens)
		a.switchScreen((a.currentScreen + delta + n) % n)
	default:
		return false
	}
	return true
}

// listScreens builds fresh labels so edits and directory changes are visible.
func (a *session) listScreens() {
	cols, _ := a.view.Size()
	width := cols*2/3 - 2
	// Standalone tools have one document and no file manager to return to.
	if len(a.screens) == 0 {
		a.view.Screens = ui.Screens([]string{a.doc.screenTitle(width)}, 0)
		return
	}
	a.rememberScreen()
	labels := make([]string, len(a.screens))
	host, _ := os.Hostname()
	login := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		login = u.Username
	}
	labels[0] = fmt.Sprintf("Panels: [%s@%s]:%s", login, host, a.panels[a.active].Title)
	for i, s := range a.screens[1:] {
		labels[i+1] = s.doc.screenTitle(width)
	}
	a.view.Screens = ui.Screens(labels, a.currentScreen)
}

// screenTitle keeps the modified marker visible when long names are clipped.
func (d *document) screenTitle(width int) string {
	label := func(name string, modified bool, n int) string {
		mark := "    "
		if modified {
			mark = "(*) "
		}
		if excess := runewidth.StringWidth(name) - n; excess > 0 {
			name = runewidth.TruncateLeft(name, excess+3, "...")
		}
		return mark + name
	}
	if d.edit != nil {
		name := d.edit.Path
		if name == "" {
			name = i18n.Translate("[NoName]")
		}
		return i18n.Translate("Edit: ") + label(name, d.edit.Modified(), width-10)
	}
	if d.read != nil {
		return i18n.Translate("View: ") + label(d.read.Path, d.read.Modified(), width-10)
	}
	v := d.diff
	n := (width - 13) / 2
	return i18n.Translate("Diff: ") + label(v.Paths[0], v.Backups[0] != nil, n) + " |  " + label(v.Paths[1], v.Backups[1] != nil, n)
}

// confirmScreens replaces the ordinary quit prompt whenever panels hide tools.
func (a *session) confirmScreens() bool {
	n := len(a.screens) - 1
	format := i18n.Plural("You have %zu opened screen. Quit anyway?", "You have %zu opened screens. Quit anyway?", n)
	a.view.Options = &ui.Prompt{Title: "The Midnight Commander", Message: fmt.Sprintf(strings.ReplaceAll(format, "%zu", "%d"), n), Buttons: []string{"Yes", "No"}}
	return false
}

// closeScreens visits the newest tool first. Each tool pauses shutdown
// for its own save dialogs, including modified windows below the active one.
func (a *session) closeScreens() bool {
	a.closingScreens = true
	for len(a.screens) > 1 {
		a.switchScreen(len(a.screens) - 1)
		if a.doc.diff != nil {
			a.quitDiff()
		} else {
			a.requestClose(true)
		}
		if a.doc != nil {
			return false
		}
	}
	return true
}
