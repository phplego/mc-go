package operations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStaleDestination covers edits made while a replacement prompt is open.
func TestStaleDestination(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	for _, path := range []string{src, dst} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := Request{Action: "Copy", Sources: []string{src}, Target: dst}
	r.Resolve = func(Conflict) Decision {
		if err := os.WriteFile(dst, []byte("new"), 0600); err != nil {
			t.Fatal(err)
		}
		return Decision{Action: "Yes"}
	}
	if r.Run() == nil {
		t.Fatal("stale replacement")
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "new" {
		t.Fatal(string(data), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
}

// TestRetarget keeps relative targets verbatim and rejects stale input.
func TestRetarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink("old", path); err != nil {
		t.Fatal(err)
	}
	if err := (Endpoint{}).Retarget(path, "old", "../new"); err != nil {
		t.Fatal(err)
	}
	if (Endpoint{}).Retarget(path, "old", "lost") == nil {
		t.Fatal("stale link")
	}
	if target, err := os.Readlink(path); err != nil || target != "../new" {
		t.Fatal(target, err)
	}
}

// TestOwnerMode exercises mode-only changes without requiring elevated privileges.
func TestOwnerMode(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{file}
	if SetOwner(paths, "::888", true) == nil || SetAttributes(paths, "-R") == nil {
		t.Fatal("invalid options accepted")
	}
	if err := SetOwner(paths, "::640", true); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0640 {
		t.Fatal(info, err)
	}
}

// TestAttributeMask exercises both signs in one command, without touching
// any user files. Some filesystems do not support Linux inode flags.
func TestAttributeMask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SetAttributes([]string{path}, "+A", "-d"); err != nil {
		t.Skip(err)
	}
	if err := ApplyAttributes([]string{path}, "Ad", "d"); err != nil {
		t.Fatal(err)
	}
	flags, err := Attributes(path)
	if err != nil || !strings.Contains(flags, "d") || strings.Contains(flags, "A") {
		t.Fatal(flags, err)
	}
}
