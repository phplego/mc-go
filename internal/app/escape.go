package app

import (
	"time"

	"github.com/gdamore/tcell/v2"
	"mc-go/internal/config"
)

// escapeScreen extends tcell's short sequence window for a standalone Esc.
// Mouse, resize and transfer notifications still reach the main loop while
// the next key is pending. Both launch modes share the live settings.
type escapeScreen struct {
	tcell.Screen
	settings *config.Settings
	pending  *tcell.EventTime
	timer    *time.Timer
}

// PollEvent delivers double Esc immediately. A slow second key with a
// leading Esc is an Alt shortcut. Single-press mode also accepts Esc alone.
func (s *escapeScreen) PollEvent() tcell.Event {
	for {
		event := s.Screen.PollEvent()
		switch key := event.(type) {
		case *tcell.EventTime:
			// A queued timeout may outlive the key that cancelled it.
			if key != s.pending {
				continue
			}
			s.pending = nil
			return tcell.NewEventKey(tcell.KeyEsc, 0, 0)
		case *tcell.EventKey:
			if s.pending != nil {
				s.pending = nil
				if s.timer != nil {
					s.timer.Stop()
				}
				if key.Key() != tcell.KeyEsc && key.Key() != tcell.KeyCancel {
					return tcell.NewEventKey(key.Key(), key.Rune(), key.Modifiers()|tcell.ModAlt)
				}
				return tcell.NewEventKey(tcell.KeyEsc, 0, 0)
			}
			if key.Key() == tcell.KeyCancel {
				return tcell.NewEventKey(tcell.KeyEsc, 0, 0)
			}
			if key.Key() == tcell.KeyEsc {
				token := new(tcell.EventTime)
				s.pending = token
				if s.settings.SingleEsc {
					// tcell has already waited 50 ms to rule out a terminal sequence.
					delay := time.Duration(s.settings.EscTimeout)*time.Microsecond - 50*time.Millisecond
					s.timer = time.AfterFunc(delay, func() { s.Screen.PostEventWait(token) })
				}
				continue
			}
		}
		return event
	}
}
