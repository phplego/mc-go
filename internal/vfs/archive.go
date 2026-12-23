// Package vfs provides virtual filesystems for remote hosts and archives.
package vfs

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mc-go/internal/profile"
)

// Archive holds the index returned by one list operation. Browsing a
// subdirectory never requires extracting the archive or rerunning the helper.
type Archive struct {
	Opened       time.Time
	File, Helper string
	Entries      []Entry
	source       os.FileInfo
	parentTime   time.Time
	inner        *workingCopy
	index        map[string]int // TAR header positions by member name.
}

// Entry paths are relative to the archive root and use forward slashes.
type Entry struct {
	Path         string
	Size         int64
	Modified     time.Time
	Dir          bool
	Perm         os.FileMode
	Major, Minor int64  // TAR device numbers, independent of the host system.
	Target       string // Literal text of a symbolic link.
	dataPath     string // Original TAR header for a hard link.
}

// Open searches trusted MC helper directories, never the current project.
func Open(file, name string) (*Archive, error) {
	if name != "utar" {
		helper := profile.ExtFSHelper(name)
		if helper == "" {
			return nil, fmt.Errorf("ExtFS helper %q not found", name)
		}
		name = helper
	}
	a := &Archive{File: file, Helper: name, Opened: time.Now()}
	return a, a.Reload()
}

// Reload replaces the index only after a complete listing.
func (a *Archive) Reload() error {
	info, err := os.Stat(a.File)
	if err != nil {
		return err
	}
	// The parent entry in a first-level directory retains the container
	// timestamp from the moment the archive was opened.
	if a.source == nil {
		a.parentTime = info.ModTime()
	}
	// Opening the viewer or editor also refreshes panels. A second ExtFS
	// process is unnecessary while the indexed file has not changed.
	if a.source != nil && os.SameFile(info, a.source) && info.Size() == a.source.Size() && info.ModTime() == a.source.ModTime() {
		return nil
	}
	entries, err := a.list()
	if err != nil {
		return err
	}
	if a.Helper == "utar" {
		index, err := indexTar(entries)
		if err != nil {
			return err
		}
		a.index = index
	}
	a.Entries, a.source = entries, info
	return nil
}

// list accepts Info-ZIP's warning only for a valid empty ZIP, including
// the result of deleting its last member. Other helper errors are fatal.
func (a *Archive) list() ([]Entry, error) {
	if a.Helper == "utar" {
		return a.readTar("", "")
	}
	data, err := exec.Command(a.Helper, "list", a.File).Output()
	if err == nil {
		return parse(data)
	}
	if filepath.Base(a.Helper) == "uzip" {
		if z, e := zip.OpenReader(a.File); e == nil {
			z.Close()
			if len(z.File) == 0 {
				return nil, nil
			}
		}
	}
	return nil, fmt.Errorf("%s list: %w", filepath.Base(a.Helper), err)
}

// The numeric ExtFS listing keeps whitespace inside the final filename.
var listing = regexp.MustCompile(`^([d?-]\S*)\s+\d+\s+\S+\s+\S+\s+(\d+)\s+(\S+ \S+)\s+(.+)$`)

// parse rejects unsafe names and unknown listings rather than silently
// presenting a partial tree. Only ordinary files and folders can be viewed.
func parse(data []byte) ([]Entry, error) {
	var entries []Entry
	scan := bufio.NewScanner(bytes.NewReader(data))
	for scan.Scan() {
		m := listing.FindStringSubmatch(scan.Text())
		if m == nil {
			return nil, fmt.Errorf("unsupported ExtFS listing: %s", scan.Text())
		}
		name := path.Clean(m[4])
		if name == "." {
			continue
		}
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("invalid archive path %q", name)
		}
		size, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			return nil, err
		}
		// MC's uzip uses slashes, while u7z separates dates with dashes.
		date := strings.ReplaceAll(m[3], "-", "/")
		stamp, err := time.ParseInLocation("01/02/2006 15:04:05", date, time.Local)
		// ZIP members without a DOS timestamp appear with a zero month and day.
		if err != nil && m[3] != "00/00/1980 00:00:00" {
			return nil, err
		}
		// ExtFS lists permissions in the same order as ls -l.
		var perm os.FileMode
		if len(m[1]) >= 10 {
			for i, ch := range m[1][1:10] {
				if strings.ContainsRune("rwxst", ch) {
					perm |= 0400 >> i
				}
			}
		}
		entries = append(entries, Entry{Path: name, Size: size, Modified: stamp, Dir: m[1][0] == 'd', Perm: perm})
	}
	return entries, scan.Err()
}

// Children synthesizes directories omitted by ZIP writers. An explicit
// directory record takes precedence over the inferred entry.
func (a *Archive) Children(dir string) map[string]Entry {
	result := map[string]Entry{}
	if len(a.index) > 0 && dir != "" {
		resolved, err := a.resolve(dir)
		if err != nil {
			return result
		}
		dir = resolved
		if dir == "." {
			dir = ""
		}
	}
	if dir != "" {
		dir += "/"
	}
	for _, entry := range a.Entries {
		rest, ok := strings.CutPrefix(entry.Path, dir)
		if !ok {
			continue
		}
		name, _, nested := strings.Cut(rest, "/")
		if !nested {
			result[name] = entry
		} else if _, found := result[name]; !found {
			result[name] = Entry{Path: dir + name, Dir: true}
		}
	}
	return result
}

// CopyOut passes a member as one argument and writes to a caller-owned file.
func (a *Archive) CopyOut(member, dest string) error {
	if !pathIsMember(member) {
		return fmt.Errorf("invalid archive path %q", member)
	}
	entry, err := a.Stat(member)
	if err != nil {
		return err
	}
	if a.Helper == "utar" {
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", member)
		}
		record := entry.(memberInfo).entry
		member = record.Path
		if record.dataPath != "" {
			member = record.dataPath
		}
		_, err = a.readTar(member, dest)
	} else {
		err = exec.Command(a.Helper, "copyout", a.File, member, dest).Run()
	}
	if err != nil {
		return err
	}
	// Some helpers return success even when a member no longer exists.
	info, err := os.Stat(dest)
	if err == nil && info.Size() != entry.Size() {
		return fmt.Errorf("unexpected size for archive member %q", member)
	}
	return err
}

// ParentTime follows the path represented by "..". At the archive root
// this is the containing directory. One level down it is the archive file.
func (a *Archive) ParentTime(dir string) time.Time {
	if strings.Contains(dir, "/") {
		parent := path.Dir(dir)
		for _, entry := range a.Entries {
			if entry.Path == parent && !entry.Modified.IsZero() {
				return entry.Modified
			}
		}
		return a.Opened
	}
	if dir != "" {
		return a.parentTime
	}
	// At a nested root ".." refers to the enclosing virtual directory.
	if a.inner != nil {
		if info, err := a.inner.stat(path.Dir(a.inner.member)); err == nil {
			return info.ModTime()
		}
	}
	if info, err := os.Stat(filepath.Dir(a.File)); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}
