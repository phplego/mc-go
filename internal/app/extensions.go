package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/editor"
	"mc-go/internal/operations"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"
)

// open dispatches Enter, F3 and F4 from the active listing.
func (a *session) open(action string) error {
	p := &a.panels[a.active]
	row := p.Current()
	if row == nil {
		return nil
	}
	if row.Directory {
		if action == "Open" || action == "View" || action == "ViewRaw" {
			// F3 on a directory would discard all marks. Ordinary Enter
			// follows the separate directory navigation policy.
			if action != "Open" && a.settings.ConfirmViewDir {
				if count, _ := p.Marks(); count > 0 {
					a.view.Options = &ui.Prompt{Title: "Confirmation", Message: "Files tagged, want to cd?", Buttons: []string{"Yes", "No"}}
					a.onChoice = func(i int) error {
						if i == 0 {
							return p.Change(row.Name)
						}
						return nil
					}
					return nil
				}
			}
			leaving := p.Archive != nil
			err := p.Change(row.Name)
			a.view.ConnectionStatus = ""
			if err == nil && p.Remote != nil {
				// Only SFTP refreshes the directory on return from an archive.
				switch {
				case strings.HasPrefix(p.Remote.Base, "/sftp://"):
					a.view.ConnectionStatus = "sftp: Listing done."
				case !leaving && strings.HasPrefix(p.Remote.Base, "/ftp://"):
					a.view.ConnectionStatus = "ftpfs: done."
				case !leaving:
					a.view.ConnectionStatus = "shell: done."
				}
			}
			return err
		}
		return nil
	}
	if action == "ViewRaw" && p.Archive == nil {
		return a.rawView(p.ChildPath(row.Name))
	}
	file := p.ChildPath(row.Name)
	if p.Archive != nil {
		file = p.Archive.Base() + filepath.Join(p.Member, row.Name)
	}
	var command string
	if p.Virtual() {
		if action != "ViewRaw" && (action != "View" || a.settings.Viewer) {
			command = a.settings.VirtualCommand(p, row.Name, action)
		}
	} else {
		command = a.settings.Command(file, action)
	}
	if helper, ok := strings.CutPrefix(command, "%cd %p/"); ok && strings.HasSuffix(helper, "://") && (p.Archive == nil || action == "Open") {
		helper = strings.TrimSuffix(helper, "://")
		var archive *vfs.Archive
		var err error
		if p.Remote != nil {
			// MC's FTP and shell drivers discard changes to local copies.
			// Refuse mutations there instead of acknowledging a lost save.
			var replace func(string, string, string) error
			if strings.HasPrefix(p.Remote.Base, "/sftp://") {
				replace = operations.Endpoint{Client: p.Remote.Client}.SaveArchive
			}
			var downloaded bool
			archive, downloaded, err = a.nested.OpenRemote(p.Remote, filepath.Join(p.Member, row.Name), helper, replace)
			// Only a fresh download replaces the FTP or shell status line.
			// SFTP refreshes the directory even when reusing an archive.
			if err == nil {
				switch {
				case replace != nil:
					a.view.ConnectionStatus = "Directory cache expired for " + strings.TrimPrefix(p.Member, "/")
				case downloaded && strings.HasPrefix(p.Remote.Base, "/ftp://"):
					a.view.ConnectionStatus = fmt.Sprintf("ftpfs: Getting file: %s 100%% (%d) bytes transferred", row.Name, row.Bytes)
				case downloaded:
					a.view.ConnectionStatus = "shell: done."
				}
			}
		} else {
			dir := p.Path
			if p.Archive != nil {
				dir = p.Member
			}
			archive, err = a.nested.Open(p.Archive, filepath.Join(dir, row.Name), helper)
		}
		if err != nil {
			return err
		}
		p.OpenArchive(archive)
		return nil
	}
	if p.Virtual() {
		if command != "" {
			f, err := a.readVirtual(file)
			if err != nil {
				return err
			}
			if f.data == nil {
				return os.ErrNotExist
			}
			return a.localCopy(row.Name, f, true, func(path string) error { return a.script(command, path) })
		}
		if action == "Open" {
			return nil
		}
		if p.Remote != nil {
			return a.documentFile(action == "Edit", file)
		}
	}
	if p.Archive != nil {
		if action == "Edit" {
			if a.settings.Editor {
				return a.documentFile(true, file)
			}
			f, err := a.readArchive(file)
			if err != nil {
				return err
			}
			return a.externalCopy(row.Name, f, true, 0)
		}
		// The internal viewer owns an unlinked descriptor. Display the
		// member's path, including directories inside the archive.
		if a.settings.Viewer || action == "ViewRaw" {
			view, err := p.OpenViewer(row.Name)
			if err != nil {
				return err
			}
			if action == "ViewRaw" {
				view.SetRaw(true)
				view.Hex, view.Format = false, false
			}
			a.doc = a.viewDocument(view)
			return nil
		}
		dir, err := os.MkdirTemp("", "mc-go-view-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		file = filepath.Join(dir, row.Name)
		if err = p.Archive.CopyOut(filepath.Join(p.Member, row.Name), file); err != nil {
			return err
		}
		return a.external(false, file, 0)
	}
	// External F3 bypasses extension handlers. Edit associations have
	// priority over the editor preference, including an external editor.
	if action == "View" && !a.settings.Viewer {
		return a.external(false, file, 0)
	}
	if command != "" {
		return a.script(command, file)
	}
	if action == "Open" {
		info, err := os.Stat(file)
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			run := func(i int) error {
				if i == 0 {
					cmd := exec.Command(file)
					cmd.Dir = p.Path
					a.refresh(a.runTerminal(cmd, file), false)
				}
				return nil
			}
			if a.settings.ConfirmExecute {
				a.view.Options = &ui.Prompt{Title: "Execute", Message: fmt.Sprintf("Execute %q?", row.Name), Buttons: []string{"Yes", "No"}}
				a.onChoice = run
				return nil
			}
			return run(0)
		}
		return nil
	}
	return a.documentFile(action == "Edit", file)
}

