package app

import (
	"context"
	"testing"
	"time"

	"mc-go/internal/editor"
	"mc-go/internal/search"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// TestReplace checks that skipped matches and new text are never revisited.
func TestReplace(t *testing.T) {
	for _, back := range []bool{false, true} {
		b := &editor.Buffer{Text: "a1 a2 a3", Anchor: -1, MarkEnd: -1}
		if back {
			b.Pos = len(b.Text)
		}
		d := document{edit: b}
		d.form = ui.SearchDialog("a([0-9])", "a${1}x", search.Options{Mode: search.Regex, Backward: back}, true, true)
		d.searchKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
		if len(d.pending) != 3 {
			t.Fatal(d.pending)
		}
		d.replace("Skip")
		d.replace("All")
		want := "a1 a2x a3x"
		if back {
			want = "a1x a2x a3"
		}
		if b.Text != want || len(d.pending) != 0 {
			t.Fatal(b.Text, d.pending)
		}
		b.Undo(false)
		if b.Text != "a1 a2 a3" {
			t.Fatal(b.Text)
		}
	}
}

// TestReplaceSelection checks cancellation after a length-changing edit.
func TestReplaceSelection(t *testing.T) {
	b := &editor.Buffer{Text: "xxx", Anchor: 1, MarkEnd: 3}
	d := document{edit: b}
	d.form = ui.SearchDialog("x", "你好", search.Options{Selection: true}, true, true)
	d.searchKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if len(d.pending) != 2 {
		t.Fatal(d.pending)
	}
	d.replace("Replace")
	d.replace("Cancel")
	if b.Text != "x你好x" || b.Pos != len("x你好") {
		t.Fatal(b.Text, b.Pos)
	}
}

// TestHexSafety rejects partial runes and invalid replacements before editing.
func TestHexSafety(t *testing.T) {
	for _, pair := range [][2]string{{"c3", "61"}, {"c3 a9", "ff"}} {
		b := &editor.Buffer{Text: "é", Anchor: -1, MarkEnd: -1}
		d := document{edit: b}
		d.form = ui.SearchDialog(pair[0], pair[1], search.Options{Mode: search.Hex}, true, true)
		d.searchKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
		if d.prompt == nil || d.prompt.Title != "Error" || b.Text != "é" {
			t.Fatal(pair)
		}
	}
}

// TestHexReplacement keeps the editable notation separate from the inserted text.
func TestHexReplacement(t *testing.T) {
	b := &editor.Buffer{Text: "xx", Anchor: -1, MarkEnd: -1}
	d := document{edit: b}
	d.form = ui.SearchDialog("78", "c3 a9", search.Options{Mode: search.Hex}, true, true)
	d.searchKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if len(d.pending) != 2 {
		t.Fatal(d.pending)
	}
	d.replace("All")
	d.beginSearch(false, true)
	_, value := d.form.Value()
	if b.Text != "éé" || value != "c3 a9" {
		t.Fatal(b.Text, value)
	}
}

// TestPauseGate checks that a suspended worker can leave on either signal,
// including a resume sent before the worker reaches the wait loop.
func TestPauseGate(t *testing.T) {
	for _, stop := range []bool{false, true} {
		g := pauseGate{wake: make(chan struct{}, 1)}
		g.pause(true)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- g.wait(ctx) }()
		var want error
		if stop {
			cancel()
			want = context.Canceled
		} else {
			g.pause(false)
		}
		select {
		case err := <-done:
			cancel()
			if err != want {
				t.Fatalf("wait returned %v, want %v", err, want)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatal("worker remained suspended")
		}
	}
}
