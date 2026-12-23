package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"mc-go/internal/config"
	"mc-go/internal/i18n"
	"mc-go/internal/operations"
	"mc-go/internal/panel"
	"mc-go/internal/profile"
	"mc-go/internal/ui"
	"mc-go/internal/viewer"
)

// ask keeps the action with its prompt so cancelling cannot change the panel.
func (a *session) ask(title, label, value string, apply func(string) error) {
	a.view.Options = ui.Ask(title, label, value)
	a.onInput = apply
}

// choose associates each displayed row with the item at the same index.
func (a *session) choose(title string, names []string, apply func(int) error) {
	if len(names) == 0 {
		a.report(errors.New("No entries"))
		return
	}
	a.dialog = ui.ActionList(title, names)
	a.onChoice = apply
}

// command handles panel commands shared between menu items and shortcuts.
func (a *session) command(name string) {
	p, other := &a.panels[a.active], &a.panels[1-a.active]
	switch name {
	case "Screen list":
		a.listScreens()
		return
	case "External panelize":
		if !p.Virtual() {
			a.view.Setup = a.panelCommands.Open(a.settings.Panelize)
		}
		return
	case "Chmod", "Link", "Symlink", "Relative symlink":
		a.fileDialog(name)
		return
	case "Compare directories":
		methods := []string{"Quick", "Size only", "Thorough", "Cancel"}
		a.view.Options = &ui.Prompt{Title: name, Message: "Select compare method:", Buttons: methods, Hotkeys: "qstc"}
		a.onChoice = func(i int) error { return panel.Compare(p, other, methods[i]) }
		return
	case "Show directory sizes":
		a.report(p.Measure(a.settings.MarkMoves, a.view.Height(a.active)*p.Count()))
		return
	case "Quick view", "Info":
		if a.view.Preview == name {
			name = ""
		}
		a.view.SetPreview(name)
		return
	case "Directory hotlist":
		root, err := config.Hotlist()
		if err != nil {
			a.report(err)
			return
		}
		a.dialog = ui.Hotlist(root, p.Path, a.settings.ConfirmHotlist, a.settings.SafeDelete)
		return
	case "Command history":
		a.view.ShowCommandHistory()
		return
	case "Edit extension file", "Edit menu file", "Edit highlighting group file":
		file := "menu"
		system := ""
		if name == "Edit extension file" {
			file = "mc.ext.ini"
		} else if name == "Edit highlighting group file" {
			file = "filehighlight.ini"
			system = profile.SystemConfig + "/filehighlight.ini"
		}
		path, err := config.EditPath(file)
		// Edit the active user menu, never the installed system copy.
		if file == "menu" && filepath.Dir(a.settings.Menu) == filepath.Dir(path) {
			path = a.settings.Menu
		}
		if err == nil && system != "" {
			err = copyDefault(path, system)
		}
		if err == nil {
			err = a.documentFile(true, path)
		}
		a.report(err)
		return
	case "Background jobs":
		a.listJobs()
		return
	case "Active VFS list":
		var labels []string
		var sides []int
		for i, q := range a.panels {
			if q.Virtual() {
				labels = append(labels, q.Path)
				sides = append(sides, i)
			}
		}
		a.choose(name, labels, func(i int) error { a.active = sides[i]; return nil })
		return
	case "Viewed/edited files history":
		a.choose(name, a.files, func(i int) error { return a.documentFile(false, a.files[i]) })
		return
	}
	row := p.Current()
	var file string
	if row != nil && row.Name != ".." {
		file = row.Name
	}
	path := filepath.Join(p.Path, file)
	if name == "Edit symlink" && p.Archive == nil && file != "" {
		var from operations.Endpoint
		if p.Remote != nil {
			from.Client = p.Remote.Client
			path = filepath.Join(p.Member, file)
		}
		old, err := from.ReadLink(path)
		if err != nil {
			a.report(err)
			return
		}
		a.ask(name, fmt.Sprintf(i18n.Translate("Symlink '%s' points to:"), file), old, func(target string) error {
			if old != target {
				a.refresh(from.Retarget(path, old, target), false)
			}
			return nil
		})
		return
	}
	if name == "Edit file" {
		a.ask(name, "Enter file name:", "", func(value string) error {
			if value != "" {
				value = a.editorPath(value)
			}
			return a.documentFile(true, value)
		})
		return
	}
	if name == "View file..." && p.Archive == nil {
		a.ask("View file", "Filename:", file, func(value string) error {
			if value == "" {
				return nil
			}
			return a.documentFile(false, a.editorPath(value))
		})
		return
	}
	if p.Virtual() {
		a.report(errors.New("This command requires a local directory"))
		return
	}
	switch name {
	case "Chown", "Advanced chown", "Chattr":
		paths := p.Selected()
		if len(paths) == 0 {
			a.report(errors.New("Select a file first"))
			return
		}
		if name == "Chattr" {
			a.dialog = ui.NewChattr(paths)
			return
		}
		label := "Owner:group"
		if name == "Advanced chown" {
			label += "[:mode]"
		}
		a.ask(name, fmt.Sprintf("%s (%d selected):", label, len(paths)), "", func(value string) error {
			err := operations.SetOwner(paths, value, name == "Advanced chown")
			a.refresh(err, err == nil)
			return nil
		})
	case "Compare files":
		// The destination of F5 depends on argument order. Keep the physical
		// left panel first even when the right panel has keyboard focus.
		var paths [2]string
		for i := range a.panels {
			panel := &a.panels[i]
			entry := panel.Current()
			if panel.Virtual() || entry == nil || entry.Directory {
				a.report(errors.New("Select two local files"))
				return
			}
			paths[i] = filepath.Join(panel.Path, entry.Name)
		}
		a.report(a.compareFiles(paths[0], paths[1]))
	case "Find file":
		a.openFind()
	case "Directory tree":
		a.view.Tree = a.lastTree.Reopen()
	case "Filtered view":
		a.ask(name, "Command:", "", func(script string) error {
			cmd := exec.Command("sh", "-c", script, "sh", path)
			cmd.Dir = p.Path
			if file != "" && !row.Directory {
				info, err := os.Stat(path)
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() {
					return errors.New("Select a regular file")
				}
				f, err := os.Open(path)
				if err != nil {
					return err
				}
				defer f.Close()
				cmd.Stdin = f
			}
			data, err := cmd.Output()
			if err != nil {
				return err
			}
			a.doc = a.viewDocument(viewer.FromBytes(script, data))
			return nil
		})
	default:
		a.report(fmt.Errorf("%s is not available", name))
	}
}
