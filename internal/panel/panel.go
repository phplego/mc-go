// Package panel handles directory listings and their selection state.
package panel

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"mc-go/internal/i18n"
	"mc-go/internal/vfs"
)

// Options follows a listing through reloads, directory changes and archive views.
type Options struct {
	FTP                                                                       vfs.FTPOptions
	FTPDirectoryTimeout, ShellDirectoryTimeout                                int // Seconds, zero forces a fresh listing.
	Dates                                                                     Dates
	SI, Mix, ShowBackups, ReverseFiles, PageScroll, CenterScroll, FollowLinks bool
	QuickSearch                                                               int
}

// Panel holds one directory snapshot. File metadata stays independent of the
// terminal width so that long names can expand when the window grows.
type Panel struct {
	results   []string
	Panelized bool
	Options
	Filter       Filter
	HideDotFiles bool
	Archive      *vfs.Archive
	Remote       *vfs.Remote
	AskPass      vfs.AskPass
	Member       string
	local        *Panel
	Sorting
	Listing
	Path         string
	Index, Top   int
	Search       string
	Searching    bool
	History      []string
	HistoryIndex int
	Title, Space string
	Rows         []Entry
}

// Entry keeps the link's own metadata even when it points to a directory.
type Entry struct {
	modifiedTime                 time.Time
	Stat                         syscall.Stat_t
	position                     int
	Bytes                        int64
	Marked, measured             bool
	Target                       string
	Name, Marker, Size, Modified string
	Kind                         string
	Directory                    bool
}

// Read presents directories first, then files in name order. The parent
// directory always comes first, except at the filesystem root.
func Read(path string, hideDotFiles bool) (Panel, error) {
	return ReadWithOptions(path, hideDotFiles, Options{ShowBackups: true, PageScroll: true, ReverseFiles: true, FollowLinks: true, QuickSearch: 2})
}

// ReadWithOptions creates a fresh listing without inheriting another panel's filter.
func ReadWithOptions(path string, hide bool, o Options) (Panel, error) {
	return read(path, hide, o, Filter{FilesOnly: true, Sensitive: true, Shell: true})
}

// ReadFiltered compiles the saved mask before the first directory scan.
func ReadFiltered(path string, hide bool, o Options, f Filter) (Panel, error) {
	if err := f.compile(); err != nil {
		return Panel{}, err
	}
	return read(path, hide, o, f)
}

// read applies the filter before entries become candidates for selection.
func read(path string, hideDotFiles bool, options Options, filter Filter) (Panel, error) {
	dir, err := os.Open(path)
	if err != nil {
		return Panel{}, err
	}
	// File.ReadDir preserves the underlying directory order for Unsorted.
	files, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return Panel{}, err
	}
	p := Panel{Listing: Listing{Columns: 2}, Options: options, Filter: filter, HideDotFiles: hideDotFiles, Path: path, Title: path, History: []string{path}, Space: diskSpace(path, options.SI)}
	if home, err := os.UserHomeDir(); err == nil && (path == home || strings.HasPrefix(path, home+"/")) {
		p.Title = "~" + strings.TrimPrefix(path, home)
	}
	now := time.Now()
	if parent := filepath.Dir(path); parent != path {
		info, err := os.Stat(parent)
		if err != nil {
			return Panel{}, err
		}
		p.Rows = append(p.Rows, Entry{Stat: *info.Sys().(*syscall.Stat_t), Name: "..", Marker: "/", Size: "UP--DIR", Modified: p.Dates.Date(info.ModTime(), now), Kind: "directory", Directory: true})
	}
	for pos, f := range files {
		if hideDotFiles && strings.HasPrefix(f.Name(), ".") {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue
		} // A file can disappear during the scan.
		e := localEntry(path, f.Name(), info, pos, now, options)
		if p.visible(e) {
			p.Rows = append(p.Rows, e)
		}
	}
	p.sortRows()
	return p, nil
}

