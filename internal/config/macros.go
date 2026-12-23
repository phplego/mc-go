package config

import (
	"os"
	"path/filepath"
	"strings"

	"mc-go/internal/profile"
)

// EditorMacros returns the command strings as stored by mcedit.
func EditorMacros() (map[string]string, error) {
	dir, err := profile.DataDir()
	if err != nil {
		return nil, err
	}
	sections, err := readINI(filepath.Join(dir, "mc.macros"))
	for _, s := range sections {
		if s.Name == "editor" {
			return s.Values, nil
		}
	}
	return nil, err
}

// SetEditorMacro rereads the file so a change to one shortcut preserves
// other assignments made since startup. An empty recording removes the key.
func SetEditorMacro(key, value string) error {
	dir, err := profile.DataDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "mc.macros")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	lines = (option{"editor", key, value}).change(lines, value == "")
	return WriteProfileFile(path, strings.Join(lines, ""))
}
