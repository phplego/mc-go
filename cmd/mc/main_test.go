package main

import (
	"flag"
	"reflect"
	"testing"

	"mc-go/internal/app"
)

// TestLaunchMode covers installed links, renamed builds and exact Unix aliases.
// Only the basename matters, even inside a directory named like an editor.
func TestLaunchMode(t *testing.T) {
	for name, want := range map[string]app.Mode{
		"mc": app.Panels, "mcedit/mc-go": app.Panels, "mc-next": app.Panels,
		"mcedit-go": app.Edit, "mce": app.Edit, "vi": app.Edit,
		"mcview-next": app.View, "mcv": app.View, "/bin/view": app.View,
		"mcdiff": app.Diff, "mcd-next": app.Diff, "diff": app.Diff,
		"vim": app.Panels, "viewer": app.Panels, "diffuse": app.Panels,
	} {
		if got := launchMode(name); got != want {
			t.Errorf("launchMode(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestStartupAliases checks both spellings and the last explicit mode.
// Parsing must leave positional paths and the installed profile untouched.
func TestStartupAliases(t *testing.T) {
	for _, args := range [][]string{
		{"-d", "-U", "-u", "-S", "dark", "-K", "custom", "-P", "pwd", "-l", "ftp.log", "-v", "-e"},
		{"--nomouse", "--subshell", "--nosubshell", "--skin=dark", "--keymap=custom", "--printwd=pwd", "--ftplog=ftp.log", "--view", "--edit"},
	} {
		f := flag.NewFlagSet("mc", flag.ContinueOnError)
		o, err := parse(f, append(append([]string{"mc"}, args...), "file"))
		if err != nil || !o.NoMouse || !o.NoShell || o.Skin != "dark" || o.Keys.Name != "custom" || o.PrintWD != "pwd" || o.FTPLog != "ftp.log" || o.mode != app.Edit || !reflect.DeepEqual(f.Args(), []string{"file"}) {
			t.Fatalf("%v: %+v %v %v", args, o, f.Args(), err)
		}
	}
}

// TestMixedArguments checks that paths keep their order and that neither
// option values nor paths after -- are treated as short flag clusters.
func TestMixedArguments(t *testing.T) {
	f := flag.NewFlagSet("mc", flag.ContinueOnError)
	o, err := parse(f, []string{"mc", "left", "-ucd", "-S", "-dark", "--", "-v"})
	if err != nil || !o.NoShell || !o.ForceColor || !o.NoMouse || o.Skin != "-dark" || !reflect.DeepEqual(f.Args(), []string{"left", "-v"}) {
		t.Fatalf("%+v paths %q: %v", o, f.Args(), err)
	}
}
