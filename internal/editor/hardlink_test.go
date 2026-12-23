package editor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHardLinkSave(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   int
		detach bool
		shared bool
	}{
		{"detach", QuickSave, true, false}, {"through", QuickSave, false, true}, {"safe", SafeSave, false, false}, {"backup", BackupSave, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "edit")
			if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(path, path+".peer"); err != nil {
				t.Fatal(err)
			}
			b, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			b.SaveMode, b.BackupExt = tc.mode, "~"
			b.Text = "first"
			calls := 0
			b.AskDetach = func() (bool, bool) { calls++; return tc.detach, calls > 1 }
			if tc.mode == QuickSave {
				if err = b.Save(); err != ErrSaveCancelled || !b.Modified() {
					t.Fatal(err, b.Modified())
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
					t.Fatal(string(data), err)
				}
			}
			if err = b.Save(); err != nil {
				t.Fatal(err)
			}
			b.Text = "second"
			if err = b.Save(); err != nil {
				t.Fatal(err)
			}
			if tc.mode == QuickSave && calls != 2 || tc.mode != QuickSave && calls != 0 {
				t.Fatal(calls)
			}
			want := "old"
			if tc.shared {
				want = "second"
			}
			if data, err := os.ReadFile(path + ".peer"); err != nil || string(data) != want {
				t.Fatal(string(data), err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "second" {
				t.Fatal(string(data), err)
			}
		})
	}
}

// A matching text snapshot alone must not authorize writing a replacement inode.
func TestHardLinkChangedDuringSaveAs(t *testing.T) {
	for _, detach := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "dest")
		if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(path, path+".peer"); err != nil {
			t.Fatal(err)
		}
		dst, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		b := &Buffer{Path: "source", Text: "edited"}
		asked := false
		b.AskDetach = func() (bool, bool) {
			asked = true
			if err := os.Rename(path, path+".previous"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			return detach, true
		}
		if err := b.SaveAs(dst, ""); err == nil || !asked || b.Path != "source" || !b.Modified() {
			t.Fatal(detach, asked, err)
		}
		for _, name := range []string{path, path + ".peer"} {
			if data, err := os.ReadFile(name); err != nil || string(data) != "old" {
				t.Fatal(name, string(data), err)
			}
		}
	}
}
