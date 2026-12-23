package vfs

import (
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// TestFTPAddress rejects credentials in bookmarks and control characters
// before a login prompt or FTP command can reach the server.
func TestFTPAddress(t *testing.T) {
	if !RemoteBookmark("/ftp://user@host:21/pub") || RemoteBookmark("ftp://user:secret@host") {
		t.Fatal("unexpected FTP bookmark policy")
	}
	for _, address := range []string{"ftp://user:secret@host", "ftp://user@host/a%0Ab", "ftp://user%0D@host"} {
		_, _, err := ConnectInteractive(address, func(string, string, string) (string, bool) {
			t.Fatal("prompted for an invalid address")
			return "", false
		})
		if err == nil {
			t.Fatal("accepted invalid FTP address")
		}
	}
}

// TestFTPRoute rejects an unavailable route before collecting a password.
// A failed gateway configuration must never switch to a direct login.
func TestFTPRoute(t *testing.T) {
	options := DefaultFTPOptions()
	ask := func(string, string, string) (string, bool) {
		t.Fatal("prompted before checking FTP route")
		return "", false
	}
	options.ProxyHost = ""
	if _, _, err := connectFTP("ftp://user@!local", ask, options); err == nil {
		t.Fatal("accepted empty proxy")
	}
}

// TestFTPListing covers attributes that affect sorting, Ctrl+X C and
// symlink navigation. Directory sizes come from LIST, including zero.
func TestFTPListing(t *testing.T) {
	owners := make(map[string]sftp.FileStat)
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	dir, err := ftpEntry("drwxr-x--- 2 1000 1000 4096 Dec 31 23:59 some folder", now, owners)
	if err != nil || !dir.IsDir() || dir.Size() != 4096 || dir.Mode().Perm() != 0750 || dir.Name() != "some folder" || dir.ModTime().Year() != 2025 {
		t.Fatal(dir, err)
	}
	link, err := ftpEntry("lrwxrwxrwx 1 root root 3 Jan  1  2020 a -> b c", now, owners)
	if err != nil || link.Name() != "a" || link.Sys() != "b c" {
		t.Fatal(link, err)
	}
	file, err := ftpEntry("01-02-26  01:05PM             512 a file", now, owners)
	if err != nil || file.Size() != 512 || file.Name() != "a file" || file.ModTime().Hour() != 13 {
		t.Fatal(file, err)
	}
}
