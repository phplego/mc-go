package app

// keySection follows dispatch order. A popup owns the keyboard even when
// its underlying document or panel is still visible.
func (a *session) keySection() string {
	v := a.view
	switch {
	case v.Help != nil:
		return "help"
	case v.Screens != nil || v.Recall != nil:
		return "listbox"
	case a.ctrlX:
		return "filemanager:xmap"
	case v.Bar != nil:
		return "menu"
	case v.InputFocused():
		return "input"
	case v.Options != nil || v.Work != nil:
		return "dialog"
	case v.Setup != nil:
		return v.Setup.KeySection()
	case a.dialog != nil:
		if a.dialog.Attr != nil {
			return "chattr"
		}
		if a.items != nil {
			return "listbox"
		}
		return "dialog"
	case v.Tree != nil || v.TreePanel != nil && a.active == v.TreeSide:
		return "tree"
	case v.Find != nil:
		return "listbox"
	}
	if d := a.doc; d != nil {
		switch {
		case d.literal:
			return ""
		case d.openFiles != nil || d.history != nil || d.picker != nil:
			return "listbox"
		case d.prompt != nil || d.jump != nil || d.form != nil:
			return "dialog"
		case d.setup != nil:
			return d.setup.KeySection()
		case d.menuVisible:
			return "menu"
		case d.diff != nil:
			return "diffviewer"
		case d.edit != nil:
			return "editor"
		case d.read != nil && d.read.Hex:
			return "viewer:hex"
		default:
			return "viewer"
		}
	}
	return ""
}
