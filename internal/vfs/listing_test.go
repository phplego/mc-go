package vfs

import (
	"os"
	"testing"
	"time"
)

// TestListing uses an local directory and ages the saved entry
// directly so the test never depends on sleeping for a timeout.
func TestListing(t *testing.T) {
	root := t.TempDir()
	r := Remote{Client: localListing{}}
	check := func(seconds, want int) {
		t.Helper()
		items, err := r.Listing(root, seconds)
		if err != nil || len(items) != want {
			t.Fatalf("got %d entries, want %d: %v", len(items), want, err)
		}
	}
	check(900, 0)
	if err := os.Mkdir(root+"/new", 0700); err != nil {
		t.Fatal(err)
	}
	check(900, 0)
	check(0, 1)
	r.listings[root] = directorySnapshot{loaded: time.Now().Add(-time.Minute)}
	check(60, 1)
	if err := os.Remove(root + "/new"); err != nil {
		t.Fatal(err)
	}
	check(60, 1)
	r.Invalidate()
	check(60, 0)
}

// localListing delegates only the protocol operation used by Listing.
type localListing struct{ Client }

func (localListing) ReadDir(name string) ([]os.FileInfo, error) {
	d, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.Readdir(-1)
}
