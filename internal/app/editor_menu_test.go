package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCopyDefault preserves a user's menu across changes to the system template.
func TestCopyDefault(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "system"), filepath.Join(dir, "user")
	for _, data := range []string{"first", "second"} {
		if err := os.WriteFile(src, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := copyDefault(dst, src); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(dst); err != nil || string(got) != "first" {
			t.Fatalf("user menu %q: %v", got, err)
		}
	}
}

// TestEditorMenuProfiles checks live changes and rejects unsafe user menus.
func TestEditorMenuProfiles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	for _, profile := range []string{"First", "Updated"} {
		path := filepath.Join(root, "mc", "mcedit", "menu")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(profile+"\n    true\n"), 0600); err != nil {
			t.Fatal(err)
		}
		items, err := editorMenu()
		if err != nil || len(items) != 1 || items[0].Label != profile {
			t.Fatalf("menu from %s: %v, %v", profile, items, err)
		}
	}
	if err := os.Chmod(filepath.Join(root, "mc", "mcedit", "menu"), 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := editorMenu(); err == nil {
		t.Fatal("accepted world-writable menu")
	}
}
