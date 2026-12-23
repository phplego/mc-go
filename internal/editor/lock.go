package editor

import (
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// lockOwner builds the symlink target understood by MC and mcedit.
// The last dot separates the PID even when the hostname contains dots.
func lockOwner() string {
	login := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		login = u.Username
	}
	host, _ := os.Hostname()
	return login + "@" + host + "." + strconv.Itoa(os.Getpid())
}

// lockName follows the name opened in the editor, including a symlink
// alias. The resolved write target can live in a different directory.
func (b *Buffer) lockName() string {
	return filepath.Join(filepath.Dir(b.Path), ".#"+filepath.Base(b.Path))
}

// lock takes an advisory lock only for interactive local buffers. A
// read-only directory or a regular file in the way must not prevent edits.
func (b *Buffer) lock() {
	if b.AskLock == nil || b.target == "" || b.locked != nil {
		return
	}
	name := b.lockName()
	owner := lockOwner()
	if info, err := os.Lstat(name); err == nil {
		link, err := os.Readlink(name)
		if err != nil {
			return
		}
		// Some editors append a timestamp after the PID. Only ESRCH proves
		// the owner is gone. Permission errors still indicate a live process.
		dot := strings.LastIndexByte(link, '.')
		number, _, _ := strings.Cut(link[dot+1:], ":")
		pid, err := strconv.ParseInt(number, 10, 32)
		if dot < 0 || err != nil || pid <= 0 {
			pid = 0
		}
		if pid == 0 || syscall.Kill(int(pid), 0) != syscall.ESRCH {
			if !b.AskLock(filepath.Base(b.Path), link[:max(dot, 0)], int(pid)) {
				return
			}
		}
		// Create the replacement while the old inode is still allocated.
		// Otherwise the filesystem could immediately reuse its number for
		// another editor window with the very same user, host and PID.
		temp := name + "." + strconv.Itoa(os.Getpid())
		if os.Symlink(owner, temp) != nil {
			return
		}
		if !sameLock(name, info, link) || os.Rename(temp, name) != nil {
			_ = os.Remove(temp)
			return
		}
	} else if os.Symlink(owner, name) != nil {
		return
	}
	info, _ := os.Lstat(name)
	if link, err := os.Readlink(name); err == nil && link == owner {
		b.locked = info
	}
}

// sameLock rechecks both identity and owner after a dialog or a long edit.
// Readlink fails for ordinary files, which must never be treated as locks.
func sameLock(name string, original os.FileInfo, owner string) bool {
	current, err := os.Lstat(name)
	if err != nil || !os.SameFile(current, original) {
		return false
	}
	link, err := os.Readlink(name)
	return err == nil && link == owner
}

// Unlock releases this buffer's link on save or close. Ignoring another
// editor's lock never gives this buffer ownership of it.
func (b *Buffer) Unlock() {
	if b.locked != nil {
		if name := b.lockName(); sameLock(name, b.locked, lockOwner()) {
			_ = os.Remove(name)
		}
		b.locked = nil
	}
}

// saveTo also checks an ignored lock on save, after user confirmation.
// A temporary destination lock ends with the write attempt. The original
// edit lock survives a failure so another editor still sees pending work.
func (b *Buffer) saveTo(dst *Buffer) error {
	if b.Path != dst.Path || b.locked == nil && !b.newFile {
		dst.lock()
		defer dst.Unlock()
	}
	if err := dst.write(); err != nil {
		return err
	}
	b.Unlock()
	return nil
}
