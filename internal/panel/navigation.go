package panel

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"mc-go/internal/vfs"
)

// Fit keeps the cursor visible without moving the viewport unnecessarily.
func (p *Panel) Fit(height int) {
	p.Index = max(0, min(p.Index, len(p.Rows)-1))
	p.Top = max(0, min(p.Top, len(p.Rows)-height))
	p.Top = max(p.Index-height+1, min(p.Index, p.Top))
}

// Move scrolls half a window when the cursor crosses a viewport edge.
func (p *Panel) Move(delta, height int) {
	p.Index += delta
	if p.CenterScroll {
		p.Top = p.Index - height/2
	}
	if p.CenterScroll || !p.PageScroll {
		p.Fit(height)
		return
	}
	if p.Index < p.Top {
		p.Top -= height / 2
	}
	if p.Index >= p.Top+height {
		p.Top += height / 2
	}
	p.Fit(height)
}

// Boundary handles Home and End. In torben_fj_mode, stop at the middle
// and then the visible edge before jumping to the directory boundary.
// The midpoint uses the panel capacity even on a partially filled page.
func (p *Panel) Boundary(end bool, height int, staged bool) {
	if len(p.Rows) == 0 || end && p.Index == len(p.Rows)-1 {
		return
	}
	mid, bottom := p.Top+height/2, p.Top+height-1
	switch {
	case staged && (end && p.Index < mid || !end && p.Index > mid):
		p.Index = mid
		return
	case staged && end && p.Index < bottom:
		p.Index = bottom
		return
	case staged && !end && p.Index > p.Top:
		p.Index = p.Top
	case end:
		p.Index = len(p.Rows) - 1
	default:
		p.Index = 0
	}
	p.Fit(height)
}

// Page preserves the cursor's row until the first or last page is reached.
func (p *Panel) Page(direction, height int) {
	p.Top += direction * height
	p.Index += direction * height
	p.Fit(height)
}

// Mark toggles a file or directory. The parent entry cannot be selected.
func (p *Panel) Mark() {
	if e := p.Current(); e != nil && e.Name != ".." {
		e.Marked = !e.Marked
	}
}

// Change reads the destination before replacing the listing. On the way up,
// restore the cursor to the child directory the user just left.
func (p *Panel) Change(path string) error {
	if vfs.RemotePath(path) {
		return p.Connect(path)
	}
	if p.Remote != nil && !filepath.IsAbs(path) {
		return p.remoteDir(path)
	}
	if p.Archive != nil && !filepath.IsAbs(path) {
		container := p.Archive.File
		p.browse(path)
		if p.Remote != nil {
			// Reuse the transport's directory cache on the way back just
			// as for ordinary navigation. Keep the cursor on the container.
			if err := p.remoteDir(p.Member); err != nil {
				return err
			}
			p.SelectName(filepath.Base(container))
			return nil
		}
		if p.Archive == nil {
			// Saving a member may have changed the size of the container.
			return p.Reload(false)
		}
		return nil
	}
	if p.Panelized && path == ".." {
		path = p.Path
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.Path, path)
	}
	if !p.FollowLinks {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		path = resolved
	}
	return p.visit(filepath.Clean(path), -1)
}

// Traverse follows a history entry without dropping the forward path.
func (p *Panel) Traverse(delta int) error {
	i := p.HistoryIndex + delta
	if i < 0 || i >= len(p.History) {
		return nil
	}
	return p.visit(p.History[i], i)
}

// visit commits a new snapshot only after a successful read. A new visit
// replaces any older occurrence of the same path in the history list.
func (p *Panel) visit(path string, index int) error {
	next, err := read(path, p.HideDotFiles, p.Options, p.Filter)
	if err != nil {
		return err
	}
	next.AskPass = p.AskPass
	next.Listing = p.Listing
	next.results = p.results
	if p.Sorting != (Sorting{}) {
		next.Sorting = p.Sorting
		next.sortRows()
	}
	if path == filepath.Dir(p.Path) {
		next.SelectName(filepath.Base(p.Path))
	}
	next.History = p.History
	if index < 0 {
		if old := slices.Index(next.History, path); old >= 0 {
			next.History = slices.Delete(next.History, old, old+1)
		}
		index = len(next.History)
		next.History = append(next.History, path)
	}
	next.HistoryIndex = index
	p.CloseRemote()
	*p = next
	return nil
}

// Find searches from the current row and wraps once. Ignore a character if
// it would leave the user with no matching prefix.
func (p *Panel) Find(prefix string, again bool) {
	p.Searching = true
	start := p.Index
	if again {
		start++
	}
	for n := range p.Rows {
		i := (start + n) % len(p.Rows)
		name, needle := p.Rows[i].Name, prefix
		if p.QuickSearch == 0 {
			name, needle = strings.ToLower(name), strings.ToLower(prefix)
		}
		if strings.HasPrefix(name, needle) {
			p.Index, p.Search = i, prefix
			return
		}
	}
}

// Invert toggles regular entries and leaves directory marks alone.
func (p *Panel) Invert() {
	for i := range p.Rows {
		if p.Rows[i].Name != ".." && (!p.ReverseFiles || !p.Rows[i].Directory) {
			p.Rows[i].Marked = !p.Rows[i].Marked
		}
	}
}

