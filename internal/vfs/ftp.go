package vfs

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bgentry/go-netrc/netrc"

	"mc-go/internal/profile"
)

// FTPOptions applies to new connections. An open session keeps the login
// and listing policy it negotiated when the panel connected.
type FTPOptions struct {
	Log                                *os.File // Command line only. Never persist a log path in the profile.
	RetrySeconds                       int
	IgnoreChmodErrors                  bool
	AnonymousPassword                  string
	UseNetrc, ChangeDirFirst, UnixList bool
	ProxyHost                          string
	AlwaysProxy, Passive, PassiveProxy bool
}

// DefaultFTPOptions supplies the same defaults for panels and headless callers.
func DefaultFTPOptions() FTPOptions {
	return FTPOptions{RetrySeconds: 30, IgnoreChmodErrors: true, AnonymousPassword: "anonymous@", UseNetrc: true, ChangeDirFirst: true,
		ProxyHost: "gate", Passive: true, UnixList: true}
}

// useProxy follows MC's host rules. A leading ! forces the gateway,
// while unqualified names and entries in mc.no_proxy normally stay local.
func (o FTPOptions) useProxy(host string) bool {
	if strings.HasPrefix(host, "!") {
		return true
	}
	if !o.AlwaysProxy || !strings.Contains(host, ".") {
		return false
	}
	data, _ := os.ReadFile(profile.SystemConfig + "/mc.no_proxy")
	for _, line := range strings.Split(string(data), "\n") {
		if strings.EqualFold(host, line) || strings.HasPrefix(line, ".") && strings.HasSuffix(host, line) {
			return false
		}
	}
	return true
}

// ftpAccount reads only a private regular file. Missing or malformed
// entries leave the anonymous login available.
func ftpAccount(host string) (string, string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", ""
	}
	file, err := os.Open(filepath.Join(home, ".netrc"))
	if err != nil {
		return "", ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&077 != 0 {
		return "", ""
	}
	accounts, err := netrc.Parse(file)
	if err == nil {
		m := accounts.FindMachine(host)
		if m != nil && m.Login != "" {
			return m.Login, m.Password
		}
	}
	return "", ""
}

// ftpClient serializes the control channel, including the final reply after
// each data transfer. A background job may share a connection with a panel.
type ftpClient struct {
	log               *os.File
	ignoreChmodErrors bool
	wholeFiles
	mu                        sync.Mutex
	conn                      *textproto.Conn
	local, peer               *net.TCPAddr
	passive, mfmt, mdtm, mlsd bool
	list                      string
	changeDirFirst            bool
}

// connectFTP keeps credentials out of the displayed address. Ask for a
// password only when the user explicitly selected a named account.
func connectFTP(address string, ask AskPass, options FTPOptions) (*Remote, string, error) {
	u, err := url.Parse(strings.TrimPrefix(address, "/"))
	if err != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(u.User.Username()+u.Path, "\r\n\x00") {
		return nil, "", errors.New("invalid FTP address")
	}
	// Resolve the gateway before asking for credentials. The proxy has
	// its own transfer mode and must never be bypassed on failure.
	endpoint, passive := u, options.Passive
	host := strings.TrimPrefix(u.Hostname(), "!")
	if host == "" || strings.ContainsAny(host, "\r\n\x00") {
		return nil, "", errors.New("invalid FTP target")
	}
	if options.useProxy(u.Hostname()) {
		endpoint, err = url.Parse("ftp://" + options.ProxyHost)
		if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Path != "" || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return nil, "", errors.New("invalid FTP proxy")
		}
		passive = options.PassiveProxy
	}
	user := u.User.Username()
	password, given := u.User.Password()
	if given {
		return nil, "", errors.New("use the FTP password prompt")
	}
	// MC prompts for an explicit login even if it matches .netrc.
	if user == "" && options.UseNetrc {
		user, password = ftpAccount(host)
	}
	if user == "" {
		user = "anonymous"
	}
	// A gateway routes USER to the target, but the password dialog names
	// the physical peer. Neither address contains the password.
	peer := url.URL{Scheme: "ftp", Host: endpoint.Host, User: url.User(user)}
	login := user
	if endpoint != u {
		login += "@" + host
	}
	port := endpoint.Port()
	if port == "" {
		port = "21"
	}
	var f *ftpClient
	for {
		if password == "" && (user == "anonymous" || user == "ftp") {
			password = "-" + options.AnonymousPassword
		} else if password == "" {
			if ask == nil {
				return nil, "", errors.New("FTP password required")
			}
			var ok bool
			password, ok = ask(peer.String(), "Password:", "ftp")
			if !ok {
				return nil, "", errors.New("FTP authentication cancelled")
			}
		}
		if strings.ContainsAny(login+password, "\r\n\x00") {
			return nil, "", errors.New("invalid FTP credentials")
		}
		f, err = ftpLogin(net.JoinHostPort(endpoint.Hostname(), port), login, password, options.Log)
		if err == nil {
			break
		}
		// MC retries only a rejected USER. Never replay a rejected password,
		// retry network errors, or loop without an interactive cancellation key.
		if !errors.Is(err, ErrFTPUser) || options.RetrySeconds <= 0 || ask == nil {
			return nil, "", err
		}
		for n := options.RetrySeconds; n > 0; n-- {
			if _, ok := ask(peer.String(), fmt.Sprintf("Waiting to retry... %d (Control-G to cancel)", n), "ftp-retry"); !ok {
				return nil, "", err
			}
		}
		password = ""
	}
	f.ignoreChmodErrors = options.IgnoreChmodErrors
	f.passive, f.changeDirFirst = passive, options.ChangeDirFirst
	f.list = "LIST -la"
	if !options.UnixList {
		f.list = "LIST"
		f.mlsd = false
	}
	dir := u.Path
	if dir == "" {
		msg, err := f.command(2, "PWD")
		_, quoted, ok := strings.Cut(msg, `"`)
		if err != nil || !ok {
			dir = "/"
		} else {
			dir, _, _ = strings.Cut(quoted, `"`)
		}
	}
	u.Path, u.RawPath = "", ""
	f.wholeFiles = wholeFiles{f.download, f.upload, f}
	return &Remote{Client: f, Base: "/" + u.String(), users: 1}, dir, nil
}

