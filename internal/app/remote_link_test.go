package app

import (
	"os"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestEditRemoteLink keeps a local namesake to catch accidental local reads
// or writes while the active panel points at the SFTP server.
func TestEditRemoteLink(t *testing.T) {
	useTestSFTP(t)
	root := t.TempDir()
	a := testSession(t)
	local := a.panels[0].Path + "/link"
	if err := os.Symlink("local", local); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("remote", root+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := a.panels[0].Connect("sftp://test" + root); err != nil {
		t.Fatal(err)
	}
	defer a.panels[0].CloseRemote()
	a.panels[0].SelectName("link")
	a.command("Edit symlink")
	if p := a.view.Options; p == nil || p.Value() != "remote" {
		t.Fatal(p)
	}
	a.key(tcell.NewEventKey(tcell.KeyRune, 'z', 0))
	a.key(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	for name, want := range map[string]string{local: "local", root + "/link": "z"} {
		if got, err := os.Readlink(name); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}

// TestCreateServerLinks checks the stored path as well as the identity of a
// hard link. The remote machine must never see a client-side VFS prefix.
func TestCreateServerLinks(t *testing.T) {
	useTestSFTP(t)
	a := testSession(t)
	root := t.TempDir()
	for i, name := range []string{"src", "dst"} {
		dir := root + "/" + name
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := os.WriteFile(dir+"/note", nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.panels[i].Connect("sftp://test" + dir); err != nil {
			t.Fatal(err)
		}
		defer a.panels[i].CloseRemote()
	}
	a.panels[0].SelectName("note")
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	for action, want := range map[string]string{"Symlink": root + "/src/note", "Relative symlink": "../src/note"} {
		a.fileDialog(action)
		a.key(enter)
		link := root + "/dst/note"
		if got, err := os.Readlink(link); err != nil || got != want {
			t.Fatal(action, got, err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	a.fileDialog("Link")
	a.key(tcell.NewEventKey(tcell.KeyRune, 'h', 0))
	a.key(enter)
	before, err := os.Stat(root + "/src/note")
	if err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(root + "/src/h"); err != nil || !os.SameFile(before, after) {
		t.Fatal(err)
	}

	// A VFS prefix is meaningful only to the client, never to a remote link.
	if err := a.panels[1].Connect("sftp://other" + root + "/dst"); err != nil {
		t.Fatal(err)
	}
	a.panels[0].SelectName("note")
	a.fileDialog("Symlink")
	a.key(enter)
	if _, err := os.Lstat(root + "/dst/note"); !os.IsNotExist(err) || a.dialog == nil {
		t.Fatal("cross-host link was not refused", err)
	}
}
