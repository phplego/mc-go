package vfs

import "testing"

// TestTarDecoder covers signature dispatch independently of optional tools.
func TestTarDecoder(t *testing.T) {
	for magic, want := range map[string]string{
		"\xfd7zXZ\x00": "xz", "\x28\xb5\x2f\xfd": "zstd", "\x04\x22M\x18": "lz4",
		"LZIP\x01": "lzip", "\x89LZO\x00\r": "lzop", "\x1f\x9d": "gzip", "plain": "",
	} {
		if got := tarDecoder(magic, "a.tar"); got != want {
			t.Errorf("%x: %q, want %q", magic, got, want)
		}
	}
	if tarDecoder("", "a.tlz") != "lzma" {
		t.Error("missing LZMA alias")
	}
}

// TestTarLinks keeps all resolution inside the archive even for absolute
// targets, parent references, dangling links and cycles.
func TestTarLinks(t *testing.T) {
	a := Archive{Entries: []Entry{
		{Path: "dir/data", Size: 5}, {Path: "alias", Target: "/dir"},
		{Path: "dir/rel", Target: "../alias/data"}, {Path: "cycle", Target: "cycle"},
		{Path: "broken", Target: "../outside"}, {Path: "hard", dataPath: "dir/data"},
	}}
	var err error
	a.index, err = indexTar(a.Entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alias/data", "dir/rel", "hard"} {
		if info, err := a.Stat(name); err != nil || info.Size() != 5 {
			t.Fatalf("%s: %v, %v", name, info, err)
		}
	}
	for _, name := range []string{"cycle", "broken"} {
		if _, err := a.Stat(name); err == nil {
			t.Fatal("unexpected target", name)
		}
		if _, err := a.ReadLink(name); err != nil {
			t.Fatal(err)
		}
	}
}
