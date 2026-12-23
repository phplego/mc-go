package ui

import (
	"mc-go/internal/i18n"

	"github.com/gdamore/tcell/v2"
)

// Mail keeps addresses and subject separate from the document being sent.
type Mail struct {
	Dialog
	fields [3]Field
}

// Draw uses mcedit's history keys so both editors recall the same values.
func (m *Mail) Draw(v View) {
	m.title = "Mail"
	m.clicks.targets = m.clicks.targets[:0]
	f := m.centered(v, 50, 13)
	f.frame()
	f.text(3, 2, f.base, i18n.Translate("mail -s <subject> -c <cc> <to>"))
	for i, label := range []string{"To", "Subject", "Copies to"} {
		field := &m.fields[i]
		if field.list == nil && field.Empty() {
			field.initial = true
		}
		f.bind(field, [3]string{"mail-dlg-input-3", "mail-dlg-input-2", "mail-dlg-input"}[i])
		f.text(3, 3+i*2, f.base, i18n.Translate(label))
		f.inputField(i, 4+i*2, field)
	}
	f.rule(9)
	f.buttons(3, false)
}

// Key returns the command arguments only when the user accepts the form.
// A missing recipient or subject also suppresses the command in mcedit.
func (m *Mail) Key(e *tcell.EventKey) ([]string, bool) {
	switch e.Key() {
	case tcell.KeyEsc, tcell.KeyF10, tcell.KeyCtrlC:
		return nil, true
	case tcell.KeyTab, tcell.KeyDown:
		m.focus = (m.focus + 1) % 5
	case tcell.KeyBacktab, tcell.KeyUp:
		m.focus = (m.focus + 4) % 5
	case tcell.KeyEnter:
		if m.focus == 4 {
			return nil, true
		}
		for i := range m.fields {
			m.fields[i].remember()
		}
		to, subject, cc := m.fields[0].Value(), m.fields[1].Value(), m.fields[2].Value()
		if to == "" || subject == "" {
			return nil, true
		}
		args := []string{"-s", subject}
		if cc != "" {
			args = append(args, "-c", cc)
		}
		return append(args, to), true
	default:
		if m.focus < 3 {
			m.fields[m.focus].Edit(e)
		} else if e.Key() == tcell.KeyLeft || e.Key() == tcell.KeyRight {
			m.focus = 7 - m.focus
		}
	}
	return nil, false
}
