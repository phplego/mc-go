package vfs

import (
	"io"
	"os"
	"time"

	"github.com/pkg/sftp"
)

// Stream covers sequential copies, resumed transfers and metadata preservation.
type Stream interface {
	io.ReadWriteCloser
	io.Seeker
	Name() string
	Chmod(os.FileMode) error
	Stat() (os.FileInfo, error)
}

// RemoteFile also supports random reads by the viewer.
type RemoteFile interface {
	Stream
	io.ReaderAt
}

// Client operates on absolute server paths. Stage writes a fresh sibling of
// the target. The caller checks for conflicts before publishing it by rename.
type Client interface {
	io.Closer
	Stat(string) (os.FileInfo, error)
	Lstat(string) (os.FileInfo, error)
	ReadDir(string) ([]os.FileInfo, error)
	RealPath(string) (string, error)
	ReadLink(string) (string, error)
	Open(string) (RemoteFile, error)
	Stage(string, func(Stream) error) error
	Mkdir(string) error
	Remove(string) error
	RemoveDirectory(string) error
	Rename(string, string) error
	PosixRename(string, string) error
	Chmod(string, os.FileMode) error
	Chtimes(string, time.Time, time.Time) error
	Link(string, string) error
	Symlink(string, string) error
}

// sftpClient keeps the subsystem's native seekable files and exclusive create.
type sftpClient struct{ *sftp.Client }

// Open leaves even very large files on the server for on-demand reads.
func (s *sftpClient) Open(name string) (RemoteFile, error) { return s.Client.Open(name) }

// Stage removes only a file that this connection successfully created.
func (s *sftpClient) Stage(name string, write func(Stream) error) error {
	f, err := s.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	err = write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		s.Remove(name)
	}
	return err
}
