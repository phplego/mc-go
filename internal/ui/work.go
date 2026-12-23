package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"mc-go/internal/operations"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"golang.org/x/sys/unix"
)

// Work is the terminal's copy of a transfer or the background job selector.
// A conflict temporarily takes focus above the progress display.
type Work struct {
	RotatingDash bool
	dashFrame    int
	dashTime     time.Time
	listArea
	clicks                                        clicks
	FromBase, ToBase                              string
	Group                                         bool
	Partial                                       bool
	Action                                        string
	Progress                                      operations.Progress
	Conflict                                      *operations.Conflict
	Visible, Classic, Paused, Background, Protect bool
	List                                          bool
	Labels                                        []string
	Focus, Index                                  int
}

// dash advances at most ten times per second, using existing copy progress
// redraws. The panel border returns as soon as the last block is written.
func (w *Work) dash(now time.Time) string {
	const frames = "|/-\\"
	p := w.Progress
	if !w.RotatingDash || w.Paused || w.Conflict != nil || w.Partial || p.Counting || p.Bytes <= 0 || p.Bytes >= p.Size {
		return ""
	}
	if now.Sub(w.dashTime) >= time.Second/10 {
		w.dashTime = now
		w.dashFrame = w.dashFrame%len(frames) + 1
	}
	return frames[w.dashFrame-1 : w.dashFrame]
}

// actions follows MC's tab order, including the list and checkbox stops.
func (w *Work) actions() []string {
	if w.Partial {
		return []string{"Delete", "Keep", "Continue copy"}
	}
	if w.List {
		return []string{"Stop", "Resume", "Kill", "OK", "List"}
	}
	if c := w.Conflict; c != nil {
		if c.Chmod {
			return []string{"Ignore", "Ignore all", "Retry", "Abort"}
		}
		a := []string{"Yes", "No", "Append"}
		if c.Existing.Size() > 0 && c.Existing.Size() < c.New.Size() {
			a = append(a, "Reget")
		}
		return append(a, "Protect", "All", "Older", "None", "Smaller", "Size differs", "Abort")
	}
	if w.Progress.Counting {
		return []string{"Abort", "Skip"}
	}
	pause := "Suspend"
	if w.Paused {
		pause = "Continue"
	}
	return []string{"Skip", pause, "Abort"}
}

// fits keeps confirmations inert when a terminal resize hides their buttons.
func (w *Work) fits(v View) bool {
	_, h := v.Size()
	if !v.FitsPanels() {
		return false
	}
	if w.List {
		return h >= 15
	}
	if w.Conflict != nil {
		return h >= 17
	}
	return h >= 12
}

// Key returns an explicit action only. Focus movement never wakes a worker.
func (w *Work) Key(e *tcell.EventKey, v View) string {
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyCtrlC, tcell.KeyF10:
		if w.Partial {
			return "Continue copy"
		}
		if w.List {
			return "OK"
		}
		return "Abort"
	}
	if !w.fits(v) || !w.List && !w.Visible {
		return ""
	}
	actions := w.actions()
	current := actions[w.Focus]
	switch e.Key() {
	case tcell.KeyDown, tcell.KeyUp:
		if w.List {
			delta := 1
			if e.Key() == tcell.KeyUp {
				delta = -1
			}
			w.Index = max(0, min(len(w.Labels)-1, w.Index+delta))
			return ""
		}
		fallthrough
	case tcell.KeyTab, tcell.KeyRight, tcell.KeyBacktab, tcell.KeyLeft:
		delta := 1
		if e.Key() == tcell.KeyBacktab || e.Key() == tcell.KeyLeft || e.Key() == tcell.KeyUp {
			delta = -1
		}
		w.Focus = (w.Focus + delta + len(actions)) % len(actions)
	case tcell.KeyEnter:
		if current == "List" {
			return "OK"
		}
		if current != "Protect" {
			return current
		}
	case tcell.KeyRune:
		if e.Rune() == ' ' && current == "Protect" {
			w.Protect = !w.Protect
			return ""
		}
		for _, action := range actions {
			if action == "List" {
				continue
			}
			if strings.ToLower(action)[hotIndex(action)] == byte(e.Rune()) && e.Rune() < 128 {
				if action == "Protect" {
					w.Protect = !w.Protect
					return ""
				}
				return action
			}
		}
	}
	return ""
}

