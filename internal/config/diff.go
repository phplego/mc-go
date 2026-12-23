package config

// DiffOptions maps the shared [DiffView] section to display controls and
// GNU diff switches. Display toggles do not require a new comparison.
type DiffOptions struct {
	Numbers, Symbols                                       bool
	Tab, Quality                                           int
	IgnoreCase, ExpandTabs, SpaceChange, AllSpace, StripCR bool
}

// Args omits defaults so GNU diff selects its normal algorithm.
func (o DiffOptions) Args() []string {
	var args []string
	if o.Quality == 1 {
		args = append(args, "--speed-large-files")
	}
	if o.Quality == 2 {
		args = append(args, "-d")
	}
	if o.StripCR {
		args = append(args, "--strip-trailing-cr")
	}
	if o.ExpandTabs {
		args = append(args, "-E")
	}
	if o.SpaceChange {
		args = append(args, "-b")
	}
	if o.AllSpace {
		args = append(args, "-w")
	}
	if o.IgnoreCase {
		args = append(args, "-i")
	}
	return args
}

// SaveDiff limits automatic persistence on close to changed diff settings.
// Other unsaved preferences still belong to the file manager's Save setup.
func (c *Settings) SaveDiff(options DiffOptions) error {
	if options == c.Diff {
		return nil
	}
	copy := *c
	copy.MarkClean()
	copy.Diff = options
	if err := copy.Save(); err != nil {
		return err
	}
	c.Diff = options
	for i, v := range c.saved {
		if v.section == "DiffView" {
			c.saved[i] = copy.saved[i]
		}
	}
	return nil
}
