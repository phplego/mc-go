package app

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestExternalDefaults checks the programs used with an empty environment.
func TestExternalDefaults(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, key := range []string{"EDITOR", "VIEWER", "PAGER"} {
		t.Setenv(key, "")
	}
	if externalProgram(true) != "vi" || externalProgram(false) != "view" {
		t.Fatal("unexpected default programs")
	}
}

// TestRawView bypasses both the external viewer and gzip decoding.
func TestRawView(t *testing.T) {
	a := testSession(t)
	var raw bytes.Buffer
	z := gzip.NewWriter(&raw)
	z.Write([]byte("uncompressed"))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	p := &a.panels[0]
	if err := os.WriteFile(filepath.Join(p.Path, "source"), raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	p.SelectName("source")
	a.panelKey(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModShift))
	if a.doc == nil || a.doc.read.Data != raw.String() || a.doc.read.Hex {
		t.Fatal("raw view must show the original bytes in text mode")
	}
	a.doc.read.Close()
}

// TestRemoteExternalView lets a viewer modify its copy. F3 must not send
// the changes to the server, even when the chosen program is an editor.
func TestRemoteExternalView(t *testing.T) {
	useTestSFTP(t)
	a := testSession(t)
	dir := t.TempDir()
	name := filepath.Join(dir, "note")
	if err := os.WriteFile(name, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(dir, "viewer")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nprintf '%s' \"$1\" > \"$LOG\"\nprintf changed > \"$1\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIEWER", helper)
	t.Setenv("LOG", filepath.Join(dir, "log"))
	p := &a.panels[0]
	if err := p.Connect("sftp://test" + dir); err != nil {
		t.Fatal(err)
	}
	defer p.CloseRemote()
	p.SelectName("note")
	if err := a.open("View"); err != nil {
		t.Fatal(err)
	}
	path, err := os.ReadFile(os.Getenv("LOG"))
	if err != nil || filepath.Base(string(path)) != "note" {
		t.Fatal(string(path), err)
	}
	if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
		t.Fatal("working copy retained")
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "original" {
		t.Fatal(string(data), err)
	}
}
