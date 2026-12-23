package config

import (
	"os"
	"path/filepath"
	"testing"

	"mc-go/internal/panel"
)

// TestConditionalMenu keeps addition and default conditions attached to the
// following label and evaluates them against the selected panel entries.
func TestConditionalMenu(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mc.menu")
	content := "+ f *.txt\nText files\n    true\n= f *.go\nGo files\n    true\nAlways\n    true\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := ReadMenu(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Addition != "f *.txt" || items[1].Default != "f *.go" {
		t.Fatalf("parsed conditions: %#v", items)
	}
	current := &panel.Panel{Rows: []panel.Entry{{Name: "notes.txt"}}}
	menu := MenuContext{Current: current, ShellPatterns: true}
	visible, focus := menu.VisibleMenu(items)
	if len(visible) != 3 || visible[0].Label != "Text files" || focus != -1 {
		t.Fatalf("txt menu: %#v, focus %d", visible, focus)
	}
	current.Rows[0].Name = "main.go"
	visible, focus = menu.VisibleMenu(items)
	if len(visible) != 2 || visible[0].Label != "Go files" || focus != 0 {
		t.Fatalf("go menu: %#v, focus %d", visible, focus)
	}
}

// TestMenuExpression follows MC's documented left-to-right operator order.
func TestMenuExpression(t *testing.T) {
	entry := &panel.Panel{Rows: []panel.Entry{{Name: "main.go"}}}
	menu := MenuContext{Current: entry, ShellPatterns: true}
	if !menu.menuExpression("f *.go | f *.txt & f main.go") {
		t.Fatal("expected left-to-right expression to match")
	}
	if menu.menuExpression("! f *.go") {
		t.Fatal("negated match unexpectedly succeeded")
	}
}

// TestPanelMenuTerms distinguishes the panel directory from the selected entry.
func TestPanelMenuTerms(t *testing.T) {
	left := &panel.Panel{Path: t.TempDir(), Rows: []panel.Entry{{Name: "a"}, {Name: "b", Marked: true}}}
	right := &panel.Panel{Path: "/tmp", Rows: []panel.Entry{{Name: "other"}}}
	if err := os.WriteFile(filepath.Join(left.Path, "run"), []byte(""), 0700); err != nil {
		t.Fatal(err)
	}
	menu := MenuContext{Current: left, Other: right, ShellPatterns: true}
	for _, expr := range []string{"t t", "F other", "D /tmp", "x run", "d " + left.Path, "f a & ! F a"} {
		if !menu.menuExpression(expr) {
			t.Errorf("did not match %q", expr)
		}
	}
}

// TestEditorMenuContext checks the editor's file and syntax independently
// of panel selection. Indentation must not break a shell here-document.
func TestEditorMenuContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "menu")
	const source = `shell_patterns=0
+ y Shell\ Script | f \.sh$
s   Insert template
    cat > %b <<EOF
    #!/bin/sh
    EOF
+ f \.go$
g   Go only
    true
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := ReadMenu(path)
	if err != nil {
		t.Fatal(err)
	}
	m := MenuContext{Current: &panel.Panel{Rows: []panel.Entry{{Name: "main.go"}}}, File: "build", Syntax: "Shell Script"}
	for _, syntax := range []string{"Shell Script", "unknown"} {
		m.Syntax = syntax
		visible, _ := m.VisibleMenu(items)
		if len(visible) != 1 || visible[0].Script != "cat > %b <<EOF\n#!/bin/sh\nEOF\n" {
			t.Fatalf("menu for %s: %#v", m.File, visible)
		}
		m.File = "build.sh"
	}
}

// TestSharedArchiveRule follows the escaped filename pattern and shared
// command section found in MC's installed tar.gzip rule.
func TestSharedArchiveRule(t *testing.T) {
	c := Settings{Extensions: []Section{
		{Name: "tar.gzip", Values: map[string]string{"Regex": `\\.t([gp]?z|ar\\.g?[zZ])$`, "Include": "tar.gz"}},
		{Name: "Include/tar.gz", Values: map[string]string{"Open": "%cd %p/utar://"}},
	}}
	for _, name := range []string{"file.tgz", "file.tar.gz"} {
		if got := c.Command(name, "Open"); got != "%cd %p/utar://" {
			t.Fatalf("%s: %q", name, got)
		}
	}
}

// TestExtensionPriority distinguishes disabled actions from omitted ones
// and checks that a shared handler replaces the matching section.
func TestExtensionPriority(t *testing.T) {
	c := Settings{Extensions: []Section{
		{Name: "Default", Values: map[string]string{"Open": "fallback", "Edit": "editor"}},
		{Name: "Make", Values: map[string]string{"Shell": "Makefile", "Open": "make"}},
		{Name: "Text", Values: map[string]string{"Shell": ".zip", "Regex": "[.]txt$", "RegexIgnoreCase": "true", "Include": "text", "Open": "ignored"}},
		{Name: "Include/text", Values: map[string]string{"Open": "text", "Edit": ""}},
	}}
	for name, want := range map[string]string{"Makefile": "make", "MyMakefile": "fallback", "file.TXT": "text", "file.zip": "fallback"} {
		if got := c.Command(name, "Open"); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	if c.Command("file.txt", "Edit") != "" || c.Command("Makefile", "Edit") != "editor" {
		t.Fatal("incorrect default inheritance")
	}
}

// TestExtensionProbe uses a local stub to count file invocations. Neither
// virtual members nor disabled type checks may inspect a local file.
func TestExtensionProbe(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("LOG", filepath.Join(dir, "calls"))
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("#!/bin/sh\necho called >> \"$LOG\"\necho ASCII\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := Settings{GuessType: true, Extensions: []Section{
		{Name: "binary", Values: map[string]string{"Type": "ELF", "Open": "binary"}},
		{Name: "text", Values: map[string]string{"Type": "ascii", "TypeIgnoreCase": "true", "Open": "text"}},
	}}
	path := filepath.Join(dir, "test")
	if c.Command(path, "Open") != "text" || c.Command("test", "Open") != "" {
		t.Fatal("wrong type filter")
	}
	c.GuessType = false
	if c.Command(path, "Open") != "" {
		t.Fatal("disabled type filter matched")
	}
	if data, err := os.ReadFile(os.Getenv("LOG")); err != nil || string(data) != "called\n" {
		t.Fatalf("probe count: %q %v", data, err)
	}
}
