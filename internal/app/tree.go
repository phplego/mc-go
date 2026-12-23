package app

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"mc-go/internal/i18n"
	"mc-go/internal/operations"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// treeKey routes the same selection to a search field, the active listing
// or the opposite panel. Only a panel passes global shortcuts through.
func (a *session) treeKey(tree *ui.Tree, e *tcell.EventKey) bool {
	panel := tree == a.view.TreePanel
	path := tree.Path()
	// A terminal resize can hide the dialog while a key is already queued.
	if !a.view.FitsPanels() && e.Key() != tcell.KeyEsc && e.Key() != tcell.KeyF10 && e.Key() != tcell.KeyCtrlC {
		return true
	}
	action := tree.Key(e)
	// XTree follows the tree panel, never the modal directory picker.
	if panel && a.settings.XTree && tree.Path() != path {
		a.report(a.panels[1-a.active].Change(tree.Path()))
	}
	switch action {
	case "Pass":
		return !panel
	case "Choose", "Cancel":
		if panel {
			if action == "Cancel" {
				return false
			}
			a.report(a.panels[1-a.active].Change(path))
		} else {
			a.lastTree = tree
			a.view.Tree = nil
			p := &a.panels[a.active]
			if a.view.Find != nil {
				if action == "Cancel" {
					path = p.Path
				}
				a.view.Find.SetStart(path)
			} else if action == "Choose" {
				a.report(p.Change(path))
			}
		}
	case "Scan", "Child":
		entries, err := os.ReadDir(path)
		if err != nil {
			a.report(err)
			break
		}
		var names []string
		for _, entry := range entries {
			if entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		tree.Expand(names)
		if action == "Child" {
			tree.Child()
		}
	case "Copy", "Move":
		a.ask(action, fmt.Sprintf("%s %q directory to:", action, path), "", func(target string) error {
			if path == "/" {
				return fmt.Errorf("Cannot transfer the filesystem root")
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(a.panels[a.active].Path, target)
			}
			// Completion runs in the transfer worker. Only the terminal loop
			// may change the tree, and skipped moves must keep their source.
			screen := a.view.Screen
			a.launch(operations.Request{Action: action, Sources: []string{path}, Target: target, Preserve: true, Completed: func(source string) {
				if action == "Move" && source == path {
					screen.PostEventWait(tcell.NewEventInterrupt(func() { tree.Forget() }))
				}
			}})
			return nil
		})
	case "Delete":
		if path == "/" {
			break
		}
		a.view.Options = &ui.Prompt{Title: "Delete", Message: fmt.Sprintf(i18n.Translate("Delete %s?"), path), Buttons: []string{"Yes", "No"}}
		a.onChoice = func(i int) error {
			if i != 0 {
				return nil
			}
			// Rmdir only removes empty directories. Never turn this into recursive removal.
			if err := syscall.Rmdir(path); err != nil {
				return err
			}
			tree.Forget()
			a.refresh(nil, false)
			return nil
		}
	}
	return true
}
