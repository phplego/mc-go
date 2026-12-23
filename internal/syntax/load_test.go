package syntax

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstalledRules checks every installed definition, including aliases
// and catalog expressions that are rarely selected by automatic detection.
func TestInstalledRules(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	path, err := Source("Syntax")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("MC syntax catalog not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	names, err := Names()
	if err != nil || len(names) == 0 {
		t.Fatal(names, err)
	}
	for _, name := range names {
		h, err := Load("", "", name)
		if err != nil || h == nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*.syntax"))
	t.Logf("%d catalog entries, %d definition files", len(names), len(files))
	if _, err := Load("unknown.zzz", "", ""); err != nil {
		t.Fatal(err)
	}
}

// testRules installs a private definition so the tests do not depend on
// a particular release of MC or on the developer's personal catalog.
func testRules(t *testing.T, rules string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	path, err := UserCatalog()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"Syntax":      "file demo$ Demo ^#!demo\ninclude demo.syntax\n",
		"demo.syntax": rules,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDetection checks both automatic routes and a forced language choice.
func TestDetection(t *testing.T) {
	testRules(t, `caseinsensitive
define Special yellow blue bold
context default
    keyword whole IF Special
    keyword linestart #*\n green
context exclusive /\* \*/ red
`)
	for _, tc := range [][3]string{{"demo", "", ""}, {"other", "#!demo\n", ""}, {"other", "", "Demo"}} {
		h, err := Load(tc[0], tc[1], tc[2])
		if err != nil || h == nil {
			t.Fatal(tc, err)
		}
		text := "If iffy /*if*/ IF\n#hello\n"
		for pos, want := range map[int]Color{0: {"yellow", "blue", "bold"}, 3: {}, 8: {}, 10: {"red"}, 12: {}, 15: {"yellow", "blue", "bold"}, 18: {"green"}} {
			if got := h.At(text, pos); got != want {
				t.Errorf("at %d: got %v, want %v", pos, got, want)
			}
		}
	}
}

// TestLookahead invalidates a checkpoint even when the edit lies beyond it.
// Both successful and failed matches can depend on a later delimiter.
func TestLookahead(t *testing.T) {
	testRules(t, `context default
    keyword <*> yellow
context /\* \*/ red`)
	h, err := Load("demo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 1200)
	text := "<" + pad + "!"
	if got := h.At(text, 800); got[0] != "" {
		t.Fatal(got)
	}
	h.Invalidate(len(text) - 1)
	if got := h.At("<"+pad+">", 800); got[0] != "yellow" {
		t.Fatal(got)
	}
	h.Invalidate(0)
	for _, close := range []string{"*/", "* ", "*/"} {
		h.Invalidate(len(pad) + 3)
		text = "/*" + pad + close + "\n" + pad
		if got := h.At(text, len(text)-1); (got[0] == "red") != (close == "* ") {
			t.Fatal(close, got)
		}
	}
}

// TestInvalidRules ensures broken includes identify the source line.
func TestInvalidRules(t *testing.T) {
	for _, rules := range []string{"include demo.syntax", "context default\nkeyword whole", "keyword first red"} {
		testRules(t, rules)
		if _, err := Load("demo", "", ""); err == nil || !strings.Contains(err.Error(), "demo.syntax:") {
			t.Fatal(rules, err)
		}
	}
}

// TestPatterns distinguishes MC operators from ordinary regular expressions.
func TestPatterns(t *testing.T) {
	for _, tc := range []struct {
		rule, text string
		end        int
	}{
		{`\{ab\}\[012\]`, "b102!", 4},
		{`\{ab\}\[012\]`, "z12", -1},
		{`a\+b\*`, "a+b*", 4},
		{"@+@", "@a@b@", 3},
		{"<*>", "<a b>", 5},
		{"@*", "@foo @bar", 5},
	} {
		p := pattern{text: decode(tc.rule, true)}
		if tc.rule == "@*" {
			p.right = "abcdefghijklmnopqrstuvwxyz"
		}
		if got := p.match(&input{text: tc.text}, 0); got != tc.end {
			t.Errorf("%s in %s: got %d, want %d", tc.rule, tc.text, got, tc.end)
		}
	}
}
