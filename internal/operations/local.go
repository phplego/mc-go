package operations

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Chown may clear the set-ID bits. Restore them only after data and ownership.
func preserveLocal(f *os.File, src os.FileInfo) error {
	st := src.Sys().(*syscall.Stat_t)
	if os.Geteuid() == 0 {
		if err := f.Chown(int(st.Uid), int(st.Gid)); err != nil {
			return err
		}
	}
	return f.Chmod(src.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky))
}

type inode struct{ dev, ino uint64 }
type copiedLink struct {
	path           string
	source, target os.FileInfo
}

func inodeOf(info os.FileInfo) inode {
	st := info.Sys().(*syscall.Stat_t)
	return inode{uint64(st.Dev), uint64(st.Ino)}
}

func multipleNames(info os.FileInfo) bool { return info.Sys().(*syscall.Stat_t).Nlink > 1 }

// A cross-device move unlinks each completed name, so the last source
// may have a link count of one. Look it up before checking the count.
func (t *transfer) copyRegular(src, dst string, info, old os.FileInfo) error {
	if t.Follow {
		return t.regular(src, dst, info, old)
	}
	key := inodeOf(info)
	if first, ok := t.links[key]; ok && old == nil {
		if first.source.Size() != info.Size() || !first.source.ModTime().Equal(info.ModTime()) {
			return fmt.Errorf("source changed: %s", src)
		}
		if err := unchanged(first.path, first.target); err != nil {
			return err
		}
		if err := os.Link(first.path, dst); err != nil {
			return err
		}
		t.progress.Done += info.Size()
		if t.Action == "Move" {
			if err := unchanged(src, info); err != nil {
				return err
			}
			return os.Remove(src)
		}
		return nil
	}
	return t.regular(src, dst, info, old)
}

// Remember successful overwrites too. A symbolic link would link the symlink
// itself, and an append or resume may contain bytes from the previous file.
func (t *transfer) rememberLink(info os.FileInfo, dst string) error {
	if t.Follow || !multipleNames(info) {
		return nil
	}
	target, err := os.Lstat(dst)
	if err != nil {
		return err
	}
	if !target.Mode().IsRegular() {
		return fmt.Errorf("destination changed: %s", dst)
	}
	if t.links == nil {
		t.links = make(map[inode]copiedLink)
	}
	t.links[inodeOf(info)] = copiedLink{dst, info, target}
	return nil
}

// A rename would detach other names or destroy a destination symlink.
// Finish the cancellable transfer first, then write through a checked
// descriptor. The final in-place write cannot be atomic across all names.
func (t *transfer) publishLinked(tmp *os.File, dst string, old, info os.FileInfo, action string) (err error) {
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	current, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(current, old) || current.Size() != old.Size() || !current.ModTime().Equal(old.ModTime()) {
		return fmt.Errorf("file changed during transfer: %s", dst)
	}
	n, err := io.Copy(f, tmp)
	if err != nil {
		return err
	}
	if err = f.Truncate(n); err != nil {
		return err
	}
	if t.Preserve && action != "Append" && action != "Reget" {
		if err = preserveLocal(f, info); err != nil {
			return err
		}
	}
	stamp := unix.NsecToTimeval(info.ModTime().UnixNano())
	if err = unix.Futimes(int(f.Fd()), []unix.Timeval{stamp, stamp}); err != nil {
		return err
	}
	return f.Sync()
}
