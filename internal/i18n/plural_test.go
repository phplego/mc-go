package i18n

import (
	"strings"
	"testing"
)

func TestPlural(t *testing.T) {
	old := messages
	defer func() { messages = old }()
	messages = map[string]string{
		"":              "Language: ru\nPlural-Forms: nplurals=4; plural=(n%10==1 && n%100!=11 ? 0 : n%10>=2 && n%10<=4 && (n%100<12 || n%100>14) ? 1 : n%10==0 || (n%10>=5 && n%10<=9) || (n%100>=11 && n%100<=14)? 2 : 3);\n",
		"file\x00files": "one\x00few\x00many\x00other",
	}
	for n, want := range map[int]string{0: "many", 1: "one", 2: "few", 5: "many", 11: "many", 12: "many", 21: "one", 24: "few", 101: "one", 111: "many"} {
		if got := Plural("file", "files", n); got != want {
			t.Errorf("n=%d: got %q, want %q", n, got, want)
		}
	}
	for _, bad := range []string{"n%0", "n?1", "(n", "1||", "99", "n+2", strings.Repeat("(", 100) + "1" + strings.Repeat(")", 100)} {
		messages[""] = "Plural-Forms: nplurals=4; plural=" + bad + ";"
		if got := Plural("file", "files", 5); got != "files" {
			t.Errorf("bad rule %q: %s", bad, got)
		}
	}
	if Text("") != "" || Translate("a|b") != "a|b" {
		t.Error("literal label changed")
	}
}
