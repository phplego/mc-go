package app

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"mc-go/internal/i18n"
	"mc-go/internal/ui"
	"mc-go/internal/vfs"
)

// editorLimit accepts products such as 2x32M. An invalid factor or an
// overflowing product invalidates the whole expression, even after a zero.
func editorLimit(value string) int64 {
	const fallback = 64 << 20
	size := int64(1)
	for _, part := range strings.Split(value, "x") {
		n := sizeFactor(part)
		if n < 0 || n != 0 && size > math.MaxInt64/n {
			return fallback
		}
		size *= n
	}
	return size
}

// sizeFactor applies MC's binary and decimal suffixes. Return -1 on
// invalid input so the caller can distinguish it from a zero threshold.
func sizeFactor(value string) int64 {
	digits := strings.TrimRight(value, "kKMGTPEiBbcw")
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	unit := value[len(digits):]
	scale := int64(1)
	switch unit {
	case "", "c":
	case "b":
		scale = 512
	case "w":
		scale = 2
	default:
		base := int64(1024)
		if strings.HasSuffix(unit, "iB") {
			unit = strings.TrimSuffix(unit, "iB")
		} else if strings.HasSuffix(unit, "B") {
			unit = strings.TrimSuffix(unit, "B")
			base = 1000
		}
		power := strings.Index("KMGTPE", strings.ToUpper(unit))
		if len(unit) != 1 || power < 0 {
			return -1
		}
		for i := 0; i <= power; i++ {
			scale *= base
		}
	}
	if n > math.MaxInt64/scale {
		return -1
	}
	return n * scale
}

// editStat checks the connected filesystem before downloading a file.
// Either panel can own a path entered in the editor's Open dialog.
func (a *session) editStat(name string) (os.FileInfo, error) {
	for _, p := range a.panels {
		if r := p.Remote; r != nil && vfs.ServerPath(name) && strings.HasPrefix(name, r.Base+"/") {
			return r.Stat(strings.TrimPrefix(name, r.Base))
		}
		if ar := p.Archive; ar != nil {
			if member, ok := strings.CutPrefix(name, ar.Base()); ok {
				return ar.Stat(member)
			}
		}
	}
	return os.Stat(name)
}

// confirmEdit checks regular files before the editor allocates a buffer.
// Missing files still go through normal creation and error handling.
func (a *session) confirmEdit(path string, standalone bool) bool {
	if path == "" {
		return true
	}
	info, err := a.editStat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= editorLimit(a.settings.EditorThreshold) {
		return true
	}
	p := &ui.Prompt{Title: "Warning", Message: fmt.Sprintf(i18n.Translate("File \"%s\" is too large.\nOpen it anyway?"), path), Buttons: []string{"Yes", "No"}, Hotkeys: "yn"}
	v := a.view
	_, yes := waitPrompt(v, p, func() {
		v.BeginFrame()
		switch {
		case standalone:
			v.Clear()
			p.Draw(v)
			v.Present()
		case a.doc != nil:
			a.doc.prompt = p
			a.drawDocument()
			a.doc.prompt = nil
		default:
			v.Options = p
			v.Draw(&a.panels, a.active, nil)
		}
	})
	return yes
}
