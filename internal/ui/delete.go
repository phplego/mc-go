package ui

import (
	"fmt"

	"github.com/mattn/go-runewidth"
)

// RecursiveDelete keeps the full VFS address until rendering, so the same
// prompt can be drawn again after a terminal resize.
func RecursiveDelete(path string, processed, total int, safe bool) *Prompt {
	p := &Prompt{Title: "Delete", Message: path, processed: processed, total: total, Buttons: []string{"Yes", "No", "All", "None", "Abort"}}
	if safe {
		p.Focus = 1
	}
	return p
}

// recursiveDelete distinguishes the five-way query from ordinary Yes/No.
func (p *Prompt) recursiveDelete() bool { return p.Title == "Delete" && len(p.Buttons) == 5 }

// drawRecursiveDelete positions the second query over MC's delete progress
// window. The shortened path keeps both the server and final component visible.
func (p *Prompt) drawRecursiveDelete(v View, d *Dialog) {
	w, h := v.Size()

	f := form{View: v, Dialog: d, w: w * 2 / 3, h: 8, base: v.Style("dialog._default_")}
	f.x, f.y = (w-f.w)/2, min((h-f.h)/2, h-f.h-2)
	f.frame()
	f.text(3, 2, f.base, shortName(p.Message, f.w-6))
	f.text(3, 3, f.base, fmt.Sprintf("Files processed: %d / %d", p.processed, p.total))
	f.rule(4)
	f.w = 59
	f.x, f.y = (w-f.w+1)/2, f.y+2
	f.base = v.Style("error._default_")
	f.frame()
	for i, line := range []string{`Directory "` + shortName(p.Message, 30) + `" not empty.`, "Delete it recursively?"} {
		f.text((f.w-runewidth.StringWidth(line))/2, i+2, f.base, line)
	}
	f.rule(4)
	x := 7
	for i, label := range p.Buttons {
		f.control(i, x, 5, "[ "+label+" ]", []int{2, 2, 3, 5, 2}[i])
		x += len(label) + 6
	}
}
