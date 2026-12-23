package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestStartupProfile verifies that exit saves only preferences edited after
// launch. Another session's changes and transient command flags must survive.
func TestStartupProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	path := filepath.Join(root, "mc", "ini")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const raw = "[Midnight-Commander]\nverbose=true\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := (Startup{Skin: "dark", NoHints: true, NoMouse: true}).settings()
	if err != nil {
		t.Fatal(err)
	}
	a := session{settings: settings}
	a.settings.MarkClean()
	if err := a.finish(""); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != raw {
		t.Fatal(string(got), err)
	}
	if err := os.WriteFile(path, []byte(raw+"skin=gotar\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.settings.Verbose = false
	if err := a.finish(""); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "[Midnight-Commander]\nverbose=false\nskin=gotar\n" {
		t.Fatal(string(got), err)
	}
}
