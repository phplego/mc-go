// Package shell owns one interactive shell per file manager session.
package shell

import (
	"bufio"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// Bash reads the integration from a pipe, without installing a user rc file.
//
//go:embed bash.sh
var bashScript string

//go:embed zsh.zsh
var zshScript string

//go:embed fish.fish
var fishScript string

// Line uses a byte offset, as Bash Readline does. Convert at the socket
// boundary for editors that count Unicode characters.
type Line struct {
	Text  string
	Point int
}

// Shell keeps the terminal stream separate from the shell control channel.
// Only the foreground event loop reads state or sends editor requests.
type Shell struct {
	master, control *os.File
	send            *os.File // Fish reads fd 3, the other shells use the control socket.
	input           *bufio.Reader
	cmd             *exec.Cmd
	done            chan struct{}
	Dir             string
	ready, shown    bool
	draft           Line
	prompt          string
	promptChanged   bool
	name            string
	mu              sync.Mutex
	output          io.Writer
}

// Start creates a controlling terminal for job control and passes the child
// a pipe on fd 3 and a control socket on fd 4. Fish keeps reading the pipe
// after startup. Bash and Zsh consume only their startup script from it.
func Start(path, dir string, size *pty.Winsize) (*Shell, error) {
	var script string
	cmd := exec.Command(path)
	name := filepath.Base(path)
	switch name {
	case "bash":
		script = bashScript
		cmd.Args = append(cmd.Args, "--rcfile", "/dev/fd/3", "-i")
	case "zsh":
		// -g keeps the space-prefixed bootstrap out of history. Zsh
		// has no --rcfile option and must load its own startup files.
		script = zshScript
		cmd.Args = append(cmd.Args, "-Z", "-g", "-i")
	case "fish":
		cmd.Args = append(cmd.Args, "-i", "--init-command", "set -g __mc_csi_u 1; "+fishScript)
	default:
		return nil, fmt.Errorf("unsupported shell: %s", name)
	}
	rc, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	// Fish's read builtin needs a file redirection rather than <&4.
	// Its inline init leaves fd 3 free as a dedicated input pipe.
	if name != "fish" {
		_, err = w.WriteString(script)
		w.Close()
		if err != nil {
			return nil, err
		}
	} else {
		defer func() {
			if w != nil {
				w.Close()
			}
		}()
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	for _, fd := range pair {
		unix.CloseOnExec(fd)
	}
	// Go can interrupt a blocked control write only on a pollable socket.
	// Keep the child's end blocking so its read builtin sees complete fields.
	if err := unix.SetNonblock(pair[0], true); err != nil {
		unix.Close(pair[0])
		unix.Close(pair[1])
		return nil, err
	}
	control := os.NewFile(uintptr(pair[0]), "mc-go")
	child := os.NewFile(uintptr(pair[1]), "shell")
	cmd.Dir = dir
	cmd.ExtraFiles = []*os.File{rc, child}
	cmd.Env = append(cmd.Environ(), fmt.Sprintf("MC_SID=%d", os.Getpid()))
	master, err := pty.StartWithSize(cmd, size)
	child.Close()
	if err != nil {
		control.Close()
		return nil, err
	}
	s := &Shell{
		name: name, master: master, control: control, send: control,
		input: bufio.NewReader(control), cmd: cmd, done: make(chan struct{}),
	}
	if name == "fish" {
		s.send = w
		w = nil // Shell.Close now owns the pipe.
	}
	go s.wait()
	// PTY setup uses File.Fd, which disables interruptible I/O. Reopen
	// the descriptor with O_NONBLOCK already set so even resizing via Fd
	// leaves reads interruptible when Close hangs up an idle shell.
	fd, err := unix.FcntlInt(master.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		s.Close()
		return nil, err
	}
	if err = unix.SetNonblock(fd, true); err != nil {
		unix.Close(fd)
		s.Close()
		return nil, err
	}
	s.master = os.NewFile(uintptr(fd), master.Name())
	master.Close()
	go s.forward()
	if name == "zsh" {
		if _, err := s.master.WriteString(" source /dev/fd/3\r"); err != nil {
			s.Close()
			return nil, err
		}
	}
	if _, err = s.expect('P'); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// wait also wakes a blocked poll if a background process inherited fd 4.
func (s *Shell) wait() {
	s.cmd.Wait()
	unix.Shutdown(int(s.control.Fd()), unix.SHUT_RD)
	close(s.done)
}

// Close hangs up the terminal and reaps the child even if it ignores SIGHUP.
func (s *Shell) Close() {
	s.master.Close()
	select {
	case <-s.done:
	case <-time.After(time.Second):
		s.cmd.Process.Kill()
		<-s.done
	}
	if s.send != s.control {
		s.send.Close()
	}
	s.control.Close()
}

// event reads one complete control record. Command output never participates
// in this protocol, even if a program prints a perfect copy of the prompt.
func (s *Shell) event(returnToPanels bool) (byte, string, error) {
	msg, err := s.input.ReadString(0)
	if err != nil {
		return 0, "", err
	}
	if len(msg) < 2 {
		return 0, "", errors.New("empty shell control message")
	}
	data := msg[1 : len(msg)-1]
	switch msg[0] {
	case 'P':
		// Acknowledge the boundary only after the last command bytes
		// have reached the main screen. The shell can now print its prompt.
		if returnToPanels {
			s.display(nil)
		}
		if _, err := s.send.WriteString("+"); err != nil {
			return 0, "", err
		}
		s.ready = true
		s.promptChanged = true
		s.Dir = data
	case 'R':
		s.Dir = data
	case 'E':
		return 0, "", fmt.Errorf("shell could not change directory from %s", data)
	}
	return msg[0], data, nil
}

// expect bounds the handshake, never the lifetime of a running command.
// A custom rc file can disable editing or replace a binding.
func (s *Shell) expect(kind byte) (string, error) {
	for {
		ok, err := s.poll(false, 5000)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errors.New("Shell integration did not respond")
		}
		k, data, err := s.event(false)
		if err != nil || k == kind {
			return data, err
		}
	}
}

// poll watches the control socket and optionally the real terminal.
// No goroutine may keep reading keystrokes after tcell resumes ownership.
func (s *Shell) poll(keyboard bool, timeout int) (bool, error) {
	if s.input.Buffered() > 0 {
		return true, nil
	}
	fds := [2]unix.PollFd{{Fd: int32(s.control.Fd()), Events: unix.POLLIN}, {Fd: -1, Events: unix.POLLIN}}
	if keyboard {
		fds[1].Fd = int32(os.Stdin.Fd())
	}
	for {
		_, err := unix.Poll(fds[:], timeout)
		if err != unix.EINTR {
			return fds[0].Revents != 0, err
		}
	}
}

// Busy consumes prompt notifications that arrived while panels were open.
func (s *Shell) Busy() (bool, error) {
	for {
		ok, err := s.poll(false, 0)
		if !ok || err != nil {
			return !s.ready, err
		}
		if _, _, err = s.event(false); err != nil {
			return false, err
		}
	}
}

// changeDir asks the shell for a fresh prompt after cd. A line editor binding
// alone would redraw the cached prompt with the old working directory.
// Submit only an acknowledged empty buffer so the draft stays out of history.
func (s *Shell) changeDir(dir string) error {
	if err := s.load(dir, Line{}); err != nil {
		return err
	}
	if _, err := s.master.WriteString("\r"); err != nil {
		return err
	}
	s.shown = false
	s.ready = false
	_, err := s.expect('P')
	return err
}

// load changes directory and restores the draft without adding a history entry.
func (s *Shell) load(dir string, line Line) error {
	if strings.ContainsRune(dir, 0) || strings.ContainsRune(line.Text, 0) {
		return errors.New("NUL in shell input")
	}
	// Start the reader before sending the payload. Large drafts can exceed
	// the socket buffer, and a disabled line editor binding must not block us.
	if _, err := s.master.WriteString("\x1b[98~"); err != nil {
		return err
	}
	if err := s.send.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	defer s.send.SetWriteDeadline(time.Time{})
	// ZLE and Fish count characters, whereas Readline counts bytes.
	if s.name != "bash" {
		line.Point = utf8.RuneCountInString(line.Text[:min(max(line.Point, 0), len(line.Text))])
	}
	if _, err := fmt.Fprintf(s.send, "%s%c%d%c%s%c", dir, 0, line.Point, 0, line.Text, 0); err != nil {
		return err
	}
	_, err := s.expect('R')
	return err
}

// save asks the editor for its actual buffer, including edits made by completion.
func (s *Shell) save() (Line, error) {
	if _, err := s.master.WriteString("\x1b[99~"); err != nil {
		return Line{}, err
	}
	data, err := s.expect('L')
	if err != nil {
		return Line{}, err
	}
	pos, text, _ := strings.Cut(data, ":")
	// Fish's commandline adds exactly one newline after the buffer.
	if s.name == "fish" {
		text = strings.TrimSuffix(text, "\n")
	}
	point, err := strconv.Atoi(pos)
	if s.name != "bash" {
		// Convert without allocating a separate rune slice.
		for i := range text {
			if point == 0 {
				return Line{text, i}, err
			}
			point--
		}
		point = len(text)
	}
	return Line{text, point}, err
}