// hotIndex selects the distinct mnemonic used by each neighboring button.
func hotIndex(action string) int {
	switch action {
	case "Append", "All", "Smaller":
		return 1
	case "Ignore all":
		return 8
	case "None":
		return 3
	case "Suspend":
		return 1
	case "Continue":
		return 3
	case "Protect":
		return 3
	}
	return 0
}

// Draw layers an overwrite query above the active progress window.
func (w *Work) Draw(v View) {
	w.clicks.targets = w.clicks.targets[:0]
	width, height := v.Size()
	if !w.fits(v) {
		v.Clear()
		put(v, 0, 0, v.Style("core._default_"), "Enlarge the terminal to continue.")
		return
	}
	f := form{View: v, Dialog: &Dialog{focus: w.Focus}, base: v.Style("dialog._default_")}
	f.clicks.targets = w.clicks.targets
	defer func() { w.clicks.targets = f.clicks.targets }()
	if w.List {
		f.title = "Background jobs"
		f.w, f.h = 60, 15
		f.x, f.y = (width-f.w)/2, (height-f.h)/2
		f.frame()
		first := max(0, w.Index-8)
		w.setList(f.x+3, f.y+2, 52, 9, first)
		for i := 0; i < 9; i++ {
			text := ""
			if first+i < len(w.Labels) {
				text = w.Labels[first+i]
			}
			style := f.base
			if first+i == w.Index {
				style = v.Style("dialog.dfocus")
				if f.focus == 4 {
					style = v.Style("dialog.dhotfocus")
				}
			}
			f.text(3, 2+i, style, runewidth.FillRight(shortName(text, 52), 52))
		}
		f.rule(11)
		if f.focus == 4 {
			v.ShowCursor(f.x+13, f.y+12)
		}
		f.control(0, 11, 12, "[ Stop ]", 2)
		f.control(1, 20, 12, "[ Resume ]", 2)
		f.control(2, 31, 12, "[ Kill ]", 2)
		f.control(3, 40, 12, "[< OK >]", 3)
		return
	}
	if !w.Visible {
		return
	}
	if !w.Background {
		w.drawProgress(f, width, height)
		if dash := w.dash(time.Now()); dash != "" {
			_, top, _, _ := v.Bounds(0)
			put(v, width-1, top, v.Style("core._default_"), dash)
		}
	}
	// Progress remains visible under the question but cannot accept clicks.
	if w.Partial || w.Conflict != nil {
		f.clicks.targets = f.clicks.targets[:0]
	}
	if w.Partial {
		f.title = w.Action
		f.w, f.h = 47, 7
		f.warning = true
		f.base = f.Style("error._default_")
		f.x, f.y = (width-f.w+1)/2, (height-f.h)/2-1
		f.frame()
		f.text(9, 2, f.base, "Incomplete file was retrieved")
		f.rule(3)
		f.control(0, 4, 4, "[ Delete ]", 2)
		f.control(1, 16, 4, "[ Keep ]", 2)
		f.control(2, 26, 4, "[ Continue copy ]", 2)
	} else if w.Conflict != nil {
		if w.Conflict.Chmod {
			w.drawChmod(f, width, height)
		} else {
			w.drawConflict(f, width, height)
		}
	}
}

// drawChmod places the ExtFS error over the transfer dialog. MC shortens
// the path in the middle so the member name remains visible.
func (w *Work) drawChmod(f form, width, height int) {
	f.title = "Error"
	f.warning = true
	f.base = f.Style("error._default_")
	f.w, f.h = 63, 8
	f.x, f.y = (width-f.w+1)/2, (height-f.h)/2
	f.frame()
	f.text(3, 2, f.base, fmt.Sprintf("Cannot chmod target file %q", shortName(w.ToBase+w.Conflict.Target, 30)))
	f.text(17, 3, f.base, fmt.Sprintf("Operation not supported (%d)", unix.ENOTSUP))
	f.rule(4)
	x := 7
	for i, label := range w.actions() {
		f.control(i, x, 5, "[ "+label+" ]", 2+hotIndex(label))
		x += len(label) + 6
	}
}

