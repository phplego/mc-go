package vfs

import (
	"io"
	"os/exec"
	"path/filepath"
	"strings"
)

// tarDecoder follows MC's compression signatures. Traditional LZMA streams
// have no reliable magic, so MC also recognizes their filename suffixes.
func tarDecoder(magic, name string) string {
	switch {
	case strings.HasPrefix(magic, "\xfd7zXZ\x00"):
		return "xz"
	case strings.HasPrefix(magic, "\x28\xb5\x2f\xfd"):
		return "zstd"
	case strings.HasPrefix(magic, "\x04\x22M\x18"):
		return "lz4"
	case strings.HasPrefix(magic, "LZIP"):
		return "lzip"
	case strings.HasPrefix(magic, "\x89LZO\x00\r"):
		return "lzop"
	case strings.HasPrefix(magic, "\x1f\x9d"), strings.HasPrefix(magic, "\x1f\x1e"), strings.HasPrefix(magic, "\x1f\xa0"):
		return "gzip"
	case magic == "\xffLZMA\x00", filepath.Ext(name) == ".tlz", filepath.Ext(name) == ".lzma":
		return "lzma"
	}
	return ""
}

// decodeTar streams the decoder's output into the same Go TAR reader.
// A listing consumes the trailer to catch decoder errors. Extraction can
// close the pipe early once the complete requested member has been read.
func decodeTar(program string, input io.Reader, member, dest string) ([]Entry, error) {
	cmd := exec.Command(program, "-dc")
	cmd.Stdin = input
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	entries, err := scanTar(pipe, member, dest)
	if err == nil && member == "" {
		_, err = io.Copy(io.Discard, pipe)
	}
	pipe.Close()
	if waitErr := cmd.Wait(); err == nil && member == "" {
		err = waitErr
	}
	return entries, err
}
