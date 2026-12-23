package panel

import (
	"errors"
	"fmt"
	"path/filepath"

	"mc-go/internal/operations"
)

// Compare marks unique files and the newer side of a difference. Matching
// names and timestamps with different data mark both sides in Thorough mode.
func Compare(left, right *Panel, method string) error {
	if left.Archive != nil || right.Archive != nil {
		return errors.New("Cannot compare archive directories")
	}
	from, src := left.compareRoot()
	to, dst := right.compareRoot()
	other := make(map[string]int)
	for j, e := range right.Rows {
		if !e.Directory || e.Target != "" {
			other[e.Name] = j
		}
	}
	l, r := make([]bool, len(left.Rows)), make([]bool, len(right.Rows))
	for i, a := range left.Rows {
		if a.Directory && a.Target == "" {
			continue
		}
		j, exists := other[a.Name]
		if !exists {
			l[i] = true
			continue
		}
		delete(other, a.Name)
		b := right.Rows[j]
		different := a.Bytes != b.Bytes
		newer := a.modifiedTime.Unix() - b.modifiedTime.Unix()
		switch method {
		case "Size only":
			newer = 0
		case "Quick":
			different = different || newer != 0
		case "Thorough":
			if !different {
				equal, err := from.SameContents(filepath.Join(src, a.Name), to, filepath.Join(dst, b.Name))
				if err != nil {
					return err
				}
				different = !equal
			}
		default:
			return fmt.Errorf("unknown comparison method: %s", method)
		}
		l[i], r[j] = different && newer >= 0, different && newer <= 0
	}
	for _, j := range other {
		r[j] = true
	}
	for i := range l {
		left.Rows[i].Marked = l[i]
	}
	for j := range r {
		right.Rows[j].Marked = r[j]
	}
	return nil
}

// compareRoot separates the transport from the path. A server can only
// open its own member path, without the displayed SFTP address.
func (p *Panel) compareRoot() (operations.Endpoint, string) {
	if p.Remote != nil {
		return operations.Endpoint{Client: p.Remote.Client}, p.Member
	}
	return operations.Endpoint{}, p.Path
}
