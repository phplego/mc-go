package panel

import (
	"testing"
	"time"
)

func TestLocalizedCalendar(t *testing.T) {
	old := calendar
	defer func() { calendar = old }()
	calendar = [][]string{{"янв"}, {"января"}, {"Вс", "Пн"}, {"Воскресенье", "Понедельник"}}
	stamp := time.Date(2024, time.January, 1, 0, 3, 0, 0, time.UTC)
	layout := dateLayout.Replace("%A %a %d %B %b %-H:%M")
	if got := (Dates{}).format(stamp, layout); got != "Понедельник Пн 01 января янв 0:03" {
		t.Fatal(got)
	}
}
