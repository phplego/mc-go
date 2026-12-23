package app

import (
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// waitPrompt suspends an operation until the user answers its question.
// Keep background events moving without routing input to the underlying view.
func waitPrompt(v ui.View, p *ui.Prompt, draw func()) (string, bool) {
	for {
		key := waitKey(v, p, draw)
		if key == nil {
			return "", false
		}
		switch action := p.Key(key); action {
		case "Ignore", "Ignore all", "Retry":
			return action, true
		case "OK":
			return p.Value(), true
		case "Yes", "Grab lock", "Continue":
			return "yes", true
		case "No", "Cancel", "Ignore lock":
			return "", false
		}
	}
}

// waitKey redraws a modal question while its caller is suspended. The
// modal owns mouse events as well, so no click reaches the editor below.
func waitKey(v ui.View, p interface {
	Pointer(*ui.View, ui.Mouse) *tcell.EventKey
}, draw func()) *tcell.EventKey {
	for {
		draw()
		var key *tcell.EventKey
		switch e := v.PollEvent().(type) {
		case *tcell.EventKey:
			key = e
		case *tcell.EventMouse:
			key = p.Pointer(&v, ui.Mouse{EventMouse: e})
		case *tcell.EventInterrupt:
			e.Data().(func())()
		case *tcell.EventError, nil:
			return nil
		}
		if key != nil {
			return key
		}
	}
}
