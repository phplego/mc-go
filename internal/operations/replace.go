package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// Conflict describes either a pending overwrite or a failed chmod after
// writing a member. Only the overwrite question has two file snapshots.
type Conflict struct {
	Source, Target string
	New, Existing  os.FileInfo
	Chmod          bool
}

// Decision applies to one file unless the user selected a batch rule.
type Decision struct {
	Action       string
	ProtectEmpty bool
}

// decide remembers only explicit batch policies. The zero decision cannot write.
func (t *transfer) decide(c Conflict) (string, error) {
	if t.Resolve == nil {
		return "", &os.PathError{Op: "copy", Path: c.Target, Err: os.ErrExist}
	}
	d := t.policy
	if d.Action == "" {
		d = t.Resolve(c)
	}
	switch d.Action {
	case "All", "Older", "None", "Smaller", "Size differs":
		t.policy = d
	case "Yes", "Append", "Reget":
	case "No":
		return "", ErrSkip
	default:
		return "", context.Canceled
	}
	x, y := c.New, c.Existing
	// Compare the incoming file against the existing destination. Equal
	// timestamps and equal sizes do not satisfy a strict replacement rule.
	switch {
	case d.ProtectEmpty && x.Size() == 0, d.Action == "None":
		return "", ErrSkip
	case d.Action == "Older" && !x.ModTime().After(y.ModTime()):
		return "", ErrSkip
	case d.Action == "Smaller" && x.Size() <= y.Size():
		return "", ErrSkip
	case d.Action == "Size differs" && x.Size() == y.Size():
		return "", ErrSkip
	}
	return d.Action, nil
}

// unchanged detects a substituted name or an in-place edit during a prompt.
func unchanged(path string, expected os.FileInfo) error {
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(current, expected) || current.Size() != expected.Size() || !current.ModTime().Equal(expected.ModTime()) {
		return fmt.Errorf("file changed during transfer: %s", path)
	}
	return nil
}

// regular stages writes beside the destination. Cancellation, short reads and
// failed allocations leave the existing file untouched, even for Append.
func (t *transfer) regular(src, dst string, info, old os.FileInfo) error {
	action := "Yes"
	var err error
	if old != nil {
		if !old.Mode().IsRegular() {
			return fmt.Errorf("cannot replace a link or special file: %s", dst)
		}
		action, err = t.decide(Conflict{Source: src, Target: dst, New: info, Existing: old})
		if err != nil {
			return err
		}
		if err = unchanged(dst, old); err != nil {
			return err
		}
		// A local rename keeps the inode and all hard links. Append and Reget need a
		// new stream even when both names are on the same filesystem.
		if t.Action == "Move" && action != "Append" && action != "Reget" {
			if err = unchanged(src, info); err != nil {
				return err
			}
			err = os.Rename(src, dst)
			if err == nil {
				t.progress.Done += info.Size()
				return nil
			}
			if !errors.Is(err, unix.EXDEV) {
				return err
			}
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	current, err := in.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(current, info) {
		return fmt.Errorf("source changed: %s", src)
	}
	dir, err := os.MkdirTemp(filepath.Dir(dst), ".mc-go-copy-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	tmp := filepath.Join(dir, "data")
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	err = t.write(out, in, dst, info, old, action)
	if closeErr := out.Close(); closeErr != nil {
		return closeErr
	}
	if err != nil {
		if old == nil && errors.Is(err, ErrKeep) {
			if publish := renameExclusive(tmp, dst); publish != nil {
				return publish
			}
		}

		return err
	}
	if t.Action == "Move" {
		if err = unchanged(src, info); err != nil {
			return err
		}
	}
	if old == nil {
		err = renameExclusive(tmp, dst)
	} else if err = unchanged(dst, old); err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		return err
	}
	if t.Action == "Move" {
		return os.Remove(src)
	}
	return nil
}

// write resumes at the existing length for Reget. Append instead consumes
// the entire source after the original bytes. Both retain the destination mode.
func (t *transfer) write(out, in stream, dst string, info, old os.FileInfo, action string) error {
	size := info.Size()
	if action == "Append" {
		size += old.Size()
	}
	if local, ok := out.(*os.File); ok && t.Preallocate && size > 0 {
		err := preallocate(local.Fd(), size)
		if err != nil && !errors.Is(err, unix.EOPNOTSUPP) && !errors.Is(err, unix.ENOSYS) {
			return err
		}
	}
	if action == "Append" || action == "Reget" {
		prior, err := t.To.open(dst)
		if err != nil {
			return err
		}
		err = t.pump(out, prior, old.Size(), false)
		prior.Close()
		if err != nil {
			return err
		}
		if err = out.Chmod(old.Mode().Perm()); err != nil {
			return err
		}
		if action == "Reget" {
			if old.Size() >= size {
				return errors.New("cannot resume past end of source")
			}
			if _, err = in.Seek(old.Size(), io.SeekStart); err != nil {
				return err
			}
			t.progress.Bytes = old.Size()
			t.progress.Done += old.Size()
		}
	}
	if err := t.pump(out, in, info.Size()-t.progress.Bytes, true); err != nil {
		return err
	}
	if t.Preserve || t.Action == "Move" {
		// Appending preserves the destination mode but takes the timestamp
		// from the source, just like an ordinary preserved copy.
		if action != "Append" && action != "Reget" {
			if err := out.Chmod(info.Mode().Perm()); err != nil {
				return err
			}
		}
		// ExtFS copyin records the write time of its local staging file.
		if t.To.Archive == nil {
			if pending, ok := out.(interface{ SetModTime(time.Time) }); ok {
				pending.SetModTime(info.ModTime())
				return nil
			}
			return t.To.times(out.Name(), info.ModTime())
		}
	}
	return nil
}

// pump checks for pause, skip and cancellation between bounded writes.
// Staging old bytes must not inflate the source progress counters.
func (t *transfer) pump(out io.Writer, in io.Reader, n int64, source bool) error {
	for n > 0 {
		written, err := io.CopyN(out, in, min(n, 256<<10))
		if err != nil {
			return err
		}
		n -= written
		if source {
			t.progress.Bytes += written
			t.progress.Done += written
		}
		if err = t.tick(); err != nil {
			return err
		}
	}
	return nil
}
