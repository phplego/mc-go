package shell

import (
	"bytes"
	"regexp"
	"strings"
)

// The shell writes terminal controls for colors, window titles and editing.
// Only printable text belongs in the panel, never the escape sequences.
var terminalControls = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[ -/]*[0-~])|[\x00-\x09\x0b\x0c\x0e-\x1f\x7f]`)

// PanelPrompt follows a local panel only while the shell is idle. The previous
// prompt remains valid while a job owns the terminal. Ordinary redraws need
// no editor requests until the shell reports another prompt.
func (s *Shell) PanelPrompt(dir string) (string, error) {
	if !s.ready {
		busy, err := s.Busy()
		if err != nil || busy {
			return s.prompt, err
		}
	}
	if dir != "" && dir != s.Dir {
		if err := s.changeDir(dir); err != nil {
			return s.prompt, err
		}
	}
	if !s.promptChanged {
		return s.prompt, nil
	}

	// Ask the line editor to redraw its cached prompt with an empty buffer.
	// Expanding PS1 ourselves would run user command substitutions twice.
	// The panel owns the draft and restores it on the next Ctrl+O.
	var out bytes.Buffer
	s.display(&out)
	err := s.load("", Line{})
	if err == nil {
		// A second binding ensures the redraw has reached the PTY before
		// we stop capturing. Readline clears the line before each binding.
		_, err = s.save()
	}
	s.display(nil)
	if err != nil {
		return s.prompt, err
	}
	// The editor may finish with a carriage return. Preserve trailing spaces
	// because they separate the prompt from the first typed character.
	text := strings.TrimRight(terminalControls.ReplaceAllString(out.String(), ""), "\r\n")
	s.prompt = text[strings.LastIndexAny(text, "\r\n")+1:]
	s.promptChanged = false
	return s.prompt, nil
}
