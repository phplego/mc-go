package app

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"

	"mc-go/internal/i18n"
	"mc-go/internal/shell"
	"mc-go/internal/ui"

	"github.com/creack/pty"
	"golang.org/x/term"
)

// closeShell is shared by normal exit, terminal loss and failed handshakes.
func (a *session) closeShell() {
	if a.subshell != nil {
		a.subshell.Close()
		a.subshell = nil
		a.view.ShellPrompt = nil
	}
}

// shellDir keeps remote and archive paths out of the local shell.
func (a *session) shellDir() string {
	p := &a.panels[a.active]
	if p.Virtual() {
		return ""
	}
	return p.Path
}

// startShell initializes the shell before the first panel draw. Ctrl+O can also
// start a fresh session after a failed handshake or a closed shell.
func (a *session) startShell() error {
	size, err := pty.GetsizeFull(os.Stdin)
	if err == nil {
		a.subshell, err = shell.Start(a.shellPath, a.shellDir(), size)
	}
	return err
}

// updateShellPrompt follows panel changes from the keyboard, mouse and
// dialogs in one place. A failed shell must not block subsequent redraws.
func (a *session) updateShellPrompt() {
	if a.subshell == nil {
		return
	}
	prompt, err := a.subshell.PanelPrompt(a.shellDir())
	if err != nil {
		a.closeShell()
		a.report(err)
		return
	}
	a.view.ShellPrompt = &prompt
}

// toggleShell gives the shell exclusive access to the terminal and restores
// tcell before showing errors. Remote and archive paths stay on the panel.
func (a *session) toggleShell(execute bool) bool {
	if a.shellPath == "" {
		a.report(a.showOutput())
		return false
	}
	p := &a.panels[a.active]
	dir := a.shellDir()
	if a.subshell == nil {
		if err := a.startShell(); err != nil {
			a.report(err)
			return false
		}
	}
	if execute {
		if busy, err := a.subshell.Busy(); err == nil && busy {
			a.report(shell.ErrBusy)
			return false
		}
	}
	if err := a.view.Suspend(); err != nil {
		a.report(err)
		return false
	}
	a.saveDirs()
	text, point := a.view.Prompt.Draft()
	line, err := a.subshell.Enter(dir, shell.Line{Text: text, Point: point}, execute)
	if err == nil && execute {
		// Detaching a running command with Ctrl+O must never pause.
		if busy, e := a.subshell.Busy(); e == nil && !busy {
			a.pauseAfterRun()
		}
	}
	resume := a.view.Resume()
	a.view.Sync()
	if err != nil {
		a.beforeCommand = [2]dirStamp{}
		a.closeShell()
		if errors.Is(err, io.EOF) && len(a.jobs) == 0 && a.doc == nil {
			if len(a.screens) > 1 {
				return a.confirmScreens()
			}
			return true
		}
		a.report(err)
		return false
	}
	if execute {
		a.history.Add("cmdline", text)
	}
	a.view.Prompt.SetDraft(line.Text, line.Point)
	if dir != "" && a.subshell.Dir != dir {
		err = p.Change(a.subshell.Dir)
	}
	a.refresh(errors.Join(err, resume), false)
	return false
}

// canQuitShell asks before hanging up a foreground job, even when the
// ordinary exit confirmation is disabled.
func (a *session) canQuitShell() bool {
	if a.subshell != nil {
		if busy, _ := a.subshell.Busy(); busy {
			a.view.Options = &ui.Prompt{Title: "Warning", Message: "The shell is still active. Quit anyway?", Buttons: []string{"Yes", "No"}}
			return false
		}
	}
	return true
}

// waitTerminalKey consumes the acknowledgement before tcell regains stdin.
// Raw mode makes a single key sufficient even on a canonical terminal.
func waitTerminalKey() error {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state)
	var buf [64]byte
	_, err = os.Stdin.Read(buf[:])
	return err
}

// pauseAfterRun leaves the last command visible on terminals where MC
// cannot restore the user's underlying shell screen.
func (a *session) pauseAfterRun() {
	mode := a.settings.PauseAfterRun
	if mode == 0 || mode == 1 && (os.Getenv("TERM") != "dumb" && os.Getenv("TERM") != "") {
		return
	}
	os.Stdout.WriteString(i18n.Translate("Press any key to continue..."))
	waitTerminalKey()
	os.Stdout.WriteString("\r\n")
}

// showOutput implements Ctrl+O without a persistent subshell. A shell
// launched here owns its own working directory and exits back to the panels.
func (a *session) showOutput() error {
	if err := a.view.Suspend(); err != nil {
		return err
	}
	var err error
	if a.settings.OutputStartsShell {
		name := os.Getenv("SHELL")
		if strings.TrimSpace(name) == "" {
			name = "/bin/sh"
		}
		cmd := exec.Command(name)
		cmd.Dir = a.shellDir()
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		os.Stderr.WriteString("Type 'exit' to return to the Midnight Commander\n\n")
		err = cmd.Run()
	} else {
		err = waitTerminalKey()
	}
	if resume := a.view.Resume(); resume != nil {
		return resume
	}
	a.view.Sync()
	return err
}
