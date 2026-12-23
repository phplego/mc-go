// Package operations executes filesystem requests without terminal state.
package operations

import (
	"errors"
	"os"
)

// Request captures paths at confirmation time. A background worker never
// consults the live panel, whose selection may have changed in the meantime.
type Request struct {
	From, To                            Endpoint
	Completed                           func(string)
	Action                              string
	Mode, Mask                          uint32
	Sources                             []string
	Target                              string
	Preserve, Preallocate               bool
	Background                          bool
	Recursive                           bool
	MaskText                            string
	Regex, Follow, Dive, Stable, Totals bool
	Update                              func(Progress) error
	Resolve                             func(Conflict) Decision
}

// Run stops on the first error. An existing destination directory receives
// the original names. A single item can also be given a new name.
func (r Request) Run() error {
	if r.From.Archive != nil || r.To.Archive != nil {
		if r.To.Archive != nil && r.To.Archive.ReadOnly() || r.Action == "Move" && r.From.Archive != nil && r.From.Archive.ReadOnly() {
			return errors.New("read-only archive")
		}
		if r.Action != "Copy" && r.Action != "Move" || r.Follow {
			return errors.New("unsupported archive operation")
		}
		// ExtFS mutates the container in place. Do not allow overlapping writers.
		if r.Background && (r.To.Archive != nil || r.Action == "Move") {
			return errors.New("archive writes require a foreground transfer")
		}
	}
	remote := r.From.Client != nil || r.To.Client != nil
	if r.Action == "Mkdir" && !remote {
		return os.Mkdir(r.Target, 0777)
	}
	if len(r.Sources) == 0 {
		return errors.New("no files selected")
	}
	switch r.Action {
	case "Chmod":
		return r.changeMode()
	case "Link", "Symbolic link":
		if r.From != r.To {
			return errors.New("links require the same filesystem")
		}
		if r.Action == "Symbolic link" {
			return r.To.symlink(r.Sources[0], r.Target)
		}
		if r.To.Client != nil {
			return r.To.Client.Link(r.Sources[0], r.Target)
		}
		return os.Link(r.Sources[0], r.Target)
	case "Copy", "Move":
		if remote && r.Follow {
			return errors.New("following remote links during transfer is unavailable")
		}
		return r.transfer()
	case "Delete":
		if remote {
			return errors.New("Remote deletion requires a server selection")
		}
	default:
		return errors.New("unknown file action")
	}
	for _, src := range r.Sources {
		var err error
		if r.Recursive {
			err = os.RemoveAll(src)
		} else {
			err = os.Remove(src)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// HasNonemptyDir checks a single entry per real directory. A symlink
// to a directory is removed as a link and never traversed.
func HasNonemptyDir(paths []string) bool {
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		names, _ := f.Readdirnames(1)
		f.Close()
		if len(names) > 0 {
			return true
		}
	}
	return false
}
