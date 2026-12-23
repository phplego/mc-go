package app

import (
	"github.com/gdamore/tcell/v2"
	"mc-go/internal/config"
	"mc-go/internal/operations"
	"mc-go/internal/ui"
	"os"
	"path/filepath"
	"testing"
)

// TestTransferConfirmation checks both responses against real file contents.
func TestTransferConfirmation(t *testing.T) {
	a := testSession(t)
	a.settings.SafeOverwrite = true
	a.settings.Preallocate = true
	dst := filepath.Join(a.panels[1].Path, "source")
	if err := os.WriteFile(dst, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	press := func(keys ...tcell.Key) {
		for _, key := range keys {
			a.key(tcell.NewEventKey(key, 0, 0))
		}
	}
	press(tcell.KeyF5, tcell.KeyEnter)
	a.waitJob(t, true)
	if p := a.view.Work; p == nil || p.Focus != 1 {
		t.Fatal("overwrite should default to No")
	}
	press(tcell.KeyEnter)
	a.waitJob(t, false)
	if data, err := os.ReadFile(dst); err != nil || string(data) != "keep" {
		t.Fatal(string(data), err)
	}
	press(tcell.KeyF5, tcell.KeyEnter)
	a.waitJob(t, true)
	press(tcell.KeyLeft, tcell.KeyEnter)
	a.waitJob(t, false)
	if data, err := os.ReadFile(dst); err != nil || string(data) != "data" {
		t.Fatal(string(data), err)
	}
}

// TestHistoryRecall ensures selecting a command never executes it immediately.
func TestHistoryRecall(t *testing.T) {
	a := testSession(t)
	a.view.CommandPrompt = true
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	history, err := config.OpenHistory(60)
	if err != nil {
		t.Fatal(err)
	}
	a.history = history
	a.view.Inputs = &ui.Inputs{InputHistory: history}
	root := a.panels[0].Path
	if err := os.Mkdir(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	a.view.Prompt = ui.CommandField("cd sub")
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	a.key(enter)
	if a.panels[0].Path != filepath.Join(root, "sub") {
		t.Fatal("cd failed")
	}
	a.command("Command history")
	a.key(enter)
	if a.view.Prompt.Value() != "cd sub" || len(a.history.Values("cmdline")) != 1 {
		t.Fatal("command history")
	}
}

// TestRecursiveConfirmation keeps the second question even without the first.
func TestRecursiveConfirmation(t *testing.T) {
	a := testSession(t)
	a.settings.ConfirmDelete = false
	p := &a.panels[0]
	path := filepath.Join(p.Path, "sub")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "child"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.Reload(false); err != nil {
		t.Fatal(err)
	}
	p.SelectName("sub")
	a.key(tcell.NewEventKey(tcell.KeyF8, 0, 0))
	if a.dialog == nil {
		t.Fatal("missing recursive confirmation")
	}
	a.key(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	if _, err := os.Stat(filepath.Join(path, "child")); err != nil {
		t.Fatal(err)
	}
}

// TestBackgroundReplace requires the same completion event as a new copy.
func TestBackgroundReplace(t *testing.T) {
	a := testSession(t)
	dst := filepath.Join(a.panels[1].Path, "source")
	if err := os.WriteFile(dst, nil, 0600); err != nil {
		t.Fatal(err)
	}
	d := &ui.Dialog{Request: &operations.Request{Action: "Copy", Sources: a.panels[0].Selected(), Target: dst, Background: true}}
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	a.finishDialog(d, enter)
	a.waitJob(t, true)
	a.key(enter)
	a.waitJob(t, false)
	if data, err := os.ReadFile(dst); err != nil || string(data) != "data" {
		t.Fatal(string(data), err)
	}
}

// TestHiddenOverwrite rejects Enter while the window hides the confirmation.
func TestHiddenOverwrite(t *testing.T) {
	a := testSession(t)
	dst := filepath.Join(a.panels[1].Path, "source")
	if err := os.WriteFile(dst, nil, 0600); err != nil {
		t.Fatal(err)
	}
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	a.key(tcell.NewEventKey(tcell.KeyF5, 0, 0))
	a.key(enter)
	a.waitJob(t, true)
	a.view.Screen.(tcell.SimulationScreen).SetSize(40, 8)
	a.key(enter)
	if a.view.Work.Conflict == nil {
		t.Fatal("hidden confirmation accepted")
	}
	a.key(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	a.waitJob(t, false)
	if a.view.Work != nil {
		t.Fatal("stale confirmation")
	}
	if info, err := os.Stat(dst); err != nil || info.Size() != 0 {
		t.Fatal(info, err)
	}
}

// TestWaitingJob parks a background conflict behind another dialog. Stopping
// and killing the worker must not close that dialog or overwrite the target.
func TestWaitingJob(t *testing.T) {
	a := testSession(t)
	dst := filepath.Join(a.panels[1].Path, "source")
	if err := os.WriteFile(dst, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.listJobs()
	a.launch(operations.Request{Action: "Copy", Sources: a.panels[0].Selected(), Target: dst, Background: true})
	a.listJobs()
	for _, key := range "srsk" {
		a.key(tcell.NewEventKey(tcell.KeyRune, key, 0))
		if key != 'k' && a.jobs[0].paused.Load() != (key == 's') {
			t.Fatal("wrong pause state", key)
		}
	}
	a.waitJob(t, false)
	if !a.view.Work.List || len(a.view.Work.Labels) != 0 {
		t.Fatal("stale job")
	}
	if info, err := os.Stat(dst); err != nil || info.Size() != 0 {
		t.Fatal(info, err)
	}
}

// TestJobSelection protects the next Stop or Kill from landing on a neighbor.
func TestJobSelection(t *testing.T) {
	a := testSession(t)
	first, selected, last := &job{}, &job{}, &job{}
	first.work.Background = true
	a.jobs = []*job{first, selected, last}
	a.listJobs()
	a.view.Work.Index = 1
	a.finishJob(first, nil, nil)
	a.key(tcell.NewEventKey(tcell.KeyRune, 's', 0))
	if !selected.paused.Load() || last.paused.Load() {
		t.Fatal("selection changed after job completion")
	}
}

// TestBackgroundSFTP leaves the server while a transfer is waiting for an
// overwrite decision. Its destination must still be the original server.
func TestBackgroundSFTP(t *testing.T) {
	useTestSFTP(t)
	a := testSession(t)
	dir := t.TempDir()
	dst := filepath.Join(dir, "source")
	if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	panel := &a.panels[1]
	local := panel.Path
	if err := panel.Connect("sftp://test" + dir); err != nil {
		t.Fatal(err)
	}
	defer panel.CloseRemote()
	server := panel.Remote
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
	a.key(tcell.NewEventKey(tcell.KeyF5, 0, 0))
	for range 6 {
		a.key(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	}
	a.key(enter)
	a.waitJob(t, true)
	if err := panel.Change(local); err != nil {
		t.Fatal(err)
	}
	a.key(enter)
	a.waitJob(t, false)
	if data, err := os.ReadFile(dst); err != nil || string(data) != "data" {
		t.Fatal(string(data), err)
	}
	if _, err := server.Stat(dst); err == nil {
		t.Fatal("connection outlived its final owner")
	}
}

// useTestSFTP runs OpenSSH's local protocol server over pipes. Panel tests
// need no network, keys, agent or changes to the user's SSH configuration.
func useTestSFTP(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("/usr/lib/openssh/sftp-server"); err != nil {
		t.Skip("OpenSSH sftp-server unavailable")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nexec /usr/lib/openssh/sftp-server\n"), 0700); err != nil {
		t.Fatal(err)
	}
}
