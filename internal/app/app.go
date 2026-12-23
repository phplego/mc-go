// Package app translates terminal events into panel and dialog actions.
package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/panel"
	"mc-go/internal/search"
	"mc-go/internal/shell"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"

	"github.com/gdamore/tcell/v2"
)

// A session owns both panels and at most one modal dialog.
type session struct {
	nested        vfs.Nested
	subshell      *shell.Shell
	shellPath     string
	click         mouseClick
	pressedKey    tcell.Key
	macros        map[string][]macroKey
	history       *config.InputHistory
	lastFind      *search.FileQuery
	walk          *fileWalk
	panelCommands ui.PanelCommands
	beforeCommand [2]dirStamp
	files         []string
	onInput       func(string) error
	onChoice      func(int) error

	screens        []screen
	currentScreen  int
	closingScreens bool
	returnToDiff   *document // The editor window stack contains only editable buffers.

	lastTree  *ui.Tree
	menus     ui.MenuBar
	ctrlX     bool
	doc       *document
	view      ui.View
	settings  config.Settings
	items     []config.MenuItem
	panels    [2]panel.Panel
	active    int
	dialog    *ui.Dialog
	jobs      []*job
	front     *job
	completed error
	pending   bool
}

// Startup holds command-line overrides shared by all launch modes.
type Startup struct {
	Skin, PrintWD, Colors, FTPLog                string
	StickChars, Slow, OldMouse, Xterm, ResetSoft bool
	NoShell, NoHints, NoMouse                    bool
	NoColor, ForceColor                          bool
	Keys                                         config.Keymap
}

// settings applies transient overrides after reading the shared MC profile.
// Both entry points use this path, including previews in Appearance.
func (opts Startup) settings() (config.Settings, error) {
	c, err := config.LoadWithKeymap(opts.Keys)
	if opts.Skin != "" {
		c.Skin = opts.Skin
	}
	c.Hints = c.Hints && !opts.NoHints
	c.StickChars, c.Slow = opts.StickChars, opts.Slow
	// Slow terminals omit the detailed file operation progress display.
	if opts.Slow {
		c.Verbose = false
	}
	c.Monochrome = opts.NoColor && !opts.ForceColor
	c.Colors += ":" + opts.Colors
	return c, err
}

