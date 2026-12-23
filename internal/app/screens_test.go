package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestScreenShutdown checks that closing one screen cannot discard another
// screen's changes. The newest editor is asked first, even from the panels.
func TestScreenShutdown(t *testing.T) {
	a := testSession(t)
	a.screens = []screen{{}}
	var files []string
	for i := range a.panels {
		path := filepath.Join(a.panels[i].Path, "note")
		files = append(files, path)
		if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := a.internalDocument(true, path); err != nil {
			t.Fatal(err)
		}
		a.doc.edit.Text = "edited"
		a.rememberScreen()
		a.switchScreen(0)
	}
	press := func(k tcell.Key) bool { return a.key(tcell.NewEventKey(k, 0, 0)) }
	if press(tcell.KeyF10) || press(tcell.KeyEnter) || a.doc == nil || a.doc.edit.Path != files[1] {
		t.Fatal("expected the newest editor")
	}
	if press(tcell.KeyEnter) || a.doc == nil || a.doc.edit.Path != files[0] {
		t.Fatal("expected the older editor")
	}
	if press(tcell.KeyEsc) || a.closingScreens || !a.doc.edit.Modified() {
		t.Fatal("cancelling lost pending edits")
	}
	// Decline the remaining save explicitly after cancelling the first exit.
	a.rememberScreen()
	a.switchScreen(0)
	if press(tcell.KeyF10) || press(tcell.KeyEnter) || press(tcell.KeyRight) || !press(tcell.KeyEnter) {
		t.Fatal("shutdown did not finish")
	}
	for i, want := range []string{"old", "edited"} {
		if got, err := os.ReadFile(files[i]); err != nil || string(got) != want {
			t.Fatalf("file %d: %q, %v", i, got, err)
		}
	}
}

// TestSuspendedSFTP keeps the original transport alive through the last
// save even if the panel has already returned to a local directory.
func TestSuspendedSFTP(t *testing.T) {
	useTestSFTP(t)
	a := testSession(t)
	a.screens = []screen{{}}
	dir := t.TempDir()
	path := filepath.Join(dir, "note")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	local := a.panels[0]
	if err := a.panels[0].Connect("sftp://test" + dir); err != nil {
		t.Fatal(err)
	}
	if err := a.internalDocument(true, "/sftp://test"+path); err != nil {
		t.Fatal(err)
	}
	a.doc.edit.Text = "saved"
	a.rememberScreen()
	a.switchScreen(0)
	a.panels[0].CloseRemote()
	a.panels[0] = local
	a.switchScreen(1)
	if err := a.doc.edit.Save(); err != nil {
		t.Fatal(err)
	}
	a.closeDocument()
	if got, err := os.ReadFile(path); err != nil || string(got) != "saved" {
		t.Fatal(string(got), err)
	}
}