// script passes names as positional parameters. Only standalone macros are
// accepted, so no filename is ever inserted into shell source.
func (a *session) script(script, name string) error {
	p := &a.panels[a.active]
	// Capture the selection before %u consumes any marks in the command.
	var env []string
	if filepath.IsAbs(name) {
		selected, tagged := a.extensionSelection()
		env = append(os.Environ(), "MC_EXT_FILENAME="+name, "MC_EXT_BASENAME="+filepath.Base(name), "MC_EXT_CURRENTDIR="+p.Location(), "MC_EXT_SELECTED="+selected, "MC_EXT_ONLYTAGGED="+tagged)
	}
	args := []string{name}
	var mode viewMode
	expanded, err := a.expandMenu(script, nil, &args, &mode)
	if errors.Is(err, errMenuCancelled) {
		return nil
	}
	if err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", expanded, "mc-go"}, args...)...)
	cmd.Dir = p.Path
	if p.Virtual() {
		// Resolve relative outputs beside the private copy, never in the
		// local directory from which the panel entered the archive.
		cmd.Dir = filepath.Dir(name)
	}
	cmd.Env = env
	if mode.enabled {
		return a.viewScript(cmd, name, mode)
	}
	return a.run(cmd)
}

// extensionSelection matches MC's exported word lists. Tagged names
// have a trailing space. Only SELECTED falls back to the current entry.
func (a *session) extensionSelection() (string, string) {
	var list strings.Builder
	appendName := func(name string) {
		for _, r := range name {
			if strings.ContainsRune(" \t\n\\\"'$&;<>|()*?[]{}!#~"+"`", r) {
				list.WriteByte('\\')
			}
			list.WriteRune(r)
		}
	}
	p := &a.panels[a.active]
	for _, row := range p.Rows {
		if row.Marked {
			appendName(row.Name)
			list.WriteByte(' ')
		}
	}
	tagged := list.String()
	if tagged == "" && p.Current() != nil {
		appendName(p.Current().Name)
	}
	return list.String(), tagged
}

// panelMacro follows the active listing for lower-case macros and the
// opposite listing for upper-case ones. Extension handlers pass an absolute
// filename for %f, while %p always refers to the selected panel entry.
func (a *session) panelMacro(code byte, file string) ([]string, error) {
	side := a.active
	if code >= 'A' && code <= 'Z' {
		side = 1 - side
		code += 'a' - 'A'
		file = ""
	}
	p := &a.panels[side]
	name := ""
	if e := p.Current(); e != nil {
		name = e.Name
	}
	switch code {
	case 'f':
		if file != "" {
			return []string{file}, nil
		}
		fallthrough
	case 'p':
		return []string{name}, nil
	case 'b':
		return []string{strings.TrimSuffix(name, filepath.Ext(name))}, nil
	case 'x':
		return []string{strings.TrimPrefix(filepath.Ext(name), ".")}, nil
	case 'd':
		return []string{p.Location()}, nil
	case 'm':
		return []string{a.settings.Menu}, nil
	case 's', 't', 'u':
		// Preserve listing order. %s falls back to the cursor, %u consumes
		// marks so that a following %t sees the updated selection.
		var names []string
		for i, e := range p.Rows {
			if e.Marked {
				names = append(names, e.Name)
				if code == 'u' {
					p.Rows[i].Marked = false
				}
			}
		}
		if code == 's' && len(names) == 0 {
			names = append(names, name)
		}
		return names, nil
	}
	return nil, errors.New("unsupported menu macro")
}

