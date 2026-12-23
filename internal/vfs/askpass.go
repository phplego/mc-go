package vfs

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
)

// AskPass runs on the terminal thread. Returning false cancels the handshake.
type AskPass func(address, question, kind string) (string, bool)

const askSocket = "MC_GO_ASKPASS_SOCKET"

// RunAskPass handles the short-lived helper process started by OpenSSH.
// Only the socket name travels in the environment. stdout belongs to ssh.
func RunAskPass() {
	socket := os.Getenv(askSocket)
	if socket == "" || len(os.Args) != 2 {
		return
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		os.Exit(1)
	}
	question := [2]string{os.Args[1], os.Getenv("SSH_ASKPASS_PROMPT")}
	var answer string
	if json.NewEncoder(conn).Encode(question) != nil || json.NewDecoder(conn).Decode(&answer) != nil {
		os.Exit(1)
	}
	fmt.Println(answer)
	os.Exit(0)
}

// askListener gives only this SSH process a private route back to the UI.
// The SFTP pipes remain exclusively binary, even when ssh has a controlling tty.
func askListener(cmd *exec.Cmd) (net.Listener, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "mc-go-ssh-*")
	if err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "ask")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	cmd.Env = append(cmd.Environ(), "SSH_ASKPASS="+exe, "SSH_ASKPASS_REQUIRE=force", askSocket+"="+socket)
	return listener, nil
}

// handshake lets OpenSSH ask multiple questions before the server greeting.
// Closing the listener wakes Accept for both key-only logins and failures.
func handshake(listener net.Listener, cmd *exec.Cmd, address string, ask AskPass, start func() (Client, error)) (Client, error) {
	if listener == nil {
		return start()
	}
	cancelled := false
	var client Client
	var err error
	done := make(chan struct{})
	go func() {
		client, err = start()
		listener.Close()
		close(done)
	}()
	for {
		c, e := listener.Accept()
		if e != nil {
			break
		}
		var q [2]string
		if json.NewDecoder(c).Decode(&q) == nil {
			reply, ok := ask(address, q[0], q[1])
			if ok {
				json.NewEncoder(c).Encode(reply)
			} else {
				cancelled = true
				cmd.Process.Kill()
			}
		}
		c.Close()
	}
	<-done
	if cancelled {
		return nil, fmt.Errorf("authentication cancelled")
	}
	return client, err
}
