package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/ui"
)

// askFilter keeps shell input separate from sort options. A missing mark
// must never turn a block operation into a whole-document operation.
func (d *document) askFilter(sort bool) {
	if !sort {
		d.prompt = ui.Ask("Paste output of external command", "Enter shell command(s):", "")
		return
	}
	lo, hi := d.edit.Block()
	if lo == hi {
		d.prompt = &ui.Prompt{Title: "Error", Message: "You must first highlight a block of text", Buttons: []string{"OK"}}
		return
	}
	d.prompt = ui.Ask("Run sort", "Enter sort options (see sort(1) manpage) separated by whitespace:", "")
}

// filterText supplies the selection as data, never as part of the command.
// Only Alt+U interprets shell syntax. Discard partial output on failure.
func (a *session) filterText(sort bool, input string) {
	d := a.doc
	var cmd *exec.Cmd
	if sort {
		cmd = exec.Command("sort", strings.Fields(input)...)
		cmd.Stdin = strings.NewReader(d.edit.SelectionText())
	} else {
		if input == "" {
			return
		}
		cmd = exec.Command("/bin/sh", "-c", input)
	}
	cmd.Dir = a.panels[a.active].Path
	output, err := cmd.Output()
	if err != nil {
		d.prompt = &ui.Prompt{Title: "Error", Message: "Cannot execute external command", Buttons: []string{"OK"}}
		if sort && cmd.ProcessState == nil {
			d.prompt.Message = "Cannot execute sort command"
		} else if sort {
			// MC displays the Unix wait status returned by system(3).
			d.prompt.Message = fmt.Sprintf("Sort returned non-zero: %d ", cmd.ProcessState.Sys())
		}
		return
	}
	if err = d.edit.InsertOutput(string(output), sort); err != nil {
		d.error(err)
		return
	}
	d.start, d.end, d.hits = 0, 0, nil
}

// externalFormatter uses the first entry of MC's numbered editor menu.
// Only execute a private, user-installed menu from the port's data directory.
func (a *session) externalFormatter() error {
	clip, err := editor.ClipPath()
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(clip), "macros.d", "macro.0.sh")
	items, err := readEditorMenu(path)
	if err != nil {
		return err
	}
	if items[0].Addition != "" || items[0].Default != "" {
		return fmt.Errorf("external formatter requires an unconditional menu entry")
	}
	return a.runEditorScript(items[0].Script)
}

// runEditorScript exchanges a selected block with one shell command. Apply
// its output as a single undoable edit only after the command succeeds.
func (a *session) runEditorScript(source string) error {
	d := a.doc
	b := d.edit

	// A private directory lets the formatter replace the block by renaming
	// a new file over it, without sharing a name with another editor session.
	dir, err := os.MkdirTemp("", "mc-go-format-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	block := filepath.Join(dir, "mcedit.block")
	original := b.SelectionText()
	if original != "" {
		if err := os.WriteFile(block, []byte(original), 0600); err != nil {
			return err
		}
	}
	cwd := a.panels[a.active].Path
	// The first four arguments are reserved for editor macros. Parameter
	// answers follow them in the order in which the prompts appeared.
	args := []string{b.Path, cwd, a.panels[1-a.active].Path, block}
	script, err := a.expandMenu(source, b, &args, nil)
	if err == errMenuCancelled {
		return nil
	}
	if err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", script, "mc-go"}, args...)...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "MC_TMPDIR="+dir)
	if err = a.run(cmd); err != nil {
		return err
	}
	data, err := os.ReadFile(block)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) == 0 || string(data) == original {
		return nil
	}

	if err := b.ApplyFormatter(string(data)); err != nil {
		return err
	}
	d.start, d.end, d.hits = 0, 0, nil
	return nil
}
