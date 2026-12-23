package app

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestSSHQuestions keeps server challenges secret and requires an explicit
// choice before the SSH client may trust a new host.
func TestSSHQuestions(t *testing.T) {
	for _, tc := range []struct{ question, title, label string }{
		{"tester@server's password: ", "sftp: Enter password for tester", "Password:"},
		{"Enter passphrase for key '/test/key': ", "sftp: Enter passphrase for user", "Password:"},
		{"Verification code: ", "sftp: Authentication", "Verification code:"},
	} {
		p := sshQuestion("sftp", "user", tc.question, "")
		if !p.Secret || p.Title != tc.title || p.Message != tc.label {
			t.Errorf("unexpected prompt for %q", tc.question)
		}
	}
	if p := sshQuestion("shell", "user", "Password:", ""); !p.Secret || p.Title != "shell: Enter password for user" {
		t.Fatal(p.Title)
	}
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	for _, kind := range []string{"", "confirm"} {
		p := sshQuestion("sftp", "user", "Fingerprint\nContinue (yes/no/[fingerprint])? ", kind)
		if p.Key(tcell.NewEventKey(tcell.KeyRune, 'y', 0)) != "" {
			t.Fatal("single key accepted an unknown host")
		}
		if p.Key(enter) != "No" {
			t.Fatal("Enter accepted an unknown key")
		}
		p.Key(tcell.NewEventKey(tcell.KeyLeft, 0, 0))
		if p.Key(enter) != "Yes" {
			t.Fatal("explicit confirmation failed")
		}
	}
}