// classify chooses the marker, foreground and sort group. A symlink to a
// directory sorts with folders, but retains a distinct marker.
func classify(dir string, info os.FileInfo, stat func(string) (os.FileInfo, error)) (string, string, bool) {
	mode := info.Mode()
	switch {
	case mode.IsDir():
		return "/", "directory", true
	case mode&os.ModeSymlink != 0:
		dest, err := stat(filepath.Join(dir, info.Name()))
		if err != nil {
			return "!", "stalelink", false
		}
		if dest.IsDir() {
			return "~", "directory", true
		}
		return "@", "symlink", false
	case mode&os.ModeCharDevice != 0:
		return "-", "device", false
	case mode&os.ModeDevice != 0:
		return "+", "device", false
	case mode&os.ModeNamedPipe != 0:
		return "|", "special", false
	case mode&os.ModeSocket != 0:
		return "=", "special", false
	case mode&0111 != 0:
		return "*", "executable", false
	}
	return classifyName(info.Name())
}

// classifyName shares extension highlighting between local and virtual files.
func classifyName(name string) (string, string, bool) {
	name = strings.ToLower(name)
	if strings.HasSuffix(name, "~") {
		return " ", "temp", false
	}
	switch filepath.Ext(name) {
	case ".bak", ".tmp", ".part":
		return " ", "temp", false
	case ".zip", ".tar", ".gz", ".xz", ".7z", ".rar", ".bz2", ".zst", ".deb", ".rpm", ".tgz",
		".lz", ".lz4", ".lzma", ".tbz", ".tbz2", ".tlz", ".txz", ".tzst", ".z":
		return " ", "archive", false
	case ".txt", ".md", ".html", ".css", ".xml", ".json", ".pdf", ".doc", ".docx", ".xls", ".xlsx":
		return " ", "doc", false
	case ".go", ".c", ".cpp", ".h", ".js", ".sh", ".py", ".java", ".php", ".rb", ".tsx":
		return " ", "source", false
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".bmp", ".webp":
		return " ", "graph", false
	case ".dat", ".db", ".sql", ".sqlite":
		return " ", "database", false
	case ".mp3", ".mp4", ".wav", ".ogg", ".mov", ".avi", ".mkv", ".mod":
		return " ", "media", false
	}
	return " ", "_default_", false
}

// FileSize formats a byte count within a fixed number of terminal cells.
func FileSize(n int, width int, si bool) string { return compact(uint64(n), width, 0, si) }

// compact keeps the most precise binary unit that fits, including the suffix.
// File sizes start in bytes, filesystem statistics in KiB.
func compact(n uint64, width, unit int, si bool) string {
	units := " KMGTPE"
	if si {
		units = " kmgtpe"
	}
	for {
		text := strconv.FormatUint(n, 10)
		if unit > 0 {
			text += units[unit : unit+1]
		}
		if len(text) <= width || unit == len(units)-1 {
			return text
		}
		base := uint64(1024)
		if si {
			base = 1000
		}
		n = (n + base/2) / base
		unit++
	}
}

// diskSpace reports space available to an ordinary user. Reserved blocks
// count toward the total, but cannot be used for a normal copy.
func diskSpace(path string, si bool) string {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil || st.Blocks == 0 {
		return ""
	}
	base := uint64(1024)
	if si {
		base = 1000
	}
	return " " + compact(st.Bavail*uint64(st.Bsize)/base, 5, 1, si) + " / " + compact(st.Blocks*uint64(st.Bsize)/base, 5, 1, si) + " (" + strconv.FormatUint(100*st.Bavail/st.Blocks, 10) + "%) "
}

// Current also returns nil when a screen-relative command lands below
// the last file. An empty display row must never act on a nearby file.
func (p *Panel) Current() *Entry {
	if p.Index < 0 || p.Index >= len(p.Rows) {
		return nil
	}
	return &p.Rows[p.Index]
}

// Status is the mini-info line under the listing. A link shows its stored
// target even when the destination has disappeared.
func (p *Panel) Status() string {
	if p.Searching {
		return "/" + p.Search
	}
	e := p.Current()
	switch {
	case e == nil:
		return ""
	case e.Name == "..":
		return "UP--DIR"
	case e.Target != "":
		return "-> " + e.Target
	default:
		return e.Marker + e.Name
	}
}

// Marks returns the selection count and its size without scanning subtrees.
func (p *Panel) Marks() (count int, bytes int64) {
	for _, e := range p.Rows {
		if e.Marked {
			count++
			if !e.Directory || e.Target != "" || e.measured {
				bytes += e.Bytes
			}
		}
	}
	return
}

