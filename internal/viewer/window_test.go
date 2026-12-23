package viewer

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mc-go/internal/search"
)

// countedFile represents a repeating log without allocating the full file.
// Its read count detects scans during open, nearby scrolling and End.
type countedFile struct {
	reads  int
	closed bool
	fail   bool
}

// ReadAt synthesizes fixed-width lines and can simulate a truncated file.
func (f *countedFile) ReadAt(b []byte, off int64) (int, error) {
	f.reads++
	if f.fail {
		return 0, io.EOF
	}
	const line = "0123456789abcde\n"
	for i := range b {
		b[i] = line[(int(off)+i)%len(line)]
	}
	return len(b), nil
}

// Close records ownership of the handle passed to OpenSource.
func (f *countedFile) Close() error { f.closed = true; return nil }

// TestBoundedReads verifies that the file size does not determine the
// amount of work needed to open, scroll within a page or jump to EOF.
func TestBoundedReads(t *testing.T) {
	f := new(countedFile)
	v, err := OpenSource("log", f, 8<<30)
	if err != nil {
		t.Fatal(err)
	}
	v.Layout(96, 25)
	v.Top++
	v.Layout(96, 25)
	if f.reads != 1 || len(v.Data) > windowSize || v.Offset(v.Top) != 16 {
		t.Fatal(f.reads, v.Top)
	}
	v.Seek(v.Size())
	v.Layout(96, 25)
	if f.reads != 2 || v.Offset(v.Top) != v.Size()-400 {
		t.Fatal(f.reads, v.Offset(v.Top))
	}
	v.Seek(0)
	v.Layout(96, 25)
	if f.reads != 3 || v.Offset(v.Top) != 0 {
		t.Fatal("Home did not return to byte zero")
	}
	// A disconnected source must not trap the user in an error dialog.
	// Only another explicit jump should retry the failed read.
	for _, hex := range []bool{false, true} {
		v.Hex = hex
		v.Seek(0)
		v.Layout(96, 25)
		f.fail = true
		v.Seek(v.Size())
		v.Layout(96, 25)
		if v.TakeError() == nil {
			t.Fatal("missing read error")
		}
		reads := f.reads
		v.Layout(96, 25)
		if f.reads != reads || v.Offset(v.Top) != 0 || v.TakeError() != nil {
			t.Fatal("redraw retried the failed read", hex)
		}
		f.fail = false
		v.Seek(v.Size())
		v.Layout(96, 25)
		if f.reads != reads+1 || v.Offset(v.Top) < v.Size()-windowSize {
			t.Fatal("explicit retry failed", hex)
		}
	}
	v.Close()
	if !f.closed {
		t.Fatal("file still open")
	}
}

// TestWindowSearch checks a match spanning two reads in both directions.
func TestWindowSearch(t *testing.T) {
	text := strings.Repeat("a\n", windowSize/2-1) + "needle" + strings.Repeat("b\n", windowSize/2-1)
	path := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	p, err := search.Compile("needle", search.Options{Sensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	pos := windowSize - 2
	for _, back := range []bool{false, true} {
		a, b := v.Find(p, 0, v.Size(), back)
		if a != pos || b != pos+6 {
			t.Fatal(a, b)
		}
	}
	if v.LineOffset(windowSize/2) != pos || v.LineStart(pos+4) != pos {
		t.Fatal("lost line address")
	}
	v.Seek(pos)
	v.Layout(80, 24)
	if v.Row(v.Top) != "needleb" {
		t.Fatal(v.Row(v.Top))
	}
}

// TestWindowEdits ensures that evicting a page and saving twice preserve
// earlier edits, including those outside the current byte window.
func TestWindowEdits(t *testing.T) {
	file := filepath.Join(t.TempDir(), "data")
	data := make([]byte, windowSize*3)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	v.Hex = true
	v.ToggleEdit()
	for _, pos := range []int{0, len(data) - 1, windowSize + 1} {
		v.Seek(pos)
		v.Layout(96, 25)
		if !v.EditRune('A') || !v.EditRune('B') || !v.Changed(pos) {
			t.Fatal(pos)
		}
		data[pos] = 0xab
		if pos != 0 {
			if err := v.Save(); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := os.ReadFile(file)
	if err != nil || string(data) != string(got) || v.Modified() {
		t.Fatal("save mismatch", err)
	}
}

// TestContinuousWrap scrolls across window boundaries in both directions.
// Width 96 does not divide the read size, exposing a one-row alignment drift.
func TestContinuousWrap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wide")
	if err := os.WriteFile(path, make([]byte, windowSize*3), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	v.Layout(96, 25)
	for _, delta := range []int{25, -25} {
		for i := 0; i < 240; i++ {
			want := v.Offset(v.Top) + delta*96
			v.Top += delta
			v.Layout(96, 25)
			if got := v.Offset(v.Top); got != want {
				t.Fatalf("step %d: offset %d, want %d", i, got, want)
			}
		}
	}
}

// TestWindowSaveConflict replaces the path while the viewer still holds
// the old file open. Equal lengths alone cannot validate a byte patch.
func TestWindowSaveConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	data := make([]byte, windowSize+1)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	v.Hex = true
	v.ToggleEdit()
	v.EditRune('A')

	data[0] = 42
	if err := os.WriteFile(path+".new", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	if v.Save() == nil || !v.Modified() {
		t.Fatal("expected conflict with pending edits intact")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(data) {
		t.Fatal("replacement changed", err)
	}
}
