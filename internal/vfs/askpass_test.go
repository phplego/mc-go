package vfs

import (
	"os"
	"testing"
)

// TestMain lets the test executable serve as its own SSH_ASKPASS helper.
func TestMain(m *testing.M) {
	RunAskPass()
	os.Exit(m.Run())
}

// TestAskPass uses a local subsystem so the ordinary suite requires no
// network service, credentials or changes to the user's SSH profile.
func TestAskPass(t *testing.T) {
	if _, err := os.Stat("/usr/lib/openssh/sftp-server"); err != nil {
		t.Skip("OpenSSH subsystem unavailable")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	t.Setenv("TMPDIR", root)
	if err := os.WriteFile(root+"/ssh", []byte(`#!/bin/sh
set -eu
test "$SSH_ASKPASS_REQUIRE" = force
test "$("$SSH_ASKPASS" 'Password:')" = 'two words'
test "$(SSH_ASKPASS_PROMPT=confirm "$SSH_ASKPASS" 'Confirm?')" = yes
exec /usr/lib/openssh/sftp-server
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, cancel := range []bool{false, true} {
		count := 0
		remote, _, err := ConnectInteractive("sftp://test/", func(address, question, kind string) (string, bool) {
			count++
			if address != "sftp://test/" {
				t.Error(address)
			}
			if count == 1 && question == "Password:" && kind == "" {
				return "two words", !cancel
			}
			if count == 2 && question == "Confirm?" && kind == "confirm" {
				return "yes", true
			}
			t.Errorf("unexpected prompt %q", question)
			return "", false
		})
		if remote != nil {
			remote.Close()
		}
		if cancel && (err == nil || count != 1) || !cancel && (err != nil || count != 2) {
			t.Fatalf("cancel=%v prompts=%d: %v", cancel, count, err)
		}
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
			t.Fatalf("socket cleanup: %v %v", entries, err)
		}
	}
}
