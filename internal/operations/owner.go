package operations

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
)

// identity resolves a numeric ID or account name. An omitted component leaves
// that part of the ownership unchanged, as required by lchown.
func identity(name string, group bool) (int, error) {
	if name == "" {
		return -1, nil
	}
	if _, err := strconv.ParseUint(name, 10, 32); err != nil {
		if group {
			g, err := user.LookupGroup(name)
			if err != nil {
				return 0, err
			}
			name = g.Gid
		} else {
			u, err := user.Lookup(name)
			if err != nil {
				return 0, err
			}
			name = u.Uid
		}
	}
	id, err := strconv.ParseUint(name, 10, 32)
	if err != nil || id == 1<<32-1 {
		return 0, errors.New("invalid user or group ID")
	}
	return int(id), nil
}

// SetOwner accepts user:group and an optional octal mode. Ownership changes
// operate on the link itself. Mode changes use the same safeguards as Chmod.
func SetOwner(paths []string, value string, advanced bool) error {
	fields := strings.Split(value, ":")
	if len(fields) > 3 || len(fields) == 3 && !advanced {
		return errors.New("invalid ownership format")
	}
	uid, err := identity(fields[0], false)
	if err != nil {
		return err
	}
	gid := -1
	if len(fields) > 1 {
		gid, err = identity(fields[1], true)
		if err != nil {
			return err
		}
	}
	var mode uint64
	if len(fields) == 3 {
		mode, err = strconv.ParseUint(fields[2], 8, 12)
		if err != nil {
			return errors.New("invalid octal mode")
		}
		for _, path := range paths {
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("cannot change permissions on a symlink")
			}
		}
	}
	if uid >= 0 || gid >= 0 {
		for _, path := range paths {
			if err = os.Lchown(path, uid, gid); err != nil {
				return err
			}
		}
	}
	if len(fields) == 3 {
		return (Request{Action: "Chmod", Sources: paths, Mask: 07777, Mode: uint32(mode)}).Run()
	}
	return nil
}

// SetAttributes passes only attribute changes, never recursive switches or
// shell expressions. Panel paths are absolute and passed as separate arguments.
func SetAttributes(paths []string, changes ...string) error {
	for _, change := range changes {
		if len(change) < 2 || !strings.ContainsAny(change[:1], "+-") || strings.Trim(change[1:], "aAcCdDeFiIjmPsStTux") != "" {
			return errors.New("expected +flags or -flags")
		}
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("cannot change attributes on a symlink")
		}
		if out, err := exec.Command("chattr", append(changes, path)...).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// Attributes reads one entry, including directories. Reject links before
// invoking either utility so the dialog never describes their target.
func Attributes(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("cannot change attributes on a symlink")
	}
	out, err := exec.Command("lsattr", "-d", "--", path).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	flags, _, ok := strings.Cut(string(out), " ")
	if !ok {
		return "", errors.New("missing file attributes")
	}
	return flags, nil
}

// ApplyAttributes preserves unmarked flags, which can differ per file.
// A single chattr invocation applies both additions and removals.
func ApplyAttributes(paths []string, mask, values string) error {
	for _, path := range paths {
		flags, err := Attributes(path)
		if err != nil {
			return err
		}
		var add, remove string
		for _, flag := range mask {
			if strings.ContainsRune(flags, flag) == strings.ContainsRune(values, flag) {
				continue
			}
			if strings.ContainsRune(values, flag) {
				add += string(flag)
			} else {
				remove += string(flag)
			}
		}
		var changes []string
		if add != "" {
			changes = append(changes, "+"+add)
		}
		if remove != "" {
			changes = append(changes, "-"+remove)
		}
		if len(changes) > 0 {
			if err := SetAttributes([]string{path}, changes...); err != nil {
				return err
			}
		}
	}
	return nil
}
