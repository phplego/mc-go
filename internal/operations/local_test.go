package operations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalTreeLinksAndModes(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(src, "a")
	if err := os.WriteFile(a, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, filepath.Join(src, "sub", "b")); err != nil {
		t.Fatal(err)
	}
	dirMode := os.ModeSticky | os.ModeSetgid | 0770
	fileMode := os.ModeSetuid | os.ModeSetgid | 0750
	if err := os.Chmod(src, dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(a, fileMode); err != nil {
		t.Fatal(err)
	}
	if err := (Request{Action: "Copy", Sources: []string{src}, Target: dst, Preserve: true, Totals: true}).Run(); err != nil {
		t.Fatal(err)
	}
	stat := func(path string) os.FileInfo {
		t.Helper()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	first := stat(filepath.Join(dst, "a"))
	if os.SameFile(first, stat(a)) || !os.SameFile(first, stat(filepath.Join(dst, "sub", "b"))) {
		t.Fatal("incorrect link group")
	}
	if stat(dst).Mode() != stat(src).Mode() || first.Mode() != stat(a).Mode() {
		t.Fatal(stat(dst).Mode(), first.Mode())
	}
}

func TestLinkedReplacement(t *testing.T) {
	for _, tc := range []struct{ action, want string }{{"Yes", "abc"}, {"Reget", "xbc"}, {"Append", "xabc"}, {"No", "x"}} {
		for _, sym := range []bool{false, true} {
			r := pair(t, "abc", "x")
			peer := r.Target + ".peer"
			if err := os.Rename(r.Target, peer); err != nil {
				t.Fatal(err)
			}
			link := os.Link
			if sym {
				link = os.Symlink
			}
			if err := link(peer, r.Target); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(r.Target)
			if err != nil {
				t.Fatal(err)
			}
			r.Resolve = func(Conflict) Decision { return Decision{Action: tc.action} }
			if err = r.Run(); err != nil {
				t.Fatal(err)
			}
			after, err := os.Lstat(r.Target)
			if err != nil || !os.SameFile(before, after) {
				t.Fatal("link replaced", err)
			}
			if data, err := os.ReadFile(peer); err != nil || string(data) != tc.want {
				t.Fatal(tc, sym, string(data), err)
			}
		}
	}
}

func TestLinkedConflictAndCancellation(t *testing.T) {
	for _, action := range []string{"cancel", "swap", "change", "self"} {
		r := pair(t, "data", "keep")
		peer := r.Target + ".peer"
		if err := os.Rename(r.Target, peer); err != nil {
			t.Fatal(err)
		}
		dest := peer
		if action == "self" {
			dest = r.Sources[0]
		}
		if err := os.Symlink(dest, r.Target); err != nil {
			t.Fatal(err)
		}
		r.Resolve = func(Conflict) Decision {
			switch action {
			case "self":
				t.Fatal("same file must be rejected before prompting")
			case "swap":
				if err := os.Rename(peer, peer+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(peer, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			case "change":
				if err := os.WriteFile(peer, []byte("other"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			return Decision{Action: "Yes"}
		}
		r.Update = func(p Progress) error {
			if action == "cancel" && p.Bytes > 0 {
				return context.Canceled
			}
			return nil
		}
		err := r.Run()
		if err == nil || action == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatal(action, err)
		}
		want := "keep"
		if action == "change" {
			want = "other"
		}
		if data, err := os.ReadFile(peer); err != nil || string(data) != want {
			t.Fatal(action, string(data), err)
		}
	}
}
