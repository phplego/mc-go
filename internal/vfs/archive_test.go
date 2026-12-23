package vfs

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"mc-go/internal/profile"
)

// TestZIP exercises MC's installed helper on a generated ZIP with an
// implicit parent and whitespace in both archive and member names.
func TestZIP(t *testing.T) {
	if profile.ExtFSHelper("uzip") == "" {
		t.Skip("uzip unavailable")
	}
	if _, err := exec.LookPath("unzip"); err != nil {
		t.Skip("unzip unavailable")
	}
	root := t.TempDir()
	file := filepath.Join(root, "my file.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	member := "my folder/a b.txt"
	w, err := z.Create(member)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte("example")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := Open(file, "uzip")
	if err != nil {
		t.Fatal(err)
	}
	if !a.Children("")["my folder"].Dir || a.Children("my folder")["a b.txt"].Size != 7 {
		t.Fatal(a.Entries)
	}
	dest := filepath.Join(root, "view")
	if err = a.CopyOut(member, dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != "example" {
		t.Fatal(string(b), err)
	}
}

// TestInvalidMember ensures a malformed listing cannot escape its root.
func TestInvalidMember(t *testing.T) {
	if _, err := parse([]byte("-rw-r--r-- 1 1 1 7 12/18/2026 01:00:00 ../file")); err == nil {
		t.Fatal("accepted traversal")
	}
}
