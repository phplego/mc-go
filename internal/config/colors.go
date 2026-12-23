package config

import "strings"

// colorRoles maps legacy -C keywords to the section and key used by skins.
// An unrecognized keyword must not create a new style.
var colorRoles = map[string]string{
	"normal": "core._default_", "errors": "error._default_", "dnormal": "dialog._default_",
	"menunormal": "menu._default_", "pmenunormal": "popupmenu._default_", "pmenusel": "popupmenu.menusel", "pmenutitle": "popupmenu.menutitle",
	"editnormal": "editor._default_", "viewnormal": "viewer._default_", "helpnormal": "help._default_",
	"bbarhotkey": "buttonbar.hotkey", "bbarbutton": "buttonbar.button", "statusbar": "statusbar._default_",
}

// init adds roles whose keyword already matches the skin's key.
func init() {
	for section, names := range map[string]string{
		"core":   "selected marked markselect disabled reverse gauge header input inputmark inputunchanged commandlinemark",
		"dialog": "dfocus dhotnormal dhotfocus dselnormal dselfocus dtitle",
		"error":  "errdfocus errdhotnormal errdhotfocus errdtitle",
		"menu":   "menuhot menusel menuhotsel menuinactive",
		"editor": "editbold editmarked editwhitespace editrightmargin editlinestate editbg editframe editframeactive editframedrag",
		"viewer": "viewbold viewunderline viewselected",
		"help":   "helpitalic helpbold helplink helpslink",
	} {
		for _, key := range strings.Fields(names) {
			colorRoles[key] = section + "." + key
		}
	}
}

// applyColors changes raw entries before resolving inheritance. A file with
// only a foreground color inherits the overridden panel background.
func applyColors(values map[string]string, overrides string) {
	for _, entry := range strings.Split(overrides, ":") {
		key, value, ok := strings.Cut(entry, "=")
		if role := colorRoles[key]; ok && role != "" {
			values[role] = strings.ReplaceAll(value, ",", ";")
		}
	}
}

// monochrome keeps the active skin's frame glyphs. The S-Lang terminal
// represents reverse and bold as black on gray and bright white on black.
func monochrome() map[string]string {
	values := map[string]string{"core._default_": "default;default"}
	for pair, keys := range map[string]string{
		"black;lightgray": "core.selected core.reverse dialog._default_ error.errdhotnormal menu._default_ menu.menuinactive popupmenu._default_ statusbar._default_ help._default_ editor.editmarked editor.editframedrag buttonbar.button",
		"white;black":     "core.marked dialog.dfocus dialog.dhotfocus dialog.dselfocus error._default_ menu.menuhot menu.menuhotsel dialog.dhotnormal help.helpslink viewer.viewbold viewer.viewunderline editor.editbold editor.editframeactive",
		"white;white":     "core.markselect error.errdfocus error.errdhotfocus help.helpitalic help.helpbold help.helplink",
		"default;default": "menu.menusel dialog.dselnormal popupmenu.menusel",
	} {
		for _, key := range strings.Fields(keys) {
			values[key] = pair
		}
	}
	return values
}
