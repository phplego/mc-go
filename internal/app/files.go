package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"mc-go/internal/operations"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"

	"github.com/gdamore/tcell/v2"
	"golang.org/x/sys/unix"
)

// finishDialog dispatches only explicitly accepted requests. The request
// owns its original selection even if a background job updated the listing.
func (a *session) finishDialog(d *ui.Dialog, e *tcell.EventKey) {
	p := &a.panels[a.active]
	a.view.CloseInput()
	a.dialog = nil
	a.view.ConnectionStatus = ""
	if attr := d.Attr; attr != nil {
		if len(attr.Apply) > 0 {
			err := operations.ApplyAttributes(attr.Apply, attr.Mask, attr.Values)
			if next := attr.Remaining(); err == nil && len(next) > 0 {
				// Set advances one file. Esc on the next file must leave
				// every unprocessed entry marked in the panel.
				for i := range p.Rows {
					if p.Rows[i].Marked {
						p.Rows[i].Marked = false
						break
					}
				}
				a.dialog = ui.NewChattr(next)
			} else {
				a.refresh(err, err == nil)
			}
		}
		return
	}
	if a.onChoice != nil {
		apply := a.onChoice
		a.onChoice = nil
		if e.Key() == tcell.KeyEnter {
			a.report(apply(d.Index()))
		}
		return
	}
	if a.items != nil {
		items := a.items
		a.items = nil
		if e.Key() == tcell.KeyEnter {
			script := items[d.Index()].Script
			if a.doc == nil {
				// The panel menu expands %f relative to the active directory.
				name := ""
				if row := p.Current(); row != nil {
					name = row.Name
				}
				a.refresh(a.script(script, name), false)
			} else if err := a.runEditorScript(script); err != nil {
				a.doc.error(err)
			}
		}
		return
	}
	if path := d.ChosenPath(e); path != "" {
		a.report(p.Change(path))
		return
	}
	if d.Request == nil {
		return
	}
	r := *d.Request
	r.Preallocate = a.settings.Preallocate
	other := &a.panels[1-a.active]
	if p.Archive != nil {
		// A job holds its original listing even if the user leaves the archive.
		archive := *p.Archive
		r.From.Archive = &archive
		for i, name := range r.Sources {
			r.Sources[i] = filepath.Join(p.Member, filepath.Base(name))
		}
	}
	if p.Remote != nil {
		r.From.Client = p.Remote.Client
	}
	if p.Virtual() {
		switch r.Action {
		case "Mkdir":
			if !filepath.IsAbs(r.Target) {
				r.Target = filepath.Join(p.Member, r.Target)
			}
			var err error
			if p.Archive != nil {
				err = p.Archive.Mkdir(r.Target)
			} else {
				err = p.Remote.Mkdir(r.Target)
			}
			a.refresh(err, false)
			if err == nil && filepath.Dir(r.Target) == filepath.Clean(p.Member) {
				p.SelectName(filepath.Base(r.Target))
			}
			return
		case "Delete":
			a.deleteVirtual(r.Sources, 0, "")
			return
		case "Chmod", "Link", "Symbolic link":
			// The dialog already captured the selected paths.
		case "Move", "Copy":
			// A bare move target renames in place. A copy defaults to the
			// opposite panel. Preserve the ExtFS separator outside Join.
			if !filepath.IsAbs(r.Target) && !vfs.RemotePath(r.Target) {
				dest := other
				if r.Action == "Move" {
					dest = p
				}
				if dest.Archive != nil {
					r.Target = dest.Archive.Base() + filepath.Join(dest.Member, r.Target)
				} else {
					r.Target = dest.ChildPath(r.Target)
				}
			}
		default:
			a.report(errors.New("This operation requires local files"))
			return
		}
	}
	// A VFS address belongs to one live connection. Do not reinterpret a
	// changed hostname as a local filename or silently connect elsewhere.
	transfer := r.Action == "Copy" || r.Action == "Move"
	link := r.Action == "Link" || r.Action == "Symbolic link"
	if vfs.ServerPath(r.Target) {
		address := "/" + strings.TrimPrefix(r.Target, "/")
		remote := other.Remote
		if p.Remote != nil && strings.HasPrefix(address, p.Remote.Base+"/") {
			remote = p.Remote
		}
		if (!transfer && !link) || remote == nil || !strings.HasPrefix(address, remote.Base+"/") {
			a.report(errors.New("Use a connected remote destination"))
			return
		}
		r.To.Client = remote.Client
		r.Target = strings.TrimPrefix(address, remote.Base)
		// Store only a server path in the link. Never strip another host's
		// address: that would silently point at a different object.
		if link && vfs.RemotePath(r.Sources[0]) {
			from := "/" + strings.TrimPrefix(r.Sources[0], "/")
			if !strings.HasPrefix(from, remote.Base+"/") {
				a.report(errors.New("Links require the same filesystem"))
				return
			}
			r.Sources[0] = strings.TrimPrefix(from, remote.Base)
		}
	} else if transfer && strings.Contains(r.Target, "://") {
		// Resolve only an open archive. A mistyped VFS address must never
		// become a local filename. Both ends share one index for renames.
		for _, archive := range []*vfs.Archive{r.From.Archive, other.Archive} {
			if archive == nil {
				continue
			}
			if member, ok := strings.CutPrefix(r.Target, archive.Base()); ok {
				r.Target = filepath.Clean(member)
				r.To.Archive = archive
				if archive != r.From.Archive {
					snapshot := *archive
					r.To.Archive = &snapshot
				}
				break
			}
		}
		if r.To.Archive == nil || !filepath.IsLocal(r.Target) {
			a.report(errors.New("Invalid archive destination"))
			return
		}
	} else if other.Remote != nil && r.Action == "Copy" {
		a.report(errors.New("Use the connected remote destination"))
		return
	}
	if transfer {
		if len(r.Sources) > 0 {
			a.launch(r)
		}
		return
	}
	if r.Action == "Chmod" && strings.HasPrefix(p.Path, "/ftp://") {
		a.ftpChmod(d, r)
		return
	}
	err := r.Run()
	a.refresh(err, true)
	if err == nil && r.Action == "Chmod" {
		a.dialog = d.NextChmod(r.From)
	}
	if err == nil && r.Action == "Mkdir" && filepath.Dir(r.Target) == p.Path {
		p.SelectName(filepath.Base(r.Target))
	}
}