// USER rejection and PASS rejection have distinct recovery paths in MC.
var (
	ErrFTPUser     = errors.New("FTP login rejected")
	ErrFTPPassword = errors.New("FTP password rejected")
)

// ftpLogin negotiates binary transfers and discovers optional timestamp
// commands. Servers predating FEAT still support the basic file operations.
func ftpLogin(address, user, password string, log *os.File) (*ftpClient, error) {
	c, err := net.DialTimeout("tcp", address, ftpTimeout)
	if err != nil {
		return nil, err
	}
	f := &ftpClient{log: log, conn: textproto.NewConn(c), local: c.LocalAddr().(*net.TCPAddr), peer: c.RemoteAddr().(*net.TCPAddr)}
	c.SetDeadline(time.Now().Add(ftpTimeout))
	defer c.SetDeadline(time.Time{})
	if _, err = f.reply(2, ""); err == nil {
		_, err = f.command(2, "USER "+user)
		var reply *textproto.Error
		if errors.As(err, &reply) {
			if reply.Code == 331 {
				_, err = f.command(2, "PASS "+password)
				if errors.As(err, &reply) {
					err = ErrFTPPassword
				}
			} else if reply.Code >= 400 {
				err = ErrFTPUser
			}
		}
	}
	if err == nil {
		_, err = f.command(2, "TYPE I")
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	features, _ := f.command(2, "FEAT")
	for _, feature := range strings.Fields(strings.ToUpper(features)) {
		switch feature {
		case "MLST", "MLSD":
			f.mlsd = true
		case "MFMT":
			f.mfmt = true
		case "MDTM":
			f.mdtm = true
		}
	}
	return f, nil
}

// request rejects line breaks even in names copied from local files. FTP
// sends one line per command and has no escape for embedded CR or LF.
func (f *ftpClient) request(name string, run func(string) error) error {
	if strings.ContainsAny(name, "\r\n\x00") {
		return os.ErrInvalid
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return run(name)
}

// Lstat uses the parent listing because SIZE cannot distinguish missing
// names from directories. Do not translate denied listings to "not found".
func (f *ftpClient) Lstat(name string) (os.FileInfo, error) {
	if name == "/" {
		// MC uses the Unix epoch for the synthetic FTP root inside a child.
		return remoteInfo{name: "/", mode: os.ModeDir | 0755, stamp: time.Unix(0, 0)}, nil
	}
	entries, err := f.ReadDir(path.Dir(name))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name() == path.Base(name) {
			// LIST drops seconds and even the time of day for old entries.
			// Preserve exact timestamps for transfer checks when supported.
			if f.mdtm && e.Mode().IsRegular() {
				info := e.(remoteInfo)
				err := f.request(name, func(n string) error {
					stamp, err := f.command(2, "MDTM "+n)
					if err == nil {
						if t, err := time.Parse("20060102150405", stamp); err == nil {
							info.stamp = t
						}
					}
					return nil
				})
				return info, err
			}
			return e, nil
		}
	}
	return nil, os.ErrNotExist
}

// ReadLink returns the target only when LIST actually supplied one.
func (f *ftpClient) ReadLink(name string) (string, error) {
	e, err := f.Lstat(name)
	if err != nil {
		return "", err
	}
	if target, ok := e.Sys().(string); ok && target != "" {
		return target, nil
	}
	return "", errors.ErrUnsupported
}

// RealPath follows final links with a finite bound for cyclic listings.
func (f *ftpClient) RealPath(name string) (string, error) {
	for i := 0; i < 40; i++ {
		e, err := f.Lstat(name)
		if err != nil {
			return "", err
		}
		if e.Mode()&os.ModeSymlink == 0 {
			return name, nil
		}
		target, _ := e.Sys().(string)
		if target == "" {
			return "", errors.ErrUnsupported
		}
		if !path.IsAbs(target) {
			target = path.Join(path.Dir(name), target)
		}
		name = path.Clean(target)
	}
	return "", errors.New("too many symbolic links")
}

// Stat follows links for directory navigation.
func (f *ftpClient) Stat(name string) (os.FileInfo, error) {
	e, err := f.Lstat(name)
	if err != nil || e.Mode()&os.ModeSymlink == 0 {
		return e, err
	}
	target, err := f.RealPath(name)
	if err != nil {
		return nil, err
	}
	return f.Lstat(target)
}

// download consumes the final server reply before releasing the connection.
func (f *ftpClient) download(name string, w io.Writer) error {
	return f.request(name, func(name string) error {
		return f.transfer("RETR "+name, func(c net.Conn) error { _, err := io.Copy(w, c); return err })
	})
}

// upload removes a partial staging file if the data connection failed.
func (f *ftpClient) upload(name string, r io.Reader) error {
	return f.request(name, func(name string) error {
		if err := f.transfer("STOR "+name, func(c net.Conn) error { _, err := io.Copy(c, r); return err }); err != nil {
			f.command(2, "DELE "+name)
			return err
		}
		return nil
	})
}

// Rename checks both arguments before sending RNFR and RNTO together.
func (f *ftpClient) Rename(from, to string) error {
	if strings.ContainsAny(to, "\r\n\x00") {
		return os.ErrInvalid
	}
	return f.request(from, func(name string) error {
		if _, err := f.command(3, "RNFR "+name); err != nil {
			return err
		}
		_, err := f.command(2, "RNTO "+to)
		return err
	})
}

// PosixRename relies on the server's overwrite policy. Never delete the
// original to work around a rejected rename.
func (f *ftpClient) PosixRename(a, b string) error { return f.Rename(a, b) }

// simple serializes single-command operations with ongoing transfers.
func (f *ftpClient) simple(line string) error {
	return f.request(line, func(cmd string) error { _, err := f.command(2, cmd); return err })
}
func (f *ftpClient) Mkdir(p string) error           { return f.simple("MKD " + p) }
func (f *ftpClient) Remove(p string) error          { return f.simple("DELE " + p) }
func (f *ftpClient) RemoveDirectory(p string) error { return f.simple("RMD " + p) }
func (f *ftpClient) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.send("QUIT")
	return f.conn.Close()
}

// FTP has no portable link commands.
func (f *ftpClient) Link(string, string) error    { return errors.ErrUnsupported }
func (f *ftpClient) Symlink(string, string) error { return errors.ErrUnsupported }

// Chmod always attempts SITE CHMOD, including after a staged upload.
// Ignore only server refusals when requested. A broken connection or an
// invalid filename must still stop the operation.
func (f *ftpClient) Chmod(name string, mode os.FileMode) error {
	err := f.simple(fmt.Sprintf("SITE CHMOD %04o %s", mode&07777, name))
	var reply *textproto.Error
	if errors.As(err, &reply) {
		if f.ignoreChmodErrors {
			return nil
		}
		return os.ErrPermission
	}
	return err
}

// Chtimes preserves modification times on servers advertising MFMT.
func (f *ftpClient) Chtimes(name string, _, stamp time.Time) error {
	if !f.mfmt {
		return nil
	}
	return f.simple("MFMT " + stamp.UTC().Format("20060102150405") + " " + name)
}
