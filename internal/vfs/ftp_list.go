package vfs

import (
	"bufio"
	"errors"
	"net"
	"net/textproto"
	"os"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
)

// ReadDir keeps CWD and LIST on one control channel. Some servers reject
// Unix flags. Like MC, remember that refusal and use a bare LIST thereafter.
func (f *ftpClient) ReadDir(dir string) ([]os.FileInfo, error) {
	var files []os.FileInfo
	err := f.request(dir, func(name string) error {
		for {
			line := f.list
			if line != "LIST -la" || f.changeDirFirst || strings.Contains(name, " ") {
				if _, err := f.command(2, "CWD "+name); err != nil {
					return err
				}
			} else {
				line += " " + strings.TrimSuffix(name, "/") + "/."
			}
			err := f.transfer(line, func(c net.Conn) error {
				scan := bufio.NewScanner(c)
				owners := make(map[string]sftp.FileStat)
				now := time.Now()
				for scan.Scan() {
					var entry remoteInfo
					var err error
					if line == "MLSD" {
						entry, err = machineEntry(scan.Text())
					} else {
						entry, err = ftpEntry(scan.Text(), now, owners)
					}
					if err != nil {
						return err
					}
					if entry.name == "" || entry.name == "." || entry.name == ".." {
						continue
					}
					if strings.ContainsAny(entry.name, "/\r\n\x00") {
						return os.ErrInvalid
					}
					files = append(files, entry)
				}
				return scan.Err()
			})
			var reply *textproto.Error
			if len(files) != 0 || !errors.As(err, &reply) || reply.Code < 500 {
				return err
			}
			// Only switch to a machine listing if the server advertised it and
			// explicitly rejected LIST itself. A denied directory stays denied.
			switch {
			case f.list == "LIST -la":
				f.list = "LIST"
			case f.list == "LIST" && f.mlsd && (reply.Code == 500 || reply.Code == 502):
				f.list = "MLSD"
			default:
				return err
			}
		}
	})
	return files, err
}

// Keep spaces in names, including spaces immediately after the separator.
// Unix servers print a year instead of a time for older entries.
var unixList = regexp.MustCompile(`^([dlsbp-][^ ]{9})[+@.]? +[0-9]+ +(\S+) +(\S+) +(\d+) +(\w+ +\d+ +[\d:]+) (.+)$`)
var dosList = regexp.MustCompile(`^(\d\d-\d\d-\d+ +\d\d:\d\d[AP]M) +(<DIR>|\d+) +(.+)$`)

// ftpEntry preserves directory sizes and the mode bits consumed by Chmod.
// Reuse the same numeric attributes as shell and SFTP listings.
func ftpEntry(line string, now time.Time, owners map[string]sftp.FileStat) (remoteInfo, error) {
	var e remoteInfo
	if line == "" || strings.HasPrefix(line, "total ") {
		return e, nil
	}
	if m := dosList.FindStringSubmatch(line); m != nil {
		e.name, e.mode = m[3], 0644
		layout := "01-02-06 03:04PM"
		if m[1][8:9] != " " {
			layout = "01-02-2006 03:04PM"
		}
		e.stamp, _ = time.ParseInLocation(layout, m[1], time.Local)
		if m[2] == "<DIR>" {
			e.mode = os.ModeDir | 0755
		} else {
			e.size, _ = strconv.ParseInt(m[2], 10, 64)
		}
		return e, nil
	}
	m := unixList.FindStringSubmatch(line)
	if m == nil {
		return e, errors.New("unsupported FTP listing")
	}
	e.name = m[6]
	e.size, _ = strconv.ParseInt(m[4], 10, 64)
	date := m[5]
	layout := "Jan 2 2006"
	if strings.Contains(date, ":") {
		layout = "Jan 2 15:04 2006"
		date += " " + strconv.Itoa(now.Year())
	}
	e.stamp, _ = time.ParseInLocation(layout, date, time.Local)
	// A December file shown in January belongs to the preceding year.
	if strings.Contains(m[5], ":") && e.stamp.After(now.AddDate(0, 0, 1)) {
		e.stamp = e.stamp.AddDate(-1, 0, 0)
	}
	st := &sftp.FileStat{Mode: 0100000}
	switch m[1][0] {
	case 'd':
		st.Mode = 0040000
	case 'l':
		st.Mode = 0120000
	case 'p':
		st.Mode = 0010000
	case 's':
		st.Mode = 0140000
	case 'b':
		st.Mode = 0060000
	}
	for i, ch := range m[1][1:] {
		if strings.ContainsRune("rwxst", ch) {
			st.Mode |= 0400 >> i
		}
		if strings.ContainsRune("sStT", ch) {
			st.Mode |= 04000 >> (i / 3)
		}
	}
	e.mode, e.sys = st.FileMode(), st
	if e.mode&os.ModeSymlink != 0 {
		e.name, e.sys, _ = strings.Cut(e.name, " -> ")
	} else {
		// Unix listings repeat owner/group pairs. Resolve each pair only
		// once per listing, including when the system uses network accounts.
		key := m[2] + " " + m[3]
		ids, found := owners[key]
		if !found {
			owner, group := m[2], m[3]
			if u, err := user.Lookup(owner); err == nil {
				owner = u.Uid
			}
			if g, err := user.LookupGroup(group); err == nil {
				group = g.Gid
			}
			uid, _ := strconv.ParseUint(owner, 10, 32)
			gid, _ := strconv.ParseUint(group, 10, 32)
			ids.UID, ids.GID = uint32(uid), uint32(gid)
			owners[key] = ids
		}
		st.UID, st.GID = ids.UID, ids.GID
	}
	return e, nil
}

// machineEntry splits the facts at the first space only. RFC 3659 times
// are UTC, and cdir/pdir represent synthetic navigation rows.
func machineEntry(line string) (remoteInfo, error) {
	facts, name, ok := strings.Cut(line, " ")
	if !ok {
		return remoteInfo{}, errors.New("invalid MLSD entry")
	}
	e := remoteInfo{name: name, mode: 0644}
	for _, fact := range strings.Split(strings.ToLower(facts), ";") {
		key, value, _ := strings.Cut(fact, "=")
		switch key {
		case "type":
			switch value {
			case "cdir", "pdir":
				return remoteInfo{}, nil
			case "dir":
				e.mode = os.ModeDir | 0755
			}
		case "size":
			size, err := strconv.ParseInt(value, 10, 64)
			if err != nil || size < 0 {
				return remoteInfo{}, errors.New("invalid MLSD size")
			}
			e.size = size
		case "modify":
			e.stamp, _ = time.Parse("20060102150405", value)
		}
	}
	return e, nil
}
