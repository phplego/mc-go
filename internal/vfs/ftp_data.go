package vfs

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// FTP uses a separate TCP connection for each listing, upload and download.
// Bound the handshake, not the time required to transfer a large file.
const ftpTimeout = 30 * time.Second

// command sends one control line and consumes its entire multiline reply.
// The expected prefix is a reply class (1xx preliminary, 2xx complete).
func (f *ftpClient) command(class int, line string) (string, error) {
	if strings.ContainsAny(line, "\r\n\x00") {
		return "", os.ErrInvalid
	}
	if err := f.send(line); err != nil {
		return "", err
	}
	var password string
	if f.log != nil && strings.HasPrefix(line, "PASS ") {
		password = line[5:]
	}
	return f.reply(class, password)
}

// send records control traffic only. Never pass the original PASS line to
// the logger, including when the server rejects the credentials.
func (f *ftpClient) send(line string) error {
	if f.log != nil {
		text := line
		if strings.HasPrefix(line, "PASS ") {
			text = "PASS <Password not logged>"
		}
		fmt.Fprint(f.log, text, "\r\n")
	}
	return f.conn.PrintfLine("%s", line)
}

// reply also covers the initial greeting and the final transfer status.
// Some servers echo the rejected input in their diagnostic.
func (f *ftpClient) reply(class int, password string) (string, error) {
	code, msg, err := f.conn.ReadResponse(class)
	if f.log != nil && code != 0 {
		text := msg
		if password != "" {
			text = strings.ReplaceAll(text, password, "<Password not logged>")
		}
		fmt.Fprintf(f.log, "%03d %s\n", code, text)
	}
	return msg, err
}

// passiveData uses only the advertised port. A PASV address can be a
// private address behind NAT or point at an unrelated host.
func (f *ftpClient) passiveData() (net.Conn, error) {
	peer := *f.peer
	msg, err := f.command(2, "EPSV")
	if err == nil {
		_, rest, _ := strings.Cut(msg, "(")
		if len(rest) < 5 {
			return nil, errors.New("invalid EPSV reply")
		}
		port, _, _ := strings.Cut(rest[3:], rest[:1])
		peer.Port, err = strconv.Atoi(port)
	} else {
		if peer.IP.To4() == nil {
			return nil, err
		}
		msg, err = f.command(2, "PASV")
		if err != nil {
			return nil, err
		}
		_, rest, _ := strings.Cut(msg, "(")
		fields, _, _ := strings.Cut(rest, ")")
		parts := strings.Split(fields, ",")
		if len(parts) != 6 {
			return nil, errors.New("invalid PASV reply")
		}
		hi, a := strconv.ParseUint(parts[4], 10, 8)
		lo, b := strconv.ParseUint(parts[5], 10, 8)
		peer.Port, err = int(hi<<8|lo), errors.Join(a, b)
	}
	if err != nil || peer.Port < 1 || peer.Port > 65535 {
		return nil, errors.New("invalid FTP data port")
	}
	return net.DialTimeout("tcp", peer.String(), ftpTimeout)
}

// activeData binds to the control connection's interface. MC tries PORT
// on IPv4, then EPRT. IPv6 requires EPRT from the start.
func (f *ftpClient) activeData() (*net.TCPListener, error) {
	local := *f.local
	local.Port = 0
	l, err := net.ListenTCP("tcp", &local)
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	family := 2
	if local.IP.To4() != nil {
		family = 1
		address := strings.ReplaceAll(local.IP.String(), ".", ",")
		if _, err = f.command(2, fmt.Sprintf("PORT %s,%d,%d", address, port>>8, port&255)); err == nil {
			return l, nil
		}
	}
	if _, err = f.command(2, fmt.Sprintf("EPRT |%d|%s|%d|", family, local.IP, port)); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// transfer owns the data socket until EOF. After a preliminary reply
// the server owes us a completion reply even if local I/O fails. Leaving
// it unread would attribute that result to the next panel operation.
func (f *ftpClient) transfer(line string, run func(net.Conn) error) error {
	var data net.Conn
	var listener *net.TCPListener
	var err error
	if f.passive {
		data, err = f.passiveData()
		if err != nil {
			// MC remembers an unavailable passive service for this login.
			f.passive = false
		}
	}
	if data == nil {
		listener, err = f.activeData()
		if err != nil {
			return err
		}
		defer listener.Close()
	}
	if _, err = f.command(1, line); err != nil {
		if data != nil {
			data.Close()
		}
		return err
	}
	if listener != nil {
		listener.SetDeadline(time.Now().Add(ftpTimeout))
		data, err = listener.Accept()
		if err != nil || !data.RemoteAddr().(*net.TCPAddr).IP.Equal(f.peer.IP) {
			if data != nil {
				data.Close()
			}
			f.conn.Close()
			if err != nil {
				return err
			}
			return errors.New("unexpected FTP data peer")
		}
	}
	err = run(data)
	closed := data.Close()
	_, reply := f.reply(2, "")
	return errors.Join(err, closed, reply)
}
