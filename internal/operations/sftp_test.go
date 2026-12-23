package operations

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mc-go/internal/vfs"
)

// testServer runs the OpenSSH SFTP subsystem over pipes without a network.
func testServer(t *testing.T) Endpoint {
	t.Helper()
	if _, err := os.Stat("/usr/lib/openssh/sftp-server"); err != nil {
		t.Skip("OpenSSH sftp-server unavailable")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nexec /usr/lib/openssh/sftp-server\n"), 0700); err != nil {
		t.Fatal(err)
	}
	conn, _, err := vfs.Connect("test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	return Endpoint{Client: conn.Client}
}

// TestSFTPCopy checks binary round trips, interrupted replacement and edits.
func TestSFTPCopy(t *testing.T) {
	remote := testServer(t)

	local, server, back := t.TempDir(), t.TempDir(), t.TempDir()
	src := filepath.Join(local, "folder")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte{0, 1, 255, 10}, 150000)
	file := filepath.Join(src, "two words")
	if err := os.WriteFile(file, data, 0640); err != nil {
		t.Fatal(err)
	}

	upload := Request{Action: "Copy", Sources: []string{src}, Target: server, To: remote, Preserve: true, Totals: true}
	if err := upload.Run(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(server, "folder", "two words")
	download := Request{Action: "Copy", Sources: []string{dst}, Target: back, From: remote, Preserve: true}
	if err := download.Run(); err != nil {
		t.Fatal(err)
	}
	check := func(path string, want []byte) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: got %d bytes, error %v", path, len(got), err)
		}
	}
	check(filepath.Join(back, "two words"), data)
	if err := os.WriteFile(file, []byte("new"), 0640); err != nil {
		t.Fatal(err)
	}
	upload.Resolve = func(Conflict) Decision { return Decision{Action: "Yes"} }
	upload.Update = func(p Progress) error {
		if p.Bytes > 0 {
			return context.Canceled
		}
		return nil
	}
	if err := upload.Run(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	check(dst, data)
	if files, err := os.ReadDir(filepath.Dir(dst)); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	upload.Update = nil
	if err := upload.Run(); err != nil {
		t.Fatal(err)
	}
	check(dst, []byte("new"))

	// A same-size conflict cannot be detected by a coarse server clock.
	if err := remote.SaveEdit(dst, "old", "wrong", false); err == nil {
		t.Fatal("overwrote a concurrent edit")
	}
	check(dst, []byte("new"))
	if err := remote.SaveEdit(dst, "new", "updated", false); err != nil {
		t.Fatal(err)
	}
	check(dst, []byte("updated"))
	if info, err := os.Stat(dst); err != nil || info.Mode().Perm() != 0640 {
		t.Fatal(info, err)
	}
}

