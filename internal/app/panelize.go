package app

import (
	"os/exec"
	"strings"
)

// panelize executes only the explicitly accepted shell command. Its output
// is data, never shell syntax, including spaces inside file names.
func (a *session) panelize(command string) error {
	if command == "" {
		return nil
	}
	p := &a.panels[a.active]
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = p.Path
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	p.Panelize(strings.Split(string(out), "\n"))
	return nil
}
