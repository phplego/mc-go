package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"mc-go/internal/config"
	"mc-go/internal/profile"
)

// editMenuFile opens the editor menu selected by the stock MC-style chooser.
func (a *session) editMenuFile(scope string) error {
	path, err := a.editorMenuPath(scope)
	if err != nil {
		return err
	}
	if source := editorMenuDefault(); source != "" {
		if err := copyDefault(path, source); err != nil {
			return err
		}
	}
	a.openEditor(path)
	return nil
}

// editorMenuPath keeps the local and user menu locations distinct.
func (a *session) editorMenuPath(scope string) (string, error) {
	switch scope {
	case "Local":
		if a.panels[a.active].Virtual() {
			return "", errors.New("Local menus require a local directory")
		}
		return filepath.Join(a.panels[a.active].Path, ".cedit.menu"), nil
	case "User":
		return config.EditPath(filepath.Join("mcedit", "menu"))
	default:
		return "", errors.New("Unknown editor menu scope")
	}
}

// editorMenuDefault follows MC's system-config then shared-data lookup.
func editorMenuDefault() string {
	for _, path := range []string{profile.SystemConfig + "/mcedit.menu", profile.Share + "/mcedit.menu"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// copyDefault seeds a missing configuration file with the installed defaults.
// Exclusive creation protects existing edits even if another MC opens it first.
func copyDefault(path, source string) error {
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}

// editorMenu searches only installed menus and explicit user profiles.
// Opening an arbitrary checkout must not replace the user's shell commands.
func editorMenu() ([]config.MenuItem, error) {
	dir, err := profile.ConfigDir()
	if err != nil {
		return nil, err
	}
	items, err := readEditorMenu(filepath.Join(dir, "mcedit", "menu"))
	if !os.IsNotExist(err) {
		return items, err
	}
	if path := editorMenuDefault(); path != "" {
		return config.ReadMenu(path)
	}
	return nil, errors.New("No editor menu found")
}

// readEditorMenu applies the same ownership and write permissions to both
// F11 commands and numbered formatter scripts. Reject links and devices.
func readEditorMenu(path string) ([]config.MenuItem, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	uid := info.Sys().(*syscall.Stat_t).Uid
	if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || uid != 0 && int(uid) != os.Geteuid() {
		return nil, fmt.Errorf("unsafe editor menu: %s", path)
	}
	return config.ReadMenu(path)
}
