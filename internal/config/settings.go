package config

import (
	"bufio"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"mc-go/internal/editor"
	"mc-go/internal/panel"
	"mc-go/internal/profile"
	"mc-go/internal/vfs"

	"github.com/gdamore/tcell/v2"
)

// defaultSpellLanguage follows the Homebrew build without Aspell. An
// explicit language in the shared profile still enables the editor commands.
func defaultSpellLanguage() string {
	if runtime.GOOS == "darwin" {
		return ""
	}
	return "en"
}

// Layout groups preferences shared by terminal drawing and hit testing.
type Layout struct {
	// The console output strip is disabled in xterm, but Layout still displays its size.
	OutputLines int
	// A zero size follows the terminal midpoint on resize.
	VerticalSize, HorizontalSize int

	Hints, KeyBar, CommandPrompt, MenuBar, FreeSpace, Horizontal bool
	ConfirmHistory                                               bool
	MiniInfo, FileTypes, PermissionMode, Shadows                 bool
}

// Settings contains the options used by the two-panel file manager.
type Settings struct {
	SpellLanguage string
	SingleEsc     bool
	EscTimeout    int // Microseconds, as in old_esc_mode_timeout.
	// MC uses this shared preference to expire idle connections.
	VFSTimeout                                    int
	ClearBeforeExec, OutputStartsShell            bool
	PauseAfterRun                                 int // 0 never, 1 dumb terminals only, 2 always.
	ConfirmViewDir, PreserveAttributes            bool
	EditorThreshold                               string
	AutoSavePanels                                bool
	AlternatePlusMinus, OnlyLeadingPlusMinus      bool
	ShowCompletions                               bool
	ViewerEOF                                     string
	SelectFlags                                   int // [Panels] files only, case sensitivity and shell patterns.
	ViewerWrap                                    bool
	ViewerPosition                                bool
	AutoSave                                      bool
	Colors                                        string
	StickChars, Slow                              bool
	Monochrome                                    bool
	Diff                                          DiffOptions
	saved                                         []option
	Verbose, ComputeTotals, Classic, RotatingDash bool
	panel.Options
	ShellPatterns, MkdirAutoname, AskFilename, AutoMenu             bool
	Preallocate, SafeOverwrite, XTermTitle                          bool
	FastReload, FastReloadShown, XTree                              bool
	ConfirmHotlist, ConfirmDelete, ConfirmOverwrite, ConfirmExecute bool
	HistoryLimit, FilePositionLimit, MouseRepeatMS, DoubleClickMS   int
	MousePages, ViewerMousePages                                    bool

	Editor, Viewer, Syntax, GuessType bool
	Editing                           editor.Options
	HideDotFiles                      bool
	Skin                              string
	Layout
	MarkMoves, SimpleSwap, TorbenFJ              bool
	DropMenus, SafeDelete, ConfirmExit, Navigate bool
	Panelize, savedPanelize                      map[string]string
	Keys                                         map[string]*tcell.EventKey
	Extensions                                   []Section
	externalOptions                              map[string]string
	Menu                                         string
}

// Section preserves file order because extension rules use the first match.
type Section struct {
	Name   string
	Values map[string]string
	order  []string // Keymap conflicts use the first action in the default file.
}

// readINI reads scalar options. Missing optional configuration uses defaults.
func readINI(path string) ([]Section, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseINI(f)
}

// parseINI shares section and key parsing between profiles and data files.
func parseINI(f io.Reader) ([]Section, error) {
	var sections []Section
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		s := strings.TrimSpace(scanner.Text())
		if s == "" || s[0] == '#' || s[0] == ';' {
			continue
		}
		if s[0] == '[' && strings.HasSuffix(s, "]") {
			sections = append(sections, Section{Name: s[1 : len(s)-1], Values: map[string]string{}})
		} else if k, v, ok := strings.Cut(s, "="); ok && len(sections) > 0 {
			section := &sections[len(sections)-1]
			k = strings.TrimSpace(k)
			if _, ok := section.Values[k]; !ok {
				section.order = append(section.order, k)
			}
			section.Values[k] = strings.TrimSpace(v)
		}
	}
	return sections, scanner.Err()
}

