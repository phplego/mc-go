package viewer

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLayout checks wide characters at wrap boundaries and byte-based seeking.
func TestLayout(t *testing.T) {
	v := Viewer{Data: "a文b\n" + strings.Repeat("next\n", 30), Wrap: true}
	v.Layout(3, 2)
	if v.Top != 0 || v.Row(0) != "a文" || v.Row(1) != "b" {
		t.Fatal(v.Top, v.Row(0), v.Row(1))
	}
	v.Seek(40)
	pos := v.Offset(v.Top)
	v.Hex = true
	v.Seek(pos)
	if pos-v.Offset(v.Top) >= 16 || !strings.Contains(v.Row(v.Top), "next") {
		t.Fatal(v.Row(v.Top))
	}
	v.Hex = false
	v.Seek(pos)
	v.Layout(80, 2)
	if pos < v.Offset(v.Top) || pos >= v.Offset(v.Top+1) {
		t.Fatal(pos, v.Offset(v.Top))
	}
}

// TestGzip checks both the raw representation and formatted nroff text.
func TestGzip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "man.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	if _, err = z.Write([]byte("_\bx")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v.Layout(80, 24)
	v.Format = true
	if v.Row(0) != "x" {
		t.Fatal(v.Row(0))
	}
	v.SetRaw(true)
	if !v.Hex || !strings.HasPrefix(v.Data, "\x1f\x8b") {
		t.Fatal("expected gzip bytes")
	}
	v.SetRaw(false)
	if v.Hex || v.Data != "_\bx" {
		t.Fatal("failed to restore text")
	}
}

// TestHexEdit changes both nibbles, preserves the original bytes until save,
// and writes the same bytes back with the original permission bits.
func TestHexEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bytes")
	if err := os.WriteFile(path, []byte{0x10, 0x00}, 0640); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Hex || !v.ToggleEdit() {
		t.Fatal("binary file did not enter hex edit mode")
	}
	if !v.EditRune('A') || !v.EditRune('f') || v.Data != string([]byte{0xAF, 0x00}) {
		t.Fatal(v.Data)
	}
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string([]byte{0xAF, 0x00}) {
		t.Fatal(data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0640 {
		t.Fatal(info, err)
	}
}

// TestFromBytesRemainsReadOnly keeps command output and archive members out
// of the save path even if their bytes happen to contain a NUL.
func TestFromBytesRemainsReadOnly(t *testing.T) {
	v := FromBytes("output", []byte{0, 1})
	if v.Editable || v.ToggleEdit() || v.Save() == nil {
		t.Fatal("non-file viewer became writable")
	}
}
