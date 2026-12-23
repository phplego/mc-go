package vfs

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
)

// shellClient shares an authenticated OpenSSH master across shell commands.
// Separate channels carry raw file bytes and exit status without reserving
// any byte sequence as a delimiter in the user's file.
type shellClient struct {
	wholeFiles
	host, socket string
	input        io.WriteCloser
}

// startShell waits for the master to finish authentication while the
// askpass listener is still active. EOF on its stdin ends the session.
func startShell(host, socket string, in io.WriteCloser, out io.Reader) (Client, error) {
	var ready [1]byte
	if _, err := io.ReadFull(out, ready[:]); err != nil {
		return nil, err
	}
	if ready[0] != '1' {
		return nil, fmt.Errorf("unexpected SSH shell greeting")
	}
	s := &shellClient{host: host, socket: socket, input: in}
	s.wholeFiles = wholeFiles{s.download, s.upload, s}
	return s, nil
}

// Close releases the idle command holding the master connection open.
func (s *shellClient) Close() error { return s.input.Close() }

// quoteShell protects every path passed through the remote login shell.
// A literal apostrophe must be emitted outside the single-quoted segment.
func quoteShell(p string) string { return "'" + strings.ReplaceAll(p, "'", "'\\''") + "'" }

// run never opens a second connection if the master disappeared. In
// particular a failed upload must not fall back to the default SSH port.
func (s *shellClient) run(script string, in io.Reader, out io.Writer) error {
	cmd := exec.Command("ssh", "-T", "-S", s.socket, "-oBatchMode=yes", "-oProxyCommand=false", "--", s.host, script)
	var diagnostic bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, &diagnostic
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(diagnostic.String()); msg != "" {
			return fmt.Errorf("shell: %s", msg)
		}
		return err
	}
	return nil
}

// output collects metadata only. Downloads go straight to a scratch file.
func (s *shellClient) output(script string) (string, error) {
	var b strings.Builder
	err := s.run(script, nil, &b)
	return b.String(), err
}

// listing reads six NUL-separated fields per entry. GNU stat uses the raw
// Unix mode so the panel can reuse the same conversion as SFTP.
func (s *shellClient) listing(command string) ([]os.FileInfo, error) {
	raw, err := s.output(command)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
	if len(fields)%6 != 0 {
		return nil, fmt.Errorf("incomplete shell listing")
	}
	var entries []os.FileInfo
	for len(fields) > 0 {
		mode, a := strconv.ParseUint(fields[0], 16, 32)
		uid, b := strconv.ParseUint(fields[1], 10, 32)
		gid, c := strconv.ParseUint(fields[2], 10, 32)
		size, d := strconv.ParseInt(fields[3], 10, 64)
		stamp, e := strconv.ParseInt(fields[4], 10, 64)
		if a != nil || b != nil || c != nil || d != nil || e != nil {
			return nil, fmt.Errorf("invalid shell attributes")
		}
		st := &sftp.FileStat{Mode: uint32(mode), UID: uint32(uid), GID: uint32(gid)}
		entries = append(entries, remoteInfo{name: path.Base(fields[5]), mode: st.FileMode(), size: size, stamp: time.Unix(stamp, 0), sys: st})
		fields = fields[6:]
	}
	return entries, nil
}

const shellStat = "stat --printf='%f\\0%u\\0%g\\0%s\\0%Y\\0%n\\0' "

// ReadDir batches all siblings in one channel, including hidden files.
// -H follows only a directory link explicitly opened by the user.
func (s *shellClient) ReadDir(p string) ([]os.FileInfo, error) {
	return s.listing("find -H " + quoteShell(p) + " -mindepth 1 -maxdepth 1 -exec " + shellStat + "-- {} +")
}

// inspect distinguishes an absent target from a failed stat. An empty
// success is allowed only when the parent is searchable and the entry
// is missing. Dangling symbolic links remain visible to Lstat.
func (s *shellClient) inspect(p, flags string) (os.FileInfo, error) {
	q := quoteShell(p)
	entries, err := s.listing("if test -e " + q + " || test -L " + q + " || ! test -x " + quoteShell(path.Dir(p)) + "; then " + shellStat + flags + "-- " + q + "; fi")
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, os.ErrNotExist
	}
	return entries[0], nil
}

func (s *shellClient) Stat(p string) (os.FileInfo, error)  { return s.inspect(p, "-L ") }
func (s *shellClient) Lstat(p string) (os.FileInfo, error) { return s.inspect(p, "") }
func (s *shellClient) RealPath(p string) (string, error) {
	return s.output("readlink -en -- " + quoteShell(p))
}
func (s *shellClient) ReadLink(p string) (string, error) {
	return s.output("readlink -n -- " + quoteShell(p))
}

// download and upload use shell redirection to keep file data off argv.
func (s *shellClient) download(p string, w io.Writer) error {
	return s.run("cat < "+quoteShell(p), nil, w)
}
func (s *shellClient) upload(p string, r io.Reader) error {
	q := quoteShell(p)
	return s.run("umask 077; set -C; exec 3> "+q+" || exit 1; cat >&3 || { rm -f -- "+q+"; exit 1; }", r, nil)
}

// Rename checks the source because GNU mv -n reports success even when
// another writer created the destination first.
func (s *shellClient) Rename(a, b string) error {
	q := quoteShell(a)
	return s.run("mv -nT -- "+q+" "+quoteShell(b)+" && ! test -e "+q+" && ! test -L "+q, nil, nil)
}

// PosixRename publishes a checked overwrite without following a directory link.
func (s *shellClient) PosixRename(a, b string) error {
	return s.run("mv -fT -- "+quoteShell(a)+" "+quoteShell(b), nil, nil)
}
func (s *shellClient) Link(a, b string) error {
	return s.run("ln -T -- "+quoteShell(a)+" "+quoteShell(b), nil, nil)
}
func (s *shellClient) Symlink(a, b string) error {
	return s.run("ln -sT -- "+quoteShell(a)+" "+quoteShell(b), nil, nil)
}
func (s *shellClient) Mkdir(p string) error  { return s.run("mkdir -- "+quoteShell(p), nil, nil) }
func (s *shellClient) Remove(p string) error { return s.run("rm -- "+quoteShell(p), nil, nil) }
func (s *shellClient) RemoveDirectory(p string) error {
	return s.run("rmdir -- "+quoteShell(p), nil, nil)
}
func (s *shellClient) Chmod(p string, m os.FileMode) error {
	return s.run(fmt.Sprintf("chmod %o -- %s", m.Perm(), quoteShell(p)), nil, nil)
}
func (s *shellClient) Chtimes(p string, _, stamp time.Time) error {
	return s.run(fmt.Sprintf("touch -m -d @%d -- %s", stamp.Unix(), quoteShell(p)), nil, nil)
}
