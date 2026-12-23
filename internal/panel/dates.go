package panel

import (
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
	"%%", "%", "%Y", "2006", "%y", "06", "%m", "01", "%b", "Jan", "%B", "January",
	"%d", "02", "%e", "_2", "%-d", "2", "%-e", "2", "%H", "15", "%M", "04", "%S", "05",
	"%F", "2006-01-02", "%R", "15:04", "%T", "15:04:05", "%a", "Mon", "%A", "Monday",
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
	if strings.Contains(layout, "%-H") {
		return strings.ReplaceAll(t.Format(layout), "%-H", strings.TrimPrefix(t.Format("15"), "0"))
	}
	return t.Format(layout)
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
