package app

import (
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/ui"
)

// chooseLanguage lists installed dictionaries, including regional variants.
func (a *session) chooseLanguage() {
	names, err := editor.Dictionaries()
	if err != nil {
		a.doc.error(err)
	} else if len(names) > 0 {
		a.doc.languages = ui.Languages(names)
	}
}

// Known dictionary codes have a readable label in mcedit. Keep variant
// names verbatim so the user can distinguish installed dictionaries.
var spellLanguages = map[string]string{
	"br": "Breton", "cs": "Czech", "cy": "Welsh", "da": "Danish", "de": "German", "el": "Greek",
	"en": "English", "en_GB": "British English", "en_CA": "Canadian English", "en_US": "American English",
	"eo": "Esperanto", "es": "Spanish", "fo": "Faroese", "fr": "French", "it": "Italian", "nl": "Dutch",
	"no": "Norwegian", "pl": "Polish", "pt": "Portuguese", "ro": "Romanian", "ru": "Russian",
	"sk": "Slovak", "sv": "Swedish", "uk": "Ukrainian",
}

// checkSpelling highlights only the current question. The buffer owns
// replacements, including the normal file lock and undo path.
func (a *session) checkSpelling(all bool) {
	d := a.doc
	lang := a.settings.SpellLanguage
	if lang == "" || lang == "NONE" {
		return
	}
	label := spellLanguages[lang]
	if label == "" {
		label = lang
	}
	err := d.edit.CheckSpelling(lang, all, func(start, end int, choices []string) (string, string) {
		d.start, d.end, d.hits = start, end, nil
		s := ui.NewSpelling(d.edit.Text[start:end], label, choices)
		d.spelling = s
		defer func() { d.spelling = nil; d.start, d.end = 0, 0 }()
		for {
			key := waitKey(a.view, s, a.drawDocument)
			if key == nil {
				return "Cancel", ""
			}
			if action, word := s.Key(key); action != "" {
				return action, word
			}
		}
	})
	if err != nil {
		d.error(err)
	}
}

// spellRow tracks the word underneath the popup as the editor scrolls.
func (d *document) spellRow() int { return strings.Count(d.edit.Text[:d.start], "\n") - d.edit.Top }
