package operations

import (
	"errors"
	"os"
)

// ReadLink reads the stored text without resolving relative paths.
func (e Endpoint) ReadLink(path string) (string, error) {
	if e.Archive != nil {
		return e.Archive.ReadLink(path)
	}
	if e.Client != nil {
		return e.Client.ReadLink(path)
	}
	return os.Readlink(path)
}

// symlink creates the name exclusively. An existing entry is never removed.
func (e Endpoint) symlink(target, path string) error {
	if e.Client != nil {
		return e.Client.Symlink(target, path)
	}
	return os.Symlink(target, path)
}

// Retarget installs a complete symlink with a same-filesystem rename. Keep
// relative link text verbatim and reject entries changed since the prompt.
func (e Endpoint) Retarget(path, old, target string) error {
	if target == "" {
		return errors.New("empty link target")
	}
	tmp, err := temporaryName(path)
	if err != nil {
		return err
	}
	if err = e.symlink(target, tmp); err != nil {
		return err
	}
	if e.Client != nil {
		defer e.Client.Remove(tmp)
	} else {
		defer os.Remove(tmp)
	}
	current, err := e.ReadLink(path)
	if err != nil {
		return err
	}
	if current != old {
		return errors.New("link changed while editing")
	}
	if e.Client != nil {
		return e.Client.PosixRename(tmp, path)
	}
	return os.Rename(tmp, path)
}