// Run opens the initial panels before taking control of the terminal.
func Run(paths []string, opts Startup) (result error) {
	if len(paths) > 2 {
		return fmt.Errorf("usage: %s [-S skin] [-no-hints] [left [right]]", filepath.Base(os.Args[0]))
	}
	a := session{screens: []screen{{}}}
	if !opts.NoShell {
		path := os.Getenv("SHELL")
		switch filepath.Base(path) {
		case "bash", "zsh", "fish":
			a.shellPath = path
		}
	}
	// Open once per invocation. Relative log paths belong to the startup
	// directory and all FTP connections share the same file until shutdown.
	var log *os.File
	if opts.FTPLog != "" {
		var err error
		log, err = os.OpenFile(opts.FTPLog, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}
		defer log.Close()
	}
	defer a.closeShell()
	defer func() { result = errors.Join(result, a.nested.Close()) }()
	defer func() {
		for i, s := range a.screens {
			if i != a.currentScreen && s.doc != nil && s.doc.read != nil {
				s.doc.closeViewer()
			}
			if s.remote != nil {
				defer s.remote.Close()
			}
		}
		if a.doc != nil && a.doc.read != nil {
			a.doc.closeViewer()
		}
		for i := range a.panels {
			a.panels[i].CloseRemote()
		}
	}()
	settings, err := opts.settings()
	if err != nil {
		return err
	}
	settings.FTP.Log = log
	a.settings = settings
	a.history, err = config.OpenHistory(settings.HistoryLimit)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, a.history.Save()) }()
	theme, err := settings.LoadSkin(settings.Skin)
	if err != nil {
		return err
	}
	saved, err := config.LoadPanels()
	if err != nil {
		return err
	}
	a.active, paths = saved.Paths(paths)
	for i, path := range paths {
		// Resolve the local return point before connecting. Cleaning the
		// address as a local path would collapse the double slash in ://.
		local := path
		if strings.Contains(path, "://") {
			local = "."
		}
		abs, err := filepath.Abs(local)
		if err != nil {
			return err
		}
		a.panels[i], err = panel.ReadFiltered(abs, settings.HideDotFiles, settings.Options, saved.Filter(i))
		if err != nil {
			return err
		}
		saved.Restore(i, &a.panels[i])
		if strings.Contains(path, "://") && !vfs.RemotePath(path) {
			a.panels[i].OpenArchivePath(path, &a.nested)
		}
	}
	s, err := opts.newTermScreen(&a.settings)
	if err != nil {
		return err
	}
	defer s.Fini()
	defer a.unlockEditors()
	// A terminal disconnect can bypass the search dialog's close action.
	defer func() {
		if a.walk != nil {
			a.walk.cancel()
		}
	}()
	a.settings.MarkClean()
	a.view = ui.View{Dates: settings.Dates, Inputs: &ui.Inputs{InputHistory: a.history}, Screen: s, Skin: theme, Layout: a.settings.Layout}
	defer a.view.SetPreview("")
	// Directory arguments follow the saved active side. A preview always
	// reads the opposite listing, while a tree can own keyboard focus.
	for side, mode := range saved.Display {
		switch mode {
		case "tree":
			a.view.TreeSide, a.view.TreePanel = side, ui.RestoredTree(&a.panels[1-side], side)
		case "quickview", "info":
			a.view.SetPreview(map[string]string{"quickview": "Quick view", "info": "Info"}[mode])
			a.view.PreviewFocus = side == a.active
			a.view.PreviewKeys = mode == "quickview" && (side == 0 || a.view.PreviewFocus)
			a.active = 1 - side
		}
	}
	// Direct SFTP paths can request a password before the first panel redraw.
	// Both local return points and the terminal must be ready by then.
	for i := range a.panels {
		a.panels[i].AskPass = a.askSSH
		if vfs.RemotePath(paths[i]) {
			if err := a.panels[i].Connect(paths[i]); err != nil {
				return err
			}
		}
	}
	if a.shellPath != "" && a.view.CommandPrompt {
		a.report(a.startShell())
	}
	if settings.AutoMenu {
		a.report(a.menu())
	}
	var lastTitle string
	var prefix rune
	for {
		// Defer a background refresh while a modal form owns the selection.
		a.view.BeginFrame()
		a.showQuestion()
		if a.pending && a.view.Work == nil && a.dialog == nil && a.doc == nil && a.view.Bar == nil && a.view.Options == nil && a.view.Setup == nil && a.view.Find == nil && a.view.Tree == nil {
			a.refresh(a.completed, false)
			a.pending = false
			a.completed = nil
		}
		for i := range a.panels {
			p := &a.panels[i]
			height := a.view.Height(i) * p.Count()
			// End and screen-relative commands may select a visible blank
			// row on a short panel. Keep it until navigation or a resize.
			if p.Index < len(p.Rows) || p.Index >= height {
				p.Fit(height)
			}
		}
		title := ""
		if a.settings.XTermTitle {
			title = a.panels[a.active].Title
		}
		if title != lastTitle {
			s.SetTitle(title)
			lastTitle = title
		}
		if a.doc != nil {
			a.drawDocument()
		} else {
			a.updateShellPrompt()
			a.view.HasCommands = len(a.history.Values("cmdline")) > 0
			a.view.Draw(&a.panels, a.active, a.dialog)
		}
		switch e := s.PollEvent().(type) {
		case *tcell.EventKey:
			a.click = mouseClick{}
			fromPad := prefix == 'O'
			if prefix != 0 {
				e = keypad(prefix, e)
				prefix = 0
				if e == nil {
					continue
				}
			} else if e.Key() == tcell.KeyRune && e.Modifiers() == tcell.ModAlt && (e.Rune() == 'O' || e.Rune() == '[') {
				prefix = e.Rune()
				continue
			}
			if a.dispatchKey(e, fromPad) {
				return a.finish(opts.PrintWD)
			}
		case *tcell.EventMouse:
			if a.pointer(e) {
				return a.finish(opts.PrintWD)
			}
		case *tcell.EventInterrupt:
			e.Data().(func())()
		case *tcell.EventError:
			return e
		case nil:
			return a.finish(opts.PrintWD)
		}
	}
}

