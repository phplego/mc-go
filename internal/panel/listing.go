package panel

import "strings"

// Listing holds independent display preferences for one directory panel.
type Listing struct {
	Format               int
	Columns              int
	Custom, StatusFormat string
	UserStatus           bool
}

const (
	Full = iota
	Brief
	Long
	User
)

// Count returns the number of side-by-side file lists, not metadata fields.
func (l Listing) Count() int {
	if l.Format == Brief {
		return max(1, l.Columns)
	}
	return 1
}

// Wide listings cover both halves while their panel is active.
func (l Listing) Wide() bool {
	return l.Format == Long || l.Format == User && strings.HasPrefix(l.Custom, "full ")
}
