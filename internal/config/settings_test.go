package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestUserFiles verifies that the user's bindings replace the built-in keys.
func TestUserFiles(t *testing.T) {
	t.Setenv("MC_SKIN", "")
	t.Setenv("MC_KEYMAP", "")
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	dir := filepath.Join(root, "mc")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"ini":        "[Midnight-Commander]\nskin=dark\n[Layout]\nmessage_visible=false",
		"mc.keymap":  "[filemanager]\nCopy = f11\nMove = f5",
		"mc.menu":    "x   Show file\n    cat %f\n",
		"mc.ext.ini": "[zip]\nShell=.zip\nShellIgnoreCase=true\nOpen=%cd %p/uzip://",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load()
	if err != nil || c.Skin != "dark" || c.Hints {
		t.Fatal(c, err)
	}
	for from, to := range map[tcell.Key]tcell.Key{tcell.KeyF11: tcell.KeyF5, tcell.KeyF5: tcell.KeyF6, tcell.KeyF6: 0} {
		if c.Map(tcell.NewEventKey(from, 0, 0)).Key() != to {
			t.Fatal(from, to)
		}
	}
	t.Setenv("MC_SKIN", "gotar")
	if env, err := Load(); err != nil || env.Skin != "gotar" {
		t.Fatal(env.Skin, err)
	}
	if c.Command("file.ZIP", "Open") != "%cd %p/uzip://" {
		t.Fatal("extension")
	}
	m, err := ReadMenu(c.Menu)
	if err != nil || len(m) != 1 || m[0].Script != "cat %f\n" {
		t.Fatal(m, err)
	}
}

// TestSaveSetup checks a round trip through the shared MC profile.
func TestSaveSetup(t *testing.T) {
	t.Setenv("MC_SKIN", "")
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.Mkdir(filepath.Join(root, "mc"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "mc", "ini")
	original := "[Midnight-Commander]\nuse_internal_edit=true\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.DropMenus, c.SafeDelete, c.Navigate, c.ConfirmExit = true, true, true, true
	c.CommandPrompt, c.KeyBar = false, false
	c.VerticalSize, c.HorizontalSize = 39, 11
	c.Editor = false
	c.HideDotFiles = true
	c.Skin = "gotar"
	c.Editing.TabSize, c.Editing.WrapLength = 4, 65
	c.Editing.SaveMode, c.Editing.BackupExt = 2, ".prev"
	c.Editing.AutoIndent, c.Editing.ConfirmSave = true, false
	c.Editing.CheckNewline, c.Editing.GroupUndo = true, false
	if err = c.Save(); err != nil {
		t.Fatal(err)
	}
	next, err := Load()
	if err != nil || next.Editor || !next.Viewer || !next.HideDotFiles || next.Skin != "gotar" {
		t.Fatal(next, err)
	}
	if next.Editing != c.Editing {
		t.Fatal(next.Editing, c.Editing)
	}
	if next.VerticalSize != 39 || next.HorizontalSize != 11 {
		t.Fatal(next.Layout)
	}
	if !next.DropMenus || !next.SafeDelete || !next.Navigate || !next.ConfirmExit || next.CommandPrompt || next.KeyBar {
		t.Fatal(next)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "use_internal_edit=false") {
		t.Fatal(string(data), err)
	}
}

// TestSharedINI simulates two open sessions and an external edit. Saving one
// preference must not normalize defaults or revert the other session's work.
func TestSharedINI(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	path, err := EditPath("ini")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "dotfile")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	const seed = "# comment\n[Midnight-Commander]\nuse_internal_edit=1\nnum_history_items_recorded=7\nfilepos_max_saved_entries=42\n[Layout]\nkeybar_visible=1\n[Other]\ncmd = echo x=y"
	if err := os.WriteFile(target, []byte(seed), 0640); err != nil {
		t.Fatal(err)
	}
	a, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if a.FilePositionLimit != 42 {
		t.Fatal(a.FilePositionLimit)
	}
	b, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	const extra = "\n# added after opening\n"
	if err := os.WriteFile(target, []byte(seed+extra), 0600); err != nil {
		t.Fatal(err)
	}
	a.Editor = false
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b.KeyBar = false
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	a.Navigate = true
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(seed+extra, "=1\n", "=false\n") + "[Panels]\nnavigate_with_arrows=true\n"
	if data, err := os.ReadFile(target); err != nil || string(data) != want {
		t.Fatalf("%q: %v", data, err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0640 {
		t.Fatal("profile mode changed", err)
	}
	if _, err := os.Readlink(path); err != nil {
		t.Fatal(err)
	}
}

// TestFreshProfile verifies that a launch override alone does not create ini.
func TestFreshProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Viewer = false
	c.MarkClean()
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "mc", "ini")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	c.Editing.TabSize = 4
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "[Midnight-Commander]\neditor_tab_spacing=4\n" {
		t.Fatalf("%q: %v", data, err)
	}
}