// dirStamp follows MC's second-resolution directory timestamps. Changes
// inside an existing file need a manual refresh when fast reload is on.
type dirStamp struct {
	path              string
	modified, changed int64
}

// stamp excludes virtual and panelized listings. A failed stat always
// requires a full scan, as the directory itself may have gone away.
func (a *session) stamp(i int) dirStamp {
	p := &a.panels[i]
	var st unix.Stat_t
	if p.Virtual() || p.Panelized || unix.Stat(p.Path, &st) != nil {
		return dirStamp{}
	}
	return dirStamp{p.Path, st.Mtim.Sec, st.Ctim.Sec}
}

// saveDirs snapshots both sides before handing the terminal to a command.
func (a *session) saveDirs() {
	if a.settings.FastReload {
		for i := range a.panels {
			a.beforeCommand[i] = a.stamp(i)
		}
	}
}

// refresh reconciles both panels, including after a partial transfer.
func (a *session) refresh(err error, clear bool) {
	for i := range a.panels {
		before := a.beforeCommand[i]
		a.beforeCommand[i] = dirStamp{}
		if !clear && before.path != "" && before == a.stamp(i) {
			continue
		}
		err = errors.Join(err, a.panels[i].Reload(clear && i == a.active))
	}
	a.report(err)
}

// report keeps errors visible until acknowledged.
func (a *session) report(err error) {
	if err != nil {
		a.dialog = ui.Error(err.Error())
	}
}

// externalProgram uses upstream MC defaults when no program is configured.
func externalProgram(edit bool) string {
	if edit {
		if name := os.Getenv("EDITOR"); name != "" {
			return name
		}
		return "vi"
	}
	for _, key := range []string{"VIEWER", "PAGER"} {
		if name := os.Getenv(key); name != "" {
			return name
		}
	}
	return "view"
}

// MC keeps quotes and escapes in the argument itself. Only unquoted
// whitespace splits a program prefix. No shell expansion is performed.
var programWord = regexp.MustCompile(`(?:[^\s"'\\]|\\.|"(?:[^"\\]|\\.)*"|'[^']*')+`)

// external yields the terminal to the selected program. MC passes a
// filename to F3/F4, no argument for a new buffer and program-specific
// location arguments when opening a content search result.
func (a *session) external(edit bool, path string, line int) error {
	command := externalProgram(edit)
	words := programWord.FindAllString(command, -1)
	if len(words) == 0 {
		return errors.New("empty external command")
	}
	dir := a.panels[a.active].Path
	var args []string
	if path != "" {
		dir = filepath.Dir(path)
		args = []string{path}
		if line > 0 {
			// Split the template before substitution: even a filename with
			// quotes, spaces or shell operators stays a single argument.
			args = strings.Fields(a.settings.ExternalOptions(command))
			expand := strings.NewReplacer("%filename", path, "%lineno", strconv.Itoa(line))
			for i := range args {
				args[i] = expand.Replace(args[i])
			}
		}
	}
	cmd := exec.Command(words[0], append(words[1:], args...)...)
	cmd.Dir = dir
	return a.run(cmd)
}

// run returns directly to the panels after internal helpers and editors.
func (a *session) run(cmd *exec.Cmd) error { return a.runTerminal(cmd, "") }

