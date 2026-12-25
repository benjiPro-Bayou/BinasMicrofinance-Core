package reports

import (
	"testing"
	"time"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
)

func TestTimes(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("Africa/Addis_Ababa")
	if err != nil {
		t.Fatal(err)
	}
	n := func(n int) *int { return &n }
	daily, monday, first, end := times{every: coreapi.EveryDay, at: "07:00"}, times{every: coreapi.EveryWeek, weekday: n(1), at: "07:00"},
		times{every: coreapi.EveryMonth, monthDay: n(1), at: "06:00"}, times{every: coreapi.EveryMonth, monthDay: n(31), at: "23:30"}
	for _, c := range []struct {
		when        times
		after, want string
	}{
		{daily, "2026-12-24 06:59", "2026-12-24 07:00"},
		{daily, "2026-12-24 07:00", "2026-12-25 07:00"},
		{daily, "2026-12-31 23:00", "2027-01-01 07:00"},
		{monday, "2026-12-24 12:00", "2026-12-28 07:00"},
		{monday, "2026-12-28 07:00", "2027-01-04 07:00"},
		{first, "2026-12-01 06:00", "2027-01-01 06:00"},
		{end, "2026-12-31 23:30", "2027-01-31 23:30"},
		{end, "2027-01-31 23:30", "2027-02-28 23:30"},
		{end, "2028-02-01 00:00", "2028-02-29 23:30"},
	} {
		after, _ := time.ParseInLocation("2006-01-02 15:04", c.after, zone)
		got, err := c.when.next(after.UTC(), zone)
		if text := got.In(zone).Format("2006-01-02 15:04"); err != nil || text != c.want {
			t.Errorf("%s after %s: %s %v, want %s", c.when, c.after, text, err, c.want)
		}
	}
	for _, c := range []struct {
		when           times
		last, from, to string
	}{
		{daily, "2026-12-23", "2026-12-23", "2026-12-23"},
		{monday, "2026-12-27", "2026-12-21", "2026-12-27"},
		{first, "2026-12-31", "2026-12-01", "2026-12-31"},
		{first, "2026-12-30", "2026-11-01", "2026-11-30"},
		{end, "2027-02-28", "2027-02-01", "2027-02-28"},
	} {
		last, _ := day.Parse(c.last)
		if got := c.when.covers(coreapi.DatesPeriod, last); got.From.String() != c.from || got.To.String() != c.to {
			t.Errorf("%s when %s is over: %s to %s, want %s to %s", c.when, c.last, got.From, got.To, c.from, c.to)
		}
		if got := c.when.covers(coreapi.DatesDay, last); got.Day.String() != c.to || got.From != nil {
			t.Errorf("%s when %s is over: %v, want the day %s", c.when, c.last, got, c.to)
		}
	}
}
