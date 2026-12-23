package app

import (
	"net/url"
	"os/user"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/mattn/go-runewidth"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"
)

// sshQuestion translates standard OpenSSH prompts to MC's input dialog.
// A host key must be explicitly accepted. Preserve the fingerprint and
// leave unfamiliar keyboard-interactive challenges visible to the user.
func sshQuestion(protocol, login, question, kind string) *ui.Prompt {
	question = strings.TrimSpace(question)
	if kind == "confirm" || strings.Contains(question, "(yes/no") {
		return &ui.Prompt{Title: "Warning", Message: question, Buttons: []string{"Yes", "No"}, Focus: 1}
	}
	if kind == "none" {
		return &ui.Prompt{Title: "SSH", Message: question, Buttons: []string{"OK"}}
	}
	title, label := protocol+": Authentication", question
	switch {
	case kind == "ftp":
		title = "FTP: Password required for " + login
	case strings.HasPrefix(question, "Enter passphrase for key "):
		title, label = protocol+": Enter passphrase for "+login, "Password:"
	case strings.HasSuffix(question, "'s password:"), strings.EqualFold(question, "Password:"):
		if name, _, ok := strings.Cut(question, "@"); ok {
			login = name
		}
		title, label = protocol+": Enter password for "+login, "Password:"
	}
	p := ui.Ask(title, label, "")
	p.Secret = true
	return p
}

// askSSH owns input only during the synchronous handshake. Avoid routing
// credentials through command history, shortcuts or the underlying panels.
func (a *session) askSSH(address, question, kind string) (string, bool) {
	if kind == "ftp-retry" {
		return "", a.ftpWait(question)
	}
	if !vfs.RemotePath(address) {
		address = "sftp://" + address
	}
	u, _ := url.Parse(strings.TrimPrefix(address, "/"))
	login := u.User.Username()
	if login == "" {
		if me, err := user.Current(); err == nil {
			login = me.Username
		}
	}
	protocol := "sftp"
	switch u.Scheme {
	case "sh":
		protocol = "shell"
	case "ftp":
		protocol = "ftpfs"
	}
	p := sshQuestion(protocol, login, question, kind)
	v := a.view
	v.Options, v.ConnectionStatus = p, protocol+": making connection to "+u.Hostname()
	return waitPrompt(v, p, func() {
		// A host fingerprint must remain readable even on a narrow screen.
		if len(p.Buttons) > 0 {
			width, _ := v.Size()
			p.Message = runewidth.Wrap(strings.TrimSpace(question), max(1, width-6))
		}
		v.BeginFrame()
		v.Draw(&a.panels, a.active, nil)
	})
}

// ftpWait gives the countdown one second of keyboard ownership. Keep
// background events flowing and consume Ctrl+G before returning to panels.
func (a *session) ftpWait(status string) bool {
	v := a.view
	v.ConnectionStatus = status
	v.BeginFrame()
	v.Draw(&a.panels, a.active, nil)
	done := false
	timer := time.AfterFunc(time.Second, func() { v.PostEventWait(tcell.NewEventInterrupt(func() { done = true })) })
	defer timer.Stop()
	for !done {
		switch e := v.PollEvent().(type) {
		case *tcell.EventKey:
			if e.Key() == tcell.KeyCtrlG {
				return false
			}
		case *tcell.EventInterrupt:
			e.Data().(func())()
		case *tcell.EventError, nil:
			return false
		}
	}
	return true
}
