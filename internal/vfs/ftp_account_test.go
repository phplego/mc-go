package vfs

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFTPAccount exercises lookup without connecting or reading the user's profile.
func TestFTPAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := filepath.Join(home, ".netrc")
	if err := os.WriteFile(file, []byte("machine example.test login alice password test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if login, password := ftpAccount("example.test"); login != "alice" || password != "test" {
		t.Fatal("missing credentials")
	}
	if _, password := ftpAccount("other.test"); password != "" {
		t.Fatal("credentials reused for another host")
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, password := ftpAccount("example.test"); password != "" {
		t.Fatal("accepted a readable password file")
	}
	if err := os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("machine"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, password := ftpAccount("example.test"); password != "" {
		t.Fatal("accepted an incomplete entry")
	}
}
