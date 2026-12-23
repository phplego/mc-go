package ui

import (
	"fmt"
	"strings"

	"mc-go/internal/i18n"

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
	f.text(3, 3, f.base, fmt.Sprintf(i18n.Format("Files processed: %zu / %zu"), p.processed, p.total))
	f.rule(4)
	message := fmt.Sprintf(i18n.Translate("Directory \"%s\" not empty.\nDelete it recursively?"), shortName(p.Message, 30))
	lines := strings.Split(message, "\n")
	f.w = buttonWidth(p.Buttons, false, 2) + 8
	for _, line := range lines {
		f.w = max(f.w, runewidth.StringWidth(line)+6)
	}
	f.x, f.y = (w-f.w+1)/2, f.y+2
	f.base = v.Style("error._default_")
	f.frame()
	for i, line := range lines {
		f.text((f.w-runewidth.StringWidth(line))/2, i+2, f.base, line)
	}
	f.rule(4)
	f.buttonRow(0, 5, false, 2, p.Buttons...)
}
