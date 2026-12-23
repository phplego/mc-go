package operations

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Progress is a value snapshot. Rendering it never touches the worker's state.
type Progress struct {
	Source, Target           string
	Bytes, Size, Done, Total int64
	Files, Count             int
	Counting, NewFile        bool
	Directories              int
}

// ErrSkip affects one entry. Cancellation instead propagates out of the walk.
var ErrSkip = errors.New("skip entry")

// ErrKeep accompanies an interruption only after the user asks to publish
// an incomplete new file. A partial move must never remove its source.
var ErrKeep = errors.New("keep incomplete file")

// transfer keeps counters and remembered decisions local to a single request.
type transfer struct {
	Request
	progress    Progress
	policy      Decision
	ignoreChmod bool
	ancestors   []os.FileInfo
	links       map[inode]copiedLink
}

// tick lets the UI pause or cancel during both discovery and actual writes.
func (t *transfer) tick() error {
	if t.Update != nil {
		return t.Update(t.progress)
	}
	return nil
}

// transfer maps top-level names before writing. Nested names remain literal.
func (r Request) transfer() error {
	name, err := r.names()
	if err != nil {
		return err
	}
	t := transfer{Request: r}
	type pair struct{ src, dst string }
	var paths []pair
	for _, src := range r.Sources {
		dst, err := name(src)
		if err != nil {
			return err
		}
		if dst == "" {
			continue
		}
		if r.Dive {
			if a, e := r.From.lstat(src); e == nil && a.IsDir() {
				if b, e := r.To.lstat(dst); e == nil && b.IsDir() {
					dst = filepath.Join(dst, filepath.Base(src))
				}
			}
		}
		// Reject a recursive import before the first write to the container.
		if a := r.To.Archive; a != nil {
			if r.From.Archive != nil && r.From.Archive.File == a.File && (src == dst || strings.HasPrefix(dst, src+"/")) {
				return fmt.Errorf("cannot transfer an entry into itself: %s", src)
			}
			if r.From == (Endpoint{}) && (src == a.File || strings.HasPrefix(a.File, src+"/")) {
				return fmt.Errorf("source contains destination archive: %s", src)
			}
		}
		// Resolve aliases once per top-level copy, before creating anything.
		// Descendants are literal entries and never follow directory links.
		if r.Action == "Copy" && r.From.Client != nil && r.From == r.To {
			parent, err := r.To.Client.RealPath(filepath.Dir(dst))
			if err != nil {
				return err
			}
			from, err := r.From.Client.RealPath(filepath.Dir(src))
			if err != nil {
				return err
			}
			source := filepath.Join(from, filepath.Base(src))
			target := filepath.Join(parent, filepath.Base(dst))
			if source == target || strings.HasPrefix(target, source+"/") {
				return fmt.Errorf("cannot copy an entry into itself: %s", src)
			}
		}
		paths = append(paths, pair{src, dst})
	}
	if r.Totals {
		t.progress.Counting = true
		for _, p := range paths {
			err = t.entry(p.src, p.dst)
			// Skipping the scan discards partial totals, never the selected files.
			if errors.Is(err, ErrSkip) {
				t.progress = Progress{}
				break
			}
			if err != nil {
				return err
			}
		}
		t.progress.Counting = false
	}
	for _, p := range paths {
		err = t.entry(p.src, p.dst)
		if errors.Is(err, ErrSkip) {
			continue
		}
		if err != nil {
			return err
		}
		if t.Completed != nil {
			t.Completed(p.src)
		}
	}
	return nil
}

