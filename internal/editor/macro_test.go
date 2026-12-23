package editor

import "testing"

// TestMacroBoundary checks the different undo markers used by a bound
// shortcut and by the Repeat dialog. Redo advances one character at a time.
func TestMacroBoundary(t *testing.T) {
	for _, tc := range []struct {
		manual     string
		repeat     bool
		undo, redo string
	}{
		{"", false, "xy", "xy"},
		{"q", false, "", "q"},
		{"q", true, "q", "qx"},
	} {
		b := Buffer{Anchor: -1, MarkEnd: -1}
		if tc.manual != "" {
			b.Insert(tc.manual)
		}
		b.Replay(tc.repeat, func() { b.Insert("x"); b.Insert("y") })
		b.Undo(false)
		if b.Text != tc.undo {
			t.Fatalf("%+v: undo %q", tc, b.Text)
		}
		b.Undo(true)
		if b.Text != tc.redo {
			t.Fatalf("%+v: redo %q", tc, b.Text)
		}
	}
}

// TestMacroDeleteRedo verifies forward deletes and the subsequent
// backspaces without ever placing the cursor inside a UTF-8 sequence.
func TestMacroDeleteRedo(t *testing.T) {
	b := Buffer{Text: "а界с\n", Pos: 2, Anchor: -1, MarkEnd: -1}
	b.RecordMove(0, 1)
	b.Replay(false, func() { b.Replace(0, len(b.Text), "") })
	b.Undo(false)
	for _, want := range []string{"а界с\n", "ас\n", "а\n", "а", ""} {
		b.Undo(true)
		if b.Text != want {
			t.Fatalf("redo %q, want %q", b.Text, want)
		}
	}
}