// runTerminal pauses only after a user command. The terminal must remain
// suspended until the acknowledgement key has been consumed.
func (a *session) runTerminal(cmd *exec.Cmd, line string) error {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := a.view.Suspend(); err != nil {
		return err
	}
	a.saveDirs()
	if line != "" {
		width, _ := a.view.Size()
		prefix, _ := a.view.CommandPrefix(width)
		fmt.Fprintln(os.Stdout, prefix+line)
	}
	err := cmd.Run()
	if line != "" && cmd.ProcessState != nil {
		a.pauseAfterRun()
	}
	if resume := a.view.Resume(); resume != nil {
		return fmt.Errorf("resume terminal: %w", resume)
	}
	a.view.Sync()
	return err
}

// fileDialog resolves panel paths before handing keyboard control to the form.
func (a *session) fileDialog(action string) {
	p, other := &a.panels[a.active], &a.panels[1-a.active]
	if p.Archive != nil || (other.Archive != nil && action != "Chmod") {
		a.report(errors.New("This operation requires local files"))
		return
	}
	if action == "Chmod" {
		var from operations.Endpoint
		if p.Remote != nil {
			from.Client = p.Remote.Client
		}
		a.dialog = ui.Chmod(from, p.Selected())
		return
	}
	entry := p.Current()
	if entry == nil || entry.Name == ".." {
		a.report(errors.New("select a file first"))
		return
	}
	a.dialog = ui.Link(action, p, other, entry.Name)
}

// deleteVirtual consumes the original selection in order. A single Yes or
// No applies to the current directory only. All and None persist until the
// batch ends and affect only nonempty directories, not ordinary files.
func (a *session) deleteVirtual(names []string, start int, answer string) {
	p := &a.panels[a.active]
	var base string
	var remove func(string, bool) error
	if p.Archive != nil {
		base, remove = p.Archive.Base(), p.Archive.Delete
	} else {
		base, remove = p.Remote.Base, p.Remote.Delete
	}
	for i := start; i < len(names); i++ {
		name := names[i]
		if answer == "Abort" {
			break
		}
		if answer == "No" {
			answer = ""
			continue
		}
		err := remove(name, answer == "Yes" || answer == "All")
		if answer == "Yes" {
			answer = ""
		}
		if err == vfs.ErrNotEmpty {
			if answer == "None" {
				continue
			}
			prompt := ui.RecursiveDelete(base+name, i, len(names), a.settings.SafeDelete)
			a.view.Options = prompt
			a.onChoice = func(index int) error {
				a.deleteVirtual(names, i, prompt.Buttons[index])
				return nil
			}
			return
		}
		if err != nil {
			a.refresh(err, false)
			return
		}
	}
	a.refresh(nil, true)
}

// ftpChmod keeps retry scoped to the failed file. Set advances to a new
// dialog, while the bulk buttons apply the same mask to every selected file.
func (a *session) ftpChmod(d *ui.Dialog, r operations.Request) {
	next := d.NextFiles()
	bulk := len(r.Sources) > 1
	behind := d
	// Keep the panel unchanged behind bulk error prompts. On return,
	// clear the processed prefix of the selection in panel order.
	done := 0
	defer func() {
		rows := a.panels[a.active].Rows
		for i := range rows {
			if done == 0 {
				break
			}
			if rows[i].Marked {
				rows[i].Marked = false
				done--
			}
		}
	}()
	for _, name := range r.Sources {
		r.Sources = []string{name}
		for {
			err := r.Run()
			if err == nil || d.IgnoreChmod && errors.Is(err, os.ErrPermission) {
				break
			}
			if !errors.Is(err, os.ErrPermission) {
				a.report(err)
				return
			}
			prompt := &ui.Prompt{
				Behind: behind, Title: "Error", Buttons: []string{"OK"},
				Message: fmt.Sprintf("Cannot chmod %q\nOperation not permitted (1)", filepath.Base(name)),
			}
			if bulk || len(next) > 0 {
				prompt.Buttons = []string{"Ignore", "Ignore all", "Retry", "Cancel"}
				prompt.Hotkeys = "iarc"
			}
			v := a.view
			v.Options = prompt
			action, ok := waitPrompt(v, prompt, func() { v.BeginFrame(); v.Draw(&a.panels, a.active, nil) })
			// Closing the first query uncovers the panel. A retry no
			// longer has the original mode form behind it.
			behind = nil
			if !ok {
				// Bulk commands consume the current mark even on Cancel.
				// Cancelling a per-file Set leaves that file selected.
				if bulk {
					done++
				}
				return
			}
			if action == "Retry" {
				continue
			}
			d.IgnoreChmod = action == "Ignore all"
			break
		}
		done++
	}
	a.refresh(nil, false)
	if len(next) > 0 {
		a.dialog = d.NextChmod(r.From)
	}
}
