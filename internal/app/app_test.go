package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mc-go/internal/panel"

	"github.com/gdamore/tcell/v2"
)

// testSession owns a disposable pair of directories and a simulated terminal.
func testSession(t *testing.T) *session {
	t.Helper()
	a := new(session)
	a.settings.ConfirmDelete = true
	a.settings.ConfirmOverwrite = true
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	a.view.Screen = s
	for i := range a.panels {
		dir := t.TempDir()
		if i == 0 {
			if err := os.WriteFile(filepath.Join(dir, "source"), []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		p, err := panel.Read(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		a.panels[i] = p
	}
	a.panels[0].Index = 1
	return a
}

// TestHiddenDialog cannot confirm a deletion while the terminal is too small.
func TestHiddenDialog(t *testing.T) {
	a := testSession(t)
	a.key(tcell.NewEventKey(tcell.KeyF8, 0, 0))
	a.view.Screen.(tcell.SimulationScreen).SetSize(40, 8)
	a.key(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if a.dialog == nil {
		t.Fatal("accepted hidden dialog")
	}
	if _, err := os.Stat(filepath.Join(a.panels[0].Path, "source")); err != nil {
		t.Fatal(err)
	}
}

// TestBackground checks that panel changes cannot redirect a running job.
func TestBackground(t *testing.T) {
	a := testSession(t)
	dest := filepath.Join(a.panels[1].Path, "source")
	a.key(tcell.NewEventKey(tcell.KeyF5, 0, 0))
	for range 6 {
		a.key(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	}
	a.key(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	if len(a.jobs) != 1 {
		t.Fatal("missing job")
	}
	a.key(tcell.NewEventKey(tcell.KeyCtrlU, 0, 0))
	if a.key(tcell.NewEventKey(tcell.KeyF10, 0, 0)) {
		t.Fatal("quit with pending job")
	}
	a.waitJob(t, false)
	if b, err := os.ReadFile(dest); err != nil || string(b) != "data" {
		t.Fatal(err)
	}
}

// waitJob pumps the same notifications as Run until a question or completion.
func (a *session) waitJob(t *testing.T, question bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if question && a.view.Work != nil && a.view.Work.Conflict != nil {
			return
		}
		if !question && len(a.jobs) == 0 {
			return
		}
		if !a.view.HasPendingEvent() {
			time.Sleep(time.Millisecond)
			continue
		}
		if ev, ok := a.view.PollEvent().(*tcell.EventInterrupt); ok {
			ev.Data().(func())()
		}
	}
	t.Fatal("missing transfer event")
}

// TestSyntaxCatalog verifies that editing the shared catalog preserves the unsaved document.
func TestSyntaxCatalog(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	dir := filepath.Join(root, "mc", "syntax")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const rules = "file demo$ Demo\ncontext default\nkeyword test yellow\n"
	shared := filepath.Join(dir, "Syntax")
	if err := os.WriteFile(shared, []byte(rules), 0600); err != nil {
		t.Fatal(err)
	}
	a := testSession(t)
	a.settings.Editor, a.settings.Syntax = true, true
	if err := a.documentFile(true, filepath.Join(root, "demo")); err != nil {
		t.Fatal(err)
	}
	parent := a.doc
	parent.edit.Insert("test")
	if err := a.editCatalog(); err != nil {
		t.Fatal(err)
	}
	b := a.doc.edit
	if b.Text != rules || b.Path != shared {
		t.Fatal(b.Path, b.Text)
	}
	b.Replace(len(rules)-7, len(rules)-1, "red")
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	a.documentKey(tcell.NewEventKey(tcell.KeyF10, 0, 0))
	if a.doc != parent || !parent.edit.Dirty() || parent.edit.Text != "test" || parent.edit.Syntax == nil || parent.edit.Syntax.At(parent.edit.Text, 0)[0] != "red" {
		t.Fatal("document or new syntax lost")
	}
	if data, err := os.ReadFile(shared); err != nil || string(data) != b.Text {
		t.Fatal(string(data), err)
	}
}

// TestWindowMove keeps the window command separate from moving a text block.
func TestWindowMove(t *testing.T) {
	a := testSession(t)
	a.settings.Editor = true
	if err := a.documentFile(true, filepath.Join(t.TempDir(), "demo")); err != nil {
		t.Fatal(err)
	}
	b := a.doc.edit
	b.Insert("abc")
	b.Anchor, b.MarkEnd = 0, 1
	a.documentKey(tcell.NewEventKey(tcell.KeyF9, 0, 0))
	for _, key := range "wm" {
		a.documentKey(tcell.NewEventKey(tcell.KeyRune, key, 0))
	}
	if b.Text != "abc" || a.doc.prompt != nil || b.Anchor != 0 || b.MarkEnd != 1 {
		t.Fatal("Window Move dispatched as Edit Move")
	}
}

// TestFirstPosition distinguishes a missing filepos from an empty one.
// Opening a file alone must never initialize the position history.
func TestFirstPosition(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a := testSession(t)
	a.position("/file", nil)
	if _, err := os.Stat(positionPath()); !os.IsNotExist(err) {
		t.Fatal("unexpected filepos on open", err)
	}
	for _, want := range []string{"", "/file 2;1;6\n"} {
		a.position("/file", &location{2, 1, 6})
		if got, err := os.ReadFile(positionPath()); err != nil || string(got) != want {
			t.Fatalf("filepos = %q, want %q: %v", got, want, err)
		}
	}
}

// TestFilePosition checks a second session and a changed line in a path
// containing spaces. A shorter line clips the restored column.
func TestFilePosition(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	path := filepath.Join(root, "some file")
	if err := os.WriteFile(path, []byte("a\nhello"), 0600); err != nil {
		t.Fatal(err)
	}
	a := testSession(t)
	a.settings.Editor, a.settings.Editing.SavePosition = true, true
	if err := a.documentFile(true, path); err != nil {
		t.Fatal(err)
	}
	// Simulate a file with two bookmarks saved by the original editor.
	shared := filepath.Join(root, "mc", "filepos")
	if err := os.MkdirAll(filepath.Dir(shared), 0700); err != nil {
		t.Fatal(err)
	}
	a.settings.FilePositionLimit = 2
	const other = "/other 1;2;2\n"
	if err := os.WriteFile(shared, []byte(path+" 1;1;1;3;7\n"+other+"/old 2;0;7\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pos  int
		want string
	}{{0, "1;0;0;3;7"}, {6, "2;4;6;3;7"}} {
		a.doc.edit.Pos = tc.pos
		a.filePosition(a.doc.edit, true)
		if data, err := os.ReadFile(shared); err != nil || string(data) != path+" "+tc.want+"\n"+other {
			t.Fatalf("%q: %v", data, err)
		}
	}
	if err := os.WriteFile(path, []byte("longer\n文"), 0600); err != nil {
		t.Fatal(err)
	}
	b := testSession(t)
	b.settings = a.settings
	if err := b.documentFile(true, path); err != nil {
		t.Fatal(err)
	}
	if b.doc.edit.Pos != len("longer\n文") {
		t.Fatal(b.doc.edit.Pos)
	}
}

// TestFastReload checks MC's intentional tradeoff: changing file contents
// leaves directory timestamps untouched, but Ctrl+R always rescans both panels.
func TestFastReload(t *testing.T) {
	a := testSession(t)
	p := &a.panels[0]
	a.settings.FastReload = true
	a.saveDirs()
	if err := os.WriteFile(filepath.Join(p.Path, "source"), []byte("longer"), 0600); err != nil {
		t.Fatal(err)
	}
	a.refresh(nil, false)
	if p.Current().Bytes != 4 {
		t.Fatal("automatic refresh rescanned the unchanged directory")
	}
	a.key(tcell.NewEventKey(tcell.KeyCtrlR, 0, 0))
	if p.Current().Bytes != 6 {
		t.Fatal("manual refresh missed an edit")
	}
}