// TestLocalHotlist preserves quoted spaces and exposes SFTP entries.
func TestLocalHotlist(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.Mkdir(filepath.Join(root, "mc"), 0700); err != nil {
		t.Fatal(err)
	}
	data := "GROUP \"work\"\n  ENTRY \"Source files\" URL \"/my project\"\nENDGROUP\nENTRY \"Remote\" URL \"sftp://host\"\n"
	if err := os.WriteFile(filepath.Join(root, "mc", "hotlist"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := Hotlist()
	if err != nil || len(tree.Bookmarks()) != 2 || tree.Bookmarks()[1].Path != "sftp://host" {
		t.Fatal(tree, err)
	}
	work := tree.Children[0]
	if work.Name != "work" || work.Parent != tree || len(work.Children) != 1 || work.Children[0].Path != "/my project" || work.Children[0].Name != "Source files" {
		t.Fatal(work)
	}
}

// TestConfirmationOverrides honors explicit MC preferences.
func TestConfirmationOverrides(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.Mkdir(filepath.Join(root, "mc"), 0700); err != nil {
		t.Fatal(err)
	}
	data := "[Midnight-Commander]\nconfirm_overwrite=false\nconfirm_delete=false\n"
	if err := os.WriteFile(filepath.Join(root, "mc", "ini"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || c.ConfirmDelete || c.ConfirmOverwrite {
		t.Fatal(c, err)
	}
	c.ConfirmDelete, c.ConfirmOverwrite = true, true
	c.ShowBackups, c.SI, c.Mix, c.QuickSearch = false, true, true, 1
	c.Preallocate, c.SafeOverwrite, c.AskFilename = true, true, true
	if err = c.Save(); err != nil {
		t.Fatal(err)
	}
	next, err := Load()
	if err != nil || !next.ConfirmDelete || !next.ConfirmOverwrite || next.Options != c.Options || !next.Preallocate || !next.SafeOverwrite || !next.AskFilename {
		t.Fatal(next, err)
	}
}

// TestHotlistProfile preserves unsupported entries while editing the shared tree.
func TestHotlistProfile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, "mc"), 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "mc", "hotlist")
	data := `# notes
GROUP "Sources"
  ENTRY "Remote" URL "unknown://host"
  ENTRY "Private" URL "sftp://user:password@host"
  ENTRY "Docs" URL "docs"
ENDGROUP
`
	if err := os.WriteFile(source, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := Hotlist()
	if err != nil {
		t.Fatal(err)
	}
	group := tree.Bookmarks()[0]
	name := `Docs "A" \ B`
	group.Bookmarks()[0].Name = name
	if err := group.SaveHotlist(); err != nil {
		t.Fatal(err)
	}
	copy, err := os.ReadFile(source)
	if err != nil || string(copy) != strings.Replace(data, `"Docs"`, `"Docs \"A\" \\ B"`, 1) {
		t.Fatal(string(copy), err)
	}
	tree, err = Hotlist()
	if err != nil || tree.Bookmarks()[0].Bookmarks()[0].Name != name {
		t.Fatal(tree, err)
	}
	tree.Children = nil
	if err := tree.SaveHotlist(); err != nil {
		t.Fatal(err)
	}
	tree, err = Hotlist()
	if err != nil || len(tree.Children) != 0 {
		t.Fatal(tree, err)
	}
	if orig, err := os.ReadFile(source); err != nil || len(orig) != 0 {
		t.Fatal(string(orig), err)
	}
}

// TestSaveDiff leaves pending panel preferences and unrelated profile keys
// untouched when closing mcdiff, even if another process updated the file.
func TestSaveDiff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := EditPath("ini")
	if err != nil {
		t.Fatal(err)
	}
	const ini = "[DiffView]\nshow_numbers=true\ntab_size=3\ndiff_ignore_case=true\n"
	if err := os.WriteFile(path, []byte(ini), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || !c.Diff.Numbers || c.Diff.Tab != 3 || !c.Diff.IgnoreCase {
		t.Fatal(c.Diff, err)
	}
	c.HideDotFiles = !c.HideDotFiles
	next := c.Diff
	next.Tab = 4
	if err := os.WriteFile(path, []byte(ini+"other=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveDiff(next); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != strings.Replace(ini, "tab_size=3", "tab_size=4", 1)+"other=1\n" {
		t.Fatal(string(data), err)
	}
}

// TestPanelizeProfile checks that saving commands preserves unrelated profile
// entries and shell escapes across removal and a second startup.
func TestPanelizeProfile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := EditPath("ini")
	if err != nil {
		t.Fatal(err)
	}
	const header = "[Other]\nkeep=yes\n"
	if err = os.WriteFile(path, []byte(header+"[Panelize]\nOld=ls\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || len(c.Panelize) != 1 || c.Panelize["Old"] != "ls" {
		t.Fatal(err, c.Panelize)
	}
	delete(c.Panelize, "Old")
	const cmd = `find . -name \*.go -print`
	c.Panelize["Go files"] = cmd
	if err = c.Save(); err != nil {
		t.Fatal(err)
	}
	c, err = Load()
	if err != nil || len(c.Panelize) != 1 || c.Panelize["Go files"] != cmd {
		t.Fatal(err, c.Panelize)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(raw), header) {
		t.Fatal(err, string(raw))
	}
}

// TestSpellLanguage checks the shared Misc key across restarts.
func TestSpellLanguage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := Load()
	want := "en"
	if runtime.GOOS == "darwin" {
		want = ""
	}
	if err != nil || c.SpellLanguage != want {
		t.Fatal(c.SpellLanguage, err)
	}
	for _, lang := range []string{"en_GB", "NONE"} {
		c.SpellLanguage = lang
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
		c, err = Load()
		if err != nil || c.SpellLanguage != lang {
			t.Fatal(c.SpellLanguage, err)
		}
	}
}
