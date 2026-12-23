package ui

import (
	"slices"
	"strings"

	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// PanelCommands owns the session's command list. Other command is
// reserved for a one-off command and cannot be removed.
type PanelCommands struct {
	listArea
	clicks       clicks
	items        []command
	commands     map[string]string
	focus, index int
	input        Field
}

type command struct{ label, line string }

// Open restores the list with the custom command selected.
func (d *PanelCommands) Open(commands map[string]string) *Setup {
	d.commands = commands
	d.items = []command{{"Other command", ""}}
	for label, line := range commands {
		d.items = append(d.items, command{label, line})
	}
	slices.SortFunc(d.items, func(a, b command) int { return strings.Compare(a.label, b.label) })
	d.focus, d.index, d.input = 0, slices.IndexFunc(d.items, func(c command) bool { return c.label == "Other command" }), preset("")
	return &Setup{External: d, w: 62, h: 15}
}

// Command returns the editable command, including changes to a preset.
func (d *PanelCommands) Command() string { return d.input.Value() }

// Add stores a named command without executing it.
func (d *PanelCommands) Add(label string) {
	// Labels become INI keys. Never let a label create a new section.
	label = strings.TrimSpace(label)
	if label != "" && label != "Other command" && !strings.ContainsAny(label, "=\r\n[]") && !strings.ContainsAny(label[:1], "#;") {
		d.commands[label] = d.Command()
	}
}

// key gives the text field priority over action mnemonics.
func (d *PanelCommands) key(e *tcell.EventKey) string {
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return "Cancel"
	case tcell.KeyTab:
		d.focus = (d.focus + 1) % 6
		return ""
	case tcell.KeyBacktab:
		d.focus = (d.focus + 5) % 6
		return ""
	}
	action := d.focus
	if e.Key() != tcell.KeyEnter {
		if d.focus == 1 {
			d.input.Edit(e)
			return ""
		}
		switch {
		case mnemonic("Pane&lize", e.Rune()):
			action = 2
		case mnemonic("&Remove", e.Rune()):
			action = 3
		case mnemonic("&Add new", e.Rune()):
			action = 4
		case mnemonic("&Cancel", e.Rune()):
			return "Cancel"
		default:
			switch e.Key() {
			case tcell.KeyUp:
				d.index = (d.index + len(d.items) - 1) % len(d.items)
			case tcell.KeyDown:
				d.index = (d.index + 1) % len(d.items)
			case tcell.KeyHome:
				d.index = 0
			case tcell.KeyEnd:
				d.index = len(d.items) - 1
			default:
				return ""
			}
			d.input = Field{text: []rune(d.items[d.index].line)}
			return ""
		}
	}
	switch action {
	case 3:
		d.input.remember()
		delete(d.commands, d.items[d.index].label)
		return "Cancel"
	case 4:
		if d.Command() != "" {
			return "Add new"
		}
	case 5:
		return "Cancel"
	default:
		d.input.remember()
		return "Panelize"
	}
	return ""
}

// draw anchors the command field and action row below the scrolling list.
func (d *PanelCommands) draw(v View) {
	w, h := v.Size()
	f := (&Dialog{title: "External panelize", focus: d.focus}).centered(v, w-6, min(h, 20))
	f.y = (h - f.h) / 2
	f.clicks.targets = d.clicks.targets[:0]
	defer func() { d.clicks.targets = f.clicks.targets }()
	f.frame()
	f.group(3, 2, f.w-6, f.h-8, "")
	rows := f.h - 10
	top := max(0, d.index-rows+1)
	d.setList(f.x+5, f.y+3, f.w-10, rows, top)
	for j, item := range d.items[top:min(len(d.items), top+rows)] {
		style := f.base
		if j+top == d.index {
			style = f.role("focus")
			if d.focus == 0 {
				style = f.role("hotfocus")
			}
		}
		f.text(5, 3+j, style, runewidth.FillRight(shortName(item.label, f.w-10), f.w-10))
	}
	f.text(3, f.h-6, f.base, i18n.Translate("Command"))
	v.bind(&d.input, "in")
	f.inputField(1, f.h-5, &d.input)
	if d.focus == 0 {
		v.ShowCursor(f.x+3, f.y+f.h-5)
	}
	f.rule(f.h - 4)
	keys := []string{"Pane&lize", "&Remove", "&Add new", "&Cancel"}
	x := (f.w - buttonKeysWidth(keys, true, 1) - 4) / 2
	for i, key := range keys {
		f.drawButton(i+2, x, f.h-3, i == 0, key)
		x += manualWidth(key, i == 0) + 1
	}
}
