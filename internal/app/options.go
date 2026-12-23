package app

import (
	"errors"
	"net/url"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/i18n"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"

	"github.com/gdamore/tcell/v2"
)

// savePanels translates UI labels into the stable names used by panels.ini.
// Both explicit Save setup and automatic saving use the same snapshot.
func (a *session) savePanels() error {
	var display [2]string
	if a.view.TreePanel != nil {
		display[a.view.TreeSide] = "tree"
	} else {
		display[1-a.active] = map[string]string{"Quick view": "quickview", "Info": "info"}[a.view.Preview]
	}
	active := a.active
	if a.view.PreviewFocus {
		active = 1 - active
	}
	return config.SavePanels(&a.panels, active, display)
}

// menuKey reuses panel actions, bypassing custom key bindings for menu choices.
func (a *session) menuKey(e *tcell.EventKey) bool {
	m := a.view.Bar
	choice := m.Key(e)
	if choice == "" {
		return false
	}
	a.view.Bar = nil
	if choice == "Cancel" {
		return false
	}
	p := &a.panels[0]
	if m.Column == 4 {
		p = &a.panels[1]
	}
	switch choice {
	case "FTP link...", "SFTP link...", "Shell link...":
		title, prefix, section := "SFTP to machine", "sftp://", config.SFTPLink
		if choice == "FTP link..." {
			title, prefix, section = "FTP to machine", "ftp://", config.FTPLink
		} else if choice == "Shell link..." {
			title, prefix, section = "Shell link to machine", "sh://", config.ShellLink
		}
		a.ask(title, "Enter machine name (F1 for details):", a.history.Last(section), func(address string) error {
			if !strings.Contains(address, "://") {
				address = prefix + address
			}
			err := p.Connect(address)
			if errors.Is(err, vfs.ErrFTPUser) || errors.Is(err, vfs.ErrFTPPassword) {
				return a.ftpLoginError(address, err)
			}
			return err
		})
	case "Panelize":
		if !p.Virtual() {
			p.RestoreResults()
		}
	case "Filter...":
		a.dialog = ui.FilterDialog(p)
	case "Rescan":
		a.report(p.Reload(false))
	case "Tree":
		a.view.TreeSide = m.Column / 4
		a.view.TreePanel = a.lastTree.Reopen()
		a.view.SetPreview("")
	case "Quick view", "Info":
		a.view.TreePanel = nil
		if p == &a.panels[a.active] {
			a.active = 1 - a.active
		}
		a.view.SetPreview(choice)
	case "File listing":
		if a.view.TreeSide == m.Column/4 {
			a.view.TreePanel = nil
		}
		a.view.SetPreview("")
		return false
	case "Link", "Symlink", "Relative symlink", "Chmod":
		a.fileDialog(choice)
	case "Select group", "Unselect group":
		a.dialog = ui.SelectGroup(choice == "Select group", &a.settings.SelectFlags)
	case "Invert selection":
		a.panels[a.active].Invert()
	case "Quick cd":
		a.view.Options = ui.Ask("Quick cd", "CD to:", "")
	case "Sort order...", "Listing format...":
		a.view.Setup = ui.PanelSetup(choice, p)
	case "Configuration...", "Panel options...", "Layout...", "Appearance...", "Confirmation...", "Display bits...", "Virtual FS...", "Learn keys...":
		a.settings.HideDotFiles = a.panels[0].HideDotFiles
		a.view.Setup = ui.NewSetup(choice, a.settings)
	case "Save setup":
		a.settings.HideDotFiles = a.panels[0].HideDotFiles

		if err := errors.Join(a.settings.Save(), a.savePanels()); err != nil {
			a.report(err)
		} else {
			a.view.Options = setupSaved()
		}
	default:
		key := map[string]tcell.Key{"View": tcell.KeyF3, "Edit": tcell.KeyF4, "Copy": tcell.KeyF5, "Rename/Move": tcell.KeyF6, "Mkdir": tcell.KeyF7, "Delete": tcell.KeyF8, "User menu": tcell.KeyF2, "Swap panels": tcell.KeyCtrlU, "Refresh": tcell.KeyCtrlR, "Exit": tcell.KeyF10}[choice]
		if key == 0 {
			a.command(choice)
			return false
		}
		return a.panelKey(tcell.NewEventKey(key, 0, 0))
	}
	return false
}

