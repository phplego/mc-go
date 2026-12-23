package profile

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDirectories checks the default shared profile and explicit XDG roots.
func TestDirectories(t *testing.T) {
	t.Setenv("HOME", "/home/test")
	for _, tc := range []struct{ config, data, wantConfig, wantData string }{
		{"", "", "/home/test/.config/mc", "/home/test/.local/share/mc"},
		{"/config", "/data", "/config/mc", "/data/mc"},
	} {
		t.Setenv("XDG_CONFIG_HOME", tc.config)
		t.Setenv("XDG_DATA_HOME", tc.data)
		if dir, err := ConfigDir(); err != nil || dir != tc.wantConfig {
			t.Errorf("ConfigDir() = %q, %v; want %q", dir, err, tc.wantConfig)
		}
		if dir, err := DataDir(); err != nil || dir != tc.wantData {
			t.Errorf("DataDir() = %q, %v; want %q", dir, err, tc.wantData)
		}
	}
}

// TestResourceDirs prevents a missing home from redirecting lookups to cwd.
func TestResourceDirs(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	if dirs := ResourceDirs("skins", "/system"); len(dirs) != 1 || dirs[0] != "/system" {
		t.Fatalf("unexpected search path: %v", dirs)
	}
}

// TestLinkedInstallation checks that a launcher symlink and the distribution
// layout resolve to their respective configuration directories.
func TestLinkedInstallation(t *testing.T) {
	// A temporary root itself can be a symlink, as /tmp is on Darwin.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(root, "opt", "mc")
	for _, dir := range []string{root, prefix} {
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(prefix, "bin/mc"), nil, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../opt/mc/bin/mc", filepath.Join(root, "bin/mc")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(alias, "bin"))
	if got := configRoot(installPrefix()); got != filepath.Join(prefix, "etc/mc") {
		t.Fatal(got)
	}
	t.Setenv("PATH", "")
	if got := configRoot(installPrefix()); got != "/etc/mc" {
		t.Fatal(got)
	}
}
