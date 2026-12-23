package operations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mc-go/internal/vfs"

	"golang.org/x/sys/unix"
)

// Endpoint captures the filesystem at confirmation time. Its zero value
// selects local files, even when the opposite panel is virtual.
type Endpoint struct {
	Client  vfs.Client
	Archive *vfs.Archive
}

type stream = vfs.Stream

// stat follows a destination directory only when expanding the top-level mask.
func (e Endpoint) stat(path string) (os.FileInfo, error) {
	if e.Archive != nil {
		return e.Archive.Stat(path)
	}
	if e.Client != nil {
		return e.Client.Stat(path)
	}
	return os.Stat(path)
}

// lstat keeps links distinct from the files they point to.
func (e Endpoint) lstat(path string) (os.FileInfo, error) {
	if e.Archive != nil {
		return e.Archive.Lstat(path)
	}
	if e.Client != nil {
		return e.Client.Lstat(path)
	}
	return os.Lstat(path)
}

// open reads an existing source or the previous contents for Append and Reget.
func (e Endpoint) open(path string) (stream, error) {
	if e.Archive != nil {
		return e.Archive.OpenMember(path)
	}
	if e.Client != nil {
		return e.Client.Open(path)
	}
	return os.Open(path)
}

// times preserves the modification time on the destination filesystem.
func (e Endpoint) times(path string, stamp time.Time) error {
	if e.Client != nil {
		return e.Client.Chtimes(path, stamp, stamp)
	}
	return os.Chtimes(path, stamp, stamp)
}

// removeSource runs only after publication. Never recursively remove a
// directory: newly added children must survive a move in progress.
func (e Endpoint) removeSource(src string, info os.FileInfo) error {
	if e.Archive != nil {
		if err := e.Archive.Reload(); err != nil {
			return err
		}
		if info.IsDir() {
			// An implicit parent disappears when its last member moves.
			if _, err := e.Archive.Stat(src); os.IsNotExist(err) {
				return nil
			}
		} else if err := e.check(src, info); err != nil {
			return err
		}
		return e.Archive.Delete(src, false)
	}
	if !info.IsDir() {
		if err := e.check(src, info); err != nil {
			return err
		}
	}
	if e.Client != nil {
		if info.IsDir() {
			return e.Client.RemoveDirectory(src)
		}
		return e.Client.Remove(src)
	}
	return os.Remove(src)
}

// remoteEntry handles a local-to-SFTP or SFTP-to-local transfer. Never follow
// links in a server-provided tree or let a child name escape its destination.
func (t *transfer) remoteEntry(src, dst string) error {
	info, err := t.From.lstat(src)
	if err != nil {
		return err
	}
	// Protect the backing file even under nested folders and hard links.
	if a := t.To.Archive; a != nil && t.From == (Endpoint{}) && a.IsContainer(info) {
		return fmt.Errorf("cannot import open archive: %s", src)
	}
	move := t.Action == "Move"
	if move && t.From == t.To && t.From.Client != nil {
		return t.renameRemote(src, dst, info)
	}
	link := info.Mode()&os.ModeSymlink != 0
	if link && t.To.Archive != nil {
		return fmt.Errorf("cannot store symbolic link in archive: %s", src)
	}
	if !link && !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported remote file type: %s", src)
	}
	p := &t.progress
	var old os.FileInfo
	if p.Counting {
		if !info.IsDir() {
			p.Count++
			if !link {
				p.Total += info.Size()
			}
			return nil
		}
		p.Directories++
	} else {
		old, err = t.To.lstat(dst)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if a := t.From.Archive; a != nil && t.To == (Endpoint{}) && old != nil && a.IsContainer(old) {
			return fmt.Errorf("cannot overwrite open archive: %s", dst)
		}
		if !info.IsDir() {
			p.Size = info.Size()
			if link {
				err = t.copyLink(src, dst, info)
			} else {
				err = t.remoteFile(src, dst, info, old)
			}
			if err != nil {
				return err
			}
			// ExtFS has already committed the member. Ask before unlinking
			// the source so Abort leaves both copies intact on a move.
			if !link && t.To.Archive != nil && t.Preserve && !t.ignoreChmod {
				if err := t.archiveChmod(dst); err != nil {
					return err
				}
			}
			p.Files++
			if move {
				return t.From.removeSource(src, info)
			}
			return nil
		}
		if old != nil && !old.IsDir() {
			return fmt.Errorf("not a directory: %s", dst)
		}
		if old == nil {
			if t.To.Archive != nil {
				err = t.To.Archive.Mkdir(dst)
			} else if t.To.Client != nil {
				err = t.To.Client.Mkdir(dst)
			} else {
				err = os.Mkdir(dst, 0777)
			}
			if err != nil {
				return err
			}
		}
	}
	names, err := t.From.children(src)
	if err != nil {
		return err
	}
	skipped := false
	for _, name := range names {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
			return fmt.Errorf("invalid entry %q", name)
		}
		err = t.entry(filepath.Join(src, name), filepath.Join(dst, name))
		if !p.Counting && errors.Is(err, ErrSkip) {
			skipped = true
		} else if err != nil {
			return err
		}
	}
	if p.Counting || (!t.Preserve && !move) {
		return nil
	}
	// ExtFS has no chmod or timestamp operation for directory records.
	if old == nil && t.To.Archive == nil {
		if t.To.Client != nil {
			err = t.To.Client.Chmod(dst, info.Mode().Perm())
		} else {
			err = os.Chmod(dst, info.Mode().Perm())
		}
		if err != nil {
			return err
		}
	}
	if t.To.Archive == nil {
		if err = t.To.times(dst, info.ModTime()); err != nil {
			return err
		}
	}
	if move {
		if skipped {
			return ErrSkip
		}
		return t.From.removeSource(src, info)
	}
	return nil
}

