// Command mc runs the Go port of Midnight Commander.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"mc-go/internal/app"
	"mc-go/internal/i18n"
	"mc-go/internal/profile"
	"mc-go/internal/vfs"
)

// launchMode matches MC's argv[0] rules. Keep the link name intact: resolving
// it would turn every command into the panel executable. Suffixes are arbitrary.
func launchMode(argv0 string) app.Mode {
	name := filepath.Base(argv0)
	switch {
	case strings.HasPrefix(name, "mce"), name == "vi":
		return app.Edit
	case strings.HasPrefix(name, "mcv"), name == "view":
		return app.View
	case strings.HasPrefix(name, "mcd"), name == "diff":
		return app.Diff
	default:
		return app.Panels
	}
}

// options describes a single invocation. Profile settings stay independent of
// terminal overrides so another launch still uses the user's saved preferences.
type options struct {
	app.Startup
	mode                              app.Mode
	version, dirs, details, configure bool
}

// parse uses callbacks for switches whose order matters, including aliases.
func parse(f *flag.FlagSet, argv []string) (options, error) {
	o := options{mode: launchMode(argv[0])}
	for _, name := range []string{"u", "nosubshell", "U", "subshell"} {
		disable := name == "u" || name == "nosubshell"
		help := i18n.Translate("Enables subshell support (default)")
		if disable {
			help = i18n.Translate("Disables subshell support")
		}
		f.BoolFunc(name, help, func(string) error { o.NoShell = disable; return nil })
	}
	f.BoolVar(&o.configure, "configure-options", false, "print Go build options")
	f.BoolVar(&o.NoHints, "no-hints", false, "hide the hint line")
	f.BoolVar(&o.Keys.Disabled, "nokeymap", false, i18n.Translate("Don't load definitions of key bindings from file, use defaults"))
	for _, long := range []bool{false, true} {
		// Register short and long names against the same value.
		name := func(short, full string) string {
			if long {
				return full
			}
			return short
		}
		f.BoolVar(&o.NoColor, name("b", "nocolor"), false, i18n.Translate("Requests to run in black and white"))
		f.BoolVar(&o.ForceColor, name("c", "color"), false, i18n.Translate("Request to run in color mode"))
		f.StringVar(&o.Colors, name("C", "colors"), "", i18n.Translate("Specifies a color configuration"))
		f.BoolVar(&o.StickChars, name("a", "stickchars"), false, i18n.Translate("Use stickchars to draw"))
		f.BoolVar(&o.Slow, name("s", "slow"), false, i18n.Translate("To run on slow terminals"))
		f.BoolVar(&o.OldMouse, name("g", "oldmouse"), false, i18n.Translate("Tries to use an old highlight mouse tracking"))
		f.BoolVar(&o.Xterm, name("x", "xterm"), false, i18n.Translate("Forces xterm features"))
		f.BoolVar(&o.ResetSoft, name("k", "resetsoft"), false, i18n.Translate("Resets soft keys on HP terminals"))
		f.Bool(name("X", "no-x11"), false, "disable X11 (always disabled)")
		f.Bool(name("t", "termcap"), false, "accepted for compatibility (uses terminfo)")
		f.BoolVar(&o.NoMouse, name("d", "nomouse"), false, i18n.Translate("Disable mouse support in text version"))
		f.BoolVar(&o.version, name("V", "version"), false, i18n.Translate("Displays the current version"))
		f.BoolVar(&o.dirs, name("f", "datadir"), false, i18n.Translate("Print data directory"))
		f.BoolVar(&o.details, name("F", "datadir-info"), false, i18n.Translate("Print extended info about used data directories"))
		f.StringVar(&o.Skin, name("S", "skin"), "", i18n.Translate("Show mc with specified skin"))
		f.StringVar(&o.Keys.Name, name("K", "keymap"), "", i18n.Translate("Load definitions of key bindings from specified file"))
		f.StringVar(&o.FTPLog, name("l", "ftplog"), "", i18n.Translate("Log ftp dialog to specified file"))
		f.StringVar(&o.PrintWD, name("P", "printwd"), "", i18n.Translate("Print last working directory to specified file"))
		f.BoolFunc(name("e", "edit"), i18n.Translate("Edit files"), func(string) error { o.mode = app.Edit; return nil })
		f.BoolFunc(name("v", "view"), i18n.Translate("Launches the file viewer on a file"), func(string) error { o.mode = app.View; return nil })
	}
	f.Usage = func() { printHelp(f, "all") }
	var help string
	for name, group := range map[string]string{"h": "all", "help": "all", "help-all": "all", "help-terminal": "terminal", "help-color": "color"} {
		f.BoolFunc(name, "show "+group+" options", func(string) error {
			help = group
			return nil
		})
	}
	err := f.Parse(arguments(f, argv[1:]))
	if err == nil && help != "" {
		f.SetOutput(os.Stdout)
		printHelp(f, help)
		return o, flag.ErrHelp
	}
	return o, err
}

