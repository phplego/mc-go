package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"mc-go/internal/config"
	"mc-go/internal/panel"
	"mc-go/internal/ui"

	"github.com/gdamore/tcell/v2"
)

// Mode selects the initial screen before the terminal is initialized.
type Mode uint8

const (
	Panels Mode = iota
	Edit
	View
	Diff
)

// editFile keeps each compiler-style location attached to its own buffer.
type editFile struct {
	path string
	line int
}

// editFiles separates +line from file:line[:]. MC applies the last +line
// to the first file, regardless of where that option occurs in the list.
func editFiles(args []string) []editFile {
	var files []editFile
	first := -1
	for _, name := range args {
		if strings.HasPrefix(name, "+") {
			if n, err := strconv.Atoi(name[1:]); err == nil || name == "+" {
				first = n
				continue
			}
		}
		files = append(files, editLocation(name))
	}
	if len(files) == 0 {
		return []editFile{{}}
	}
	if first >= 0 {
		files[0].line = first
	}
	return files
}

// editLocation accepts compiler diagnostics with an optional trailing
// colon. An actual file named "source:7" wins over line 7 of "source".
func editLocation(name string) editFile {
	literal := editFile{path: name}
	trimmed := strings.TrimSuffix(name, ":")
	i := strings.LastIndexByte(trimmed, ':')
	if i <= 0 {
		return literal
	}
	n, err := strconv.Atoi(trimmed[i+1:])
	if err != nil || n < 0 {
		return literal
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		return literal
	}
	if _, err := os.Stat(trimmed[:i]); err != nil {
		return literal
	}
	return editFile{trimmed[:i], n}
}

// RunStandalone uses the same document stack and save prompts as F4.
func RunStandalone(mode Mode, args []string, opts Startup) (result error) {
	var files []editFile
	var path string
	switch mode {
	case Diff:
		if len(args) < 2 {
			return errors.New("Two files are required to invoke the diffviewer.")
		}
		path = args[0]
	case View:
		if len(args) == 0 {
			return errors.New("No arguments given to the viewer.")
		}
		path = args[0]
	case Edit:
		files = editFiles(args)
		path = files[0].path
	}
	settings, err := opts.settings()
	if err != nil {
		return err
	}
	theme, err := settings.LoadSkin(settings.Skin)
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if path != "" {
		if path, err = filepath.Abs(path); err != nil {
			return err
		}
		dir = filepath.Dir(path)
	}
	var a session
	a.settings = settings
	a.history, err = config.OpenHistory(settings.HistoryLimit)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, a.history.Save()) }()
	for i := range a.panels {
		a.panels[i], err = panel.ReadWithOptions(dir, settings.HideDotFiles, settings.Options)
		if err != nil {
			return err
		}
	}
	s, err := opts.newTermScreen(&a.settings)
	if err != nil {
		return err
	}
	defer s.Fini()
	defer a.unlockEditors()
	a.settings.MarkClean()
	a.view = ui.View{Dates: settings.Dates, Inputs: &ui.Inputs{InputHistory: a.history}, Screen: s, Skin: theme, Layout: settings.Layout}
	switch mode {
	case Edit:
		// MC stacks files from last to first. Next raises the oldest window.
		for i := len(files) - 1; i >= 0; i-- {
			f := files[i]
			if i == 0 {
				f.path = path
			} else if f.path != "" {
				f.path, err = filepath.Abs(f.path)
				if err != nil {
					return err
				}
			}
			if !a.confirmEdit(f.path, true) {
				continue
			}
			parent := a.doc
			if err := a.openEditorAt(f.path, f.line); err != nil {
				return err
			}
			a.doc.parent = parent
		}
		if a.doc == nil {
			return nil
		}
	case Diff:
		if err := a.compareFiles(args[0], args[1]); err != nil {
			return err
		}
	case View:
		if err := a.internalDocument(false, path); err != nil {
			return err
		}
	}
	if a.doc.read != nil {
		defer a.doc.read.Close()
	}
	if settings.XTermTitle && path != "" {
		s.SetTitle(filepath.Base(path))
	}
	defer func() {
		for i := range a.panels {
			a.panels[i].CloseRemote()
		}
	}()
	for a.doc != nil {
		a.view.BeginFrame()
		a.drawDocument()
		switch e := s.PollEvent().(type) {
		case *tcell.EventKey:
			a.click = mouseClick{}
			a.key(e)
		case *tcell.EventMouse:
			a.pointer(e)
		case *tcell.EventInterrupt:
			e.Data().(func())()
		case *tcell.EventError:
			return e
		case nil:
			return nil
		}
	}
	return nil
}

