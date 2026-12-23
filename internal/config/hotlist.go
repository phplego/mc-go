package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mc-go/internal/profile"
	"mc-go/internal/vfs"
)

// HotEntry is a directory or a group (empty Path). Preserve unsupported
// lines in place so editing a local bookmark never drops comments or VFS URLs.
type HotEntry struct {
	Name, Path string
	Parent     *HotEntry
	Children   []*HotEntry
	raw        string
}

// Hotlist reads the shared directory tree. A missing file starts an empty list.
func Hotlist() (*HotEntry, error) {
	dir, err := profile.ConfigDir()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, "hotlist"))
	root := &HotEntry{}
	if os.IsNotExist(err) {
		return root, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	group := root
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "ENDGROUP" {
			if group.Parent == nil {
				return nil, fmt.Errorf("unexpected ENDGROUP in %s", f.Name())
			}
			group = group.Parent
			continue
		}
		entry := &HotEntry{Parent: group}
		group.Children = append(group.Children, entry)
		if _, err := fmt.Sscanf(line, "GROUP %q", &entry.Name); err == nil {
			group = entry
			continue
		}
		if _, err := fmt.Sscanf(line, "ENTRY %q URL %q", &entry.Name, &entry.Path); err != nil || entry.Path == "" || (strings.Contains(entry.Path, "://") && !vfs.RemoteBookmark(entry.Path)) {
			entry.raw = scanner.Text()
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if group != root {
		return nil, fmt.Errorf("missing ENDGROUP in %s", f.Name())
	}
	return root, nil
}

// Bookmarks skips metadata and unsupported URLs while preserving their file positions.
func (g *HotEntry) Bookmarks() []*HotEntry {
	var entries []*HotEntry
	for _, item := range g.Children {
		if item.raw == "" {
			entries = append(entries, item)
		}
	}
	return entries
}

// SaveHotlist writes the entire tree, even when the dialog closes in a subgroup.
func (g *HotEntry) SaveHotlist() error {
	for g.Parent != nil {
		g = g.Parent
	}
	var out strings.Builder
	g.write(&out, "")
	path, err := EditPath("hotlist")
	if err != nil {
		return err
	}
	return WriteProfileFile(path, out.String())
}

// write uses MC's two-space nesting and escapes only quotes and backslashes.
func (g *HotEntry) write(out *strings.Builder, indent string) {
	escape := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	for _, item := range g.Children {
		switch {
		case item.raw != "":
			fmt.Fprintln(out, item.raw)
		case item.Path != "":
			fmt.Fprintf(out, "%sENTRY \"%s\" URL \"%s\"\n", indent, escape.Replace(item.Name), escape.Replace(item.Path))
		default:
			fmt.Fprintf(out, "%sGROUP \"%s\"\n", indent, escape.Replace(item.Name))
			item.write(out, indent+"  ")
			fmt.Fprintln(out, indent+"ENDGROUP")
		}
	}
}
