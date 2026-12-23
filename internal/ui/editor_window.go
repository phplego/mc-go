package ui

import (
	"fmt"
	"image"
	"strings"
	"unicode/utf8"

	"mc-go/internal/editor"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// EditorWindow retains its last rectangle while maximized. The zero value
// describes a fullscreen editor and follows every terminal resize.
type EditorWindow struct {
	lastStatus string
	Framed     bool
	box, saved image.Rectangle
	drag       string
	grip       int // Horizontal distance from the left border to the grabbed title cell.
}

// Command begins an interactive change only when a frame is visible.
// The top menu and the bottom button bar each own one terminal row.
func (w *EditorWindow) Command(command string, cols, rows int) {
	if command == "Toggle fullscreen" {
		w.Framed = !w.Framed
		if w.box.Empty() {
			w.box = image.Rect(0, 1, cols, rows-1)
		}
	} else if w.Framed {
		w.saved, w.drag, w.grip = w.box, command, 0
	}
}

// Key consumes resize and move keys until Enter commits or Esc restores
// the original rectangle. Movement can put part of the frame off screen.
func (w *EditorWindow) Key(key tcell.Key, cols, rows int) bool {
	if w.drag == "" {
		return false
	}
	var dx, dy int
	switch key {
	case tcell.KeyUp:
		dy = -1
	case tcell.KeyDown:
		dy = 1
	case tcell.KeyLeft:
		dx = -1
	case tcell.KeyRight:
		dx = 1
	case tcell.KeyEsc, tcell.KeyCtrlC:
		w.box = w.saved
		w.drag = ""
	case tcell.KeyEnter:
		w.drag = ""
	}
	if w.drag == "Window Move" {
		p := w.box.Min
		if p.Y+dy >= 1 && p.Y+dy < rows-1 && p.X+dx >= -cols && p.X+dx <= cols {
			w.box = w.box.Add(image.Pt(dx, dy))
		}
	} else if w.drag == "Resize" {
		// Two borders, an optional eight-cell line number gutter and two
		// text cells set the minimum size of a usable MC editor window.
		if w.box.Dx()+dx >= 12 && (dx <= 0 || w.box.Max.X < cols) {
			w.box.Max.X += dx
		}
		if w.box.Dy()+dy >= 4 && (dy <= 0 || w.box.Max.Y < rows-1) {
			w.box.Max.Y += dy
		}
	}
	return true
}

// Contains includes the frame so a press can raise a partially covered window.
func (w *EditorWindow) Contains(x, y int) bool {
	return !w.Framed || image.Pt(x, y).In(w.box)
}

// Drag captures the pointer until release, even outside the original frame.
// Keyboard and mouse share the saved rectangle, frame colors and Esc behavior.
func (w *EditorWindow) Drag(e *tcell.EventMouse, cols, rows int, held bool) bool {
	x, y := e.Position()
	if w.drag == "" {
		if held || !w.Framed || e.Buttons() != tcell.Button1 || !w.Contains(x, y) {
			return false
		}
		switch {
		case y == w.box.Min.Y && (x < w.box.Max.X-8 || x >= w.box.Max.X-2):
			w.Command("Window Move", cols, rows)
			w.grip = x - w.box.Min.X
		case x == w.box.Max.X-1 && y == w.box.Max.Y-1:
			w.Command("Resize", cols, rows)
		default:
			return false
		}
	} else if e.Buttons() == tcell.ButtonNone {
		w.Key(tcell.KeyEnter, cols, rows)
	} else if held {
		// Clamp the pointer, not the entire window. MC allows the frame to
		// extend beyond the screen while keeping the title within reach.
		y = min(max(y, 1), rows-2)
		if w.drag == "Window Move" {
			w.box = w.box.Add(image.Pt(x-w.grip, y).Sub(w.box.Min))
		} else {
			w.box.Max = image.Pt(max(w.box.Min.X+12, x+1), max(w.box.Min.Y+4, y+1))
		}
	}
	return true
}

// frame draws the border and the compact status fields. The same text
// renderer serves the interior and the fullscreen editor.
func (w *EditorWindow) frame(v View, b *editor.Buffer, name, flags, buttons string, row, col int, active bool) {
	x, y, width, height := w.box.Min.X, w.box.Min.Y, w.box.Dx(), w.box.Dy()
	color := v.Style("editor.editframe")
	if w.drag != "" {
		color = v.Style("editor.editframedrag")
	} else if active {
		color = v.Style("editor.editframeactive")
	}
	normal := v.Style("editor._default_")
	status := v.Style("statusbar._default_")
	g := v.glyph
	horizontal := strings.Repeat(g("horiz", "─"), width-2)
	put(v, x, y, color, g("lefttop", "┌")+horizontal+g("righttop", "┐"))
	for i := 1; i < height-1; i++ {
		put(v, x, y+i, color, g("vert", "│"))
		put(v, x+1, y+i, normal, strings.Repeat(" ", width-2))
		put(v, x+width-1, y+i, color, g("vert", "│"))
	}
	bottom := y + height - 1
	put(v, x, bottom, color, g("leftbottom", "└")+horizontal)
	put(v, x+width-1, bottom, v.Style("editor.editframedrag"), g("rightbottom", "┘"))
	if name == "" {
		name = "NoName"
	}
	if extra := runewidth.StringWidth(name) - (width - 14); extra > 0 {
		name = runewidth.TruncateLeft(name, extra+3, "...")
	}
	put(v, x+2, y, status, "["+name+"]")
	if pos := runewidth.StringWidth(name) + 8; pos+6 <= width-8 {
		put(v, x+pos, y, status, "["+flags+"]")
	}
	put(v, x+width-8, y, color, buttons)
	if width > 30 {
		info := fmt.Sprintf("%3d %5d/%d %6d/%d", col, row+1, strings.Count(b.Text, "\n")+1, b.Pos, len(b.Text))
		put(v, x+2, bottom, status, info)
	}
	if width > 42 {
		code := "<EOF>       "
		if b.Pos < len(b.Text) {
			r, _ := utf8.DecodeRuneInString(b.Text[b.Pos:])
			code = fmt.Sprintf("%05d 0x%04X", r, r)
		}
		put(v, x+32, bottom, status, "["+code+"]")
	}
}

// TextHeight excludes either the editor frame or the two fullscreen bars.
func (w *EditorWindow) TextHeight(rows int) int {
	if w.Framed {
		return w.box.Dy() - 2
	}
	return rows - 2
}

// TextBounds excludes the frame or the fullscreen status and function bars.
// Mouse positions are relative to the same first cell as the text renderer.
func (w *EditorWindow) TextBounds(cols, rows int) image.Rectangle {
	if w.Framed {
		return w.box.Inset(1)
	}
	return image.Rect(0, 1, cols, rows-1)
}
