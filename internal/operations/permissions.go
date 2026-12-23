package operations

import (
	"fmt"
	"os"
	"os/user"
	"strconv"

	"github.com/pkg/sftp"
	"golang.org/x/sys/unix"
)

// Permissions carries the Unix mode including file type for the octal display.
type Permissions struct {
	Mode         uint32
	Owner, Group string
}

// permissionBits keeps the POSIX file type and special bits intact. SFTP
// exposes the raw mode in FileStat, unlike Go's portable FileMode.
func (e Endpoint) permissionBits(path string) (mode, uid, gid uint32, err error) {
	if e.Client != nil {
		info, err := e.Client.Lstat(path)
		if err != nil {
			return 0, 0, 0, err
		}
		st, ok := info.Sys().(*sftp.FileStat)
		if !ok {
			return 0, 0, 0, fmt.Errorf("remote permissions unavailable: %s", path)
		}
		mode, uid, gid = st.Mode, st.UID, st.GID
	} else {
		var st unix.Stat_t
		err = unix.Lstat(path, &st)
		mode, uid, gid = uint32(st.Mode), st.Uid, st.Gid
	}
	if err == nil && mode&unix.S_IFMT == unix.S_IFLNK {
		err = fmt.Errorf("cannot change permissions of a symbolic link: %s", path)
	}
	return mode, uid, gid, err
}

// ReadPermissions uses the local account database for display, like MC.
// Numeric IDs are preserved if no matching name is available.
func (e Endpoint) ReadPermissions(path string) (Permissions, error) {
	mode, uid, gid, err := e.permissionBits(path)
	if err != nil {
		return Permissions{}, err
	}
	p := Permissions{mode, strconv.Itoa(int(uid)), strconv.Itoa(int(gid))}
	if u, err := user.LookupId(p.Owner); err == nil {
		p.Owner = u.Username
	}
	if g, err := user.LookupGroupId(p.Group); err == nil {
		p.Group = g.Name
	}
	return p, nil
}

// changeMode merges only the selected bits with each entry's current mode.
// SFTP v3 has no no-follow chmod flag. Reject links again after the prompt.
func (r Request) changeMode() error {
	// Reapplying the same mode can require privileges even for a no-op.
	if r.Mask == 0 {
		return nil
	}
	for _, path := range r.Sources {
		mode, _, _, err := r.From.permissionBits(path)
		if err != nil {
			return err
		}
		bits := (mode&^r.Mask | r.Mode&r.Mask) & 07777
		if r.From.Client != nil {
			err = r.From.Client.Chmod(path, os.FileMode(bits))
		} else {
			err = unix.Fchmodat(unix.AT_FDCWD, path, bits, unix.AT_SYMLINK_NOFOLLOW)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}
