package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"mc-go/internal/i18n"

	"github.com/mattn/go-runewidth"
)

// Dialog titles and verbs have distinct gettext contexts. Keep the original
// action name for event dispatch, history and style selection.
func dialogTitle(title string) string {
	switch title {
	case "Copy", "Move", "Delete", "History cleanup":
		return i18n.Text("DialogTitle|" + title)
	case helpTitle:
		return title
	}
	return i18n.Translate(title)
}

// A mnemonic is a byte offset until the control is actually painted.
func caption(key string) (string, int) {
	label := i18n.Text(key)
	hot := strings.IndexByte(label, '&')
	if hot < 0 || hot+1 == len(label) {
		return label, -1
	}
	return label[:hot] + label[hot+1:], hot
}

func mnemonic(key string, r rune) bool {
	label, hot := caption(key)
	if hot < 0 {
		return false
	}
	ch, _ := utf8.DecodeRuneInString(label[hot:])
	// MC 4.8.33 compares the first byte with g_ascii_tolower. A highlighted
	// non-ASCII letter must not confirm a destructive action.
	return ch < utf8.RuneSelf && r < utf8.RuneSelf && unicode.ToLower(ch) == unicode.ToLower(r)
}

func markedKey(label string, hot int) string {
	if hot < 0 || hot >= len(label) || !utf8.RuneStart(label[hot]) {
		return label
	}
	return label[:hot] + "&" + label[hot:]
}

func buttonKey(label string) string {
	switch label {
	case "Ignore all":
		return "Ignore &all"
	case "Continue":
		return "C&ontinue"
	case "None":
		return "Non&e"
	case "All":
		return "A&ll"
	}
	return "&" + label
}

func buttonWidth(labels []string, def bool, gap int) int {
	return buttonKeysWidth(buttonKeys(labels), def, gap)
}

func buttonKeys(labels []string) []string {
	keys := make([]string, len(labels))
	for i, label := range labels {
		keys[i] = buttonKey(label)
	}
	return keys
}

func buttonKeyWidth(key string, def bool) int {
	text, _ := caption(key)
	width := runewidth.StringWidth(text) + 4
	if def {
		width += 2
	}
	return width
}

func buttonKeysWidth(keys []string, def bool, gap int) int {
	width := max(0, len(keys)-1) * gap
	if def {
		width += 2
	}
	for _, key := range keys {
		width += buttonKeyWidth(key, false)
	}
	return width
}

func (f form) buttonRow(first, y int, def bool, gap int, labels ...string) {
	f.keyRow(first, y, def, gap, buttonKeys(labels))
}

// keyRow measures translated labels before positioning mouse targets.
func (f form) keyRow(first, y int, def bool, gap int, keys []string) {
	x := (f.w - buttonKeysWidth(keys, def, gap)) / 2
	for i, key := range keys {
		f.drawButton(first+i, x, y, def && i == 0, key)
		x += buttonKeyWidth(key, def && i == 0) + gap
	}
}

func (f form) drawButton(id, x, y int, def bool, key string) int {
	name, hot := caption(key)
	left, right := "[ ", " ]"
	if def {
		left, right = "[< ", " >]"
	}
	if hot >= 0 {
		hot += len(left)
	}
	text := left + name + right
	f.paintControl(id, x, y, text, hot)
	if hot < 0 {
		return x + len(left) - 1
	}
	return x + runewidth.StringWidth(text[:hot])
}

// MC's hand-placed dialogs count the raw mnemonic marker as one of the
// four cells around a label, even when a translation drops the marker.
func manualWidth(key string, def bool) int {
	width := runewidth.StringWidth(i18n.Translate(key)) + 3
	if def {
		width += 2
	}
	return width
}

// quickWidth matches MC's equal-width columns with a one-cell gutter.
func quickWidth(width int, keys ...string) int {
	for _, key := range keys {
		text, _ := caption(key)
		width = max(width, 2*(4+runewidth.StringWidth(text))+7)
	}
	return width
}