// finish applies the same exit policy to keyboard, mouse and terminal closure.
// A settings write failure must not prevent the shell from receiving -P.
func (a *session) finish(output string) error {
	var err error
	if a.settings.AutoSave {
		a.settings.HideDotFiles = a.panels[0].HideDotFiles
		err = a.settings.Save()
	}
	if a.settings.AutoSavePanels {
		err = errors.Join(err, a.savePanels())
	}
	if output != "" {
		err = errors.Join(err, a.writeWorkingDirectory(output))
	}
	return err
}

// key gives dialogs and prefix search first refusal. Only explicit quit
// keys leave the main loop once background operations have finished.
func (a *session) key(e *tcell.EventKey) bool {
	return a.dispatchKey(e, false)
}

// dispatchKey keeps keypad origin separate from modifiers. Only the panel
// selection shortcuts distinguish keypad operators from ordinary text.
func (a *session) dispatchKey(e *tcell.EventKey, fromPad bool) bool {
	if len(a.settings.Keys) > 0 {
		if section := a.keySection(); section != "" {
			e = a.settings.WidgetKey(section, e)
			if e == nil {
				return false
			}
		}
	}
	if a.view.Help != nil {
		if a.view.Help.Key(e) {
			a.view.Help = nil
			// Closing help repaints the viewer and its bottom key bar together.
			if a.doc != nil && a.doc.read != nil {
				a.doc.first = true
			}
		}
		return false
	}
	if list := a.view.Screens; list != nil && e.Key() != tcell.KeyF1 {
		if i, done := list.WindowKey(e); done {
			a.view.Screens = nil
			if a.doc != nil {
				a.doc.first = true
			}
			if i >= 0 {
				a.switchScreen(i)
			}
		}
		return false
	}
	if popup := a.view.Recall; popup != nil {
		if popup.Accept(e) {
			a.view.Recall = nil
		}
		return false
	}
	if a.doc != nil && a.doc.form != nil && a.doc.form.WholeWordsKey(e) {
		return false
	}
	if a.view.HistoryKey(e) || (a.view.InputFocused() && a.inputClipboard(e, false)) {
		return false
	}
	if e.Key() == tcell.KeyF1 && (a.doc == nil || !a.doc.literal) {
		topic := a.view.HelpTopic(a.dialog)
		if a.doc != nil && a.view.Screens == nil {
			a.doc.first = false
			topic = "Internal File Viewer"
			if a.doc.diff != nil {
				topic = "Diff Viewer"
			}
			if a.doc.edit != nil {
				topic = "Internal File Editor"
			}
		}
		a.view.Help = ui.OpenHelp(topic)
		return false
	}
	if a.view.Work != nil {
		a.workKey(e)
		return false
	}
	if a.ctrlX {
		a.ctrlX = false
		if e.Key() == tcell.KeyCtrlS {
			a.command("Edit symlink")
			return false
		}
		if e.Key() == tcell.KeyCtrlD {
			a.command("Compare files")
			return false
		}
		if e.Key() == tcell.KeyRune {
			if action := map[rune]string{'!': "External panelize", 's': "Symlink", 'v': "Relative symlink", 'l': "Link", 'c': "Chmod", 'd': "Compare directories", 'q': "Quick view", 'i': "Info", 'j': "Background jobs", 'o': "Chown", 'e': "Chattr", 'a': "Active VFS list"}[e.Rune()]; action != "" {
				// The Darwin menu has no Linux file attribute editor.
				if action != "Chattr" || runtime.GOOS == "linux" {
					a.command(action)
				} else if a.view.CommandPrompt {
					// Without a binding MC types the second key at the prompt.
					a.view.Prompt.Edit(e)
				}
			}
		}
		return false
	}
	// F11 shares the file manager's user menu and its input handling.
	if a.doc != nil && a.items == nil {
		a.documentKey(e)
		if a.closingScreens {
			if a.doc == nil {
				return a.closeScreens()
			}
			// A cancelled save or an error returns control to the document.
			if a.doc.prompt == nil && a.doc.setup == nil {
				a.closingScreens = false
			}
		}
		return false
	}
	if a.view.Options != nil {
		if !a.view.FitsPanels() && e.Key() != tcell.KeyEsc && e.Key() != tcell.KeyF10 && e.Key() != tcell.KeyCtrlC {
			return false
		}
		p := a.view.Options
		if p.Title == "Quit" || p.Title == "Warning" || p.Title == "The Midnight Commander" {
			action := p.Key(e)
			if action != "" {
				a.view.Options = nil
			}
			return action == "Yes" && (p.Title == "Warning" || a.canQuitShell()) && a.closeScreens()
		}
		a.optionKey(e)
		return false
	}
	if a.view.Tree != nil && a.dialog == nil {
		a.treeKey(a.view.Tree, e)
		return false
	}
	if a.view.Find != nil && a.dialog == nil {
		a.findKey(e)
		return false
	}
	if a.view.Setup != nil {
		a.setupKey(e)
		return false
	}
	if a.view.Bar != nil {
		return a.menuKey(e)
	}
	if a.dialog != nil {
		// A resize can hide a confirmation while it still has focus.
		if !a.view.FitsDialog(a.dialog) && e.Key() != tcell.KeyEsc && e.Key() != tcell.KeyF10 && e.Key() != tcell.KeyCtrlC {
			return false
		}
		if a.items != nil {
			e = a.dialog.MenuKey(e)
			if e == nil {
				return false
			}
		}
		if a.dialog.Key(e, &a.panels[a.active]) {
			a.finishDialog(a.dialog, e)
		}
		return false
	}
	if e.Key() == tcell.KeyCtrlO {
		return a.toggleShell(false)
	}
	if a.view.TreePanel != nil && a.active == a.view.TreeSide && a.treeKey(a.view.TreePanel, e) {
		return false
	}
	p := &a.panels[a.active]
	if p.Searching {
		switch e.Key() {
		case tcell.KeyRune:
			p.Find(p.Search+string(e.Rune()), false)
			return false
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			r := []rune(p.Search)
			if len(r) > 0 {
				p.Search = string(r[:len(r)-1])
			}
			return false
		case tcell.KeyCtrlS:
			p.Find(p.Search, true)
			return false
		}
		p.Searching = false
		p.Search = ""
	}
	if a.view.CommandHistoryKey(e) || (a.view.CommandPrompt && a.inputClipboard(e, true)) {
		return false
	}
	if !a.view.CommandPrompt || a.view.Prompt.Empty() {
		e = a.settings.Map(e)
	}
	typing := a.view.CommandPrompt && !a.view.Prompt.Empty()
	if e.Key() == tcell.KeyRune && strings.ContainsRune("+-*\\", e.Rune()) {
		// Alt shortcuts always select. In alternate mode the keypad selects
		// while the main keyboard types even at the start of a command.
		selectGroup := !typing || !a.settings.OnlyLeadingPlusMinus
		if a.settings.AlternatePlusMinus {
			selectGroup = fromPad
		}
		if selectGroup || e.Modifiers()&tcell.ModAlt != 0 {
			return a.panelKey(e)
		}
		if a.view.CommandPrompt {
			a.view.Prompt.Edit(e)
		}
		return false
	}
	if typing {
		switch e.Key() {
		case tcell.KeyTab:
			if e.Modifiers()&tcell.ModAlt != 0 && !a.panels[a.active].Virtual() {
				// MC inserts the common prefix even when opening the chooser.
				if !a.view.Prompt.Complete(a.panels[a.active].Path) || a.settings.ShowCompletions {
					if choices := a.view.Prompt.CompletionChoices(); len(choices) > 1 {
						selected := choices
						a.dialog = ui.CompletionList(selected)
						a.onChoice = func(index int) error {
							if index < 0 || index >= len(selected) {
								return nil
							}
							a.view.Prompt.ApplyCompletion(selected[index])
							return nil
						}
					}
				}
				return false
			}
		case tcell.KeyEnter:
			return a.submitLine()
		case tcell.KeyCtrlU:
			a.view.Prompt = ui.Field{}
			return false
		case tcell.KeyRune, tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyDelete, tcell.KeyLeft, tcell.KeyRight, tcell.KeyHome, tcell.KeyEnd:
			a.view.Prompt.Edit(e)
			return false
		}
	}
	if !a.screenKey(e) {
		return a.panelKey(e)
	}
	return false
}

