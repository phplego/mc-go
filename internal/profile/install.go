package profile

import (
	"os"
	"os/exec"
	"path/filepath"
)

// Resolve the installation once, before panel navigation changes the working
// directory. A link in ~/.local/bin may point into a versioned installation.
var (
	Prefix       = installPrefix()
	Share        = filepath.Join(Prefix, "share", "mc")
	SystemConfig = configRoot(Prefix)
)

// installPrefix follows the original MC without executing it. Keep the system
// resource paths when only the distribution's data package is installed.
func installPrefix() string {
	if path, err := exec.LookPath("mc"); err == nil && filepath.IsAbs(path) {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Dir(filepath.Dir(real))
		}
	}
	return "/usr"
}

// ExtFSHelper searches only MC helper directories, never the shell PATH.
// User scripts override both upstream and distribution-provided helpers.
func ExtFSHelper(name string) string {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return ""
	}
	for _, dir := range ResourceDirs("extfs.d", Prefix+"/libexec/mc/extfs.d", Prefix+"/lib/mc/extfs.d") {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// configRoot accounts for the system package's split between /usr and /etc.
func configRoot(prefix string) string {
	if prefix == "/usr" {
		return "/etc/mc"
	}
	return filepath.Join(prefix, "etc", "mc")
}