// children lists one level at a time, keeping file contents out of memory.
func (e Endpoint) children(dir string) ([]string, error) {
	if e.Archive != nil {
		entries := e.Archive.Children(dir)
		names := make([]string, 0, len(entries))
		for name := range entries {
			names = append(names, name)
		}
		slices.Sort(names)
		return names, nil
	}
	if e.Client == nil {
		f, err := os.Open(dir)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.Readdirnames(-1)
	}
	files, err := e.Client.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name()
	}
	return names, nil
}

// remoteFile stages the new bytes next to the final name. A failed transfer
// removes only its own temporary file. Never remove an old target to emulate
// POSIX rename on a server that lacks the atomic replacement extension.
func (t *transfer) remoteFile(src, dst string, info, old os.FileInfo) error {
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
	}
	return t.stageRemoteFile(src, dst, info, old, action)
}

// stageRemoteFile also handles same-server moves that need both files’ bytes.
// The conflict was resolved by the caller, so never ask a second time.
func (t *transfer) stageRemoteFile(src, dst string, info, old os.FileInfo, action string) error {
	in, err := t.From.open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	current, err := in.Stat()
	if err != nil {
		return err
	}
	if !current.Mode().IsRegular() || current.Size() != info.Size() || (t.From == (Endpoint{}) && !os.SameFile(current, info)) {
		return fmt.Errorf("source changed: %s", src)
	}

	return t.To.stage(dst, old, func(out stream) error {
		return t.write(out, in, dst, info, old, action)
	})
}

// SaveArchive stages the entire working copy before checking the server
// bytes. Size and timestamp alone can miss a concurrent edit to a ZIP.
func (e Endpoint) SaveArchive(dst, file, original string) error {
	old, err := e.lstat(dst)
	if err != nil {
		return err
	}
	if !old.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", dst)
	}
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	return e.stage(dst, old, func(out stream) error {
		if err := out.Chmod(old.Mode().Perm()); err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			return err
		}
		current, err := vfs.Digest(e.open(dst))
		if err == nil && current != original {
			return fmt.Errorf("file changed since opening: %s", dst)
		}
		return err
	})
}

// SaveEdit checks the actual bytes because SFTP timestamps can have only
// second precision. A conflict leaves the editor's original snapshot intact.
func (e Endpoint) SaveEdit(dst, original, text string, create bool) error {
	if e.Archive != nil {
		// Check the current member, including edits made outside this session.
		if err := e.Archive.Reload(); err != nil {
			return err
		}
		if create {
			if _, err := e.Archive.Stat(dst); !os.IsNotExist(err) {
				return os.ErrExist
			}
		}
	}
	if create {
		// Publish without replacement even if a concurrent writer has
		// created the destination since the Save As prompt.
		return e.stage(dst, nil, func(out stream) error {
			if err := out.Chmod(0600); err != nil {
				return err
			}
			_, err := io.WriteString(out, text)
			return err
		})
	}
	old, err := e.lstat(dst)
	if err != nil {
		return err
	}
	if !old.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", dst)
	}
	return e.stage(dst, old, func(out stream) error {
		if err := out.Chmod(old.Mode().Perm()); err != nil {
			return err
		}
		if _, err := io.WriteString(out, text); err != nil {
			return err
		}
		in, err := e.open(dst)
		if err != nil {
			return err
		}
		defer in.Close()
		current, err := io.ReadAll(io.LimitReader(in, int64(len(original))+1))
		if err != nil {
			return err
		}
		if string(current) != original {
			return fmt.Errorf("file changed since opening: %s", dst)
		}
		return nil
	})
}

