package app

import (
	"os"
	"testing"
)

// TestRemoteSaveAs verifies the next F2 writes to the new file, even after
// switching from a remote address to an absolute local destination.
func TestRemoteSaveAs(t *testing.T) {
	useTestSFTP(t)
	a := testSession(t)
	a.settings.Editor = true
	root := t.TempDir()
	local := a.panels[0].Path + "/copy"
	if err := os.WriteFile(root+"/note", []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.panels[0].Connect("sftp://test" + root); err != nil {
		t.Fatal(err)
	}
	defer a.panels[0].CloseRemote()
	a.panels[0].SelectName("note")
	if err := a.open("Edit"); err != nil {
		t.Fatal(err)
	}
	b := a.doc.edit
	b.Text = "first"
	a.prepareSave("copy", 0)
	if b.Path != "/sftp://test"+root+"/copy" || b.Modified() {
		t.Fatal(b.Path, a.doc.prompt)
	}
	b.Text = "second"
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("relative name used local disk", err)
	}
	a.prepareSave(local, 0)
	b.Text = "third"
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{root + "/note": "old", root + "/copy": "second", local: "third"} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatal(file, string(data), err)
		}
	}
}

// TestRemoteOverwrite keeps the destination snapshot taken before the prompt.
// Another writer may change even an initially empty file while the user decides.
func TestRemoteOverwrite(t *testing.T) {
	useTestSFTP(t)
	a := testSession(t)
	a.settings.Editor = true
	root := t.TempDir()
	if err := os.WriteFile(root+"/empty", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.panels[0].Connect("sftp://test" + root); err != nil {
		t.Fatal(err)
	}
	defer a.panels[0].CloseRemote()
	if err := a.documentFile(true, ""); err != nil {
		t.Fatal(err)
	}
	a.doc.edit.Text = "my work"
	a.prepareSave("sftp://test"+root+"/empty", 0)
	if a.doc.destination == nil || a.doc.prompt == nil {
		t.Fatal("missing overwrite prompt")
	}
	if err := os.WriteFile(root+"/empty", []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	a.finishSave()
	if a.doc.edit.Path != "" || !a.doc.edit.Modified() {
		t.Fatal("editor changed destination")
	}
	if data, err := os.ReadFile(root + "/empty"); err != nil || string(data) != "other" {
		t.Fatal(string(data), err)
	}
	if _, err := a.editorBuffer("/sftp://test-other" + root + "/empty"); err == nil {
		t.Fatal("accepted an unrelated host")
	}
}