// entry uses lstat for moves: following a symlink during a move could remove
// the target's contents. Direct renames also preserve inode identity.
func (t *transfer) entry(src, dst string) error {
	p := &t.progress
	p.Source, p.Target, p.Bytes, p.Size = src, dst, 0, 0
	if err := t.tick(); err != nil {
		return err
	}
	if t.From != (Endpoint{}) || t.To != (Endpoint{}) {
		return t.remoteEntry(src, dst)
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	move := t.Action == "Move"
	if t.Follow && !move && info.Mode()&os.ModeSymlink != 0 {
		info, err = os.Stat(src)
		if err != nil {
			return err
		}
	}
	if p.Counting {
		if info.IsDir() {
			p.Directories++
			return t.directory(src, dst, info, false)
		}
		p.Count++
		if info.Mode().IsRegular() {
			p.Total += info.Size()
		}
		return nil
	}
	old, err := os.Lstat(dst)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if old != nil && os.SameFile(info, old) {
		return fmt.Errorf("source and destination are the same file: %s", src)
	}
	link := info.Mode()&os.ModeSymlink != 0
	if move && old == nil && !t.Stable {
		err = renameExclusive(src, dst)
		if err == nil {
			p.Files++
			p.Done += info.Size()
			return nil
		}
		if !errors.Is(err, unix.EXDEV) {
			return &os.LinkError{Op: "move", Old: src, New: dst, Err: err}
		}
	}
	if info.IsDir() {
		if old != nil && !old.IsDir() {
			return fmt.Errorf("not a directory: %s", dst)
		}
		return t.directory(src, dst, info, old != nil)
	}
	if link {
		if err = t.copyLink(src, dst, info); err != nil {
			return err
		}
	} else {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file type: %s", src)
		}
		p.Size = info.Size()
		p.NewFile = old == nil
		if err = t.copyRegular(src, dst, info, old); err != nil {
			return err
		}
	}
	p.Files++
	if move && link {
		return os.Remove(src)
	}
	return nil
}

// directory rejects loops and destinations inside the source, including
// aliases through parent symlinks. Apply final directory permissions after copying children.
func (t *transfer) directory(src, dst string, info os.FileInfo, exists bool) error {
	for _, parent := range t.ancestors {
		if os.SameFile(info, parent) {
			return fmt.Errorf("symlink cycle at %s", src)
		}
	}
	t.ancestors = append(t.ancestors, info)
	defer func() { t.ancestors = t.ancestors[:len(t.ancestors)-1] }()
	if !t.progress.Counting {
		from, err := filepath.EvalSymlinks(src)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(dst))
		if err != nil {
			return err
		}
		if parent == from || strings.HasPrefix(parent, from+string(os.PathSeparator)) {
			return errors.New("cannot copy a directory into itself")
		}
		if !exists {
			mode := os.FileMode(0777)
			if t.Preserve || t.Action == "Move" {
				mode = 0700
			}
			if err = os.Mkdir(dst, mode); err != nil {
				return err
			}
		}
	}
	children, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	skipped := false
	for _, child := range children {
		err = t.entry(filepath.Join(src, child.Name()), filepath.Join(dst, child.Name()))
		if errors.Is(err, ErrSkip) {
			if t.progress.Counting {
				return err
			}
			skipped = true
			continue
		}
		if err != nil {
			return err
		}
	}
	if t.progress.Counting {
		return nil
	}
	if t.Preserve || t.Action == "Move" {
		dir, err := os.OpenFile(dst, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		if err = errors.Join(preserveLocal(dir, info), dir.Close()); err != nil {
			return err
		}
		if err = os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
			return err
		}
	}
	if skipped {
		return ErrSkip
	}
	if t.Action == "Move" {
		return os.Remove(src)
	}
	return nil
}

// copyLink transfers the literal target, even for a dangling link. Stable
// links require a shared namespace and are only meaningful on local disks.
func (t *transfer) copyLink(src, dst string, info os.FileInfo) error {
	target, err := t.From.ReadLink(src)
	if err != nil {
		return err
	}
	if t.Stable && t.From == (Endpoint{}) && t.To == (Endpoint{}) && !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(src), target)
	}
	if err = t.To.symlink(target, dst); err != nil {
		return err
	}
	// SFTP v3 Chtimes would follow the link and change its referent.
	if t.To.Client == nil && (t.Preserve || t.Action == "Move") {
		stamp := unix.NsecToTimespec(info.ModTime().UnixNano())
		return unix.UtimesNanoAt(unix.AT_FDCWD, dst, []unix.Timespec{stamp, stamp}, unix.AT_SYMLINK_NOFOLLOW)
	}
	return nil
}
