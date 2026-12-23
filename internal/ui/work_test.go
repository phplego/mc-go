package ui

import (
	"testing"
	"time"
)

// TestRotatingDash advances a synthetic clock so terminal speed cannot
// hide a skipped frame or make a fast redraw spin twice.
func TestRotatingDash(t *testing.T) {
	var w Work
	now := time.Unix(0, 0)
	w.Progress.Bytes, w.Progress.Size = 1, 2
	if w.dash(now) != "" {
		t.Fatal("disabled dash")
	}
	w.RotatingDash = true
	for _, want := range "|/-\\|" {
		if w.dash(now) != string(want) || w.dash(now.Add(time.Millisecond)) != string(want) {
			t.Fatal("unexpected dash frame", want)
		}
		now = now.Add(time.Second / 10)
	}
	w.Progress.Bytes = w.Progress.Size
	if w.dash(now) != "" {
		t.Fatal("dash remained after copy")
	}
}
