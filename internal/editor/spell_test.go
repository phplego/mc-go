package editor

import (
	"os/exec"
	"slices"
	"testing"
)

// TestSpelling checks the protocol with a real dictionary in a private
// home. Replacing the first word must not shift the next question.
func TestSpelling(t *testing.T) {
	if _, err := exec.LookPath("aspell"); err != nil {
		t.Skip("aspell not installed")
	}
	t.Setenv("HOME", t.TempDir())
	names, err := Dictionaries()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(names, "en") {
		t.Skip("English dictionary not installed")
	}
	b := Buffer{Text: "wrld wrld", Anchor: -1, MarkEnd: -1}
	count := 0
	err = b.CheckSpelling("en", true, func(start, end int, choices []string) (string, string) {
		count++
		if got := b.Text[start:end]; got != "wrld" {
			t.Fatalf("checked %q", got)
		}
		return "Replace", "world"
	})
	if err != nil || count != 2 || b.Text != "world world" || b.Pos != len(b.Text) {
		t.Fatal(count, b.Text, b.Pos, err)
	}
	if err := b.CheckSpelling("invalid_dictionary", true, nil); err == nil {
		t.Fatal("missing dictionary accepted")
	}
}