// openEditorAt lets explicit line numbers override the saved position.
// Both the standalone editor and F4 in the diff viewer use this rule.
func (a *session) openEditorAt(path string, line int) error {
	if err := a.internalDocument(true, path); err != nil {
		return err
	}
	if line > 0 {
		a.doc.edit.Pos = lineOffset(a.doc.edit.Text, line)
		a.doc.edit.Top = 0
		a.doc.first = true
	}
	return nil
}

// newTermScreen creates the same terminfo screen for panel and standalone
// launchers. F13–F15 aliases are registered on a private copy because xterm
// and terminals with dedicated keys use different sequences.
func (opts Startup) newTermScreen(settings *config.Settings) (tcell.Screen, error) {
	ti, err := tcell.LookupTerminfo(os.Getenv("TERM"))
	if err != nil {
		return nil, err
	}
	keys := *ti
	// Keep the terminal's own key definitions when forcing xterm features.
	if opts.Xterm {
		keys.XTermLike = true
		if keys.Mouse == "" {
			keys.Mouse = "\x1b[M"
		}
		if keys.EnterCA == "" {
			keys.EnterCA, keys.ExitCA = "\x1b[?1049h", "\x1b[?1049l"
		}
	}
	// HP soft keys take a fixed 16-byte label and a length-prefixed sequence.
	// Other terminals may print the programming string as ordinary text.
	if opts.ResetSoft && strings.HasPrefix(os.Getenv("TERM"), "hp") {
		for i, seq := range []string{keys.KeyF1, keys.KeyF2, keys.KeyF3, keys.KeyF4, keys.KeyF5, keys.KeyF6, keys.KeyF7, keys.KeyF8} {
			if seq != "" {
				keys.EnterCA += fmt.Sprintf("\x1b&f%dk16d%dL%16s%s", i+1, len(seq), "", seq)
			}
		}
	}
	// Without a dedicated sequence tcell collapses two Esc presses into
	// one, making an immediate cancel indistinguishable from an Alt prefix.
	keys.KeyCancel = "\x1b\x1b"
	// tcell sends Clear before leaving the alternate screen. Terminals
	// without a separate screen can keep the panel image for the command.
	if !settings.ClearBeforeExec {
		keys.Clear = ""
	}
	if keys.KeyF13 == "\x1b[1;2P" || keys.KeyF13 == "" {
		keys.KeyF13 = "\x1b[25~"
	}
	if keys.KeyF14 == "\x1b[1;2Q" || keys.KeyF14 == "" {
		keys.KeyF14 = "\x1b[26~"
	}
	if keys.KeyF15 == "\x1b[1;2R" || keys.KeyF15 == "" {
		keys.KeyF15 = "\x1b[28~"
	}
	s, err := tcell.NewTerminfoScreenFromTtyTerminfo(nil, &keys)
	if err != nil {
		return nil, err
	}
	if err := s.Init(); err != nil {
		return nil, fmt.Errorf("initialize terminal: %w", err)
	}
	if !opts.NoMouse {
		events := tcell.MouseButtonEvents
		if !opts.OldMouse {
			events |= tcell.MouseDragEvents
		}
		s.EnableMouse(events)
	}
	return &escapeScreen{Screen: s, settings: settings}, nil
}

// writeWorkingDirectory matches MC -P/--printwd: write the final active panel
// path without a newline so a shell wrapper can read it directly.
func (a *session) writeWorkingDirectory(output string) error {
	return os.WriteFile(output, []byte(a.panels[a.active].Path), 0600)
}
