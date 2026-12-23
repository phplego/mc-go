package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// testShell isolates the user's startup files and history from the real PTY.
func testShell(t *testing.T, name string) *Shell {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skip(name + " is not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HISTFILE", "/dev/null")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("LANG", "C.UTF-8")
	t.Setenv("ZDOTDIR", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_RUNTIME_DIR", home)
	s, err := Start(path, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// TestDraft checks that a directory and an unfinished command are data,
// even when they contain shell syntax, UTF-8, or literal line breaks.
func TestDraft(t *testing.T) {
	for _, name := range []string{"bash", "zsh", "fish"} {
		t.Run(name, func(t *testing.T) {
			s := testShell(t, name)
			dir := filepath.Join(s.Dir, "a '$(touch bad)\nb")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			line := Line{"echo привет: $(touch bad)\n\n", len("echo при")}
			if err := s.load(dir, line); err != nil {
				t.Fatal(err)
			}
			got, err := s.save()
			if err != nil || got != line || s.Dir != dir {
				t.Fatal(got, err, s.Dir)
			}
			if _, err := os.Stat(filepath.Join(dir, "bad")); !os.IsNotExist(err) {
				t.Fatal("draft executed")
			}
		})
	}
}

// TestPanelDirectory verifies that refreshing the prompt executes neither
// the previous draft nor a synthetic command that Up could later recall.
func TestPanelDirectory(t *testing.T) {
	s := testShell(t, "bash")
	dir := filepath.Join(s.Dir, "next")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.load("", Line{Text: "touch unwanted"}); err != nil {
		t.Fatal(err)
	}
	if err := s.changeDir(dir); err != nil || s.Dir != dir {
		t.Fatal(s.Dir, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "unwanted")); !os.IsNotExist(err) {
		t.Fatal("draft executed")
	}
	if _, err := s.master.WriteString("\x10"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.save(); err != nil || got.Text != "" {
		t.Fatal(got, err)
	}
}

// TestDetachedOutput writes more than a PTY can hold. Bash must reach
// the next prompt without a panel redraw or a second Ctrl+O.
func TestDetachedOutput(t *testing.T) {
	s := testShell(t, "bash")
	if _, err := s.master.WriteString("printf '%1048576s' x\r"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.expect('P'); err != nil {
		t.Fatal(err)
	}
}

// TestPanelPrompt reads the actual rendered string, including after cd.
// The counter detects accidental re-evaluation of PS1 by the file manager.
func TestPanelPrompt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TERM", "xterm-256color")
	dir := filepath.Join(home, "資料")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	rc := `unset HISTFILE
PS1='$(echo x >> "$HOME/count")header\n\[\e]0;title\a\]\[\e[31m\]\W\[\e(B\e[0m\]> '
`
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(rc), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Start("bash", home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, test := range []struct{ path, want string }{{home, "~> "}, {dir, "資料> "}, {dir, "資料> "}} {
		got, err := s.PanelPrompt(test.path)
		if err != nil || got != test.want {
			t.Fatalf("prompt %q, want %q: %v", got, test.want, err)
		}
	}
	if count, err := os.ReadFile(filepath.Join(home, "count")); err != nil || string(count) != "x\nx\n" {
		t.Fatalf("prompt evaluations %q: %v", count, err)
	}
}
