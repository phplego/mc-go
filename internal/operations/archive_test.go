package operations

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mc-go/internal/profile"
	"mc-go/internal/vfs"
)

// testArchive uses MC's installed ZIP helper with explicit and implicit folders.
func testArchive(t *testing.T) *vfs.Archive {
	t.Helper()
	if profile.ExtFSHelper("uzip") == "" {
		t.Skip("uzip unavailable")
	}
	for _, tool := range []string{"zip", "unzip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	file := filepath.Join(t.TempDir(), "example file.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, data := range map[string]string{"sub/a b.txt": "original", "empty/": ""} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := vfs.Open(file, "uzip")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestArchiveEdit checks consecutive saves and rejects a stale editor even
// when the other writer changed the text without changing its length.
func TestArchiveEdit(t *testing.T) {
	a := testArchive(t)
	older := *a
	e := Endpoint{Archive: a}
	const member = "sub/a b.txt"
	if err := e.SaveEdit(member, "original", "modified", false); err != nil {
		t.Fatal(err)
	}
	if err := (Endpoint{Archive: &older}).SaveEdit(member, "original", "stale", false); err == nil {
		t.Fatal("stale save succeeded")
	}
	if err := e.SaveEdit(member, "modified", "final", false); err != nil {
		t.Fatal(err)
	}
	if err := e.SaveEdit("new.txt", "", "new", true); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveDirectories covers implicit parents, recursive confirmation and
// reopening a valid ZIP after its last member has been removed.
func TestArchiveDirectories(t *testing.T) {
	a := testArchive(t)
	if err := a.Delete("sub", false); err != vfs.ErrNotEmpty {
		t.Fatal(err)
	}
	if _, err := a.Stat("sub/a b.txt"); err != nil {
		t.Fatal(err)
	}
	if a.Mkdir("../outside") == nil || a.Delete(".", true) == nil || a.Mkdir("sub") == nil {
		t.Fatal("accepted an invalid operation")
	}
	for _, dir := range []string{"sub", "empty"} {
		if err := a.Delete(dir, true); err != nil {
			t.Fatal(err)
		}
	}
	empty, err := vfs.Open(a.File, "uzip")
	if err != nil || len(empty.Entries) != 0 {
		t.Fatalf("empty ZIP: %v %v", empty, err)
	}
	if err = empty.Mkdir("new"); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveMove round-trips a tree through the archive. Each move must
// preserve bytes and remove only the original entry after verification.
func TestArchiveMove(t *testing.T) {
	a := testArchive(t)
	dir := t.TempDir()
	e := Endpoint{Archive: a}
	run := func(from, to Endpoint, src, dst string) error {
		return (Request{Action: "Move", From: from, To: to, Sources: []string{src}, Target: dst, Totals: true}).Run()
	}
	if run(e, e, "sub", "sub/nested") == nil || run(Endpoint{}, e, a.File, ".") == nil || run(e, Endpoint{}, "sub/a b.txt", a.File) == nil {
		t.Fatal("accepted a recursive move")
	}
	for _, pair := range [][2]string{{"sub", dir}, {filepath.Join(dir, "sub"), "folder"}, {"folder", "renamed"}} {
		src, dst := pair[0], pair[1]
		from, to := e, e
		if filepath.IsAbs(src) {
			from = Endpoint{}
		}
		if filepath.IsAbs(dst) {
			to = Endpoint{}
		}
		if err := run(from, to, src, dst); err != nil {
			t.Fatalf("%s -> %s: %v", src, dst, err)
		}
		if _, err := from.stat(src); !os.IsNotExist(err) {
			t.Fatalf("source still present: %s", src)
		}
	}
	if err := e.SaveEdit("renamed/a b.txt", "original", "updated", false); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveIgnoredWrite simulates a helper that reports success without
// replacing the member. A move must keep its source even for equal sizes.
func TestArchiveIgnoredWrite(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	a := testArchive(t)
	if err := a.Update("copyin", "inner.zip", testArchive(t).File); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	if err := os.WriteFile(src, []byte("changed!"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZIP_HELPER", a.Helper)
	a.Helper = filepath.Join(dir, "helper")
	if err := os.WriteFile(a.Helper, []byte(`#!/bin/sh
if [ "$1" = copyin ]; then exit 0; fi
exec "$ZIP_HELPER" "$@"
`), 0700); err != nil {
		t.Fatal(err)
	}
	r := Request{Action: "Move", Sources: []string{src}, To: Endpoint{Archive: a}, Target: "sub/a b.txt",
		Resolve: func(Conflict) Decision { return Decision{Action: "Yes"} }}
	if err := r.Run(); err == nil {
		t.Fatal("silent write accepted")
	}
	if data, err := os.ReadFile(src); err != nil || string(data) != "changed!" {
		t.Fatal("source lost", err)
	}
	// Failed writeback on exit must leave a readable recovery file.
	var n vfs.Nested
	inner, err := n.Open(a, "inner.zip", "uzip")
	if err != nil {
		t.Fatal(err)
	}
	if err = inner.Mkdir("new"); err != nil {
		t.Fatal(err)
	}
	if err = n.Close(); err == nil {
		t.Fatal("ignored nested update accepted")
	}
	recovered, err := vfs.Open(inner.File, "uzip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recovered.Stat("new"); err != nil {
		t.Fatal(err)
	}
}

// TestTarReadOnly rejects moves before a partial extraction can be mistaken
// for a completed transfer. Unsafe paths must not enter the panel index.
func TestTarReadOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "example.tar")
	for _, name := range []string{"docs/file", "../outside"} {
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		w := tar.NewWriter(f)
		if err = w.WriteHeader(&tar.Header{Name: name, Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		a, err := vfs.Open(file, "utar")
		if name == "../outside" {
			if err == nil {
				t.Fatal("accepted traversal")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		r := Request{Action: "Move", From: Endpoint{Archive: a}, Target: dir, Sources: []string{"docs"}}
		if r.Run() == nil || a.Delete("docs", true) == nil || a.Mkdir("extra") == nil {
			t.Fatal("accepted TAR mutation")
		}
		if _, err := os.Stat(filepath.Join(dir, "docs")); !os.IsNotExist(err) {
			t.Fatal("move already started")
		}
	}
}

// TestNestedArchive checks reverse writeback, cleanup and conflict handling
// when two sessions independently open the same archive member.
func TestNestedArchive(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	outer, middle, inner := testArchive(t), testArchive(t), testArchive(t)
	if err := middle.Update("copyin", "child.zip", inner.File); err != nil {
		t.Fatal(err)
	}
	if err := outer.Update("copyin", "sub/middle.zip", middle.File); err != nil {
		t.Fatal(err)
	}
	open := func(n *vfs.Nested) *vfs.Archive {
		t.Helper()
		m, err := n.Open(outer, "sub/middle.zip", "uzip")
		if err != nil {
			t.Fatal(err)
		}
		c, err := n.Open(m, "child.zip", "uzip")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	var first, second, check vfs.Nested
	child := open(&first)
	stale := open(&second)
	if err := child.Mkdir("new"); err != nil {
		t.Fatal(err)
	}
	if open(&first).File != child.File {
		t.Fatal("working copy was not reused")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(child.File); !os.IsNotExist(err) {
		t.Fatal("working copy was not removed")
	}
	if err := stale.Mkdir("other"); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err == nil {
		t.Fatal("accepted stale copy")
	}
	if err := outer.Reload(); err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	if _, err := open(&check).Stat("new"); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveIgnoreAll checks that ignoring chmod errors lasts one batch
// and never answers an overwrite question on the user's behalf.
func TestArchiveIgnoreAll(t *testing.T) {
	dir := t.TempDir()
	r := Request{Action: "Copy", To: Endpoint{Archive: testArchive(t)}, Target: "sub", Preserve: true}
	for _, name := range []string{"new.txt", "a b.txt"} {
		src := filepath.Join(dir, name)
		if err := os.WriteFile(src, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		r.Sources = append(r.Sources, src)
	}
	var modes, overwrites int
	r.Resolve = func(c Conflict) Decision {
		if c.Chmod {
			modes++
			return Decision{Action: "Ignore all"}
		}
		overwrites++
		return Decision{Action: "Yes"}
	}
	// Only the second member exists on the first pass. Both exist on replay.
	for _, want := range []int{1, 2} {
		modes, overwrites = 0, 0
		if err := r.Run(); err != nil {
			t.Fatal(err)
		}
		if modes != 1 || overwrites != want {
			t.Fatalf("got %d chmod and %d overwrite questions, want 1 and %d", modes, overwrites, want)
		}
	}
}

// archiveServer supplies a server file without requiring SSH for conflict tests.
// A second panel can open the same path while the first edits its working copy.
type archiveServer struct{ vfs.Client }

func (archiveServer) Stat(name string) (os.FileInfo, error)    { return os.Stat(name) }
func (archiveServer) Open(name string) (vfs.RemoteFile, error) { return os.Open(name) }
func (archiveServer) Close() error                             { return nil }

// TestRemoteArchiveConflict replaces the original with different bytes of the
// same size and timestamp. Keep both the replacement and the user's edits.
func TestRemoteArchiveConflict(t *testing.T) {
	src := testArchive(t)
	server := &vfs.Remote{Client: archiveServer{}, Base: "/sftp://host"}
	var n vfs.Nested
	a, fresh, err := n.OpenRemote(server, src.File, "uzip", Endpoint{}.SaveArchive)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(a.File))
	if err = a.Mkdir("new"); err != nil {
		t.Fatal(err)
	}
	b, again, err := n.OpenRemote(server, src.File, "uzip", Endpoint{}.SaveArchive)
	if err != nil || !fresh || again || b.File != a.File || b.Base() != server.Base+src.File+"/uzip://" {
		t.Fatal("working copy not shared", err)
	}
	info, err := os.Stat(src.File)
	if err != nil {
		t.Fatal(err)
	}
	other := make([]byte, info.Size())
	if err = os.WriteFile(src.File, other, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(src.File, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err = n.Close(); err == nil || !strings.Contains(err.Error(), a.File) {
		t.Fatal("missing recovery path", err)
	}
	if got, err := os.ReadFile(src.File); err != nil || !bytes.Equal(got, other) {
		t.Fatal("concurrent replacement lost", err)
	}
	recovered, err := vfs.Open(a.File, "uzip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recovered.Stat("new"); err != nil {
		t.Fatal(err)
	}
}

// TestRemoteArchiveReadOnly guards against reporting successful changes
// inside a nested archive when the outer transport cannot write them back.
func TestRemoteArchiveReadOnly(t *testing.T) {
	src := testArchive(t)
	if err := src.Update("copyin", "inner.zip", testArchive(t).File); err != nil {
		t.Fatal(err)
	}
	var n vfs.Nested
	server := &vfs.Remote{Client: archiveServer{}, Base: "/ftp://host"}
	outer, _, err := n.OpenRemote(server, src.File, "uzip", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	inner, err := n.Open(outer, "inner.zip", "uzip")
	if err != nil {
		t.Fatal(err)
	}
	if !outer.ReadOnly() || !inner.ReadOnly() || inner.Mkdir("new") == nil {
		t.Fatal("accepted an edit without a writeback path")
	}
}
