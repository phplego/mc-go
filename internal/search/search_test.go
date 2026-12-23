package search

import "testing"

// TestFind checks byte offsets because the editor and viewer share ranges.
func TestFind(t *testing.T) {
	for _, tc := range []struct {
		text, query string
		options     Options
		want        string
	}{
		{"приветы Привет!", "привет", Options{Whole: true}, "Привет"},
		{"aA", "A", Options{Sensitive: true}, "A"},
		{"id=17", `id=[0-9]+`, Options{Mode: Regex}, "id=17"},
		{"a\nfile.go", "f?le.*", Options{Mode: Wildcard}, "file.go"},
		{"\xff\x00x", "ff 00", Options{Mode: Hex}, "\xff\x00"},
		{"caf\xe9", "café", Options{Charsets: true}, "caf\xe9"},
	} {
		p, err := Compile(tc.query, tc.options)
		if err != nil {
			t.Fatal(err)
		}
		a, b := p.Find(tc.text, 0, len(tc.text), false)
		if a < 0 || tc.text[a:b] != tc.want {
			t.Errorf("%q: [%d,%d)", tc.query, a, b)
		}
	}
}

// TestLimits includes neighbors outside a selection in whole-word checks.
func TestLimits(t *testing.T) {
	p, _ := Compile("x", Options{Whole: true})
	if a, _ := p.Find("ax x x", 1, 2, false); a != -1 {
		t.Fatal(a)
	}
	if a, _ := p.Find("ax x x", 0, 6, true); a != 5 {
		t.Fatal(a)
	}
	for _, mode := range []Mode{Hex, Regex} {
		if _, err := Compile("[", Options{Mode: mode}); err == nil {
			t.Fatal(mode)
		}
	}
}

// TestAnchors ensures that resuming a search does not create a new line start.
func TestAnchors(t *testing.T) {
	p, err := Compile("(?m)^a", Options{Mode: Regex})
	if err != nil {
		t.Fatal(err)
	}
	text := "aaa\naa"
	hits := p.All(text, 0, len(text))
	if len(hits) != 2 || hits[1][0] != 4 {
		t.Fatal(hits)
	}
	if a, _ := p.Find(text, 1, len(text), false); a != 4 {
		t.Fatal(a)
	}
}

// TestLiteralStart compares byte ranges with the original expression, including
// folds of different widths, punctuation and a partial prefix at a range edge.
func TestLiteralStart(t *testing.T) {
	for _, tc := range []struct{ text, query string }{
		{"xxaBc ABCd abcD", "AbCd"},
		{"xxaK aK", "ak"},
		{"xxas aſ", "aſ"},
		{"xxпривет ПРИВЕТ", "Привет"},
		{"xx{ [", "["},
		{"xxabcdefghX AbcdefghY", "abcdefghy"},
		{"xx\xffABC ab", "abc"},
	} {
		p, err := Compile(tc.query, Options{})
		if err != nil {
			t.Fatal(err)
		}
		want := p.re.FindAllStringIndex(tc.text, -1)
		for _, back := range []bool{false, true} {
			hit := want[0]
			if back {
				hit = want[len(want)-1]
			}
			x, y := p.Find(tc.text, 1, len(tc.text), back)
			if x != hit[0] || y != hit[1] {
				t.Errorf("%q in %q (backward %t): [%d,%d), want %v", tc.query, tc.text, back, x, y, hit)
			}
		}
	}
}
