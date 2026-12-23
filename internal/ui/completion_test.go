package ui

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCompletionCommonPrefix checks the first completion step when two names
// share a prefix, then exposes the candidates for the chooser.
func TestCompletionCommonPrefix(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha", "alpine", "space name", "sub"} {
		if name == "sub" {
			if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f := CommandField("echo al")
	if !f.Complete(dir) || f.Value() != "echo alp" {
		t.Fatalf("common prefix: %q", f.Value())
	}
	if f.Complete(dir) || f.Value() != "echo alp" {
		t.Fatalf("ambiguous completion changed unexpectedly: %q", f.Value())
	}
	choices := f.CompletionChoices()
	if len(choices) != 2 || choices[0] != "alpha" || choices[1] != "alpine" {
		t.Fatalf("completion choices: %v", choices)
	}
	if !f.ApplyCompletion(choices[1]) || f.Value() != "echo alpine" {
		t.Fatalf("chosen completion: %q", f.Value())
	}
	f = CommandField("echo space\\ ")
	if !f.Complete(dir) || f.Value() != "echo space\\ name" {
		t.Fatalf("escaped space: %q", f.Value())
	}
	f = CommandField("echo sub/")
	if f.Complete(dir) {
		t.Fatalf("empty subdirectory unexpectedly completed: %q", f.Value())
	}
}

// TestCompletionSpecialWords keeps shell variables and home-relative paths
// as text, while still completing their names from the current environment.
func TestCompletionSpecialWords(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "sample-note"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MC_COMPLETION_TEST", "1")
	t.Setenv("HOME", home)
	f := CommandField("echo $MC_COMPLETION_TES")
	if !f.Complete(dir) || f.Value() != "echo $MC_COMPLETION_TEST" {
		t.Fatalf("environment completion: %q", f.Value())
	}
	f = CommandField("echo ~/sample-")
	if !f.Complete(dir) || f.Value() != "echo ~/sample-note" {
		t.Fatalf("home completion: %q", f.Value())
	}
}

// TestCommandCompletion uses a private PATH entry, so command completion is
// independent of the host's installed programs and shell configuration.
func TestCommandCompletion(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"sample-test", "sample-tool"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	old := os.Getenv("PATH")
	t.Setenv("PATH", dir)
	defer os.Setenv("PATH", old)
	f := CommandField("sample-")
	if !f.Complete(dir) || f.Value() != "sample-t" {
		t.Fatalf("command prefix: %q", f.Value())
	}
}
