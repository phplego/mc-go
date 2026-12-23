package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"mc-go/internal/operations"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"
)

// job owns one transfer. Only the terminal loop reads or changes the displayed
// snapshot. The worker receives commands through atomics and a wake-up channel.
type job struct {
	label   string
	remotes []*vfs.Remote
	pauseGate
	interrupt chan string
	cancel    context.CancelFunc
	answer    chan operations.Decision
	work      ui.Work
}

// pauseGate shares cooperative suspension between searches and transfers.
// A buffered notification covers a resume just before the worker waits.
type pauseGate struct {
	paused atomic.Bool
	wake   chan struct{}
}

// wait returns immediately during normal operation. Cancellation must
// also wake a worker that would otherwise be waiting for Resume.
func (g *pauseGate) wait(ctx context.Context) error {
	for g.paused.Load() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-g.wake:
		}
	}
	return ctx.Err()
}

// pause is cooperative: a worker finishes its current filesystem call first.
func (j *pauseGate) pause(stop bool) {
	j.paused.Store(stop)
	if !stop {
		select {
		case j.wake <- struct{}{}:
		default:
		}
	}
}

// launch runs the same operation in either mode. The terminal loop never
// waits for disk I/O, and only the loop can refresh or replace a dialog.
func (a *session) launch(r operations.Request) {
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{
		interrupt: make(chan string, 1), pauseGate: pauseGate{wake: make(chan struct{}, 1)},
		cancel: cancel, answer: make(chan operations.Decision, 1),
	}
	// Capture display addresses before starting the worker. Protocol paths
	// are absolute on the server and can look identical to local paths.
	for _, p := range a.panels {
		if p.Remote == nil || (p.Remote.Client != r.From.Client && p.Remote.Client != r.To.Client) {
			continue
		}
		if r.Background {
			p.Remote.Retain()
			j.remotes = append(j.remotes, p.Remote)
		}
		if p.Remote.Client == r.From.Client {
			j.work.FromBase = p.Remote.Base
		}
		if p.Remote.Client == r.To.Client {
			j.work.ToBase = p.Remote.Base
		}
	}
	if r.From.Archive != nil {
		j.work.FromBase = r.From.Archive.Base()
	}
	if r.To.Archive != nil {
		j.work.ToBase = r.To.Archive.Base()
	}
	j.label = r.Action + ": " + j.work.FromBase + filepath.Dir(r.Sources[0])
	j.work.Action = r.Action
	j.work.Group = len(r.Sources) > 1
	j.work.Background = r.Background
	j.work.Classic = a.settings.Classic
	j.work.RotatingDash = a.settings.RotatingDash
	a.jobs = append(a.jobs, j)
	// Only a foreground transfer owns the current selection. A background
	// job must not clear new marks made while its worker was running.
	completed := make(map[string]bool)
	if !r.Background {
		// A tree transfer owns a directory, not the marks in the underlying panel.
		if r.Completed == nil {
			r.Completed = func(path string) { completed[filepath.Base(path)] = true }
		}
		a.front = j
		a.view.Work = &j.work
	}
	r.Totals = a.settings.ComputeTotals
	confirm, safe, verbose := a.settings.ConfirmOverwrite, a.settings.SafeOverwrite, a.settings.Verbose
	screen := a.view.Screen
	// Closures capture values from a single notification, never live panel data.
	post := func(fn func()) { screen.PostEventWait(tcell.NewEventInterrupt(fn)) }
	var latest operations.Progress
	next := time.Now().Add(100 * time.Millisecond)
	r.Update = func(p operations.Progress) error {
		latest = p
		if err := j.wait(ctx); err != nil {
			return err
		}
		// Ask at a write boundary, when the worker knows exactly which file
		// would remain incomplete. A stale progress frame cannot authorize Keep.
		select {
		case command := <-j.interrupt:
			stop := context.Canceled
			if command == "Skip" {
				stop = operations.ErrSkip
			}
			if p.NewFile && p.Bytes > 0 && p.Bytes < p.Size {
				post(func() { j.work.Progress = p; j.work.Partial = true; j.work.Focus = 0; j.work.Visible = true })
				select {
				case answer := <-j.answer:
					switch answer.Action {
					case "Continue copy":
						return nil
					case "Keep":
						return errors.Join(stop, operations.ErrKeep)
					}
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return stop
		default:
		}
		// Bound terminal traffic independently of disk bandwidth.
		if verbose && !r.Background && time.Now().After(next) {
			next = time.Now().Add(80 * time.Millisecond)
			post(func() {
				if j.work.Progress.Counting != p.Counting {
					j.work.Focus = 0
				}
				j.work.Progress = p
				j.work.Visible = true
			})
		}
		return nil
	}
	r.Resolve = func(c operations.Conflict) operations.Decision {
		if !confirm && !c.Chmod {
			return operations.Decision{Action: "Yes"}
		}
		snapshot := latest
		post(func() {
			j.work.Progress = snapshot
			j.work.Visible = true
			j.work.Conflict = &c
			j.work.Focus = 0
			if safe && !c.Chmod {
				j.work.Focus = 1
			}
			a.showQuestion()
		})
		select {
		case d := <-j.answer:
			return d
		case <-ctx.Done():
			return operations.Decision{Action: "Abort"}
		}
	}
	go func() {
		err := r.Run()
		cancel()
		post(func() { a.finishJob(j, completed, err) })
	}()
}

// finishJob preserves the selected job if an earlier row disappears. Only
// foreground work can clear the marks it captured before the transfer.
func (a *session) finishJob(j *job, completed map[string]bool, err error) {
	for _, remote := range j.remotes {
		remote.Close()
	}
	i := slices.Index(a.jobs, j)
	if w := a.view.Work; w != nil && w.List && i < w.Index {
		w.Index--
	}
	a.jobs = slices.Delete(a.jobs, i, i+1)
	if a.front == j {
		a.front = nil
		a.view.Work = nil
	}
	if !errors.Is(err, context.Canceled) {
		a.completed = errors.Join(a.completed, err)
	}
	a.pending = true
	if !j.work.Background {
		p := &a.panels[a.active]
		for i := range p.Rows {
			if completed[p.Rows[i].Name] {
				p.Rows[i].Marked = false
			}
		}
		a.refresh(a.completed, false)
		a.completed = nil
		a.pending = false
	}
	if a.view.Work != nil && a.view.Work.List {
		a.listJobs()
	}
}

// showQuestion defers background prompts until no other form owns the keyboard.
func (a *session) showQuestion() {
	if a.view.Work != nil || a.doc != nil || a.dialog != nil || a.view.Options != nil || a.view.Setup != nil || a.view.Find != nil || a.view.Tree != nil || a.view.Bar != nil {
		return
	}
	for _, j := range a.jobs {
		if j.work.Conflict != nil {
			a.front = j
			a.view.Work = &j.work
			return
		}
	}
}

// listJobs rebuilds the labels from the running jobs, preserving focus.
func (a *session) listJobs() {
	w := a.view.Work
	if w == nil || !w.List {
		w = &ui.Work{List: true, Focus: 3}
		a.view.Work = w
	}
	w.Labels = nil
	for _, j := range a.jobs {
		state := "Running"
		if j.paused.Load() {
			state = "Stopped"
		} else if j.work.Conflict != nil {
			state = "Waiting"
		}
		w.Labels = append(w.Labels, fmt.Sprintf("%s %s", state, j.label))
	}
	w.Index = max(0, min(w.Index, len(a.jobs)-1))
}

// workKey routes controls to exactly one worker, even when another job finishes.
func (a *session) workKey(e *tcell.EventKey) {
	w := a.view.Work
	action := w.Key(e, a.view)
	if action == "" {
		return
	}
	if w.List {
		if action == "OK" {
			a.view.Work = nil
			return
		}
		if len(a.jobs) > 0 {
			j := a.jobs[w.Index]
			if action == "Kill" {
				j.cancel()
			} else {
				j.pause(action == "Stop")
			}
			a.listJobs()
		}
		return
	}
	j := a.front
	if w.Partial {
		w.Partial = false
		w.Focus = 0
		w.Paused = false
		j.answer <- operations.Decision{Action: action}
		return
	}
	if w.Conflict != nil {
		w.Conflict = nil
		w.Focus = 0
		j.answer <- operations.Decision{Action: action, ProtectEmpty: w.Protect}
		if w.Background {
			a.front = nil
			a.view.Work = nil
		}
		return
	}
	switch action {
	case "Abort", "Skip":
		select {
		case j.interrupt <- action:
		default:
		}
		j.pause(false)
	case "Suspend", "Continue":
		w.Paused = !w.Paused
		j.pause(w.Paused)
	}
}
