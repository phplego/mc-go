package ui

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mattn/go-runewidth"
	"golang.org/x/sys/unix"

	"mc-go/internal/editor"
	"mc-go/internal/operations"
	"mc-go/internal/panel"
	"mc-go/internal/viewer"
)

// SetPreview keeps the listing as the source even when the viewer has
// focus. MC leaves the viewer labels installed after Tab returns to the list.
func (v *View) SetPreview(name string) {
	if v.info != nil && v.info.doc != nil {
		v.info.doc.Close()
	}
	v.Preview = name
	v.PreviewFocus = false
	if name != "" {
		v.PreviewKeys = false
		v.info = &previewState{}
	} else {
		v.info = nil
	}
}

// preview uses the opposite panel's selection. Only the visible rows are drawn.
func (v View) preview(p *panel.Panel, x, top, width, bottom int) {
	g := v.glyph
	normal := v.Style("core._default_")
	w := width - 2
	rule := strings.Repeat(g("dhoriz", "─"), w)
	put(v, x, top, normal, g("dlefttop", "┌")+rule+g("drighttop", "┐"))
	put(v, x, bottom, normal, g("dleftbottom", "└")+rule+g("drightbottom", "┘"))
	for y := top + 1; y < bottom; y++ {
		put(v, x, y, normal, g("dvert", "│")+strings.Repeat(" ", w)+g("dvert", "│"))
	}
	e := p.Current()
	if e == nil || (p.Virtual() && v.Preview == "Info") {
		return
	}
	if v.Preview == "Info" {
		put(v, x+(width-13)/2, top, normal, " Information ")
		put(v, x, top+2, normal, g("dleftmiddle", "├")+rule+g("drightmiddle", "┤"))
		title := "Midnight Commander 4.8.33"
		put(v, x+3, top+1, v.Style("core.marked"), title)
		if v.info.entry != e {
			v.info.load(p, e)
		}
		for i, line := range v.info.lines {
			if top+3+i >= bottom {
				break
			}
			put(v, x+1, top+3+i, normal, runewidth.Truncate(line, w+1, ""))
		}
		return
	}
	// Reuse one viewer until the selection changes. Repaints and scrolling
	// must not fetch the same remote file or extract the same member again.
	state := v.info
	if state.entry != e {
		if state.doc != nil {
			state.doc.Close()
		}
		*state = previewState{entry: e}
		if e.Directory {
			state.doc = viewer.FromBytes("", []byte("Cannot view: not a regular file"))
		} else {
			state.doc, _ = p.OpenViewer(e.Name)
		}
	}
	doc := state.doc
	if doc == nil {
		return
	}
	rows := bottom - top - 2
	state.rows = rows
	displayPath, total := doc.Path, int64(doc.Size())
	doc.Hex = false
	doc.Layout(w, rows)
	last := doc.Offset(doc.Top + rows)
	percent := int64(100)
	if total > 0 {
		percent = int64(last) * 100 / total
	}
	status := runewidth.FillRight(shortName(displayPath, w-5), w-5) + fmt.Sprintf(" %3d%%", percent)
	if w >= 40 {
		status = runewidth.FillRight(shortName(displayPath, w-34), w-34) + fmt.Sprintf("%10d/%-19d%3d%%", last, total, percent)
	}
	put(v, x+1, top+1, v.Style("statusbar._default_"), runewidth.Truncate(status, w, ""))
	for i := 0; i < rows; i++ {
		v.textAt(x+1, top+2+i, 0, w, doc.Row(doc.Top+i), 0, 0, 0, normal, normal, nil, editor.Options{})
	}
}

// A directory reload replaces the entries used by both previews,
// so a redraw of the same selection never spawns another lsattr process.
type previewState struct {
	doc   *viewer.Viewer
	rows  int
	entry *panel.Entry
	lines []string
}

// TogglePreviewFocus restores the passive view to the start of the file.
// The viewer's key labels remain installed after focus returns to the list.
func (v *View) TogglePreviewFocus() {
	v.PreviewFocus = !v.PreviewFocus
	v.PreviewKeys = true
	if !v.PreviewFocus && v.info.doc != nil {
		v.info.doc.Seek(0)
	}
}

// ScrollPreview uses the last measured viewport for page movement.
func (v *View) ScrollPreview(delta int, page bool) {
	state := v.info
	if state == nil || state.doc == nil {
		return
	}
	if page {
		delta *= state.rows
	}
	state.doc.Top = max(0, state.doc.Top+delta)
}

// load formats the selected inode with the listing's permission and date
// rules. Disk statistics describe the panel directory, even on a symlink.
func (f *previewState) load(p *panel.Panel, e *panel.Entry) {
	f.entry = e
	path := filepath.Join(p.Path, e.Name)
	st := e.Stat
	attrs := "unavailable"
	if runtime.GOOS == "linux" {
		if flags, err := operations.Attributes(path); err == nil {
			attrs = strings.Map(func(c rune) rune {
				if strings.ContainsRune(flags, c) {
					return c
				}
				return '-'
			}, summaryFlags)
		}
	}
	ids := identities{}
	field := func(key string) string { return (column{key: key}).value(e, ids, p.Dates) }
	blocks := "blocks"
	if st.Blocks == 1 {
		blocks = "block"
	}
	f.lines = []string{
		" File: " + e.Name,
		fmt.Sprintf("  Location:   %Xh:%Xh", uint32(st.Dev), uint32(st.Ino)),
		fmt.Sprintf("  Mode:       %s (%04o)", field("perm"), st.Mode&07777),
		"  Attributes: " + attrs,
		fmt.Sprintf("  Links:      %d", st.Nlink),
		"  Owner:      " + field("owner") + "/" + field("group"),
		fmt.Sprintf("  Size:       %s (%d %s)", panel.FileSize(int(st.Size), 9, p.SI), st.Blocks, blocks),
		"  Changed:    " + field("ctime"), "  Modified:   " + field("mtime"), "  Accessed:   " + field("atime"),
	}
	var disk unix.Statfs_t
	if unix.Statfs(p.Path, &disk) != nil {
		return
	}
	mount, device, kind := mountInfo(p.Path, &disk)
	// Darwin's getmntinfo records have no numeric type in MC's mount list.
	if runtime.GOOS == "linux" {
		kind += fmt.Sprintf(" (%Xh)", st.Dev)
	}
	f.lines = append(f.lines, "  Filesystem: "+mount, "  Device:     "+device, "  Type:       "+kind,
		"  Free space:"+p.Space, fmt.Sprintf("  Free nodes: %d / %d (%d%%)", disk.Ffree, disk.Files, disk.Ffree*100/max(1, disk.Files)))
}
