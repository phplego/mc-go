package operations

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

// SameContents compares links as stored and never reads devices or FIFOs.
func (left Endpoint) SameContents(a string, right Endpoint, b string) (bool, error) {
	x, err := left.lstat(a)
	if err != nil {
		return false, err
	}
	y, err := right.lstat(b)
	if err != nil {
		return false, err
	}
	if x.Mode().Type() != y.Mode().Type() {
		return false, nil
	}
	if x.Mode()&os.ModeSymlink != 0 {
		u, err := left.ReadLink(a)
		if err != nil {
			return false, err
		}
		v, err := right.ReadLink(b)
		return u == v, err
	}
	if !x.Mode().IsRegular() {
		return false, fmt.Errorf("cannot compare special file %s", a)
	}
	f, err := left.open(a)
	if err != nil {
		return false, err
	}
	defer f.Close()
	g, err := right.open(b)
	if err != nil {
		return false, err
	}
	defer g.Close()
	var u, v [32768]byte
	for {
		n, e := io.ReadFull(f, u[:])
		m, d := io.ReadFull(g, v[:])
		if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
			return false, e
		}
		if d != nil && d != io.EOF && d != io.ErrUnexpectedEOF {
			return false, d
		}
		if !bytes.Equal(u[:n], v[:m]) {
			return false, nil
		}
		if n < len(u) {
			return true, nil
		}
	}
}
