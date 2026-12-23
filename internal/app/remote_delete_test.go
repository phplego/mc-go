package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestDeleteChoices verifies that a batch can be stopped or skipped without
// accidentally applying an earlier answer to another nonempty directory.
func TestDeleteChoices(t *testing.T) {
	useTestSFTP(t)
	for _, tc := range []struct{ keys, remaining string }{{"yn", "b"}, {"ny", "a"}, {"l", ""}, {"e", "ab"}, {"a", "abc"}} {
		t.Run(tc.keys, func(t *testing.T) {
			a := testSession(t)
			dir := t.TempDir()
			paths := []string{dir + "/a", dir + "/b", dir + "/c"}
			for _, name := range paths[:2] {
				if err := os.Mkdir(name, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(name, "note"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(paths[2], nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := a.panels[0].Connect("sftp://test" + dir); err != nil {
				t.Fatal(err)
			}
			defer a.panels[0].CloseRemote()
			a.settings.SafeDelete = true
			a.deleteVirtual(paths, 0, "")
			for _, key := range tc.keys {
				if a.view.Options == nil || a.view.Options.Focus != 1 {
					t.Fatal("missing safe confirmation")
				}
				a.key(tcell.NewEventKey(tcell.KeyRune, key, 0))
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var remaining string
			for _, e := range entries {
				remaining += e.Name()
			}
			if remaining != tc.remaining || a.view.Options != nil {
				t.Fatalf("remaining %q, expected %q", remaining, tc.remaining)
			}
		})
	}
}
