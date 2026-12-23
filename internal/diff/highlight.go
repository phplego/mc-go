package diff

import "strings"

// Changes marks differing bytes after trimming the common prefix and suffix.
// Byte offsets match Go's range loop and MC's horizontal comparison.
func Changes(a, b string) []bool {
	mark := make([]bool, len(a))
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	for len(a) > start && len(b) > start && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	// MC splits around common fragments of at least five bytes, at most
	// ten levels deep. This keeps separate edits on the same line distinct.
	markChanges(a[start:], b[start:], mark[start:], 10)
	return mark
}

// markChanges finds the longest shared fragment, then compares its flanks.
// Skip matches shorter than the best one already found.
func markChanges(a, b string, mark []bool, depth int) {
	x, y, best := 0, 0, 4
	if depth > 0 {
		for i := 0; i+best < len(a) && best < len(b); i++ {
			j := strings.Index(b, a[i:i+best+1])
			if j < 0 {
				continue
			}
			x, y, best = i, j, best+1
			for i+best < len(a) && j+best < len(b) && a[i+best] == b[j+best] {
				best++
			}
		}
	}
	if best < 5 {
		for i := range len(a) {
			mark[i] = true
		}
		return
	}
	markChanges(a[:x], b[:y], mark, depth-1)
	markChanges(a[x+best:], b[y+best:], mark[x+best:], depth-1)
}
