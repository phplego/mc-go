package vfs

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pkg/sftp"
)

// Remote shares a connection between its panel and background jobs.
type Remote struct {
	listings map[string]directorySnapshot
	Client
	Base       string
	cmd        *exec.Cmd
	users      int
	controlDir string
}

// RemotePath recognizes MC's absolute VFS paths as well as ordinary URLs.
func RemotePath(name string) bool {
	name = strings.TrimPrefix(name, "/")
	return strings.HasPrefix(name, "ftp://") || strings.HasPrefix(name, "sftp://") || strings.HasPrefix(name, "sh://")
}

// ServerPath addresses the server itself. In a path such as
// sftp://host/a.zip/uzip://note the archive owns the final component.
func ServerPath(name string) bool {
	return RemotePath(name) && strings.Count(name, "://") == 1
}

// RemoteBookmark excludes addresses with embedded passwords from the UI.
func RemoteBookmark(address string) bool {
	if !RemotePath(address) {
		return false
	}
	_, _, _, err := sshArgs(address)
	return err == nil
}

// sshArgs separates the server from the initial directory. Let OpenSSH apply
// user configuration, host verification and agent keys.
func sshArgs(address string) (string, string, []string, error) {
	if !RemotePath(address) {
		address = "sftp://" + address
	}
	u, err := url.Parse(strings.TrimPrefix(address, "/"))
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || u.RawQuery != "" || u.Fragment != "" {
		return "", "", nil, errors.New("expected [user@]host[:port][/directory]")
	}
	args := []string{"-T", "-oClearAllForwardings=yes", "-oForwardAgent=no"}
	if u.User != nil {
		if _, set := u.User.Password(); set || u.User.Username() == "" {
			return "", "", nil, errors.New("passwords are not allowed in SSH addresses")
		}
		args = append(args, "-l", u.User.Username())
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", "", nil, errors.New("invalid SSH port")
		}
		args = append(args, "-p", port)
	}
	if u.Scheme == "sh" {
		args = append(args, "--", u.Hostname(), "printf 1; exec cat >/dev/null")
	} else {
		args = append(args, "-s", "--", u.Hostname(), "sftp")
	}
	dir := u.Path
	u.Path, u.RawPath = "", ""
	return "/" + u.String(), dir, args, nil
}

// Connect opens a remote panel and resolves the server's login directory
// when no absolute path was specified. Failed handshakes leave no child behind.
func Connect(address string) (*Remote, string, error) {
	return ConnectInteractive(address, nil)
}

// ConnectInteractive uses the same OpenSSH configuration for keys and
// interactive authentication. Headless callers never prompt on the terminal.
func ConnectInteractive(address string, ask AskPass) (*Remote, string, error) {
	return ConnectWithOptions(address, ask, DefaultFTPOptions())
}

// ConnectWithOptions lets panels supply the current profile without changing
// the login policy of other connections in the process.
func ConnectWithOptions(address string, ask AskPass, options FTPOptions) (*Remote, string, error) {
	if strings.HasPrefix(strings.TrimPrefix(address, "/"), "ftp://") {
		return connectFTP(address, ask, options)
	}
	base, dir, args, err := sshArgs(address)
	if err != nil {
		return nil, "", err
	}
	// A private directory keeps multiplexed channels specific to this panel.
	var control, host, socket string
	if strings.HasPrefix(base, "/sh://") {
		control, err = os.MkdirTemp("", "mc-go-mux-*")
		if err != nil {
			return nil, "", err
		}
		defer func() {
			if control != "" {
				os.RemoveAll(control)
			}
		}()
		socket = filepath.Join(control, "c")
		server, _ := url.Parse(strings.TrimPrefix(base, "/"))
		host = server.Hostname()
		args = append([]string{"-M", "-S", socket, "-oControlPersist=no"}, args...)
	}
	mode := "-oBatchMode=yes"
	if ask != nil {
		mode = "-oBatchMode=no"
	}
	cmd := exec.Command("ssh", append([]string{mode, "-oNumberOfPasswordPrompts=1"}, args...)...)
	var listener net.Listener
	if ask != nil {
		listener, err = askListener(cmd)
		if err != nil {
			return nil, "", err
		}
		defer os.Remove(filepath.Dir(listener.Addr().String()))
		defer listener.Close()
	}
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, "", err
	}
	if err = cmd.Start(); err != nil {
		return nil, "", err
	}
	client, err := handshake(listener, cmd, address, ask, func() (Client, error) {
		if socket != "" {
			return startShell(host, socket, in, out)
		}
		c, err := sftp.NewClientPipe(out, in)
		if err != nil {
			return nil, err
		}
		return &sftpClient{c}, nil
	})
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		if message := strings.TrimSpace(diagnostic.String()); message != "" {
			err = errors.New(message)
		}
		return nil, "", fmt.Errorf("SSH: %w", err)
	}
	r := &Remote{Client: client, Base: base, cmd: cmd, users: 1, controlDir: control}
	control = ""
	if dir != "" {
		return r, dir, nil
	}
	dir, err = client.RealPath(".")
	if err != nil {
		r.Close()
		return nil, "", err
	}
	return r, dir, nil
}

// Retain keeps the transport alive if a panel disconnects during a job.
// The UI loop owns both Retain and Close. Workers only use the client.
func (r *Remote) Retain() { r.users++ }

// Close releases one owner and reaps the SSH process after the last one.
func (r *Remote) Close() {
	r.users--
	if r.users > 0 {
		return
	}
	r.Client.Close()
	if r.cmd != nil {
		r.cmd.Wait()
		if r.controlDir != "" {
			os.RemoveAll(r.controlDir)
		}
	}
}
