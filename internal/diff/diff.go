// Package diff aligns two text files for synchronized viewing and merging.
package diff

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Row holds one-based source line numbers. Zero is padding, distinct from
// a real empty line. Both sides of a replacement belong to the same change.
type Row struct {
	Line                 [2]int
	Changed, Replacement bool
}

// Symbol marks both sides of a replacement with '*', including padding.
// Pure insertions and deletions use '+' on the side containing the line.
func (r Row) Symbol(side int) string {
	switch {
	case !r.Changed:
		return " "
	case r.Replacement:
		return "*"
	case r.Line[side] == 0:
		return "-"
	default:
		return "+"
	}
}

// Comparison keeps original line endings so a merge copies the exact bytes.
type Comparison struct {
	Paths [2]string
	Lines [2][]string
	Rows  []Row
	Count int
}

// Open asks GNU diff for just the coordinates of changed groups. File contents
// never have to be parsed as diff commands, even when they look like headers.
func Open(left, right string, options ...string) (*Comparison, error) {
	c := &Comparison{Paths: [2]string{left, right}}
	for i, path := range c.Paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("Select two regular files")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		lines := strings.SplitAfter(string(data), "\n")
		// SplitAfter produces an extra empty component after a final newline.
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		c.Lines[i] = lines
	}
	return c, c.align(options)
}

// align pairs equal lines directly and pads the shorter side of each hunk.
// GNU diff reports the first line and count for both files, including count
// zero at an insertion. Status 1 is the normal result for unequal files.
func (c *Comparison) align(options []string) error {
	const coords = "%df %dn %dF %dN\n"
	args := append(options, "-a", "--unchanged-group-format=", "--old-group-format="+coords,
		"--new-group-format="+coords, "--changed-group-format="+coords, "--", c.Paths[0], c.Paths[1])
	cmd := exec.Command("diff", args...)
	// A link named "diff" in PATH can point right back to this executable.
	self, _ := os.Executable()
	program, _ := os.Stat(self)
	helper, _ := os.Stat(cmd.Path)
	if os.SameFile(program, helper) {
		return errors.New("diff in PATH points to this executable")
	}
	data, err := cmd.Output()
	var status *exec.ExitError
	if err != nil && (!errors.As(err, &status) || status.ExitCode() != 1) {
		return err
	}

	// Track the next unread line on each side. Reject inconsistent ranges
	// if a file changed between reading it and running diff.
	next := [2]int{1, 1}
	end := [2]int{len(c.Lines[0]) + 1, len(c.Lines[1]) + 1}
	for _, group := range strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' }) {
		var l, nl, r, nr int
		if _, err := fmt.Sscan(group, &l, &nl, &r, &nr); err != nil {
			return err
		}
		if l < next[0] || l-next[0] != r-next[1] || l+nl > end[0] || r+nr > end[1] {
			return errors.New("files changed during comparison")
		}
		c.equal(next, l-next[0])
		for i := 0; i < max(nl, nr); i++ {
			row := Row{Changed: true, Replacement: nl != 0 && nr != 0}
			if i < nl {
				row.Line[0] = l + i
			}
			if i < nr {
				row.Line[1] = r + i
			}
			c.Rows = append(c.Rows, row)
		}
		next = [2]int{l + nl, r + nr}
		c.Count++
	}
	if end[0]-next[0] != end[1]-next[1] {
		return errors.New("files changed during comparison")
	}
	c.equal(next, end[0]-next[0])
	return nil
}

// equal appends a run outside the changed groups, including the final tail.
func (c *Comparison) equal(start [2]int, count int) {
	for i := 0; i < count; i++ {
		c.Rows = append(c.Rows, Row{Line: [2]int{start[0] + i, start[1] + i}})
	}
}

// Position reports the preceding source line plus the offset into a gap.
func (c *Comparison) Position(row, side int) (int, int) {
	if len(c.Rows) == 0 {
		return 0, 0
	}
	i := row
	for i > 0 && c.Rows[i].Line[side] == 0 {
		i--
	}
	n := c.Rows[i].Line[side]
	if n == 0 {
		return 0, row + 1
	}
	return n, row - i
}

// Jump skips the current hunk and the unchanged rows up to the next one.
// MC's backward scan stops at the top when the first equal row is row zero.
func (c *Comparison) Jump(row, step int) int {
	if len(c.Rows) == 0 {
		return 0
	}
	for row >= 0 && row < len(c.Rows) && c.Rows[row].Changed {
		row += step
	}
	for row >= 0 && row < len(c.Rows) && !c.Rows[row].Changed {
		row += step
	}
	if step < 0 {
		for row > 0 && c.Rows[row].Changed {
			row--
		}
		if row > 0 {
			row++
		}
	}
	return max(0, min(row, len(c.Rows)-1))
}
