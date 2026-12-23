package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mc-go/internal/viewer"
)

// viewMode records the display options requested by a %view directive.
// These flags apply only to the new document, not the next ordinary F3.
type viewMode struct{ enabled, hex, format bool }

// viewScript keeps the expanded arguments and environment stable across F8.
// A menu command has no original file. Only a file association can switch
// between the command's output and the bytes on disk.
func (a *session) viewScript(command *exec.Cmd, name string, mode viewMode) error {
	association := filepath.IsAbs(name)
	if p := &a.panels[a.active]; p.Virtual() {
		name = strings.TrimPrefix(filepath.Join(p.Member, filepath.Base(name)), "/")
	}
	if !association {
		name = "User menu"
	}
	load := func() (*viewer.Viewer, error) {
		// The windowed viewer needs random reads. Unlink the scratch file before
		// running the command so closing the last handle releases all its space.
		f, err := os.CreateTemp("", "mc-go-view-*")
		if err != nil {
			return nil, err
		}
		if err = os.Remove(f.Name()); err != nil {
			f.Close()
			return nil, err
		}
		cmd := exec.Command(command.Path, command.Args[1:]...)
		cmd.Dir, cmd.Env, cmd.Stdout = command.Dir, command.Env, f
		if err = cmd.Run(); err != nil {
			f.Close()
			return nil, err
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, err
		}
		v, err := viewer.OpenSource(name, f, info.Size())
		if err == nil {
			v.CommandOutput = true
		}
		return v, err
	}
	v, err := load()
	if err != nil {
		return err
	}
	v.Hex, v.Format = mode.hex, mode.format
	a.doc = a.viewDocument(v)
	if association {
		a.doc.filter = load
	}
	return nil
}

// closeViewer releases the input of a virtual filter on both normal
// close and application shutdown, including suspended screens.
func (d *document) closeViewer() {
	d.read.Close()
	if d.filterCopy != "" {
		os.RemoveAll(filepath.Dir(d.filterCopy))
	}
}
