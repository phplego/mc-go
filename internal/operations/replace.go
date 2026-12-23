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
	entry := old
	symlink := old != nil && old.Mode()&os.ModeSymlink != 0
	if symlink {
		target, err := os.Stat(dst)
		if err != nil && !(t.Action == "Move" && errors.Is(err, os.ErrNotExist)) {
			return err
		}
		if target != nil && os.SameFile(info, target) {
			return fmt.Errorf("source and destination are the same file: %s", src)
		}
		old = target
	}
	linked := old != nil && (symlink || multipleNames(old))
	action := "Yes"
	var err error
	if entry != nil {
		if old != nil && !old.Mode().IsRegular() {
			return fmt.Errorf("cannot replace a link or special file: %s", dst)
		}
		existing := old
		if t.Action == "Move" {
			existing = entry
		}
		action, err = t.decide(Conflict{Source: src, Target: dst, New: info, Existing: existing})
		if err != nil {
			return err
		}
		if err = unchanged(dst, entry); err != nil {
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
	if symlink && old == nil {
		return fmt.Errorf("cannot write through a dangling link: %s", dst)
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
	// A new file without Preserve uses the process umask. A replacement
	// keeps the existing permissions rather than exposing private data.
	mode := os.FileMode(0666)
	if t.Preserve || old != nil {
		// An interrupted copy may be kept before final metadata is applied.
		mode = info.Mode().Perm() & 0600
	}
	out, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	err = t.write(out, in, dst, info, old, action)
	if err == nil && !linked {
		if t.Preserve && action != "Append" && action != "Reget" {
			err = preserveLocal(out, info)
		} else if old != nil {
			err = out.Chmod(old.Mode().Perm())
		}
		if err == nil {
			err = os.Chtimes(tmp, info.ModTime(), info.ModTime())
		}
	}
	if err == nil && linked {
		if err = unchanged(dst, entry); err == nil && t.Action == "Move" {
			err = unchanged(src, info)
		}
		if err == nil {
			err = t.publishLinked(out, dst, old, info, action)
		}
	}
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
	if !linked {
		if old == nil {
			err = renameExclusive(tmp, dst)
		} else if err = unchanged(dst, entry); err == nil {
			err = os.Rename(tmp, dst)
		}
	}
	if err != nil {
		return err
	}
	if !symlink && action != "Append" && action != "Reget" {
		if err = t.rememberLink(info, dst); err != nil {
			return err
		}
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
	// Local transfers apply metadata to the published inode in regular.
	if t.From == (Endpoint{}) && t.To == (Endpoint{}) {
		return nil
	}
	if t.Preserve || t.Action == "Move" {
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
