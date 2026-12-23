// Package profile locates user files shared by all launch modes.
package profile

import (
	"os"
	"path/filepath"
)

// The profile is shared with MC regardless of the executable or link name.
const directory = "mc"

// ConfigDir locates settings, key bindings, menus and bookmarks.
func ConfigDir() (string, error) {
	return userDir("XDG_CONFIG_HOME", ".config")
}

// DataDir locates history, editor data and user resources.
func DataDir() (string, error) {
	return userDir("XDG_DATA_HOME", ".local/share")
}

// userDir follows MC's XDG layout on both platforms. On macOS the Go
// default would put configuration under Library/Application Support.
func userDir(variable, fallback string) (string, error) {
	root := os.Getenv(variable)
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, fallback)
	}
	return filepath.Join(root, directory), nil
}

// ResourceDirs puts user overrides first. Without a home directory, only
// system locations are safe to search, especially for executable helpers.
func ResourceDirs(name string, system ...string) []string {
	data, err := DataDir()
	if err != nil {
		return system
	}
	return append([]string{filepath.Join(data, name)}, system...)
}
