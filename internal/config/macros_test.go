package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMacroUpdate keeps foreign commands and identically named keys in
// other sections intact when adding and removing an editor assignment.
func TestMacroUpdate(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	path := filepath.Join(root, "mc", "mc.macros")
	const original = "# custom\n[editor]\nf6=Unknown:-1;\n[other]\nctrl-A=keep\n"
	if err := WriteProfileFile(path, original); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"Left:-1;", "Right:-1;", ""} {
		if err := SetEditorMacro("ctrl-A", value); err != nil {
			t.Fatal(err)
		}
		got, err := EditorMacros()
		if err != nil || got["ctrl-A"] != value {
			t.Fatal(got, err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != original {
		t.Fatal(string(got), err)
	}
}