// Select validates a shell pattern or regular expression before changing marks.
func (p *Panel) Select(pattern string, mark, filesOnly, shell, sensitive bool) error {
	if pattern == "" {
		return nil
	}
	match, err := matcher(pattern, shell, sensitive)
	if err != nil {
		return err
	}
	for i := range p.Rows {
		row := &p.Rows[i]
		if row.Name != ".." && !(filesOnly && row.Directory) && match(row.Name) {
			row.Marked = mark
		}
	}
	return nil
}

// Selected returns absolute paths, excluding the synthetic parent entry.
func (p *Panel) Selected() []string {
	var paths []string
	dir := p.Path
	if p.Remote != nil {
		dir = p.Member
	}
	for _, e := range p.Rows {
		if e.Marked {
			paths = append(paths, filepath.Join(dir, e.Name))
		}
	}
	if e := p.Current(); len(paths) == 0 && e != nil && e.Name != ".." {
		paths = append(paths, filepath.Join(dir, e.Name))
	}
	return paths
}

// Reload keeps the cursor on the same name or its nearest surviving row.
func (p *Panel) Reload(clearMarks bool) error {
	var next Panel
	if p.Archive != nil {
		// Replace the snapshot rather than changing a running transfer's index.
		archive := *p.Archive
		if err := archive.Reload(); err != nil {
			return err
		}
		next = *p
		next.Archive = &archive
		next.browse("")
		p.Archive = next.Archive
	} else if p.Remote != nil {
		// Rescan and completed writes invalidate every visited directory.
		p.Remote.Invalidate()
		next = *p
		if err := next.remoteDir(p.Member); err != nil {
			return err
		}
	} else if p.Panelized {
		next = *p
		var names []string
		for _, row := range p.Rows {
			names = append(names, row.Name)
		}
		next.Panelize(names)
		if info, err := os.Stat(filepath.Dir(p.Path)); err == nil {
			next.Rows[0].Modified = p.Dates.Date(info.ModTime(), time.Now())
		}
	} else {
		var err error
		next, err = read(p.Path, p.HideDotFiles, p.Options, p.Filter)
		if err != nil {
			return err
		}
	}
	var name string
	if current := p.Current(); current != nil {
		name = current.Name
	}
	if !clearMarks {
		marked := map[string]bool{}
		for _, e := range p.Rows {
			if e.Marked {
				marked[e.Name] = true
			}
		}
		for i := range next.Rows {
			next.Rows[i].Marked = marked[next.Rows[i].Name]
		}
	}
	p.Rows, p.Space = next.Rows, next.Space
	p.Index = max(0, min(p.Index, len(p.Rows)-1))
	p.sortRows()
	p.SelectName(name)
	return nil
}

// ToggleHidden refreshes local entries without resetting order or history.
func (p *Panel) ToggleHidden() error {
	if p.Archive != nil {
		if err := p.local.ToggleHidden(); err != nil {
			return err
		}
		p.HideDotFiles = p.local.HideDotFiles
		p.browse("")
		return nil
	}
	p.HideDotFiles = !p.HideDotFiles
	if err := p.Reload(false); err != nil {
		p.HideDotFiles = !p.HideDotFiles
		return err
	}
	return nil
}

// matcher validates a pattern before changing any marks or visible entries.
func matcher(pattern string, shell, sensitive bool) (func(string) bool, error) {
	var match func(string) bool
	if shell {
		if !sensitive {
			pattern = strings.ToLower(pattern)
		}
		if _, err := filepath.Match(pattern, ""); err != nil {
			return nil, err
		}
		match = func(name string) bool {
			if !sensitive {
				name = strings.ToLower(name)
			}
			ok, _ := filepath.Match(pattern, name)
			return ok
		}
	} else {
		if !sensitive {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, err
		}
		match = re.MatchString
	}

	return match, nil
}

// Filter is local to one panel. An empty pattern restores the full listing.
type Filter struct {
	Pattern                     string
	FilesOnly, Shell, Sensitive bool
	match                       func(string) bool
}

// visible always keeps the synthetic parent accessible.
func (p *Panel) visible(e Entry) bool {
	if !p.ShowBackups && strings.HasSuffix(e.Name, "~") {
		return false
	}
	return p.Filter.match == nil || (p.Filter.FilesOnly && e.Directory) || p.Filter.match(e.Name)
}

// compile shares pattern validation between startup and the Filter dialog.
func (f *Filter) compile() error {
	if f.Pattern == "" {
		f.match = nil
		return nil
	}
	var err error
	f.match, err = matcher(f.Pattern, f.Shell, f.Sensitive)
	return err
}

// SetFilter leaves the previous listing intact on invalid input or a read error.
func (p *Panel) SetFilter(f Filter) error {
	if err := f.compile(); err != nil {
		return err
	}
	old := p.Filter
	p.Filter = f
	if p.Archive != nil {
		p.browse("")
		return nil
	}
	if err := p.Reload(false); err != nil {
		p.Filter = old
		return err
	}
	return nil
}

// Configure refreshes each listing with its own filter and current selection.
func (p *Panel) Configure(o Options, hide bool) error {
	if p.Options == o && p.HideDotFiles == hide {
		return nil
	}
	if p.Archive != nil {
		if err := p.local.Configure(o, hide); err != nil {
			return err
		}
		p.Options, p.HideDotFiles = o, hide
		p.browse("")
		return nil
	}
	old, hidden := p.Options, p.HideDotFiles
	p.Options, p.HideDotFiles = o, hide
	if err := p.Reload(false); err != nil {
		p.Options, p.HideDotFiles = old, hidden
		return err
	}
	return nil
}
