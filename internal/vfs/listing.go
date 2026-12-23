package vfs

import (
	"os"
	"time"
)

// directorySnapshot holds immutable server attributes. The panel reapplies filters,
// sorting and time formatting on each visit.
type directorySnapshot struct {
	files  []os.FileInfo
	loaded time.Time
}

// Listing is only for panel navigation on the UI thread. Transfers, deletes
// and conflict checks always call the underlying client directly.
func (r *Remote) Listing(dir string, seconds int) ([]os.FileInfo, error) {
	if seconds <= 0 {
		return r.ReadDir(dir)
	}
	if old, ok := r.listings[dir]; ok && time.Since(old.loaded)/time.Second < time.Duration(seconds) {
		return old.files, nil
	}
	files, err := r.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if r.listings == nil {
		r.listings = make(map[string]directorySnapshot)
	}
	for name, item := range r.listings {
		if time.Since(item.loaded)/time.Second >= time.Duration(seconds) {
			delete(r.listings, name)
		}
	}
	r.listings[dir] = directorySnapshot{files, time.Now()}
	return files, nil
}

// Invalidate drops directory snapshots without closing the transport.
func (r *Remote) Invalidate() { r.listings = nil }
