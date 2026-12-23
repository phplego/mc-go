package vfs

import (
	"os"
	"path/filepath"
	"testing"
)

// TestShellPaths runs the remote commands in an isolated local directory.
// The stub executes the final SSH argument through a POSIX shell.
func TestShellPaths(t *testing.T) {
	root := t.TempDir()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nfor script do :; done\nexec /bin/sh -c \"$script\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	s := &shellClient{host: "example", socket: "unused"}
	name := "a' $HOME\nfile"
	p := filepath.Join(root, name)
	if err := os.WriteFile(p, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Chmod(p, 0640); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != name || entries[0].Mode() != 0640 {
		t.Fatal(entries, err)
	}
	link := filepath.Join(root, "link")
	if err = s.Symlink(name, link); err != nil {
		t.Fatal(err)
	}
	if target, err := s.ReadLink(link); err != nil || target != name {
		t.Fatal(target, err)
	}
	if resolved, err := s.RealPath(link); err != nil || resolved != p {
		t.Fatal(resolved, err)
	}
	if err = s.Rename(link, p); err == nil {
		t.Fatal("overwrote an existing file")
	}
	if err = s.Remove(p); err != nil {
		t.Fatal(err)
	}
	if info, err := s.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal(info, err)
	}
	if _, err = s.Lstat(p); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
