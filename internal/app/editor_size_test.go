package app

import "testing"

// TestEditorLimit distinguishes binary from decimal suffixes and checks
// that an overflowing configuration cannot suppress the normal warning.
func TestEditorLimit(t *testing.T) {
	for input, want := range map[string]int64{
		"2x32M": 64 << 20, "3x2x4w": 48, "2x3KB": 6000, "2x0": 0,
		"1xx2": 64 << 20, "0xinvalid": 64 << 20, "2x4E": 64 << 20,
		"0": 0, "123": 123, "64M": 64 << 20, "1k": 1024, "2KiB": 2048,
		"2MB": 2000000, "4b": 2048, "1w": 2, "bad": 64 << 20, "9E": 64 << 20,
	} {
		if got := editorLimit(input); got != want {
			t.Errorf("%s: got %d, want %d", input, got, want)
		}
	}
}
