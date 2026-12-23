package ui

import (
	"fmt"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"mc-go/internal/i18n"
	"mc-go/internal/panel"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// A field has a natural width and can optionally absorb spare cells.
// The same layout drives headings, entries, and the mini status line.
type column struct {
	key, title string
	width      int
	align      byte
	grow       bool
}

var fields = map[string]column{
	"atime": {"atime", "&Access time", 12, '>', false},
	"ctime": {"ctime", "C&hange time", 12, '>', false},
	"mode":  {"mode", "Perm", 6, '>', false},
	"bsize": {"bsize", "Block Size", 7, '>', false},
	"type":  {"type", "", 1, 0, false},
	"name":  {"name", "&Name", 12, 0, true},
	"size":  {"size", "&Size", 7, '>', false},
	"mtime": {"mtime", "&Modify time", 12, '>', false},
	"perm":  {"perm", "Permission", 10, 0, false},
	"nlink": {"nlink", "Nl", 2, '>', false},
	"owner": {"owner", "Owner", 8, 0, false},
	"group": {"group", "Group", 8, 0, false},
	"inode": {"inode", "&Inode", 5, '>', false},
	"uid":   {"uid", "UID", 5, '>', false},
	"gid":   {"gid", "GID", 5, '>', false},
	"space": {"space", "", 1, 0, false},
	"|":     {"|", "", 1, 0, false},
}

// Match one field at a time. MC permits adjacent names, such as permname.
var fieldPattern = regexp.MustCompile(`([<>=]?)(bsize|type|name|size|mtime|atime|ctime|mode|perm|nlink|owner|group|inode|uid|gid|space|\|)(?::([0-9]+)(\+?))?`)

// listingColumns interprets MC's field[:width[+]] notation. An explicit
// width fixes the field unless '+' allows it to share the remaining space.
func listingColumns(p *panel.Panel, w int, status bool) []column {
	spec := "type name | size | mtime"
	switch p.Format {
	case panel.Brief:
		spec = "type name"
		if status {
			spec = "type name space bsize space perm space"
		}
	case panel.Long:
		spec = "perm space nlink space owner space group space size space mtime space name"
	case panel.User:
		spec = p.Custom
	}
	if status && p.UserStatus {
		spec = p.StatusFormat
	}
	var cols []column
	spare, grow := w, 0
	for _, match := range fieldPattern.FindAllStringSubmatch(spec, -1) {
		c := fields[match[2]]
		// A user-defined field width below takes precedence over the date format.
		if p.Dates.Width != 0 && (c.key == "mtime" || c.key == "atime" || c.key == "ctime") {
			c.width = p.Dates.Width
		}
		if match[1] != "" {
			c.align = match[1][0]
		}
		if match[3] != "" {
			n, _ := strconv.Atoi(match[3])
			c.width = min(w, max(1, n))
			c.grow = match[4] != ""
		}
		if c.grow {
			grow++
		}
		spare -= c.width
		cols = append(cols, c)
	}
	// A narrow listing loses one cell per field per pass. Once all
	// fields are one cell wide, the right border clips the rest.
	for spare < 0 {
		before := spare
		for i := range cols {
			if cols[i].width > 1 && spare < 0 {
				cols[i].width--
				spare++
			}
		}
		if before == spare {
			break
		}
	}
	if spare > 0 && grow > 0 {
		remainder := spare % grow
		for i, c := range cols {
			if c.grow {
				cols[i].width += spare/grow + remainder
				remainder = 0
			}
		}
	}
	return cols
}

// identities shares name lookups between visible rows.
type identities map[string]string

// name falls back to a numeric ID when the account is unknown.
func (ids identities) name(kind string, id uint32) string {
	n := strconv.FormatUint(uint64(id), 10)
	key := kind + n
	if value, ok := ids[key]; ok {
		return value
	}
	value := n
	if kind == "owner" {
		if u, err := user.LookupId(n); err == nil {
			value = u.Username
		}
	} else if g, err := user.LookupGroupId(n); err == nil {
		value = g.Name
	}
	ids[key] = value
	return value
}

// value uses the entry's own metadata, including for symbolic links.
func (c column) value(e *panel.Entry, ids identities, dates panel.Dates) string {
	if e == nil {
		return ""
	}
	switch c.key {
	case "type":
		return e.Marker
	case "name":
		return e.Name
	case "bsize":
		if e.Directory {
			return i18n.Text("SUB-DIR")
		}
		return e.Size
	case "size":
		if e.Name == ".." {
			return i18n.Text(e.Size)
		}
		return e.Size
	case "atime":
		return dates.Date(time.Unix(e.AccessTime(), 0), time.Now())
	case "ctime":
		return dates.Date(time.Unix(e.ChangeTime(), 0), time.Now())
	case "mode":
		return fmt.Sprintf("%06o", e.Stat.Mode)
	case "mtime":
		return e.Modified
	case "perm":
		mode := e.Stat.Mode
		b := []byte("----------")
		b[0] = "-pc?d?b?-?l?s???"[mode>>12&15]
		for i, ch := range []byte("rwxrwxrwx") {
			if mode&(256>>i) != 0 {
				b[i+1] = ch
			}
		}
		// Setuid, setgid and sticky replace their execute cell. Uppercase
		// means the corresponding execute permission is missing.
		for i, pos := range []int{3, 6, 9} {
			if mode&(04000>>i) != 0 {
				if b[pos] == 'x' {
					b[pos] = "sst"[i]
				} else {
					b[pos] = "SST"[i]
				}
			}
		}
		return string(b)
	case "owner":
		return ids.name(c.key, e.Stat.Uid)
	case "group":
		return ids.name(c.key, e.Stat.Gid)
	case "uid":
		return fmt.Sprint(e.Stat.Uid)
	case "gid":
		return fmt.Sprint(e.Stat.Gid)
	case "inode":
		return fmt.Sprint(e.Stat.Ino)
	case "nlink":
		return fmt.Sprint(e.Stat.Nlink)
	}
	return ""
}

// sortFields associates sortable headings with the panel's ordering.
var sortFields = map[panel.Order]string{panel.ByName: "name", panel.BySize: "size", panel.ByTime: "mtime", panel.ByInode: "inode", panel.ByAccess: "atime", panel.ByChange: "ctime"}

// SortHeader uses the same widths as the rendered heading. All columns
// in a brief listing represent file names.
func SortHeader(p *panel.Panel, x, w int) {
	if p.Format == panel.Brief {
		p.Sort(panel.ByName)
		return
	}
	for _, c := range listingColumns(p, w, false) {
		if x < c.width {
			for order, key := range sortFields {
				if c.key == key {
					p.Sort(order)
					return
				}
			}
			return
		}
		x -= c.width
	}
}

// drawListing renders a complete column from the heading to the last
// visible file. Brief mode fills down before continuing to the right.
func (s View) drawListing(p *panel.Panel, x, y, w, h int, active bool) {
	normal, header := s.Style("core._default_"), s.Style("core.header")
	vert := s.glyph("vert", "│")
	ids := identities{}
	arrow := s.glyph("sort-down-char", ".")
	if p.Descending {
		arrow = s.glyph("sort-up-char", "'")
	}
	count := min(p.Count(), max(1, w/2))
	stride := w / count
	if count == 1 {
		stride = w + 1
	}
	// Keep the headings equally wide. The last column pads its file
	// rows to the frame using the file's color, including the selection.
	spare := w + 1 - stride*count
	if spare > 0 {
		put(s, x+w-spare, y-1, normal, strings.Repeat(" ", spare))
	}
	for j := 0; j < count; j++ {
		width := stride - 1
		cols := listingColumns(p, width, false)
		for k := -1; k < h; k++ {
			pos := x + j*stride
			if j > 0 {
				put(s, pos-1, y+k, normal, vert)
			}
			style := normal
			var e *panel.Entry
			index := p.Top + j*h + k
			selected := active && index == p.Index && k >= 0 && index < len(p.Rows)
			if k < 0 {
				style = header
			} else if index < len(p.Rows) {
				e = &p.Rows[index]
				if s.FileTypes {
					style = s.FileStyle(e)
				}
				switch {
				case selected && e.Marked:
					style = s.Style("core.markselect")
				case selected:
					style = s.Style("core.selected")
				case e.Marked:
					style = s.Style("core.marked")
				}
			}
			// Without fields there is no file or heading to colour.
			if len(cols) == 0 {
				style = normal
			}
			rowWidth := width
			if j == count-1 && k >= 0 {
				rowWidth += spare
			}
			s.drawFields(cols, e, ids, pos, y+k, rowWidth, style, k < 0, selected, p, arrow)
		}
		arrow = ""
	}
}

// The effective group need not appear in the supplementary group list.
// Query it once, only when the user enables permission highlighting.
var permissionGroups = sync.OnceValue(func() []int {
	groups, _ := os.Getgroups()
	return append(groups, os.Getegid())
})

// permissionClass selects the owner, group or other bits displayed by MC.
// Root sees the owner bits even on files belonging to another user.
func permissionClass(e *panel.Entry) int {
	if uid := os.Geteuid(); uid == 0 || uid == int(e.Stat.Uid) {
		return 0
	}
	if slices.Contains(permissionGroups(), int(e.Stat.Gid)) {
		return 1
	}
	return 2
}

// drawFields clips each field to the panel, including narrow custom layouts.
func (s View) drawFields(cols []column, e *panel.Entry, ids identities, x, y, w int, style tcell.Style, heading, selected bool, p *panel.Panel, arrow string) {
	end := x + w
	start := x
	for _, c := range cols {
		n := min(c.width, end-x)
		if n <= 0 {
			break
		}
		color := style
		text := c.value(e, ids, p.Dates)
		align := c.align
		if heading {
			text = strings.Replace(i18n.Text(c.title), "&", "", 1)
			if c.key == "name" && p.Filter.Pattern != "" {
				text += " [" + p.Filter.Pattern + "]"
			}
			align = '='
		}
		if c.key == "|" {
			text = s.glyph("vert", "│")
			color = s.Style("core._default_")
			if selected {
				color = s.Style("core.selected")
			}
		}
		switch {
		case c.key == "name":
			text = shortName(text, n)
		case align == '>':
			text = runewidth.TruncateLeft(text, max(0, runewidth.StringWidth(text)-n), "")
		default:
			text = runewidth.Truncate(text, n, "")
		}
		pad := max(0, n-runewidth.StringWidth(text))
		if align == '=' {
			if c.key == "name" && p.Wide() {
				pad++
			}
			pad /= 2
		} else if align != '>' {
			pad = 0
		}
		if heading && p.Wide() && c.key == sortFields[p.Order] && pad > 0 {
			text = arrow + text
			pad--
		}
		text = runewidth.FillRight(strings.Repeat(" ", pad)+text, n)
		put(s, x, y, color, text)
		if s.PermissionMode && e != nil && (c.key == "perm" || c.key == "mode") {
			// Symbolic permissions follow the file type. The last three
			// octal digits encode the same triplets from the right edge.
			class := permissionClass(e)
			offset, count := 1+3*class, 3
			if c.key == "mode" {
				offset, count = n-3+class, 1
			}
			highlight := s.Style("core.marked")
			if selected {
				highlight = s.Style("core.markselect")
			}
			if offset >= 0 && offset < n {
				put(s, x+offset, y, highlight, text[offset:min(offset+count, n)])
			}
		}
		x += n
	}
	if x < end {
		put(s, x, y, style, strings.Repeat(" ", end-x))
	}
	if heading && !p.Wide() && arrow != "" {
		put(s, start, y, style, arrow+i18n.Text("sort|"+string("nuvesmahi"[p.Order])))
	}
}
