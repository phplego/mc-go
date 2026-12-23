package ui

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// mountInfo selects the deepest enclosing mount, matching whole path
// components so a mount at /home never matches /home2.
func mountInfo(dir string, _ *unix.Statfs_t) (mount, device, kind string) {
	data, _ := os.ReadFile("/proc/self/mounts")
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		path := strings.ReplaceAll(fields[1], `\040`, " ")
		if len(path) >= len(mount) && (dir == path || strings.HasPrefix(dir, strings.TrimSuffix(path, "/")+"/")) {
			mount, device, kind = path, fields[0], fields[2]
		}
	}
	return
}
