package ui

import (
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestHelpWithoutManual verifies that an absent system package still leaves
// useful hints, and that an unavailable index cannot trap the user.
func TestHelpWithoutManual(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "mc.hlp")
	for _, topic := range []string{"main", "Internal File Editor", "Internal File Viewer"} {
		h := readHelp(topic, missing)
		if len(h.layout(64)) == 0 {
			t.Fatal("empty hints for", topic)
		}
		h.Key(tcell.NewEventKey(tcell.KeyF2, 0, 0))
		if h.topic != topic || !h.Key(tcell.NewEventKey(tcell.KeyF10, 0, 0)) {
			t.Fatal("cannot dismiss", topic)
		}
	}
}

// TestHelpRewrap checks that the source position survives a width change.
// The hidden destination must never appear as a word on the screen.
func TestHelpRewrap(t *testing.T) {
	h := &Help{pages: map[string]string{"main": "first second third\n\x01index\x02Contents\x03"}, helpPosition: helpPosition{topic: "main", top: 1}, height: 3}
	for _, width := range []int{10, 80} {
		words := h.layout(width)
		if len(words) != 4 || words[3].text != "index" || h.links[0].target != "Contents" || h.offset != words[3].y {
			t.Fatal("incorrect link layout", words)
		}
	}
}