// panelKey executes a resolved panel action from the keyboard or menu.
func (a *session) panelKey(e *tcell.EventKey) bool {
	p := &a.panels[a.active]
	if a.view.PreviewFocus && a.view.Preview == "Quick view" {
		switch e.Key() {
		case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn:
			delta := 1
			if e.Key() == tcell.KeyUp || e.Key() == tcell.KeyPgUp {
				delta = -1
			}
			a.view.ScrollPreview(delta, e.Key() == tcell.KeyPgUp || e.Key() == tcell.KeyPgDn)
			return false
		}
	}
	rows := a.view.Height(a.active)
	h := rows * p.Count()
	var err error
	switch e.Key() {
	case tcell.KeyCtrlBackslash:
		a.command("Directory hotlist")
	case tcell.KeyCtrlSpace:
		a.command("Show directory sizes")
	case tcell.KeyCtrlX:
		a.ctrlX = true
	case tcell.KeyF9:
		a.view.ConnectionStatus = ""
		a.menus.Horizontal = a.view.Horizontal
		a.menus.Column = 4 * a.active
		a.menus.Open = a.settings.DropMenus
		a.view.Bar = &a.menus
	case tcell.KeyF10, tcell.KeyCtrlC:
		if len(a.jobs) > 0 {
			a.dialog = ui.Error("Background operations are still running.")
			return false
		}
		if len(a.screens) > 1 {
			return a.confirmScreens()
		}
		if a.settings.ConfirmExit {
			a.view.Options = &ui.Prompt{Title: "The Midnight Commander", Message: "Do you really want to quit the Midnight Commander?", Buttons: []string{"Yes", "No"}}
			return false
		}
		return a.canQuitShell()
	case tcell.KeyLeft:
		if p.Count() > 1 {
			p.Move(-rows, h)
		} else if a.settings.Navigate {
			err = p.Change("..")
		}
	case tcell.KeyRight:
		if p.Count() > 1 {
			p.Move(rows, h)
		} else if entry := p.Current(); a.settings.Navigate && entry != nil && entry.Directory {
			err = p.Change(entry.Name)
		}
	case tcell.KeyCtrlR:
		a.view.ConnectionStatus = ""
		a.beforeCommand = [2]dirStamp{}
		a.refresh(nil, false)
	case tcell.KeyF2:
		err = a.menu()
	case tcell.KeyF3, tcell.KeyF13:
		a.view.ConnectionStatus = ""
		action := "View"
		if e.Key() == tcell.KeyF13 || e.Modifiers()&tcell.ModShift != 0 {
			action = "ViewRaw"
		}
		// Directory navigation already loads the destination. A second
		// refresh would invalidate the remote listing we just fetched.
		if row := p.Current(); p.Archive != nil || row != nil && row.Directory {
			err = a.open(action)
		} else {
			a.refresh(a.open(action), false)
		}
	case tcell.KeyF4, tcell.KeyF14:
		// Only EditNew asks for a name. Plain F4 always edits the selection.
		if e.Key() == tcell.KeyF14 || e.Modifiers()&tcell.ModShift != 0 {
			if a.settings.AskFilename {
				a.command("Edit file")
			} else {
				a.report(a.documentFile(true, ""))
			}
			return false
		}
		// ExtFS retains its listing after an association changes a member.
		// Ctrl+R reloads the metadata. Opening F4 alone does not invalidate it.
		if p.Archive != nil {
			err = a.open("Edit")
		} else {
			a.refresh(a.open("Edit"), false)
		}
	case tcell.KeyTab:
		a.view.ConnectionStatus = ""
		switch a.view.Preview {
		case "Info":
			a.view.PreviewFocus = false
		case "Quick view":
			a.view.TogglePreviewFocus()
		default:
			a.active = 1 - a.active
		}
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyCtrlP, tcell.KeyCtrlN:
		if e.Modifiers()&tcell.ModShift != 0 {
			p.Mark()
		}
		delta := 1
		if e.Key() == tcell.KeyUp || e.Key() == tcell.KeyCtrlP {
			delta = -1
		}
		p.Move(delta, h)
	case tcell.KeyPgUp:
		p.Page(-1, h)
	case tcell.KeyPgDn:
		p.Page(1, h)
	case tcell.KeyHome, tcell.KeyEnd:
		p.Boundary(e.Key() == tcell.KeyEnd, h, a.settings.TorbenFJ)
	case tcell.KeyInsert, tcell.KeyCtrlT:
		p.Mark()
		if a.settings.MarkMoves {
			p.Move(1, h)
		}
	case tcell.KeyCtrlS:
		p.Find("", false)
	case tcell.KeyEnter:
		err = a.open("Open")
	case tcell.KeyCtrlU:
		a.panels[0], a.panels[1] = a.panels[1], a.panels[0]
		if !a.settings.SimpleSwap {
			// A directory swap leaves presentation settings on the physical side.
			left, right := &a.panels[0], &a.panels[1]
			left.Listing, right.Listing = right.Listing, left.Listing
			if left.Sorting != right.Sorting {
				order := left.Sorting
				left.ApplySort(right.Sorting)
				right.ApplySort(order)
			}
			a.active = 1 - a.active
		}
	case tcell.KeyRune:
		switch e.Rune() {
		case '+', '-', '\\':
			a.dialog = ui.SelectGroup(e.Rune() == '+', &a.settings.SelectFlags)
		case '*':
			p.Invert()
		default:
			if e.Modifiers()&tcell.ModAlt == 0 {
				if a.view.CommandPrompt {
					a.view.Prompt.Edit(e)
				}
				break
			}
			switch e.Rune() {
			// Move within the visible page without scrolling. MC uses the
			// panel capacity for the midpoint even on a partially filled page.
			case 'g':
				p.Index = p.Top
			case 'r':
				p.Index = p.Top + h/2
			case 'j':
				p.Index = p.Top + h - 1
			case '?':
				a.command("Find file")
			case '!':
				a.command("Filtered view")
			case 'E':
				a.command("Viewed/edited files history")
			case 'c':
				a.view.Options = ui.Ask("Quick cd", "CD to:", "")
			case '.':
				err = errors.Join(a.panels[0].ToggleHidden(), a.panels[1].ToggleHidden())
			case 'H':
				a.dialog = ui.History(p, a.active == 1)
			case 'y':
				err = p.Traverse(-1)
			case 'u':
				err = p.Traverse(1)
			case 's':
				p.Find("", false)
			}
		}
	case tcell.KeyF5, tcell.KeyF6, tcell.KeyF7, tcell.KeyF8:
		other := &a.panels[1-a.active]
		a.dialog = ui.NewDialog(e.Key(), p, other.Location(), a.settings.SafeDelete, a.settings.MkdirAutoname, a.settings.PreserveAttributes)
		if e.Key() == tcell.KeyF8 && !a.settings.ConfirmDelete && a.dialog.SkipDelete(p) {
			a.finishDialog(a.dialog, e)
		}
	}
	if err != nil {
		a.dialog = ui.Error(err.Error())
	}
	return false
}
