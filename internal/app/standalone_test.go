package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestEditFiles distinguishes literal filenames from compiler locations,
// including a real file whose name ends with a colon and a number.
func TestEditFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "source")
	for _, path := range []string{file, file + ":7"} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		want []editFile
	}{
		{nil, []editFile{{}}},
		{[]string{"+notes.txt"}, []editFile{{"+notes.txt", 0}}},
		{[]string{"+1", file + ":5", "+2", file + ":4:", file + ":7"}, []editFile{{file, 2}, {file, 4}, {file + ":7", 0}}},
	} {
		if got := editFiles(tc.args); !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.args, got, tc.want)
		}
	}
}