// arguments accepts options between paths and grouped short switches.
// Go's flag parser stops at the first path, so move operands behind --.
// A string option consumes its next token even when it starts with a dash.
func arguments(f *flag.FlagSet, args []string) []string {
	var flags, paths []string
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			paths = append(paths, args...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			paths = append(paths, arg)
			continue
		}
		name, _, attached := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		// MC registers these as mode switches. Even with an equals sign
		// the file comes from the positional arguments.
		if attached && (name == "edit" || name == "view") {
			arg = "--" + name
		}
		if len(name) > 1 && arg[1] != '-' && !attached && f.Lookup(name) == nil {
			for _, ch := range name {
				flags = append(flags, "-"+string(ch))
			}
			name = name[len(name)-1:]
		} else {
			flags = append(flags, arg)
		}
		if opt := f.Lookup(name); opt != nil && !attached {
			if _, boolean := opt.Value.(interface{ IsBoolFlag() bool }); !boolean {
				if len(args) == 0 {
					return flags // Let flag report the missing value.
				}
				flags = append(flags, args[0])
				args = args[1:]
			}
		}
	}
	return append(append(flags, "--"), paths...)
}

// printHelp derives all groups from the registered switches so aliases and
// descriptions stay in sync with the options this binary actually supports.
func printHelp(f *flag.FlagSet, group string) {
	fmt.Fprintf(f.Output(), "Usage: %s [options] [path [other-path]]\n", filepath.Base(f.Name()))
	selected := flag.NewFlagSet(f.Name(), flag.ContinueOnError)
	selected.SetOutput(f.Output())
	f.VisitAll(func(opt *flag.Flag) {
		category := "main"
		switch opt.Name {
		case "b", "c", "C", "S", "nocolor", "color", "colors", "skin":
			category = "color"
		case "a", "s", "g", "x", "k", "X", "t", "stickchars", "slow", "oldmouse",
			"xterm", "resetsoft", "no-x11", "termcap", "d", "K", "nomouse", "keymap", "nokeymap":
			category = "terminal"
		}
		if group == "all" || group == category {
			selected.Var(opt.Value, opt.Name, opt.Usage)
		}
	})
	selected.PrintDefaults()
}

// run handles diagnostics before opening a terminal or creating profile files.
func run(o options, args []string) error {
	switch {
	case o.version:
		version := "(devel)"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			version = info.Main.Version
		}
		fmt.Printf("Midnight Commander (Go port) %s\n%s %s/%s\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	case o.dirs:
		fmt.Printf("%s/ (%s/)\n", profile.SystemConfig, profile.Share)
	case o.details:
		config, err := profile.ConfigDir()
		if err != nil {
			return err
		}
		data, err := profile.DataDir()
		if err != nil {
			return err
		}
		fmt.Printf("[System data]\n    Config directory: %s/\n    Data directory:   %s/\n\n[User data]\n    Config directory: %s/\n    Data directory:   %s/\n", profile.SystemConfig, profile.Share, config, data)
	case o.configure:
		// Report the build target and compiler without exposing local paths
		// or arbitrary linker flags embedded in the executable.
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				switch setting.Key {
				case "-buildmode", "-compiler", "CGO_ENABLED", "GOOS", "GOARCH":
					fmt.Printf("%s=%s\n", setting.Key, setting.Value)
				}
			}
		}
	case o.mode != app.Panels:
		return app.RunStandalone(o.mode, args, o.Startup)
	default:
		return app.Run(args, o.Startup)
	}
	return nil
}

// main serves SSH password prompts before parsing normal file manager flags.
func main() {
	vfs.RunAskPass()
	o, err := parse(flag.CommandLine, os.Args)
	if err == flag.ErrHelp {
		return
	}
	if err == nil {
		err = run(o, flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.Translate(err.Error()))
		os.Exit(1)
	}
}
