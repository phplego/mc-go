package operations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// pair creates a source and a destination with deterministic timestamps.
func pair(t *testing.T, src, dst string) Request {
	t.Helper()
	root := t.TempDir()
	r := Request{Action: "Copy", Sources: []string{filepath.Join(root, "src")}, Target: filepath.Join(root, "dst")}
	for i, name := range []string{r.Sources[0], r.Target} {
		if err := os.WriteFile(name, []byte([]string{src, dst}[i]), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(int64(2-i), 0)
		if err := os.Chtimes(name, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// TestConflictRules distinguishes appending, resuming and conditional overwrites.
func TestConflictRules(t *testing.T) {
	for _, tc := range []struct{ action, src, dst, want string }{
		{"Yes", "new", "old", "new"}, {"No", "new", "old", "old"},
		{"Append", "abc", "x", "xabc"}, {"Reget", "abc", "x", "xbc"},
		{"All", "abc", "xy", "abc"}, {"Older", "new", "old", "new"},
		{"Smaller", "abc", "xy", "abc"}, {"Smaller", "ab", "xyz", "xyz"},
		{"None", "abc", "x", "x"}, {"Size differs", "ab", "xy", "xy"},
		{"Size differs", "ab", "x", "ab"}, {"All", "", "keep", "keep"},
	} {
		r := pair(t, tc.src, tc.dst)
		r.Resolve = func(Conflict) Decision { return Decision{Action: tc.action, ProtectEmpty: true} }
		if err := r.Run(); err != nil {
			t.Fatal(tc, err)
		}
		if b, err := os.ReadFile(r.Target); err != nil || string(b) != tc.want {
			t.Fatal(tc, string(b), err)
		}
	}
}

// TestInterruptedCopy stops after the first block, before publication.
func TestInterruptedCopy(t *testing.T) {
	r := pair(t, "", "keep")
	if err := os.Truncate(r.Sources[0], 1<<20); err != nil {
		t.Fatal(err)
	}
	r.Resolve = func(Conflict) Decision { return Decision{Action: "Yes"} }
	r.Update = func(p Progress) error {
		if p.Bytes > 0 && p.Bytes < p.Size {
			return context.Canceled
		}
		return nil
	}
	if err := r.Run(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(r.Target); err != nil || string(b) != "keep" {
		t.Fatal(string(b), err)
	}
	if names, err := os.ReadDir(filepath.Dir(r.Target)); err != nil || len(names) != 2 {
		t.Fatal(names, err)
	}
}

// TestSkippedMove leaves skipped files in their original directory while
// subsequent conflicts share the rule selected for the remaining batch.
func TestSkippedMove(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	r := Request{Action: "Move", Target: dst, Totals: true}
	for _, name := range []string{"a", "b", "c"} {
		path := filepath.Join(src, name)
		r.Sources = append(r.Sources, path)
		if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, name), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	r.Resolve = func(Conflict) Decision {
		calls++
		if calls == 1 {
			return Decision{Action: "No"}
		}
		return Decision{Action: "All"}
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(src)
	if err != nil || calls != 2 || len(files) != 1 || files[0].Name() != "a" {
		t.Fatal(files, calls, err)
	}
}

// TestMasksAndCycles checks capture substitution and a symlink to an ancestor.
func TestMasksAndCycles(t *testing.T) {
	root, dst := t.TempDir(), t.TempDir()
	file := filepath.Join(root, "data.txt")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	r := Request{Action: "Copy", Sources: []string{file}, Target: filepath.Join(dst, `\1.bak`), Regex: true, MaskText: `(.*)\.txt`}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "data.bak")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".", filepath.Join(root, "cycle")); err != nil {
		t.Fatal(err)
	}
	r = Request{Action: "Copy", Sources: []string{root}, Target: dst, Follow: true, Totals: true}
	if err := r.Run(); err == nil {
		t.Fatal("followed a symlink cycle")
	}
	if _, err := os.Stat(filepath.Join(dst, filepath.Base(root))); !os.IsNotExist(err) {
		t.Fatal("wrote during counting")
	}
}

// TestSkipCounting starts the copy without using a partial directory total.
func TestSkipCounting(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "item"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	r := Request{Action: "Copy", Sources: []string{src}, Target: dst, Totals: true}
	r.Update = func(p Progress) error {
		if p.Counting && p.Directories > 0 {
			return ErrSkip
		}
		return nil
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, filepath.Base(src), "item")); err != nil || string(b) != "ok" {
		t.Fatal(string(b), err)
	}
}

// TestKeepIncomplete publishes only bytes already written, never an allocated tail.
func TestKeepIncomplete(t *testing.T) {
	r := pair(t, "", "")
	if err := os.Remove(r.Target); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(r.Sources[0], 1<<20); err != nil {
		t.Fatal(err)
	}
	r.Preallocate = true
	r.Preserve = true
	var written int64
	r.Update = func(p Progress) error {
		if p.Bytes > 0 {
			written = p.Bytes
			return errors.Join(context.Canceled, ErrKeep)
		}
		return nil
	}
	if err := r.Run(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	info, err := os.Stat(r.Target)
	if err != nil || info.Mode().Perm()&0077 != 0 || info.Size() != written || written == 0 || written >= 1<<20 {
		t.Fatal(info, written, err)
	}
}

// TestRenameExclusive models another writer creating the target after
// conflict resolution. Both names and their contents must survive.
func TestRenameExclusive(t *testing.T) {
	for _, dir := range []bool{false, true} {
		root := t.TempDir()
		src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
		for _, name := range []string{src, dst} {
			file := name
			if dir {
				if err := os.Mkdir(name, 0700); err != nil {
					t.Fatal(err)
				}
				file = filepath.Join(name, "item")
			}
			if err := os.WriteFile(file, []byte(name), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := renameExclusive(src, dst); !errors.Is(err, os.ErrExist) {
			t.Fatalf("rename onto %s: %v", dst, err)
		}
		for _, name := range []string{src, dst} {
			file := name
			if dir {
				file = filepath.Join(name, "item")
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != name {
				t.Fatalf("%s: %q, %v", file, data, err)
			}
		}
	}
}
