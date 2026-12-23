package app

import (
	"strings"

	"mc-go/internal/editor"

	"github.com/gdamore/tcell/v2"
)

// inputClipboard supplies panel names only when Store has no text to copy.
// A missing external clipboard does not prevent a subsequent internal yank.
func (a *session) inputClipboard(e *tcell.EventKey, prompt bool) bool {
	return a.view.ClipboardKey(e, prompt, func(text string) {
		if text == "" {
			p := &a.panels[a.active]
			var names []string
			for _, row := range p.Rows {
				if row.Marked {
					names = append(names, row.Name)
				}
			}
			if len(names) == 0 && p.Current() != nil {
				names = append(names, p.Current().Name)
			}
			text = strings.Join(names, "\n")
		}
		if text != "" {
			_ = editor.StoreClip(text, a.settings.Editing.ClipboardStore)
		}
	})
}
