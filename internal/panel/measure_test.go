package panel

import (
	"os"
	"testing"
)

// TestMeasure exercises batch selection and checks the byte count includes
// the link's two bytes without ever visiting its parent a second time.
func TestMeasure(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"one", "two"} {
		if err := os.Mkdir(root+"/"+dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(root+"/"+dir+"/data", []byte("four"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("..", root+"/one/back"); err != nil {
		t.Fatal(err)
	}
	p, err := Read(root, false)
	if err != nil {
		t.Fatal(err)
	}
	p.SelectName("one")
	if err = p.Measure(false, 10); err != nil || p.Current().Name != "one" || p.Current().Bytes != 6 {
		t.Fatal(p.Current(), err)
	}
	p.Index = 0
	if err = p.Measure(true, 10); err != nil || p.Index != 0 {
		t.Fatal(p.Index, err)
	}
	p.Rows[1].Marked = true
	if _, size := p.Marks(); size != 6 || p.Rows[2].Bytes != 4 {
		t.Fatal(size, p.Rows)
	}
	if err = os.WriteFile(root+"/two/data", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err = p.Measure(true, 10); err != nil || p.Rows[2].Bytes != 4 {
		t.Fatal(p.Rows, err)
	}
}