// errMenuCancelled stops the entire script, including commands preceding
// the question. MC collects every answer before starting the shell.
var errMenuCancelled = errors.New("menu cancelled")

// menuParameter keeps the same prompt above either the panels or F11.
// File associations accept an empty answer. A blank F2 or F11 answer
// cancels the command, just like Esc.
func (a *session) menuParameter(label string, extension bool) (string, error) {
	v := a.view
	p := ui.Ask("Parameter", label, "")
	section := "inpmc.fm.menu.exec.parameter"
	if extension {
		section = "inpmc.ext.parameter"
	}
	v.BindPrompt(p, section)
	v.Options = p
	answer, ok := waitPrompt(v, p, func() {
		v.BeginFrame()
		if a.doc != nil {
			a.doc.prompt = p
			a.drawDocument()
			a.doc.prompt = nil
		} else {
			v.Draw(&a.panels, a.active, nil)
		}
	})
	if !ok || answer == "" && !extension {
		return "", errMenuCancelled
	}
	return answer, nil
}

// expandMenu passes all file names as shell arguments, including the
// editor's private block file. Keep filenames out of executable source.
func (a *session) expandMenu(script string, b *editor.Buffer, args *[]string, mode *viewMode) (string, error) {
	// Preserve shell syntax and whitespace around the macros. Reject a
	// macro inside quoted text rather than guessing how it is escaped.
	var expanded strings.Builder
	quote := rune(0)
	escaped := false
	for i := 0; i < len(script); i++ {
		ch := script[i]
		if escaped {
			escaped = false
		} else if ch == '\\' && quote != '\'' {
			escaped = true
		} else if ch == '\'' || ch == '"' || ch == '`' {
			if quote == 0 {
				quote = rune(ch)
			} else if quote == rune(ch) {
				quote = 0
			}
		} else if ch == '%' {
			// A literal percent needs no shell substitution, even in a
			// quoted date format such as "%%Y-%%m-%%d".
			if i+1 < len(script) && script[i+1] == '%' {
				expanded.WriteByte('%')
				i++
				continue
			}
			if quote != 0 || i+1 >= len(script) {
				return "", errors.New("unsupported quoted or incomplete macro")
			}
			i++
			// Directives may occur after assignments in a multi-line F2 script.
			// Parse them here so %%view stays literal and answers are never reparsed.
			if mode != nil && strings.HasPrefix(script[i:], "view") {
				mode.enabled = true
				i += 3
				if strings.HasPrefix(script[i+1:], "{") {
					flags, _, ok := strings.Cut(script[i+2:], "}")
					if !ok {
						return "", errors.New("missing } in %view")
					}
					for _, flag := range strings.Split(flags, ",") {
						switch strings.TrimSpace(flag) {
						case "hex":
							mode.hex = true
						case "ascii":
							mode.hex = false
						case "nroff":
							mode.format = true
						case "unform":
							mode.format = false
						}
					}
					i += len(flags) + 2
				}
				continue
			}
			// %0 enables word splitting, %1 keeps a single argument. Even
			// unquoted values are positional arguments, never shell source.
			unquoted := script[i] == '0'
			if unquoted || script[i] == '1' {
				i++
				if i == len(script) {
					return "", errors.New("incomplete menu macro")
				}
			}
			variable := strings.HasPrefix(script[i:], "var{")
			if b == nil || script[i] == '{' || variable {
				var names []string
				var err error
				if variable {
					spec, _, ok := strings.Cut(script[i+4:], "}")
					if !ok {
						return "", errors.New("missing } in %var")
					}
					i += len(spec) + 4
					key, fallback, _ := strings.Cut(spec, ":")
					value, found := os.LookupEnv(key)
					if !found {
						value = fallback
					}
					names = []string{value}
				} else if script[i] == '{' {
					label, _, ok := strings.Cut(script[i+1:], "}")
					if !ok {
						return "", errors.New("missing } in menu parameter")
					}
					i += len(label) + 1
					answer, e := a.menuParameter(label, b == nil && filepath.IsAbs((*args)[0]))
					if e != nil {
						return "", e
					}
					names = []string{answer}
				} else {
					names, err = a.panelMacro(script[i], (*args)[0])
				}
				if err != nil {
					return "", err
				}
				for j, name := range names {
					if j > 0 {
						expanded.WriteByte(' ')
					}
					*args = append(*args, name)
					arg := "${" + strconv.Itoa(len(*args)) + "}"
					if !unquoted {
						arg = `"` + arg + `"`
					}
					expanded.WriteString(arg)
				}
				continue
			}
			switch script[i] {
			case 'f', 'p':
				expanded.WriteString(`"$1"`)
			case 'd':
				expanded.WriteString(`"$2"`)
			case 'b':
				expanded.WriteString(`"$4"`)
			case 'i':
				// Templates insert spaces up to the visible cursor column.
				// Tabs and wide characters can occupy several cells.
				start, _ := b.Line()
				expanded.WriteString(strings.Repeat(" ", b.Columns(b.Text[start:b.Pos])+b.Extra))
			case 'D':
				expanded.WriteString(`"$3"`)
			default:
				return "", errors.New("unsupported menu macro")
			}
			continue
		}
		expanded.WriteByte(ch)
	}
	return expanded.String(), nil
}

