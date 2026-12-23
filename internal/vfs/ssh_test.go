package vfs

import (
	"os"
	"slices"
	"testing"
)

// TestSSHAddress keeps remote paths out of the command and credentials out of titles.
func TestSSHAddress(t *testing.T) {
	base, dir, args, err := sshArgs("/sftp://me@[::1]:2222/a%20b")
	if err != nil || base != "/sftp://me@[::1]:2222" || dir != "/a b" || !slices.Equal(args[len(args)-8:], []string{"-l", "me", "-p", "2222", "-s", "--", "::1", "sftp"}) {
		t.Fatal(base, dir, args, err)
	}
	for _, bad := range []string{"", "-F", "me:password@host", "host:0", "host:65536", "host:notaport"} {
		if _, _, _, err := sshArgs(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// TestSSHSubsystem runs a local OpenSSH subsystem without a network listener.
// The stub also verifies the arguments passed to the real ssh executable.
func TestSSHSubsystem(t *testing.T) {
	if _, err := os.Stat("/usr/lib/openssh/sftp-server"); err != nil {
		t.Skip("OpenSSH sftp-server unavailable")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("TEST_ROOT", dir)
	if err := os.WriteFile(dir+"/ssh", []byte(`#!/bin/sh
case "$*" in
  *"-s -- example sftp") exec /usr/lib/openssh/sftp-server -d "$TEST_ROOT" ;;
  *) exit 1 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	r, home, err := Connect("example")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	files, err := r.ReadDir(home)
	if err != nil || home != dir || len(files) != 1 || files[0].Name() != "ssh" {
		t.Fatal(home, files, err)
	}
}

// TestRemoteDelete exercises both a selected symlink and a nested cycle.
// The first refusal must leave the complete tree available for a retry.
func TestRemoteDelete(t *testing.T) {
	if _, err := os.Stat("/usr/lib/openssh/sftp-server"); err != nil {
		t.Skip("OpenSSH sftp-server unavailable")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	if err := os.WriteFile(root+"/ssh", []byte("#!/bin/sh\nexec /usr/lib/openssh/sftp-server\n"), 0700); err != nil {
		t.Fatal(err)
	}
	r, _, err := Connect("test")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	tree := root + "/dir"
	if err := os.MkdirAll(tree+"/nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, tree+"/nested/outside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(tree, root+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(root+"/link", false); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(tree, false); err != ErrNotEmpty {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tree + "/nested/outside"); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(tree, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tree); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat(root + "/ssh"); err != nil {
		t.Fatal("followed directory symlink", err)
	}
}

// TestShellAddress ensures a shell link requests a remote command rather
// than the SFTP subsystem, even when both protocols share the same host.
func TestShellAddress(t *testing.T) {
	base, dir, args, err := sshArgs("/sh://me@example/tmp")
	if err != nil || base != "/sh://me@example" || dir != "/tmp" || slices.Contains(args, "-s") {
		t.Fatal(base, dir, args, err)
	}
}
