package panel

import "testing"

// TestShortPanelEnd checks that the intermediate empty row cannot
// accidentally select a file for a destructive command.
func TestShortPanelEnd(t *testing.T) {
	p := Panel{Rows: make([]Entry, 5)}
	p.Rows[4].Name = "last"
	for _, want := range []int{3, 6, 4, 4} {
		p.Boundary(true, 7, true)
		if p.Index != want {
			t.Fatalf("End reached %d, want %d", p.Index, want)
		}
		if want == 6 && (p.Current() != nil || p.Status() != "" || len(p.Selected()) != 0) {
			t.Fatal("blank row selected a file")
		}
	}
}