// menu uses the same popup for panel commands (F2) and editor commands
// (F11). Match conditions before assigning shortcuts to visible entries.
func (a *session) menu() error {
	// Both F2 and F11 run shell commands in the active directory. MC
	// rejects a virtual working directory before reading either menu.
	if a.panels[a.active].Virtual() {
		return errors.New("Cannot execute commands on non-local filesystems")
	}
	menu := config.MenuContext{Current: &a.panels[a.active], Other: &a.panels[1-a.active], ShellPatterns: a.settings.ShellPatterns}
	var items []config.MenuItem
	var err error
	if a.doc == nil {
		items, err = config.ReadMenu(a.settings.Menu)
	} else {
		b := a.doc.edit
		menu.File, menu.Syntax = b.Path, "unknown"
		if b.Syntax != nil {
			menu.Syntax = b.Syntax.Name
		}
		items, err = editorMenu()
	}
	if err != nil {
		return err
	}
	items, focus := menu.VisibleMenu(items)
	if len(items) == 0 {
		return errors.New("no user menu entries match the current files")
	}
	a.items = items
	labels := make([]string, len(items))
	for i, item := range items {
		labels[i] = item.Label
	}
	a.dialog = ui.MenuWithFocus(labels, focus, items[0].Width)
	return nil
}

// submitLine keeps panel navigation available during a running job.
// A virtual panel must never execute a command in a stale local directory.
func (a *session) submitLine() bool {
	text := strings.TrimSpace(a.view.Prompt.Value())
	if a.shellPath != "" && !a.panels[a.active].Virtual() && text != "" && !isCD(text) {
		return a.toggleShell(true)
	}
	a.report(a.executeLine())
	return false
}

// isCD recognizes MC's built-in directory command.
func isCD(text string) bool {
	return text == "cd" || strings.HasPrefix(text, "cd ")
}

// executeLine handles cd in the panel because a child cannot change the
// parent's directory. Other input runs once in the panel's working directory.
func (a *session) executeLine() error {
	p := &a.panels[a.active]
	if p.Archive != nil {
		return errors.New("Commands require a local directory")
	}
	line := a.view.Prompt.Value()
	a.view.Prompt = ui.Field{}
	text := strings.TrimSpace(line)
	if text == "" {
		return nil
	}
	a.history.Add("cmdline", line)
	if isCD(text) {
		path := strings.TrimSpace(text[2:])
		if path == "" || path == "~" || strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			path = filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
		return p.Change(path)
	}
	if p.Remote != nil {
		return errors.New("Commands require a local directory")
	}
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir = p.Path
	a.refresh(a.runTerminal(cmd, line), false)
	return nil
}

// externalCopy gives the external program a private local file with the
// original extension. Keep edited bytes recoverable if the upload fails.
func (a *session) externalCopy(name string, f *remoteFile, edit bool, line int) error {
	return a.localCopy(name, f, edit, func(path string) error { return a.external(edit, path, line) })
}

// localCopy shares conflict detection between external editors and
// extension handlers. Only a successful command may publish changes.
func (a *session) localCopy(name string, f *remoteFile, edit bool, run func(string) error) error {
	dir, err := os.MkdirTemp("", "mc-go-edit-")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if err = os.WriteFile(path, f.data, 0600); err != nil {
		os.RemoveAll(dir)
		return err
	}
	runErr := run(path)
	// A viewer can rerun the command with F8, even after changing panels.
	if a.doc != nil && a.doc.filter != nil {
		a.doc.filterCopy = path
		return runErr
	}
	// Viewing never grants permission to upload changes to the original.
	if !edit {
		os.RemoveAll(dir)
		return runErr
	}
	data, err := os.ReadFile(path)
	if err == nil && string(data) != string(f.data) {
		err = runErr
		if err == nil {
			err = f.save(string(f.data), string(data), f.data == nil)
			// The panel keeps its displayed rows until Ctrl+R, but extraction
			// must verify the new size against the index rebuilt by SaveEdit.
			if err == nil && f.server.Archive != nil {
				a.panels[a.active].Archive = f.server.Archive
			}
		}
	}
	if err != nil {
		return fmt.Errorf("%w (working copy: %s)", err, path)
	}
	os.RemoveAll(dir)
	return runErr
}
