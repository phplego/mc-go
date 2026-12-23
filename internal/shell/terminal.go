package shell

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// ErrBusy prevents a panel command from becoming input to a foreground job.
var ErrBusy = errors.New("The shell is already running a command")

// forward drains output even behind the panels so a verbose job can finish.
// Wait outside the lock, then choose the destination and read in one step.
// This prevents a delayed read from crossing a screen switch.
func (s *Shell) forward() {
	raw, err := s.master.SyscallConn()
	if err != nil {
		return
	}
	var n int
	for {
		err = raw.Read(func(fd uintptr) bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			var readErr error
			n, readErr = s.drain(fd)
			// Ask the runtime to wait only when the PTY is empty.
			return readErr != unix.EAGAIN
		})
		if err != nil || n <= 0 {
			return
		}
	}
}

// drain consumes queued bytes without waiting. Read one chunk per lock.
// Bound each pass so continuous output cannot starve the keyboard.
func (s *Shell) drain(fd uintptr) (int, error) {
	var buf [32768]byte
	n, err := unix.Read(int(fd), buf[:])
	for err == unix.EINTR {
		n, err = unix.Read(int(fd), buf[:])
	}
	if n > 0 && s.output != nil {
		s.output.Write(buf[:n])
	}
	return n, err
}

// display flushes queued PTY bytes to their original destination before
// switching screens. Prompt notifications travel over a separate socket.
func (s *Shell) display(out io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drain(s.master.Fd())
	s.output = out
}

// resize keeps interactive programs inside the PTY at the real terminal
// size. Setting the PTY size signals its foreground process group.
func (s *Shell) resize(ch <-chan os.Signal) {
	for range ch {
		pty.InheritSize(os.Stdin, s.master)
	}
}

// Enter keeps the two command lines independent on macOS, where MC
// leaves the panel draft untouched during interactive shell visits.
func (s *Shell) Enter(dir string, line Line, execute bool) (Line, error) {
	if runtime.GOOS != "darwin" || execute {
		return s.attach(dir, line, execute)
	}
	draft, err := s.attach(dir, s.draft, false)
	s.draft = draft
	return line, err
}

// attach connects the real keyboard to the shell. An explicit panel command
// returns at the next prompt. An interactive visit lasts until Ctrl+O.
// A running job can be reattached, but must never receive a draft or cd.
func (s *Shell) attach(dir string, line Line, execute bool) (Line, error) {
	busy, err := s.Busy()
	if err != nil {
		return line, err
	}
	if busy && execute {
		return line, ErrBusy
	}
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return line, err
	}
	defer term.Restore(fd, state)
	changes := make(chan os.Signal, 1)
	signal.Notify(changes, syscall.SIGWINCH)
	defer close(changes)
	defer signal.Stop(changes)
	go s.resize(changes)
	pty.InheritSize(os.Stdin, s.master)
	if !busy && dir != "" && dir != s.Dir {
		if err := s.changeDir(dir); err != nil {
			return line, err
		}
	}
	// The terminal restores the main cursor when tcell leaves the
	// alternate screen. Start below the command that launched mc-go.
	if !busy && !s.shown {
		os.Stdout.WriteString("\r\n")
		// Fish keeps its prompt between edits. On macOS the terminal
		// also needs a prompt for the first echo of a panel command.
		if s.name == "fish" || runtime.GOOS == "darwin" && execute {
			prompt, err := s.PanelPrompt(dir)
			if err != nil {
				return line, err
			}
			os.Stdout.WriteString(prompt)
		}
		s.shown = true
	}
	s.display(os.Stdout)
	defer s.display(nil)

	if !busy {
		// A virtual panel has no local directory. Keep the current one
		// and reserve an empty directory for hidden prompt capture.
		if dir == "" {
			dir = s.Dir
		}
		// Homebrew MC echoes the panel command before the line editor
		// redraws it. Only the line editor submits it to the shell.
		if runtime.GOOS == "darwin" && execute {
			os.Stdout.WriteString(terminalControls.ReplaceAllString(line.Text, "") + "\r\n")
		}
		if err = s.load(dir, line); err != nil {
			return line, err
		}
		if execute {
			if _, err = s.master.WriteString("\r"); err != nil {
				return line, err
			}
			s.ready = false
			// Submitting a panel command replaces any interactive draft.
			s.draft = Line{}
			line = Line{}
		}
	}
	var buf [4096]byte
	for {
		control, err := s.poll(true, -1)
		if err != nil {
			return line, err
		}
		if control {
			if _, _, err = s.event(execute); err != nil {
				return line, err
			}
			if execute && s.ready {
				// A panel command can end without a newline. Preserve its
				// last line when the editor next redraws the prompt.
				s.shown = false
				return Line{}, nil
			}
			continue
		}
		n, err := os.Stdin.Read(buf[:])
		if err != nil {
			return line, err
		}
		input := buf[:n]
		// Ctrl+O belongs to the file manager even when the shell is waiting for
		// a program. Forward preceding bytes, including Ctrl+C, unchanged.
		before, _, toggle := bytes.Cut(input, []byte{15})
		if len(before) > 0 {
			if _, err = s.master.Write(before); err != nil {
				return line, err
			}
			if bytes.ContainsAny(before, "\r\n") {
				s.ready = false
				line = Line{}
			}
		}
		if toggle {
			if !s.ready {
				return line, nil
			}
			// Readline clears the line before invoking a binding. Leave the
			// visible prompt intact while taking the snapshot.
			s.display(nil)
			return s.save()
		}
	}
}