// stage publishes only a complete, closed file. Keeping the temporary name
// in the same directory lets both transfers and editor saves use rename.
func (e Endpoint) stage(dst string, old os.FileInfo, write func(stream) error) error {
	if e.Archive != nil {
		// copyin needs a closed file. Keep the staged bytes until the new
		// member has been read back and verified, including for F6 moves.
		out, err := os.CreateTemp("", "mc-go-copyin-*")
		if err != nil {
			return err
		}
		defer os.Remove(out.Name())
		if err = errors.Join(write(out), out.Close()); err != nil {
			return err
		}
		if err = e.Archive.Update("copyin", dst, out.Name()); err != nil {
			return err
		}
		same, err := e.SameContents(dst, Endpoint{}, out.Name())
		if err != nil {
			return err
		}
		if !same {
			return fmt.Errorf("archive write failed verification: %s", dst)
		}
		return nil
	}
	tmp, err := temporaryName(dst)
	if err != nil {
		return err
	}
	remote := e.Client
	if remote != nil {
		if err := remote.Stage(tmp, write); err != nil {
			return err
		}
		defer remote.Remove(tmp)
	} else {
		out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
		if err = errors.Join(write(out), out.Close()); err != nil {
			return err
		}
	}
	if remote == nil {
		if old == nil {
			return renameExclusive(tmp, dst)
		}
	} else if old == nil {
		return remote.Rename(tmp, dst)
	}
	if err = e.check(dst, old); err != nil {
		return err
	}
	if remote == nil {
		return os.Rename(tmp, dst)
	}
	return remote.PosixRename(tmp, dst)
}

// check uses inode identity locally. SFTP v3 exposes only metadata, so
// concurrent replacements with identical attributes cannot be distinguished.
func (e Endpoint) check(dst string, old os.FileInfo) error {
	if e == (Endpoint{}) {
		return unchanged(dst, old)
	}
	latest, err := e.lstat(dst)
	if err != nil {
		return err
	}
	if latest.Mode() != old.Mode() || latest.Size() != old.Size() || !latest.ModTime().Equal(old.ModTime()) {
		return fmt.Errorf("file changed during transfer: %s", dst)
	}
	return nil
}

// renameRemote moves the directory entry itself, including links and whole
// directory trees. Only an explicit overwrite may replace an existing file.
func (t *transfer) renameRemote(src, dst string, info os.FileInfo) error {
	if src == dst {
		return fmt.Errorf("source and destination are the same: %s", src)
	}
	p := &t.progress
	if p.Counting {
		p.Count++
		p.Total += info.Size()
		return nil
	}
	old, err := t.To.lstat(dst)
	if errors.Is(err, os.ErrNotExist) {
		err = t.To.Client.Rename(src, dst)
	} else if err == nil {
		if !old.Mode().IsRegular() || !info.Mode().IsRegular() {
			return fmt.Errorf("cannot replace: %s", dst)
		}
		action, err := t.decide(Conflict{Source: src, Target: dst, New: info, Existing: old})
		if err != nil {
			return err
		}
		if action == "Append" || action == "Reget" {
			p.Size = info.Size()
			if err := t.stageRemoteFile(src, dst, info, old, action); err != nil {
				return err
			}
			return t.From.removeSource(src, info)
		}
		if err = t.To.check(dst, old); err != nil {
			return err
		}
		if err = t.From.check(src, info); err != nil {
			return err
		}
		return t.To.Client.PosixRename(src, dst)
	}
	return err
}

// temporaryName keeps the staging entry beside its final name for rename.
// Callers create it exclusively and clean it up only after successful creation.
func temporaryName(dst string) (string, error) {
	var suffix [12]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(dst), ".mc-go-copy-"+hex.EncodeToString(suffix[:])), nil
}

// archiveChmod handles ExtFS's unsupported mode change. Retrying chmod
// always gives the same error and must never upload the content twice.
func (t *transfer) archiveChmod(dst string) error {
	if t.Resolve == nil {
		return unix.EOPNOTSUPP
	}
	for {
		switch t.Resolve(Conflict{Target: dst, Chmod: true}).Action {
		case "Retry":
			continue
		case "Ignore all":
			t.ignoreChmod = true
			return nil
		case "Ignore":
			return nil
		default:
			return context.Canceled
		}
	}
}
