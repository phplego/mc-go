package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestEditorMacroRecordsReplaysAndDeletes verifies the complete raw-key flow
// without a terminal process or a persistent configuration file.
func TestEditorMacroRecordsReplaysAndDeletes(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a := testSession(t)
	a.settings.Editor = true
	path := filepath.Join(a.panels[0].Path, "macro.txt")
	if err := os.WriteFile(path, []byte("abc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.documentFile(true, path); err != nil {
		t.Fatal(err)
	}
	key := func(k tcell.Key, r rune) { a.documentKey(tcell.NewEventKey(k, r, 0)) }
	key(tcell.KeyCtrlR, 0)
	key(tcell.KeyRune, 'x')
	key(tcell.KeyCtrlR, 0)
	if a.doc.prompt == nil {
		t.Fatal("missing macro key prompt")
	}
	key(tcell.KeyCtrlA, 0)
	key(tcell.KeyEnd, 0)
	key(tcell.KeyCtrlA, 0)
	if got := a.doc.edit.Text; got != "xabcx\n" {
		t.Fatal(got)
	}
	// Delete through Command > Delete macro, then verify the old key
	// no longer runs the recorded command.
	key(tcell.KeyF9, 0)
	key(tcell.KeyRune, 'c')
	key(tcell.KeyRune, 'o')
	key(tcell.KeyCtrlA, 0)
	key(tcell.KeyCtrlA, 0)
	if a.doc.edit.Text != "xabcx\n" || len(a.macros) != 0 {
		t.Fatal(a.doc.edit.Text, a.macros)
	}
}

// TestMacroStopsAtPrompt prevents a later Enter from confirming a dialog
// that was not part of the recorded editing action.
func TestMacroStopsAtPrompt(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a := testSession(t)
	a.settings.Editor = true
	if err := a.documentFile(true, ""); err != nil {
		t.Fatal(err)
	}
	a.doc.edit.Text = "unsaved"
	a.playMacro([]macroKey{{key: tcell.KeyF10}, {key: tcell.KeyEnter}}, 1, false)
	if a.doc == nil || a.doc.prompt == nil || a.doc.prompt.Title != "Close file" {
		t.Fatal("lost close prompt")
	}
}

// TestMacroFormat rejects incomplete UTF-8 and unsupported commands before
// replay, so a partial sequence cannot edit the wrong part of the buffer.
func TestMacroFormat(t *testing.T) {
	for _, raw := range []string{"InsertChar:209;", "InsertChar:0;", "Left:-1;Unknown:-1;", "InsertChar:209;Right:-1;InsertChar:143;"} {
		if seq := decodeMacro(raw); seq != nil {
			t.Errorf("decoded %q as %v", raw, seq)
		}
	}
	for _, raw := range []string{"InsertChar:209;InsertChar:143;Tab:-1;Enter:-1;", "Right:-1;BackSpace:-1;End:-1;"} {
		if got, ok := encodeMacro(decodeMacro(raw)); !ok || got != raw {
			t.Errorf("round trip %q: %q", raw, got)
		}
	}
}

// TestMacroCommands checks both directions, including modifier distinctions.
// A local-only command in the middle must prevent writing the whole macro.
func TestMacroCommands(t *testing.T) {
	for name := range macroCommands {
		raw := name + ":-1;"
		if got, ok := encodeMacro(decodeMacro(raw)); !ok || got != raw {
			t.Errorf("round trip %q: %q", raw, got)
		}
	}
	if _, ok := encodeMacro([]macroKey{{key: tcell.KeyHome}, {key: tcell.KeyF9}, {key: tcell.KeyEnd}}); ok {
		t.Fatal("exported an unsupported command")
	}
	if decodeMacro("Home:-1;Unknown:-1;End:-1;") != nil {
		t.Fatal("partially decoded a macro with an unknown command")
	}
}

// TestMacroShortcuts covers the spelling used in the shared INI file.
func TestMacroShortcuts(t *testing.T) {
	right := "ctrl-right"
	if runtime.GOOS == "darwin" {
		right = "ctrl-kpright"
	}
	for k, want := range map[macroKey]string{
		{tcell.KeyRune, 'X', tcell.ModAlt}: "meta-X",
		{tcell.KeyRune, '7', 0}:            "7",
		{tcell.KeyRune, '.', 0}:            "dot",
		{tcell.KeyCtrlA, 1, tcell.ModCtrl}: "ctrl-A",
		{tcell.KeyRight, 0, tcell.ModCtrl}: right,
		{tcell.KeyF20, 0, 0}:               "f20",
	} {
		if got := k.name(); got != want {
			t.Errorf("%v: got %q, want %q", k, got, want)
		}
	}
}
