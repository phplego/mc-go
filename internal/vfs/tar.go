package vfs

import (
	"archive/tar"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// ReadOnly distinguishes MC's built-in tar filesystem from ExtFS helpers.
// In particular, moving out of a tarball cannot remove the original member.
func (a *Archive) ReadOnly() bool {
	if a.inner != nil && a.inner.remote != nil && a.inner.replace == nil {
		return true
	}
	return a.Helper == "utar" || a.inner != nil && a.inner.parent.ReadOnly()
}

// readTar indexes headers when member is empty. For extraction it streams
// just the requested file to a caller-owned path, never a path from the TAR.
// A compressed stream must be scanned again to reach the selected header.
func (a *Archive) readTar(member, dest string) ([]Entry, error) {
	file, err := os.Open(a.File)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	// Pick the decoder by signature so aliases such as .tgz work too.
	input := bufio.NewReader(file)
	magic, _ := input.Peek(6)
	var stream io.Reader = input
	switch string(magic[:min(3, len(magic))]) {
	case "\x1f\x8b\x08":
		gz, err := gzip.NewReader(input)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		stream = gz
	case "BZh":
		stream = bzip2.NewReader(input)
	default:
		if program := tarDecoder(string(magic), a.File); program != "" {
			return decodeTar(program, input, member, dest)
		}
	}
	return scanTar(stream, member, dest)
}

// scanTar always writes to the caller's destination, never to a header path.
func scanTar(stream io.Reader, member, dest string) ([]Entry, error) {
	var entries []Entry
	reader := tar.NewReader(stream)
	for {
		h, err := reader.Next()
		if err == io.EOF {
			if member != "" {
				return nil, os.ErrNotExist
			}
			return entries, nil
		}
		if err != nil {
			return nil, err
		}
		name := path.Clean(h.Name)
		if name == "." {
			continue
		}
		if !pathIsMember(name) {
			return nil, fmt.Errorf("invalid TAR path %q", h.Name)
		}
		if member == "" {
			e := Entry{Path: name, Size: h.Size, Dir: h.Typeflag == tar.TypeDir, Modified: h.ModTime.Local(), Perm: h.FileInfo().Mode()}
			switch h.Typeflag {
			case tar.TypeBlock, tar.TypeChar:
				e.Major, e.Minor = h.Devmajor, h.Devminor
			case tar.TypeSymlink:
				e.Target = h.Linkname
			case tar.TypeLink:
				e.dataPath = path.Clean(h.Linkname)
			}
			entries = append(entries, e)
		} else if name == member {
			out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
			if err != nil {
				return nil, err
			}
			_, err = io.Copy(out, reader)
			return nil, errors.Join(err, out.Close())
		}
	}
}

// indexTar shares one lookup table between hard links and symlinks.
// A hard link reuses a previous header, including its original data offset.
func indexTar(entries []Entry) (map[string]int, error) {
	index := make(map[string]int, len(entries))
	for i, e := range entries {
		if e.dataPath != "" {
			j, ok := index[e.dataPath]
			if !ok {
				return nil, fmt.Errorf("missing TAR link target %q", e.dataPath)
			}
			entries[i] = entries[j]
			entries[i].Path = e.Path
			if entries[i].dataPath == "" {
				entries[i].dataPath = e.dataPath
			}
		}
		index[e.Path] = i
	}
	return index, nil
}

// link returns the stored target without following it.
func (a *Archive) link(name string) string {
	if i, ok := a.index[name]; ok {
		return a.Entries[i].Target
	}
	return ""
}

// resolve follows TAR symlinks inside the archive namespace. Absolute links
// start at the archive root. No target is passed to the host filesystem.
func (a *Archive) resolve(name string) (string, error) {
	name = path.Clean(name)
	if len(a.index) == 0 {
		return name, nil
	}
	// MC limits virtual symlink traversal to fifteen levels.
	for range 15 {
		dir, rest := "", name
		for rest != "" {
			part, tail, _ := strings.Cut(rest, "/")
			full := path.Join(dir, part)
			if target := a.link(full); target != "" {
				if path.IsAbs(target) {
					dir = ""
				}
				name = strings.TrimPrefix(path.Join("/", dir, target, tail), "/")
				break
			}
			dir, rest = full, tail
		}
		if rest == "" {
			return path.Clean(name), nil
		}
	}
	return "", fmt.Errorf("too many symbolic links: %s", name)
}

// ReadLink preserves relative and dangling link text for F5.
func (a *Archive) ReadLink(name string) (string, error) {
	dir, err := a.resolve(path.Dir(name))
	if err != nil {
		return "", err
	}
	target := a.link(path.Join(dir, path.Base(name)))
	if target == "" {
		return "", fmt.Errorf("not a symbolic link: %s", name)
	}
	return target, nil
}
