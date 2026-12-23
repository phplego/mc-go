package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"mc-go/internal/profile"
)

// MC's input dialogs prefix their section names with "inp". Spaces inside
// the brackets are significant, including the last space after "machine".
const (
	FTPLink   = "inp:ftplink_cmd: FTP to machine "
	ShellLink = "inp:fishlink_cmd: Shell link to machine "
	SFTPLink  = "inp:sftplink_cmd: SFTP to machine "
)

// InputHistory stores each field's values oldest first. Keep only accepted
// edits in pending so closing a second window can merge intervening writes.
type InputHistory struct {
	root    string
	limit   int
	lists   map[string][]string
	pending []historyEntry
}

// historyEntry records one accepted input in submission order.
type historyEntry struct {
	name, value string
	remove      bool
}

// OpenHistory loads the shared MC history unless recording is disabled.
func OpenHistory(limit int) (*InputHistory, error) {
	h := &InputHistory{limit: limit}
	if limit == 0 {
		return h, nil
	}
	var err error
	h.root, err = profile.DataDir()
	if err != nil {
		return nil, err
	}
	_, err = h.read()
	return h, err
}

// GLib key files escape backslashes, whitespace and embedded line breaks.
var historyDecode = strings.NewReplacer(`\\`, `\`, `\s`, " ", `\n`, "\n", `\t`, "\t", `\r`, "\r")
var historyEncode = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\t", `\t`, "\r", `\r`)

// read follows numeric key order even when a text editor reordered lines.
func (h *InputHistory) read() (string, error) {
	data, err := os.ReadFile(filepath.Join(h.root, "history"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	h.lists = make(map[string][]string)
	raw := string(data)
	sections, err := parseINI(strings.NewReader(raw))
	if err != nil {
		return "", err
	}
	for _, section := range sections {
		for i := 0; i < len(section.Values); i++ {
			// Empty rows are selectable, for example MC's final blank command.
			if text, ok := section.Values[strconv.Itoa(i)]; ok {
				h.remember(historyEntry{name: section.Name, value: historyDecode.Replace(text)})
			}
		}
	}
	return raw, nil
}

// Enabled also controls temporary history navigation in empty fields.
func (h *InputHistory) Enabled() bool { return h != nil && h.limit > 0 }

// Values is read-only. A disabled or absent history has no suggestions.
func (h *InputHistory) Values(name string) []string {
	if h == nil {
		return nil
	}
	return h.lists[name]
}

// Last supplies MC's most recent value for dialogs that prefill the input.
func (h *InputHistory) Last(name string) string {
	if list := h.Values(name); len(list) > 0 {
		return list[len(list)-1]
	}
	return ""
}

// remember moves a repeated value to the newest position before trimming.
func (h *InputHistory) remember(e historyEntry) {
	list := h.lists[e.name]
	if i := slices.Index(list, e.value); i >= 0 {
		list = slices.Delete(list, i, i+1)
	}
	if !e.remove {
		list = append(list, e.value)
	}
	h.lists[e.name] = list[max(0, len(list)-h.limit):]
}

// Add keeps connection passwords out of both the popup and the data file.
// A colon after the host separator denotes a port and must survive.
func (h *InputHistory) Add(name, value string) {
	if !h.Enabled() || name == "" || name == "cmdline" && strings.TrimSpace(value) == "" {
		return
	}
	if name == FTPLink || name == ShellLink || name == SFTPLink {
		start := 0
		if i := strings.Index(value, "://"); i >= 0 {
			start = i + 3
		}
		if at := strings.LastIndex(value, "@"); at > start {
			if colon := strings.IndexByte(value[start:at], ':'); colon >= 0 {
				value = value[:start+colon] + value[at:]
			}
		}
	}
	if len(h.lists[name]) > 0 && value == h.Last(name) {
		return
	}
	e := historyEntry{name: name, value: value}
	h.remember(e)
	h.pending = append(h.pending, e)
}

// Remove replays only the values visible to this session. A concurrent
// session may have appended other values before this one saves.
func (h *InputHistory) Remove(name string, values []string) {
	for _, value := range values {
		e := historyEntry{name: name, value: value, remove: true}
		h.remember(e)
		h.pending = append(h.pending, e)
	}
}

// Save never creates a file for a read-only visit. Replay this session's
// changes on the latest file and atomically replace the shared history.
func (h *InputHistory) Save() error {
	if h == nil || len(h.pending) == 0 {
		return nil
	}
	raw, err := h.read()
	if err != nil {
		return err
	}
	var names []string
	for _, e := range h.pending {
		h.remember(e)
		if !slices.Contains(names, e.name) {
			names = append(names, e.name)
		}
	}
	// Preserve unrelated MC sections verbatim, including directory history
	// and groups with keys that are not numeric input records.
	var out strings.Builder
	skip := false
	for _, line := range strings.SplitAfter(raw, "\n") {
		header := strings.TrimSpace(line)
		if strings.HasPrefix(header, "[") && strings.HasSuffix(header, "]") {
			skip = slices.Contains(names, header[1:len(header)-1])
		}
		if !skip {
			out.WriteString(line)
		}
	}
	for _, name := range names {
		if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n\n") {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "[%s]\n", name)
		for i, value := range h.lists[name] {
			text := historyEncode.Replace(value)
			// Escape spaces only at the edges. Commands stay human-readable.
			if strings.HasPrefix(text, " ") {
				text = `\s` + text[1:]
			}
			if strings.HasSuffix(text, " ") {
				text = text[:len(text)-1] + `\s`
			}
			fmt.Fprintf(&out, "%d=%s\n", i, text)
		}
	}
	if err := WriteProfileFile(filepath.Join(h.root, "history"), out.String()); err != nil {
		return err
	}
	h.pending = nil
	return nil
}