// Keymap contains startup overrides only. They never change the saved profile.
type Keymap struct {
	Name     string
	Disabled bool
}

// Load uses the profile without command-line overrides.
func Load() (Settings, error) { return LoadWithKeymap(Keymap{}) }

// LoadWithKeymap reads user files only from the MC configuration directory. A local
// directory containing an untrusted project must not supply executable rules.
func LoadWithKeymap(k Keymap) (Settings, error) {
	dir, err := profile.ConfigDir()
	if err != nil {
		return Settings{}, err
	}
	c := Settings{SpellLanguage: defaultSpellLanguage(), RotatingDash: true, SingleEsc: true, EscTimeout: 1000000, ClearBeforeExec: true, PauseAfterRun: 1, PreserveAttributes: true, EditorThreshold: "64M", OnlyLeadingPlusMinus: true, SelectFlags: 6, ViewerWrap: true, AutoSave: true, Diff: DiffOptions{Tab: 8}, HistoryLimit: 60, FilePositionLimit: 1024, Verbose: true, ComputeTotals: true, Classic: true,
		VFSTimeout:    60,
		Options:       panel.Options{FTP: vfs.DefaultFTPOptions(), FTPDirectoryTimeout: 900, ShellDirectoryTimeout: 900, Dates: panel.DateFormats("", ""), ShowBackups: true, PageScroll: true, ReverseFiles: true, FollowLinks: true, QuickSearch: 2},
		MkdirAutoname: true, ShellPatterns: true, MousePages: true, ViewerMousePages: true, MouseRepeatMS: 100, DoubleClickMS: 250, ConfirmDelete: true, ConfirmOverwrite: true, XTermTitle: true,
		Editor: true, Viewer: true, Syntax: true, GuessType: true, Editing: editor.Options{StopFormatChars: "-+*\\,.;:&>", DropSelectionOnCopy: true, ConfirmSave: true, SavePosition: true, Persistent: true, WrapLength: 72, BackupExt: "~", HalfTabs: true, AutoIndent: true, TabSize: 8, VisibleTabs: true, VisibleSpaces: true}, Skin: "default", Layout: Layout{ConfirmHistory: true, Hints: true, KeyBar: true, CommandPrompt: true, MenuBar: true, FreeSpace: true, MiniInfo: true, FileTypes: true, Shadows: true}, MarkMoves: true, Keys: map[string]*tcell.EventKey{}, Menu: filepath.Join(dir, "menu")}
	ini, err := readINI(filepath.Join(dir, "ini"))
	if err != nil {
		return c, err
	}
	// A custom Panelize section replaces the four factory commands.
	c.Panelize = map[string]string{
		"Modified git files":          "git ls-files --modified",
		"Find *.orig after patching":  `find . -name \*.orig -print`,
		"Find SUID and SGID programs": `find . \( \( -perm -04000 -a -perm /011 \) -o \( -perm -02000 -a -perm /01 \) \) -print`,
		"Find rejects after patching": `find . -name \*.rej -print`,
	}
	var keymap string
	for _, s := range ini {
		if s.Name == "Panelize" && len(s.Values) > 0 {
			c.Panelize = map[string]string{}
			for label, line := range s.Values {
				if label != "Other command" {
					c.Panelize[label] = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\r`, "\r", `\s`, " ").Replace(line)
				}
			}
		}
		if s.Name == "Colors" {
			c.Colors = s.Values["base_color"] + ":" + s.Values[os.Getenv("TERM")]
		}
		if s.Name == "Misc" {
			if lang := s.Values["spell_language"]; lang != "" {
				c.SpellLanguage = lang
			}
			if host, ok := s.Values["ftp_proxy_host"]; ok {
				c.FTP.ProxyHost = host
			}
			if password, ok := s.Values["ftpfs_password"]; ok {
				c.FTP.AnonymousPassword = password
			}
			c.Editing.ClipboardStore = s.Values["clipboard_store"]
			c.Editing.ClipboardPaste = s.Values["clipboard_paste"]
			c.Dates = panel.DateFormats(s.Values["timeformat_recent"], s.Values["timeformat_old"])
		}
		if s.Name == externalSection {
			c.externalOptions = s.Values
		}
		if s.Name == "Midnight-Commander" && s.Values["skin"] != "" {
			c.Skin = s.Values["skin"]
		}
		if s.Name == "Midnight-Commander" {
			if chars, ok := s.Values["editor_stop_format_chars"]; ok {
				c.Editing.StopFormatChars = strings.ReplaceAll(chars, "\\\\", "\\")
			}
			if limit := s.Values["editor_filesize_threshold"]; limit != "" {
				c.EditorThreshold = limit
			}
			if n, err := strconv.Atoi(s.Values["pause_after_run"]); err == nil && n >= 0 && n <= 2 {
				c.PauseAfterRun = n
			}
			// MC stores Esc delays in microseconds and VFS lifetimes in seconds.
			for key, dst := range map[string]*int{"old_esc_mode_timeout": &c.EscTimeout, "vfs_timeout": &c.VFSTimeout, "ftpfs_retry_seconds": &c.FTP.RetrySeconds, "ftpfs_directory_timeout": &c.FTPDirectoryTimeout, "shell_directory_timeout": &c.ShellDirectoryTimeout} {
				if n, err := strconv.Atoi(s.Values[key]); err == nil && n >= 0 {
					*dst = n
				}
			}
			c.ViewerEOF = s.Values["mcview_eof"]
			if name := s.Values["keymap"]; name != "" {
				keymap = name
			}
			// MC keeps 60 values per input by default. Zero disables history.
			if n, err := strconv.Atoi(s.Values["num_history_items_recorded"]); err == nil && n >= 0 {
				c.HistoryLimit = n
			}
			// Limit recent file positions independently of input histories.
			if n, _ := strconv.Atoi(s.Values["filepos_max_saved_entries"]); n > 0 {
				c.FilePositionLimit = n
			}
			// The terminal repeats held mouse actions at this interval in milliseconds.
			if n, err := strconv.Atoi(s.Values["mouse_repeat_rate"]); err == nil && n > 0 {
				c.MouseRepeatMS = n
			}
			// MC stores the maximum interval between presses in milliseconds.
			if n, err := strconv.Atoi(s.Values["double_click_speed"]); err == nil && n >= 0 {
				c.DoubleClickMS = n
			}
			if n, err := strconv.Atoi(s.Values["editor_option_save_mode"]); err == nil && n >= 0 && n <= editor.BackupSave {
				c.Editing.SaveMode = n
			}
			if n, _ := strconv.Atoi(s.Values["editor_word_wrap_line_length"]); n > 0 {
				c.Editing.WrapLength = n
			}
			if ext, ok := s.Values["editor_backup_extension"]; ok {
				c.Editing.BackupExt = ext
			}
			if n, _ := strconv.Atoi(s.Values["editor_tab_spacing"]); n > 0 && n <= 256 {
				c.Editing.TabSize = n
			}
		}
		if s.Name == "DiffView" {
			if n, _ := strconv.Atoi(s.Values["tab_size"]); n > 0 && n <= 8 {
				c.Diff.Tab = n
			}
			if n, _ := strconv.Atoi(s.Values["diff_quality"]); n >= 0 && n <= 2 {
				c.Diff.Quality = n
			}
		}
		if s.Name == "Layout" {
			if n, err := strconv.Atoi(s.Values["output_lines"]); err == nil && n >= 0 && n <= 99 {
				c.OutputLines = n
			}
			if s.Values["vertical_equal"] == "false" {
				c.VerticalSize, _ = strconv.Atoi(s.Values["left_panel_size"])
			}
			if s.Values["horizontal_equal"] == "false" {
				c.HorizontalSize, _ = strconv.Atoi(s.Values["top_panel_size"])
			}
		}
		if s.Name == "Panels" {
			if n, err := strconv.Atoi(s.Values["select_flags"]); err == nil {
				c.SelectFlags = n
			}
			if show, err := strconv.ParseBool(s.Values["show_dot_files"]); err == nil {
				c.HideDotFiles = !show
			}

			if mode, err := strconv.Atoi(s.Values["quick_search_mode"]); err == nil && mode >= 0 && mode <= 2 {
				c.QuickSearch = mode
			}
		}
		for _, b := range c.flags(s.Name) {
			switch strings.ToLower(s.Values[b.key]) {
			case "1", "true":
				*b.value = true
			case "0", "false":
				*b.value = false
			}
		}
	}
	var keys []Section
	if !k.Disabled {
		keys, err = readINI(keymapPath(dir, k.Name, keymap))
		if err != nil {
			return c, err
		}
	}
	if err = c.widgetKeys(keys); err != nil {
		return c, err
	}
	for _, s := range keys {
		if s.Name != "filemanager" && s.Name != "panel" {
			continue
		}
		// Clear old bindings before assigning new ones so swaps are deterministic.
		for action := range s.Values {
			if e := actionKey(action); e != nil {
				c.Keys[eventName(e)] = tcell.NewEventKey(0, 0, 0)
			}
		}
		for action, list := range s.Values {
			key := actionKey(action)
			if key == nil {
				continue
			}
			for _, name := range strings.Split(list, ";") {
				c.Keys[strings.ToLower(strings.TrimSpace(name))] = key
			}
		}
	}
	c.Colors += ":" + os.Getenv("MC_COLOR_TABLE")
	// The explicit -S option is applied by the launcher after Load.
	if skin := os.Getenv("MC_SKIN"); skin != "" {
		c.Skin = skin
	}
	// The terminal override takes precedence over the saved profile.
	if n, err := strconv.Atoi(os.Getenv("KEYBOARD_KEY_TIMEOUT_US")); err == nil && n >= 0 {
		c.EscTimeout = n
	}
	c.MarkClean()
	// Only load commands from a profile or the installed MC defaults.
	for _, path := range []string{c.Menu, filepath.Join(dir, "mc.menu"), profile.SystemConfig + "/mc.menu", profile.Share + "/mc.menu"} {
		if _, e := os.Stat(path); !os.IsNotExist(e) {
			c.Menu = path
			break
		}
	}
	c.Extensions, err = readINI(filepath.Join(dir, "mc.ext.ini"))
	if err == nil && c.Extensions == nil {
		c.Extensions, err = readINI(profile.SystemConfig + "/mc.ext.ini")
	}
	return c, err
}

// keymapPath applies MC's user keymap priority. Relative names refer to
// a profile or installed keymap, never a file in the active project.
func keymapPath(dir, override, configured string) string {
	for _, name := range []string{override, os.Getenv("MC_KEYMAP"), configured} {
		if name == "" {
			continue
		}
		if filepath.IsAbs(name) {
			if _, err := os.Stat(name); err == nil {
				return name
			}
			continue
		}
		if !strings.HasSuffix(name, ".keymap") {
			name += ".keymap"
		}
		for _, base := range []string{dir, profile.SystemConfig, profile.Share} {
			path := filepath.Join(base, filepath.Base(name))
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
	}
	return filepath.Join(dir, "mc.keymap")
}

const externalSection = "External editor or viewer parameters"

// ExternalOptions looks up the exact program name in ini, then mc.lib.
// Without a matching template MC passes only the filename.
func (c Settings) ExternalOptions(name string) string {
	if value, ok := c.externalOptions[name]; ok {
		return value
	}
	path := profile.Share + "/mc.lib"
	sections, _ := readINI(path)
	for _, section := range sections {
		if section.Name == externalSection {
			if value, ok := section.Values[name]; ok {
				return value
			}
		}
	}
	return "%filename"
}

// EditPath creates the user directory only when editing a profile file.
func EditPath(name string) (string, error) {
	dir, err := profile.ConfigDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	return path, os.MkdirAll(filepath.Dir(path), 0700)
}

// Map canonicalizes overrides only outside input fields and modal forms.
func (c Settings) Map(e *tcell.EventKey) *tcell.EventKey {
	if len(c.Keys) == 0 {
		return e
	}
	if key, ok := c.Keys[eventName(e)]; ok {
		return key
	}
	return e
}

// eventName uses MC's symbolic spellings for punctuation and modifiers.
func eventName(e *tcell.EventKey) string {
	if e.Key() == tcell.KeyCtrlBackslash {
		return "ctrl-backslash"
	}
	if e.Key() != tcell.KeyRune {
		name := strings.ToLower(strings.ReplaceAll(tcell.KeyNames[e.Key()], "+", "-"))
		if e.Key() >= tcell.KeyRune {
			if e.Modifiers()&tcell.ModShift != 0 {
				name = "shift-" + name
			}
			if e.Modifiers()&tcell.ModAlt != 0 {
				name = "alt-" + name
			}
			if e.Modifiers()&tcell.ModCtrl != 0 {
				name = "ctrl-" + name
			}
		}
		return name
	}
	name := string(e.Rune())
	if e.Modifiers()&tcell.ModAlt != 0 {
		switch e.Rune() {
		case '?':
			name = "question"
		case '!':
			name = "exclamation"
		case '.':
			name = "dot"
		default:
			if e.Rune() >= 'A' && e.Rune() <= 'Z' {
				name = "shift-" + strings.ToLower(name)
			}
		}
		return "alt-" + name
	}
	return name
}

// actionKey reuses the same event handlers as the built-in bindings.
// Preserve Alt and the rune together when an action moves to a function key.
func actionKey(action string) *tcell.EventKey {
	if key, ok := actions[action]; ok {
		return tcell.NewEventKey(key, 0, 0)
	}
	if ch, ok := altActions[action]; ok {
		return tcell.NewEventKey(tcell.KeyRune, ch, tcell.ModAlt)
	}
	return nil
}

var altActions = map[string]rune{
	"TopOnScreen": 'g', "MiddleOnScreen": 'r', "BottomOnScreen": 'j',
	"HistoryPrev": 'y', "HistoryNext": 'u', "ShowHidden": '.', "CdQuick": 'c',
	"Find": '?', "ViewFiltered": '!', "EditorViewerHistory": 'E',
}

var actions = map[string]tcell.Key{
	"Menu": tcell.KeyF9, "HotList": tcell.KeyCtrlBackslash, "DirSize": tcell.KeyCtrlSpace,
	"Left": tcell.KeyLeft, "Right": tcell.KeyRight, "Search": tcell.KeyCtrlS,
	"ViewRaw": tcell.KeyF13, "EditNew": tcell.KeyF14,
	"UserMenu": tcell.KeyF2, "View": tcell.KeyF3, "Edit": tcell.KeyF4,
	"Copy": tcell.KeyF5, "Move": tcell.KeyF6, "MakeDir": tcell.KeyF7, "Delete": tcell.KeyF8,
	"Quit": tcell.KeyF10, "ChangePanel": tcell.KeyTab, "Swap": tcell.KeyCtrlU, "Reread": tcell.KeyCtrlR,
	"Mark": tcell.KeyInsert, "Up": tcell.KeyUp, "Down": tcell.KeyDown, "PageUp": tcell.KeyPgUp,
	"PageDown": tcell.KeyPgDn, "Top": tcell.KeyHome, "Bottom": tcell.KeyEnd, "Enter": tcell.KeyEnter,
}

// A flag binds one MC key to the same field for both loading and saving.
type flag struct {
	key   string
	value *bool
}

// flags preserves the section names and spelling used in MC's ini.
func (c *Settings) flags(section string) []flag {
	switch section {
	case "DiffView":
		return []flag{
			{"show_symbols", &c.Diff.Symbols}, {"show_numbers", &c.Diff.Numbers},
			{"diff_ignore_tws", &c.Diff.StripCR}, {"diff_ignore_all_space", &c.Diff.AllSpace},
			{"diff_ignore_space_change", &c.Diff.SpaceChange}, {"diff_tab_expansion", &c.Diff.ExpandTabs},
			{"diff_ignore_case", &c.Diff.IgnoreCase},
		}
	case "Midnight-Commander":
		return []flag{
			{"wrap_mode", &c.ViewerWrap}, {"mcview_remember_file_position", &c.ViewerPosition}, {"auto_save_setup", &c.AutoSave}, {"use_file_to_guess_type", &c.GuessType}, {"verbose", &c.Verbose}, {"file_op_compute_totals", &c.ComputeTotals}, {"classic_progressbar", &c.Classic},
			{"editor_edit_confirm_save", &c.Editing.ConfirmSave}, {"editor_check_new_line", &c.Editing.CheckNewline},
			{"editor_drop_selection_on_copy", &c.Editing.DropSelectionOnCopy},
			{"editor_simple_statusbar", &c.Editing.SimpleStatus}, {"editor_show_right_margin", &c.Editing.RightMargin},
			{"editor_line_state", &c.Editing.LineNumbers}, {"editor_state_full_filename", &c.Editing.FullFilename},
			{"editor_option_save_position", &c.Editing.SavePosition}, {"editor_persistent_selections", &c.Editing.Persistent},
			{"editor_cursor_after_inserted_block", &c.Editing.CursorAfter}, {"editor_cursor_beyond_eol", &c.Editing.BeyondEOL},
			{"editor_option_auto_para_formatting", &c.Editing.AutoParagraph}, {"editor_option_typewriter_wrap", &c.Editing.Typewriter},
			{"editor_fill_tabs_with_spaces", &c.Editing.FillTabs}, {"editor_return_does_auto_indent", &c.Editing.AutoIndent},
			{"editor_backspace_through_tabs", &c.Editing.ThroughTabs}, {"editor_visible_tabs", &c.Editing.VisibleTabs}, {"editor_visible_spaces", &c.Editing.VisibleSpaces},
			{"editor_group_undo", &c.Editing.GroupUndo}, {"editor_fake_half_tabs", &c.Editing.HalfTabs}, {"editor_syntax_highlighting", &c.Syntax}, {"use_internal_edit", &c.Editor}, {"use_internal_view", &c.Viewer}, {"drop_menus", &c.DropMenus},
			{"mouse_move_pages_viewer", &c.ViewerMousePages},
			{"safe_delete", &c.SafeDelete}, {"confirm_exit", &c.ConfirmExit}, {"shadows", &c.Shadows},
			{"alternate_plus_minus", &c.AlternatePlusMinus}, {"only_leading_plus_minus", &c.OnlyLeadingPlusMinus},
			{"show_all_if_ambiguous", &c.ShowCompletions},
			{"shell_patterns", &c.ShellPatterns}, {"auto_fill_mkdir_name", &c.MkdirAutoname},
			{"editor_ask_filename_before_edit", &c.AskFilename}, {"auto_menu", &c.AutoMenu},
			{"preallocate_space", &c.Preallocate}, {"confirm_delete", &c.ConfirmDelete},
			{"confirm_overwrite", &c.ConfirmOverwrite}, {"safe_overwrite", &c.SafeOverwrite},
			{"xtree_mode", &c.XTree},
			{"confirm_history_cleanup", &c.ConfirmHistory},
			{"confirm_directory_hotlist_delete", &c.ConfirmHotlist},
			{"nice_rotating_dash", &c.RotatingDash}, {"old_esc_mode", &c.SingleEsc},
			{"clear_before_exec", &c.ClearBeforeExec}, {"show_output_starts_shell", &c.OutputStartsShell},
			{"ignore_ftp_chattr_errors", &c.FTP.IgnoreChmodErrors},
			{"ftpfs_always_use_proxy", &c.FTP.AlwaysProxy},
			{"ftpfs_use_passive_connections", &c.FTP.Passive},
			{"ftpfs_use_passive_connections_over_proxy", &c.FTP.PassiveProxy},
			{"ftpfs_use_unix_list_options", &c.FTP.UnixList},
			{"use_netrc", &c.FTP.UseNetrc}, {"ftpfs_first_cd_then_ls", &c.FTP.ChangeDirFirst},
			{"confirm_view_dir", &c.ConfirmViewDir}, {"copymove_persistent_attr", &c.PreserveAttributes},
			{"confirm_execute", &c.ConfirmExecute}, {"cd_symlinks", &c.FollowLinks},
		}
	case "Panels":
		return []flag{
			{"fast_reload", &c.FastReload}, {"fast_reload_msg_shown", &c.FastReloadShown},
			{"auto_save_setup_panels", &c.AutoSavePanels},
			{"navigate_with_arrows", &c.Navigate}, {"mark_moves_down", &c.MarkMoves}, {"torben_fj_mode", &c.TorbenFJ}, {"simple_swap", &c.SimpleSwap},
			{"filetype_mode", &c.FileTypes}, {"permission_mode", &c.PermissionMode}, {"show_mini_info", &c.MiniInfo}, {"kilobyte_si", &c.SI},
			{"mix_all_files", &c.Mix}, {"show_backups", &c.ShowBackups}, {"reverse_files_only", &c.ReverseFiles},
			{"panel_scroll_pages", &c.PageScroll}, {"panel_scroll_center", &c.CenterScroll}, {"mouse_move_pages", &c.MousePages},
		}
	case "Layout":
		return []flag{
			{"message_visible", &c.Hints}, {"keybar_visible", &c.KeyBar}, {"command_prompt", &c.CommandPrompt},
			{"menubar_visible", &c.MenuBar}, {"free_space", &c.FreeSpace}, {"horizontal_split", &c.Horizontal}, {"xterm_title", &c.XTermTitle},
		}
	}
	return nil
}

// option identifies a single scalar in a GLib key file. Keep the list in
// stable order so new keys appear together and saves produce small diffs.
type option struct{ section, key, value string }

// options serializes only preferences the UI can change. Comparing effective
// values avoids writing defaults or normalizing unrelated values such as 0/1.
func (c *Settings) options() []option {
	var values []option
	for _, section := range []string{"Midnight-Commander", "Layout", "Panels", "DiffView"} {
		for _, b := range c.flags(section) {
			values = append(values, option{section, b.key, strconv.FormatBool(*b.value)})
		}
	}
	values = append(values,
		option{"DiffView", "tab_size", strconv.Itoa(c.Diff.Tab)}, option{"DiffView", "diff_quality", strconv.Itoa(c.Diff.Quality)},
		option{"Midnight-Commander", "editor_option_save_mode", strconv.Itoa(c.Editing.SaveMode)},
		option{"Midnight-Commander", "editor_backup_extension", c.Editing.BackupExt},
		option{"Midnight-Commander", "editor_word_wrap_line_length", strconv.Itoa(c.Editing.WrapLength)},
		option{"Midnight-Commander", "editor_tab_spacing", strconv.Itoa(c.Editing.TabWidth())},
		option{"Midnight-Commander", "old_esc_mode_timeout", strconv.Itoa(c.EscTimeout)},
		option{"Midnight-Commander", "pause_after_run", strconv.Itoa(c.PauseAfterRun)},
		option{"Misc", "ftp_proxy_host", c.FTP.ProxyHost},
		option{"Midnight-Commander", "vfs_timeout", strconv.Itoa(c.VFSTimeout)},
		option{"Misc", "ftpfs_password", c.FTP.AnonymousPassword},
		option{"Midnight-Commander", "ftpfs_retry_seconds", strconv.Itoa(c.FTP.RetrySeconds)},
		option{"Midnight-Commander", "ftpfs_directory_timeout", strconv.Itoa(c.FTPDirectoryTimeout)},
		option{"Midnight-Commander", "shell_directory_timeout", strconv.Itoa(c.ShellDirectoryTimeout)},
		option{"Midnight-Commander", "skin", c.Skin},
		option{"Layout", "output_lines", strconv.Itoa(c.OutputLines)},
		option{"Layout", "vertical_equal", strconv.FormatBool(c.VerticalSize == 0)},
		option{"Layout", "left_panel_size", strconv.Itoa(c.VerticalSize)},
		option{"Layout", "horizontal_equal", strconv.FormatBool(c.HorizontalSize == 0)},
		option{"Layout", "top_panel_size", strconv.Itoa(c.HorizontalSize)},
		option{"Panels", "show_dot_files", strconv.FormatBool(!c.HideDotFiles)},
		option{"Panels", "select_flags", strconv.Itoa(c.SelectFlags)},
		option{"Panels", "quick_search_mode", strconv.Itoa(c.QuickSearch)})
	if c.SpellLanguage != "" {
		values = append(values, option{"Misc", "spell_language", c.SpellLanguage})
	}
	return values
}

// MarkClean includes launch options in the baseline. Opening the internal
// editor with -e must not change the user's F4 preference on Save setup.
func (c *Settings) MarkClean() { c.saved = c.options(); c.savedPanelize = maps.Clone(c.Panelize) }

// Save merges edits into the latest ini. A second open session may have
// changed even keys we understand since Load. Leave those lines untouched.
func (c *Settings) Save() error {
	values := c.options()
	changed := !maps.Equal(c.Panelize, c.savedPanelize)
	if !changed && slices.Equal(values, c.saved) {
		return nil
	}
	path, err := EditPath("ini")
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.SplitAfter(string(raw), "\n")
	for i, v := range values {
		if i < len(c.saved) && c.saved[i] == v {
			continue
		}
		if strings.ContainsAny(v.value, "\r\n") {
			return errors.New("invalid line break in " + v.key)
		}
		lines = v.update(lines)
	}
	// Materialize the remaining defaults on the first edit, even when
	// the profile did not previously have a Panelize section.
	if changed {
		for label := range c.savedPanelize {
			if _, keep := c.Panelize[label]; !keep {
				lines = (option{"Panelize", label, ""}).change(lines, true)
			}
		}
		for _, v := range c.panelizeOptions() {
			lines = v.update(lines)
		}
	}
	if err := WriteProfileFile(path, strings.Join(lines, "")); err != nil {
		return err
	}
	c.MarkClean()
	return nil
}

// update replaces the last occurrence, just as MC reads duplicate keys.
// For a missing key, insert immediately after its section header. Keeping
// the original lines preserves comments, unknown groups and line endings.
func (o option) update(lines []string) []string {
	return o.change(lines, false)
}

// change preserves unrelated lines, including commands unknown to this build.
func (o option) change(lines []string, remove bool) []string {
	section, header, match := "", -1, -1
	for i, line := range lines {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
			section = s[1 : len(s)-1]
			if section == o.section {
				header = i
			}
		} else if k, _, ok := strings.Cut(s, "="); ok && section == o.section && strings.TrimSpace(k) == o.key {
			match = i
		}
	}
	if remove {
		if match >= 0 {
			return slices.Delete(lines, match, match+1)
		}
		return lines
	}
	entry := o.key + "=" + o.value
	if match >= 0 {
		line := lines[match]
		lines[match] = entry + line[len(strings.TrimRight(line, "\r\n")):]
		return lines
	}
	if header < 0 {
		header = len(lines)
		lines = append(lines, "["+o.section+"]\n")
	}
	if header > 0 && lines[header-1] != "" && !strings.HasSuffix(lines[header-1], "\n") {
		lines[header-1] += "\n"
	}
	if !strings.HasSuffix(lines[header], "\n") {
		lines[header] += "\n"
	}
	return slices.Insert(lines, header+1, entry+"\n")
}

// WriteProfileFile atomically replaces one configuration or data file.
// Use a private temporary file in the target directory so readers see
// either the old contents or the complete new version.
func WriteProfileFile(path, data string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// Resolve an existing dotfile link before renaming. Otherwise an atomic
	// replacement would silently detach the profile from its link target.
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info != nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		info, err = os.Stat(path)
		if err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(data)
	// New files remain private. Preserve existing permissions only after
	// writing, so the temporary file never exposes incomplete contents.
	if err == nil && info != nil {
		err = f.Chmod(info.Mode().Perm())
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Split returns the first panel's extent. Keep both panels large enough
// for their borders and a usable listing after a terminal resize.
func (l Layout) Split(extent int) int {
	size, minimum := l.VerticalSize, 12
	if l.Horizontal {
		size, minimum = l.HorizontalSize, 5
	}
	if size <= 0 {
		return extent / 2
	}
	return max(minimum, min(size, extent-minimum))
}

// panelizeOptions escapes shell backslashes for MC's GLib key file format.
func (c *Settings) panelizeOptions() []option {
	var values []option
	escape := strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	for label, line := range c.Panelize {
		values = append(values, option{"Panelize", label, escape.Replace(line)})
	}
	slices.SortFunc(values, func(a, b option) int { return strings.Compare(b.key, a.key) })
	return values
}
