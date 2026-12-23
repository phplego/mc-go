package panel

import (
	"testing"
	"time"
)

// TestDateFormats checks both inclusive boundaries and the width shared
// by old and recent timestamps in a custom panel listing.
func TestDateFormats(t *testing.T) {
	d := DateFormats("%F %T", "%F")
	stamp := time.Date(2020, 2, 1, 7, 8, 9, 0, time.UTC)
	if d.Width != 19 {
		t.Fatal(d.Width)
	}
	for _, offset := range []time.Duration{-time.Hour, 180 * 24 * time.Hour} {
		if got := d.Date(stamp, stamp.Add(offset)); got != "2020-02-01 07:08:09" {
			t.Fatal(got)
		}
	}
	for _, offset := range []time.Duration{-time.Hour - time.Second, 180*24*time.Hour + time.Second} {
		if got := d.Date(stamp, stamp.Add(offset)); got != "2020-02-01" {
			t.Fatal(got)
		}
	}
}