// optionKey applies accepted settings to this session. Save setup is the
// only command that writes the shared configuration file.
func (a *session) optionKey(e *tcell.EventKey) {
	p := a.view.Options
	action := p.Key(e)
	if action == "" {
		return
	}
	a.view.Options = nil
	if a.onInput != nil {
		if a.view.Setup != nil && a.view.Setup.External != nil {
			a.view.Setup = nil
		}
		apply := a.onInput
		a.onInput = nil
		// EditNew accepts an empty name for an untitled buffer.
		if action == "OK" && (p.Value() != "" || p.Title == "Edit file") {
			a.report(apply(p.Value()))
		}
		return
	}
	if a.onChoice != nil {
		apply := a.onChoice
		a.onChoice = nil
		if action != "Cancel" {
			a.report(apply(p.Focus))
		}
		return
	}
	if action != "OK" {
		return
	}
	switch p.Title {
	case "Skin path":
		a.previewSkin(p.Value())
	case "Quick cd":
		a.report(a.panels[a.active].Change(p.Value()))
	}
}

// setupKey applies the pending settings only when all resources are available.
func (a *session) setupKey(e *tcell.EventKey) {
	s := a.view.Setup
	if !s.Fits(a.view) {
		if e.Key() == tcell.KeyEsc || e.Key() == tcell.KeyF10 {
			a.view.Setup = nil
		}
		return
	}
	oldSkin := s.Values.Skin
	action := s.Key(e)
	if s.Values.Skin != oldSkin {
		name := s.Values.Skin
		s.Values.Skin = oldSkin
		a.previewSkin(name)
	}
	switch action {
	case "Panelize":
		a.view.Setup = nil
		a.report(a.panelize(s.External.Command()))
		return
	case "Add new":
		a.view.Options = ui.Ask("Add to external panelize", "Enter command label:", "")
		a.onInput = func(label string) error { s.External.Add(label); return nil }
		return
	case "Skin path":
		a.view.Options = ui.Ask("Skin path", "Skin name or path:", s.Values.Skin)
		return
	case "":
		return
	case "Cancel":
		a.view.Setup = nil
		return
	case "OK":
	default:
		a.view.Options = &ui.Prompt{Title: "Options", Message: action, Buttons: []string{"OK"}}
		return
	}
	a.view.Setup = nil
	if s.ApplyPanel() {
		return
	}
	s.ApplyInputs()
	c := s.Values
	if s.Preview != nil {
		a.view.Skin = *s.Preview
	}
	if c.Options != a.settings.Options || c.HideDotFiles != a.settings.HideDotFiles {
		for i := range a.panels {
			if err := a.panels[i].Configure(c.Options, c.HideDotFiles); err != nil {
				a.report(err)
				return
			}
		}
	}
	if s.WarnFastReload() {
		c.FastReloadShown = true
		a.view.Options = &ui.Prompt{Title: "Information", Buttons: []string{"OK"}, Message: "Using the fast reload option may not reflect the exact\ndirectory contents. In this case you'll need to do a\nmanual reload of the directory. See the man page for\nthe details."}
	}
	a.settings = c
	a.view.Layout = c.Layout
}

// previewSkin keeps the active skin unchanged until the parent form is accepted.
func (a *session) previewSkin(name string) {
	if name == "" || strings.ContainsAny(name, "\r\n") {
		a.view.Options = &ui.Prompt{Title: "Appearance", Message: "Invalid skin name", Buttons: []string{"OK"}}
		return
	}
	skin, err := a.settings.LoadSkin(name)
	if err != nil {
		a.view.Options = &ui.Prompt{Title: "Appearance", Message: err.Error(), Buttons: []string{"OK"}}
		return
	}
	a.view.Setup.Values.Skin = name
	a.view.Setup.Preview = &skin
}

// ftpLoginError displays the password failure before the directory error.
// A cancelled USER retry has no password failure to acknowledge.
func (a *session) ftpLoginError(address string, err error) error {
	address = "/" + strings.TrimPrefix(address, "/")
	reason := "No such file or directory (2)"
	a.view.ConnectionStatus = "ftpfs: CWD failed."
	if errors.Is(err, vfs.ErrFTPPassword) {
		u, _ := url.Parse(address[1:])
		v := a.view
		v.ConnectionStatus = "ftpfs: sending user password"
		p := &ui.Prompt{Title: "Error", Message: strings.Replace(i18n.Translate("ftpfs: Login incorrect for user %s "), "%s", u.User.Username(), 1), Buttons: []string{"OK"}}
		v.Options = p
		waitPrompt(v, p, func() { v.BeginFrame(); v.Draw(&a.panels, a.active, nil) })
		a.view.ConnectionStatus = strings.Replace(i18n.Translate("ftpfs: Disconnecting from %s"), "%s", u.Hostname(), 1)
		reason = "Input/output error (5)"
	}
	return errors.New("Cannot change directory to\n" + address + "\n" + reason)
}