// TestSFTPMove exercises cancellation, a skipped child and both transfer
// directions. Server-side rename must keep the original file identity.
func TestSFTPMove(t *testing.T) {
	remote := testServer(t)
	local, server := t.TempDir(), t.TempDir()
	src, dst := filepath.Join(local, "dir"), filepath.Join(server, "dir")
	for _, dir := range []string{src, dst} {
		if err := os.Mkdir(dir, 0750); err != nil {
			t.Fatal(err)
		}
	}
	file, target := filepath.Join(src, "file"), filepath.Join(dst, "file")
	if err := os.WriteFile(file, []byte("source"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	move := Request{Action: "Move", To: remote, Sources: []string{src}, Target: server, Totals: true}
	answer := "No"
	move.Resolve = func(Conflict) Decision {
		return Decision{Action: answer}
	}
	if err := move.Run(); err != nil {
		t.Fatal(err)
	}
	answer = "Yes"
	move.Update = func(p Progress) error {
		if p.Bytes > 0 {
			return context.Canceled
		}
		return nil
	}
	if err := move.Run(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "old" {
		t.Fatal(string(data), err)
	}
	move.Update = nil
	if err := move.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source directory still present", err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dst, "renamed")
	rename := Request{Action: "Move", From: remote, To: remote, Sources: []string{target}, Target: name}
	if err := rename.Run(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(name); err != nil || !os.SameFile(before, after) {
		t.Fatal("rename changed identity", err)
	}
	move.To, move.From, move.Sources, move.Target = Endpoint{}, remote, []string{dst}, local
	if err := move.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("remote directory still present", err)
	}
	if data, err := os.ReadFile(filepath.Join(src, "renamed")); err != nil || string(data) != "source" {
		t.Fatal(string(data), err)
	}
}

// TestMoveChangedSource replaces the source just before publication. The
// completed copy may remain, but the new source must never be removed.
func TestMoveChangedSource(t *testing.T) {
	remote := testServer(t)
	src := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(src, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	move := Request{Action: "Move", From: remote, Sources: []string{src}, Target: t.TempDir()}
	move.Update = func(p Progress) error {
		if p.Bytes > 0 {
			return os.WriteFile(src, []byte("changed"), 0600)
		}
		return nil
	}
	if err := move.Run(); err == nil {
		t.Fatal("missed a concurrent change")
	}
	if data, err := os.ReadFile(src); err != nil || string(data) != "changed" {
		t.Fatal(string(data), err)
	}
}

// TestSFTPLinks checks a dangling upload and a move into a directory where
// the same relative target exists. Neither operation may touch the referent.
func TestSFTPLinks(t *testing.T) {
	remote := testServer(t)
	dir, server := t.TempDir(), t.TempDir()
	src, dst := filepath.Join(dir, "link"), filepath.Join(server, "link")
	if err := os.Symlink("missing", src); err != nil {
		t.Fatal(err)
	}
	upload := Request{Action: "Copy", To: remote, Sources: []string{src}, Target: server, Preserve: true}
	if err := upload.Run(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(dst); err != nil || got != "missing" {
		t.Fatal(got, err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "missing")
	if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	move := Request{Action: "Move", From: remote, Sources: []string{dst}, Target: dir, Totals: true}
	if err := move.Run(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(target); err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal(after, err)
	}
	if got, err := os.Readlink(src); err != nil || got != "missing" {
		t.Fatal(got, err)
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// TestSFTPSelfCopy resolves parent aliases before creating a destination.
// Otherwise a directory walk would keep discovering its own output.
func TestSFTPSelfCopy(t *testing.T) {
	remote := testServer(t)
	dir := t.TempDir()
	src, alias := filepath.Join(dir, "src"), filepath.Join(dir, "alias")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, alias); err != nil {
		t.Fatal(err)
	}
	r := Request{Action: "Copy", Sources: []string{src}, Target: alias, From: remote, To: remote}
	if err := r.Run(); err == nil {
		t.Fatal("accepted recursive destination")
	}
	if files, err := os.ReadDir(src); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

// TestSFTPChmod changes one bit across different modes, then replaces the
// selected name with a link while the permission dialog would be open.
func TestSFTPChmod(t *testing.T) {
	remote := testServer(t)
	root := t.TempDir()
	files := []string{root + "/one", root + "/two"}
	for i, file := range files {
		if err := os.WriteFile(file, nil, []os.FileMode{0600, 0644}[i]); err != nil {
			t.Fatal(err)
		}
	}
	r := Request{Action: "Chmod", From: remote, Sources: files, Mask: 0100, Mode: 0100}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	for i, file := range files {
		info, err := remote.ReadPermissions(file)
		if err != nil || info.Mode&07777 != []uint32{0700, 0744}[i] {
			t.Fatal(info, err)
		}
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(files[1], files[0]); err != nil {
		t.Fatal(err)
	}
	r.Mode = 0
	if err := r.Run(); err == nil {
		t.Fatal("changed permissions via link")
	}
	if info, err := os.Stat(files[1]); err != nil || info.Mode().Perm() != 0744 {
		t.Fatal(info, err)
	}
}

// TestRemoteRetarget rejects a stale answer and checks that neither save
// leaves a temporary link or normalizes the target text.
func TestRemoteRetarget(t *testing.T) {
	server := testServer(t)
	root := t.TempDir()
	link := root + "/name"
	if err := os.Symlink("old", link); err != nil {
		t.Fatal(err)
	}
	if err := server.Retarget(link, "old", "../next"); err != nil {
		t.Fatal(err)
	}
	if err := server.Retarget(link, "old", "lost"); err == nil {
		t.Fatal("stale edit")
	}
	if name, err := os.Readlink(link); err != nil || name != "../next" {
		t.Fatal(name, err)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

// TestCreateEdit never overwrites an entry that appeared after the prompt.
func TestCreateEdit(t *testing.T) {
	server := testServer(t)
	path := t.TempDir() + "/note"
	if err := server.SaveEdit(path, "", "first", true); err != nil {
		t.Fatal(err)
	}
	if err := server.SaveEdit(path, "", "lost", true); err == nil {
		t.Fatal("replaced concurrent file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "first" {
		t.Fatal(string(data), err)
	}
}

// TestResumeMove uses a different prefix to distinguish Reget from a rename.
// The same-server path must keep the prefix and remove the source only once.
func TestResumeMove(t *testing.T) {
	for _, endpoint := range []Endpoint{{}, testServer(t)} {
		r := pair(t, "abc", "x")
		r.Action, r.From, r.To = "Move", endpoint, endpoint
		r.Resolve = func(Conflict) Decision { return Decision{Action: "Reget"} }
		if err := r.Run(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(r.Sources[0]); !os.IsNotExist(err) {
			t.Fatal("source still present", err)
		}
		if b, err := os.ReadFile(r.Target); err != nil || string(b) != "xbc" {
			t.Fatal(string(b), err)
		}
		if info, err := os.Stat(r.Target); err != nil || info.ModTime().Unix() != 2 {
			t.Fatal(info, err)
		}
	}
}