// drawConflict displays both snapshots, including timestamps and sizes,
// before offering one-file actions and rules for the rest of the transfer.
func (w *Work) drawConflict(f form, width, height int) {
	c := w.Conflict
	f.title = "File exists"
	f.warning = true
	f.w, f.h = 61, 17
	f.x, f.y = (width-f.w)/2, (height-f.h)/2
	f.base = f.Style("error._default_")
	f.frame()
	home, _ := os.UserHomeDir()
	for i, path := range []string{w.FromBase + c.Source, w.ToBase + c.Target} {
		label, info := "New     : ", c.New
		if i == 1 {
			label, info = "Existing: ", c.Existing
		}
		if home != "" && strings.HasPrefix(path, home+"/") {
			path = "~" + path[len(home):]
		}
		f.text(3, 2+i*2, f.base, label+shortName(path, 45))
		f.text(3, 3+i*2, f.base, fmt.Sprintf("%27d%28s", info.Size(), f.Dates.Date(info.ModTime(), time.Now())))
	}
	f.rule(6)
	f.rule(9)
	f.rule(13)
	f.text(20, 7, f.base, "Overwrite this file?")
	f.text(20, 10, f.base, "Overwrite all files?")
	actions := w.actions()
	n := len(actions) - 7
	x := 18
	if n == 4 {
		x = 13
	}
	for i, name := range actions[:n] {
		f.control(i, x, 8, "[ "+name+" ]", 2+hotIndex(name))
		x += len(name) + 5
	}
	f.checkbox(n, 3, 11, 25, "Don't overwrite with zero length file", w.Protect)
	x = 3
	for i, name := range actions[n+1 : len(actions)-1] {
		f.control(n+1+i, x, 12, "[ "+name+" ]", 2+hotIndex(name))
		x += len(name) + 5
	}
	f.control(len(actions)-1, 26, 14, "[ Abort ]", 2)
}

// drawProgress uses file and batch counters from the same worker snapshot.
func (w *Work) drawProgress(f form, width, height int) {
	p := w.Progress
	f.w, f.h = width*2/3, 12
	if (w.Group || p.Count > 1) && height >= 16 {
		f.h = 16
	}
	f.x, f.y = (width-f.w)/2, (height-f.h)/2
	f.Dialog = &Dialog{title: w.Action, focus: w.Focus}
	if p.Counting {
		f.title = "Directory scanning"
		f.w, f.h = width/2, 8
		f.x, f.y = (width-f.w)/2, (height-f.h)/2
		f.frame()
		f.text(3, 2, f.base, shortName(w.FromBase+p.Source, f.w-6))
		f.text(3, 3, f.base, shortName(fmt.Sprintf("Directories: %d, total size: %d B", p.Directories, p.Total), f.w-6))
		f.rule(4)
		f.control(0, (f.w-19)/2, 5, "[ Abort ]", 2)
		f.control(1, (f.w-19)/2+10, 5, "[ Skip ]", 2)
		return
	}
	if w.Partial || w.Conflict != nil {
		f.focus = -1
	}
	f.frame()
	f.text(3, 2, f.base, "Source")
	// The progress window shows the source path even when a conflict
	// dialog covers its middle. Only VFS prefixes carry a leading slash.
	source := strings.TrimPrefix(w.FromBase, "/") + p.Source
	f.text(3, 3, f.base, shortName(source, f.w-10))
	f.text(3, 4, f.base, "Target")
	f.text(3, 5, f.base, shortName(w.ToBase+p.Target, f.w-10))
	if w.Conflict == nil {
		f.gauge(6, p.Bytes, p.Size, w.Classic)
		if !w.Classic {
			f.text(3, 7, f.base, fmt.Sprintf("%d / %d B", p.Bytes, p.Size))
		}
	}
	f.rule(8)
	if f.h == 16 {
		f.rule(12)
		if w.Conflict == nil && p.Count > 0 {
			f.text(3, 9, f.base, fmt.Sprintf("Files: %d / %d", p.Files, p.Count))
			f.gauge(10, p.Done, p.Total, w.Classic)
		}
	}
	x := (f.w - 30) / 2
	if w.Paused {
		x--
	}
	for i, label := range []string{"Skip", "Suspend", "Abort"} {
		if i == 1 && w.Paused {
			label = "Continue"
		}
		f.control(i, x, f.h-3, "[ "+label+" ]", 2+hotIndex(label))
		x += len(label) + 5
	}
}

// gauge clamps percentages because a source can grow after totals were read.
func (f form) gauge(y int, n, total int64, classic bool) {
	percent := 0
	if total > 0 {
		percent = min(100, int(float64(n)*100/float64(total)))
	}
	width := f.w - 19
	f.text(6, y, f.base, "["+strings.Repeat(" ", width)+fmt.Sprintf("] %3d%%", percent))
	filled := width * percent / 100
	if classic {
		f.text(7, y, f.Style("core.gauge"), strings.Repeat(" ", filled))
	} else {
		f.text(7, y, f.Style("core.selected"), strings.Repeat(" ", filled))
	}
}
