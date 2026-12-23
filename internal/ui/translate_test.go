package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"mc-go/internal/panel"
)

func TestCaption(t *testing.T) {
	// Offsets in UTF-8 strings are byte offsets. A mnemonic can follow wide text.
	if name, offset := caption("界&Go"); name != "界Go" || offset != len("界") {
		t.Fatal(name, offset)
	}
	if !mnemonic("界&Go", 'g') || mnemonic("&Нет", 'н') || mnemonic("No marker", 'n') {
		t.Fatal("unexpected mnemonic dispatch")
	}
}

func TestOperationNameIsLiteral(t *testing.T) {
	p := &panel.Panel{Rows: []panel.Entry{{Name: "%m|%o%d%s"}}}
	for _, key := range []tcell.Key{tcell.KeyF5, tcell.KeyF6, tcell.KeyF8} {
		d := NewDialog(key, p, "target", false, false, false)
		if d == nil || !strings.Contains(d.message, p.Rows[0].Name) {
			t.Errorf("filename changed in %v", d)
		}
	}
}