// Summary uses groups of three digits in the English MC layout.
func (p *Panel) Summary() string {
	count, size := p.Marks()
	if count == 0 {
		return ""
	}
	digits := strconv.FormatInt(size, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	format := i18n.Plural("%s in %d file", "%s in %d files", count)
	return " " + fmt.Sprintf(format, digits+" "+i18n.Text("B"), count) + " "
}

// Order identifies the visible column used for sorting.
type Order int

const (
	ByName Order = iota
	Unsorted
	ByVersion
	ByExtension
	BySize
	ByTime
	ByAccess
	ByChange
	ByInode
)

// Sorting belongs to a panel and survives directory changes.
type Sorting struct {
	Order                             Order
	Descending, FoldCase, Executables bool
}

// Sort toggles repeated clicks and keeps the current file under the cursor.
func (p *Panel) Sort(order Order) {
	next := p.Sorting
	next.Descending = p.Order == order && !p.Descending
	next.Order = order
	p.ApplySort(next)
}

// ApplySort preserves the selected name even if its position changes.
func (p *Panel) ApplySort(next Sorting) {
	name := ""
	if row := p.Current(); row != nil {
		name = row.Name
	}
	p.Sorting = next
	p.sortRows()
	p.SelectName(name)
}

// sortRows pins the parent and optionally groups directories first. Ties use the same
// name order as the Name column, including its direction.
func (p *Panel) sortRows() {
	rows := p.Rows
	if len(rows) > 0 && rows[0].Name == ".." {
		rows = rows[1:]
	}
	slices.SortFunc(rows, func(a, b Entry) int {
		if p.Order == Unsorted {
			return cmp.Compare(a.position, b.position)
		}
		if !p.Mix && a.Directory != b.Directory {
			if a.Directory {
				return -1
			}
			return 1
		}
		if p.Executables && (a.Stat.Mode&0111 != 0) != (b.Stat.Mode&0111 != 0) {
			if a.Stat.Mode&0111 != 0 {
				return -1
			}
			return 1
		}
		left, right := a.Name, b.Name
		if p.FoldCase {
			left, right = strings.ToLower(left), strings.ToLower(right)
		}
		var result int
		switch p.Order {
		case ByVersion:
			result = versionCompare(left, right)
		case ByExtension:
			result = strings.Compare(filepath.Ext(left), filepath.Ext(right))
		case ByAccess:
			result = cmp.Compare(a.AccessTime(), b.AccessTime())
		case ByChange:
			result = cmp.Compare(a.ChangeTime(), b.ChangeTime())
		case ByInode:
			result = cmp.Compare(a.Stat.Ino, b.Stat.Ino)
		case BySize:
			result = cmp.Compare(a.Bytes, b.Bytes)
		case ByTime:
			result = cmp.Compare(a.modifiedTime.Unix(), b.modifiedTime.Unix())
		}
		if result == 0 {
			// Reverse changes the order within each group. Dot files
			// still precede visible names, including when breaking ties.
			if strings.HasPrefix(left, ".") != strings.HasPrefix(right, ".") {
				if strings.HasPrefix(left, ".") {
					return -1
				}
				return 1
			}
			result = strings.Compare(left, right)
		}
		if p.Descending {
			return -result
		}
		return result
	})
}

// SelectName restores a cursor by filename after a change of order or path.
func (p *Panel) SelectName(name string) {
	for i, e := range p.Rows {
		if e.Name == name {
			p.Index = i
			return
		}
	}
}

// versionCompare compares digit runs by length before their contents so
// file2 precedes file10 without converting unbounded numbers to integers.
func versionCompare(a, b string) int {
	for len(a) > 0 && len(b) > 0 {
		i, j := 0, 0
		for i < len(a) && a[i] >= '0' && a[i] <= '9' {
			i++
		}
		for j < len(b) && b[j] >= '0' && b[j] <= '9' {
			j++
		}
		if i == 0 || j == 0 {
			i, j = 1, 1
		}
		if i != j {
			return i - j
		}
		if a[:i] != b[:j] {
			return strings.Compare(a[:i], b[:j])
		}
		a, b = a[i:], b[j:]
	}
	return len(a) - len(b)
}
