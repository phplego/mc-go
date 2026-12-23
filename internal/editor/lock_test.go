package editor

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// lockFixture opens a real local file. Unexpected questions fail the test.
func lockFixture(t *testing.T) (*Buffer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample")
	if err := os.WriteFile(path, []byte("hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	b.AskLock = func(string, string, int) bool { t.Fatal("unexpected lock question"); return false }
	return b, filepath.Join(filepath.Dir(path), ".#sample")
}

// TestEditLock checks first change, successful save, undo and failed save.
func TestEditLock(t *testing.T) {
	b, name := lockFixture(t)
	b.Insert("x")
	if got, _ := os.Readlink(name); got != lockOwner() {
		t.Fatal(got)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal("lock after save")
	}
	b.Undo(false)
	if err := os.WriteFile(b.Path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.Save() == nil {
		t.Fatal("overwrote external changes")
	}
	if got, _ := os.Readlink(name); got != lockOwner() {
		t.Fatal("lost edit lock")
	}
	b.Unlock()
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal("lock after discard")
	}
}

// TestIgnoreLock asks once per modified buffer and once again on save.
func TestIgnoreLock(t *testing.T) {
	b, name := lockFixture(t)
	owner := "other@host.example." + strconv.Itoa(os.Getpid()) + ":123"
	if err := os.Symlink(owner, name); err != nil {
		t.Fatal(err)
	}
	calls := 0
	b.AskLock = func(file, who string, pid int) bool {
		if file != "sample" || who != "other@host.example" || pid != os.Getpid() {
			t.Fatal(file, who, pid)
		}
		calls++
		return false
	}
	b.Insert("x")
	b.Insert("y")
	if calls != 1 {
		t.Fatal(calls)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.Readlink(name); got != owner || calls != 2 {
		t.Fatal(got, calls)
	}
}

// TestGrabLock verifies that closing the previous owner cannot release
// the newer editor's link, even when both windows share one PID.
func TestGrabLock(t *testing.T) {
	b, name := lockFixture(t)
	if err := os.Symlink("old@host.2147483647", name); err != nil {
		t.Fatal(err)
	}
	b.Insert("x")
	second, err := Open(b.Path)
	if err != nil {
		t.Fatal(err)
	}
	second.AskLock = func(string, string, int) bool { return true }
	second.Insert("y")
	b.Unlock()
	if got, _ := os.Readlink(name); got != lockOwner() {
		t.Fatal("new owner lost lock")
	}
	second.Unlock()
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal("lock after close")
	}
}

// TestLockCollision leaves an unrelated file in the lock location intact.
func TestLockCollision(t *testing.T) {
	b, name := lockFixture(t)
	if err := os.WriteFile(name, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	b.Insert("x")
	b.Unlock()
	if data, _ := os.ReadFile(name); string(data) != "keep" {
		t.Fatal("removed regular file")
	}
}

// TestSaveAsLock keeps the old name protected after a failed write and
// binds subsequent edits to the new name, including after line conversion.
func TestSaveAsLock(t *testing.T) {
	b, name := lockFixture(t)
	b.Insert("x")
	path := filepath.Join(filepath.Dir(b.Path), "destination")
	dst, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("appeared"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.SaveAs(dst, "") == nil {
		t.Fatal("replaced a new file")
	}
	if _, err := os.Readlink(name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dst.lockName()); !os.IsNotExist(err) {
		t.Fatal("destination lock after failure")
	}
	dst, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SaveAs(dst, "\r\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal("original lock after save")
	}
	b.Insert("z")
	if _, err := os.Readlink(dst.lockName()); err != nil {
		t.Fatal(err)
	}
	b.Unlock()
}

// TestLockChangedDuringPrompt simulates a third editor taking ownership
// before the user answers the question about the previous owner.
func TestLockChangedDuringPrompt(t *testing.T) {
	b, name := lockFixture(t)
	if err := os.Symlink(lockOwner(), name); err != nil {
		t.Fatal(err)
	}
	replacement := "another@host." + strconv.Itoa(os.Getpid())
	b.AskLock = func(string, string, int) bool {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(replacement, name); err != nil {
			t.Fatal(err)
		}
		return true
	}
	b.Insert("x")
	b.Unlock()
	if got, _ := os.Readlink(name); got != replacement {
		t.Fatal("replaced another editor's lock", got)
	}
}
