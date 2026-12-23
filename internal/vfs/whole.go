package vfs

import (
	"io"
	"os"
	"time"
)

// wholeFiles adapts sequential protocols to the seekable files used by F3,
// F4 and resumed copies. Only one file at a time needs local disk space.
type wholeFiles struct {
	get        func(string, io.Writer) error
	put        func(string, io.Reader) error
	attributes interface {
		Chmod(string, os.FileMode) error
		Chtimes(string, time.Time, time.Time) error
		Remove(string) error
	}
}

// scratch unlinks the file immediately. Its descriptor remains usable until
// the viewer closes it, even if the panel has since disconnected.
func scratch() (*os.File, error) {
	f, err := os.CreateTemp("", "mc-go-*")
	if err != nil {
		return nil, err
	}
	if err = os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Open hands the viewer a complete snapshot positioned at byte zero.
func (w wholeFiles) Open(name string) (RemoteFile, error) {
	f, err := scratch()
	if err != nil {
		return nil, err
	}
	if err = w.get(name, f); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// stagedFile defers metadata until the upload creates the remote entry.
type stagedFile struct {
	*os.File
	mode  *os.FileMode
	stamp time.Time
}

func (f *stagedFile) Chmod(m os.FileMode) error { f.mode = &m; return nil }
func (f *stagedFile) SetModTime(t time.Time)    { f.stamp = t }

// Stage uploads only a complete local copy. The remote name is the random
// sibling allocated by the transfer, never the user's destination.
func (w wholeFiles) Stage(name string, write func(Stream) error) error {
	f, err := scratch()
	if err != nil {
		return err
	}
	defer f.Close()
	pending := &stagedFile{File: f}
	if err = write(pending); err != nil {
		return err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err = w.put(name, f); err != nil {
		return err
	}
	if pending.mode != nil {
		err = w.attributes.Chmod(name, *pending.mode)
	}
	if err == nil && !pending.stamp.IsZero() {
		err = w.attributes.Chtimes(name, pending.stamp, pending.stamp)
	}
	if err != nil {
		w.attributes.Remove(name)
	}
	return err
}

// remoteInfo carries listing attributes without requiring a local inode.
type remoteInfo struct {
	name  string
	size  int64
	mode  os.FileMode
	stamp time.Time
	sys   any
}

func (i remoteInfo) Name() string       { return i.name }
func (i remoteInfo) Size() int64        { return i.size }
func (i remoteInfo) Mode() os.FileMode  { return i.mode }
func (i remoteInfo) ModTime() time.Time { return i.stamp }
func (i remoteInfo) IsDir() bool        { return i.mode.IsDir() }
func (i remoteInfo) Sys() any           { return i.sys }
