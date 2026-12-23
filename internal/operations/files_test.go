package operations

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTransfer checks a directory copy, collision, rename and both levels
// of delete confirmation without touching anything outside the fixture.
func TestTransfer(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "tree")
	dst := filepath.Join(root, "copy")
	if err := os.Mkdir(src, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "one")
	if err := os.WriteFile(file, []byte("original"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	r := Request{Action: "Copy", Sources: []string{src}, Target: dst, Preserve: true}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if link, err := os.Readlink(filepath.Join(dst, "link")); err != nil || link != file {
		t.Fatal(link, err)
	}
	r.Target = filepath.Join(src, "nested")
	if r.Run() == nil {
		t.Fatal("copied a directory into itself")
	}
	r.Sources = []string{file}
	r.Target = filepath.Join(dst, "one")
	for _, op := range []string{"Copy", "Move"} {
		r.Action = op
		if r.Run() == nil {
			t.Fatal("replaced existing file", op)
		}
	}
	r.Target = filepath.Join(root, "moved")
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	r = Request{Action: "Delete", Sources: []string{dst}}
	if !HasNonemptyDir(r.Sources) || r.Run() == nil {
		t.Fatal("missing recursive confirmation")
	}
	r.Recursive = true
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "moved")); err != nil || string(b) != "original" {
		t.Fatal(err)
	}
}

// TestLinks checks relative link text, inode identity and collision handling.
func TestLinks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, request := range []Request{
		{Action: "Symbolic link", Sources: []string{"src"}, Target: filepath.Join(dir, "sym")},
		{Action: "Link", Sources: []string{src}, Target: filepath.Join(dir, "hard")},
	} {
		if err := request.Run(); err != nil {
			t.Fatal(err)
		}
		if err := request.Run(); !os.IsExist(err) {
			t.Fatal(err)
		}
		info, err := os.Stat(request.Target)
		original, _ := os.Stat(src)
		if err != nil || !os.SameFile(info, original) {
			t.Fatal(err)
		}
	}
	if target, err := os.Readlink(filepath.Join(dir, "sym")); err != nil || target != "src" {
		t.Fatal(target, err)
	}
}

// TestPermissionMask checks independent modes and a symlink substituted after selection.
func TestPermissionMask(t *testing.T) {
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}
	for i, path := range files {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, []os.FileMode{0600, 0644}[i]); err != nil {
			t.Fatal(err)
		}
	}
	r := Request{Action: "Chmod", Sources: files, Mask: 0100, Mode: 0100}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	for i, path := range files {
		info, err := (Endpoint{}).ReadPermissions(path)
		if err != nil || info.Mode&07777 != []uint32{0700, 0744}[i] {
			t.Fatal(info, err)
		}
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(files[0], link); err != nil {
		t.Fatal(err)
	}
	r.Sources = []string{link}
	r.Mode = 0
	if err := r.Run(); err == nil {
		t.Fatal("followed symlink")
	}
	if info, err := (Endpoint{}).ReadPermissions(files[0]); err != nil || info.Mode&0777 != 0700 {
		t.Fatal(info, err)
	}
}
