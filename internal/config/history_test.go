package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestInputHistory uses a shared temporary profile and merges edits from two sessions.
func TestInputHistory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	path := filepath.Join(root, "mc", "history")

	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const other = "[unknown]\n# keep this\nextra=one\n\n"
	seed := other + "[" + ShellLink + "]\n1=two\n0=one\n"
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	open := func(limit int) *InputHistory {
		t.Helper()
		h, err := OpenHistory(limit)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a, b := open(2), open(2)
	if a.Last(ShellLink) != "two" {
		t.Fatal(a.Values(ShellLink))
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != seed {
		t.Fatal("read-only access changed history")
	}
	a.Add(ShellLink, "one")
	a.Add(FTPLink, "ftp://user:secret@host:21")
	a.Add(SFTPLink, "sftp://user:secret@x@host:22/path")
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b.Add(ShellLink, "user:secret@host:22")
	const command = " echo a=b\\c\nnext  "
	b.Add("cmdline", command)
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	h := open(2)
	if h.Last(FTPLink) != "ftp://user@host:21" {
		t.Fatal(h.Values(FTPLink))
	}
	if !slices.Equal(h.Values(ShellLink), []string{"one", "user@host:22"}) || h.Last(SFTPLink) != "sftp://user@host:22/path" || h.Last("cmdline") != command {
		t.Fatal(h.lists)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(data), other) || strings.Contains(string(data), "secret") {
		t.Fatal("invalid shared history", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("history permissions", err)
	}
	disabled := open(0)
	disabled.Add("cmdline", "ignored")
	if disabled.Enabled() || disabled.Last("cmdline") != "" || disabled.Save() != nil {
		t.Fatal("history disabled")
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if open(2).Last(ShellLink) != "" {
		t.Fatal("empty history retained old values")
	}
}

// TestRemoveHistory preserves values appended by another session while
// the user was deciding whether to clear the entries visible in this one.
func TestRemoveHistory(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	open := func() *InputHistory {
		h, err := OpenHistory(60)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := open()
	first.Add("test", "old")
	if err := first.Save(); err != nil {
		t.Fatal(err)
	}
	second := open()
	second.Add("test", "concurrent")
	if err := second.Save(); err != nil {
		t.Fatal(err)
	}
	first.Remove("test", slices.Clone(first.Values("test")))
	first.Add("test", "accepted")
	if err := first.Save(); err != nil {
		t.Fatal(err)
	}
	if got := open().Values("test"); !slices.Equal(got, []string{"concurrent", "accepted"}) {
		t.Fatal(got)
	}
}
