package panel

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"mc-go/internal/i18n"

	"github.com/mattn/go-runewidth"
)

// Dates keeps the two layouts and their shared column width together.
type Dates struct {
	recent, old string
	Width       int
}

// Translate the strftime directives used by MC catalogs and common numeric
// profile formats once, before scanning any directory.
var dateLayout = strings.NewReplacer(
	"%%", "%", "%Y", "2006", "%y", "06", "%m", "01", "%b", "\x01", "%B", "\x02",
	"%d", "02", "%e", "_2", "%-d", "2", "%-e", "2", "%H", "15", "%M", "04", "%S", "05",
	"%F", "2006-01-02", "%R", "15:04", "%T", "15:04:05", "%a", "\x03", "%A", "\x04",
	"%z", "-0700", "%Z", "MST",
)

// DateFormats measures all twelve months like MC's i18n_checktimelength.
// Keep a stable column when switching between old and recent files.
func DateFormats(recent, old string) Dates {
	if recent == "" {
		recent = i18n.Text("%b %e %H:%M")
	}
	if old == "" {
		old = i18n.Text("%b %e  %Y")
	}
	d := Dates{recent: dateLayout.Replace(recent), old: dateLayout.Replace(old)}
	for month := time.January; month <= time.December; month++ {
		t := time.Date(2006, month, 10, 10, 10, 10, 0, time.Local)
		d.Width = max(d.Width, runewidth.StringWidth(d.format(t, d.recent)), runewidth.StringWidth(d.format(t, d.old)))
	}
	// MC rejects unusually narrow or wide columns to keep filenames visible.
	if d.Width < 10 || d.Width > 20 {
		d.Width = 12
	}
	return d
}

// format handles unpadded 24-hour times, which have no Go layout token.
func (d Dates) format(t time.Time, layout string) string {
	text := t.Format(layout)
	if strings.Contains(text, "%-H") {
		text = strings.ReplaceAll(text, "%-H", strconv.Itoa(t.Hour()))
	}
	for i, mark := range []string{"\x01", "\x02", "\x03", "\x04"} {
		if !strings.Contains(text, mark) {
			continue
		}
		var name string
		if calendar == nil {
			name = t.Format([]string{"Jan", "January", "Mon", "Monday"}[i])
		} else if i < 2 {
			name = calendar[i][t.Month()-1]
		} else {
			name = calendar[i][t.Weekday()]
		}
		text = strings.ReplaceAll(text, mark, name)
	}
	return text
}

// Calendar names follow LC_TIME independently of the gettext language.
// Read the system tables once. Minimal installations may lack locale(1).
var calendar = calendarNames()

func calendarNames() [][]string {
	locale := os.Getenv("LC_ALL")
	if locale == "" {
		locale = os.Getenv("LC_TIME")
	}
	if locale == "" {
		locale = os.Getenv("LANG")
	}
	base, _, _ := strings.Cut(locale, ".")
	if base == "" || base == "C" || base == "POSIX" || strings.HasPrefix(base, "en_") {
		return nil
	}
	out, err := exec.Command("/usr/bin/locale", "abmon", "mon", "abday", "day").Output()
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 4 {
		return nil
	}
	var result [][]string
	for i, line := range lines {
		names := strings.Split(line, ";")
		if len(names) != []int{12, 12, 7, 7}[i] {
			return nil
		}
		result = append(result, names)
	}
	return result
}

var defaultDates = DateFormats("", "")

// Date shows a year after six 30-day months. Allow one hour of clock skew
// before treating a future timestamp as an old-style date.
func (d Dates) Date(t, now time.Time) string {
	if d.Width == 0 {
		d = defaultDates
	}
	if now.Sub(t) > 180*24*time.Hour || t.Sub(now) > time.Hour {
		return d.format(t, d.old)
	}
	return d.format(t, d.recent)
}
