package groups

import (
	"fmt"
	"strings"
	"testing"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
)

func date(t *testing.T, text string) day.Date {
	t.Helper()
	d, err := day.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// week is a calendar without work on Sundays. A meeting then is on the day
// after. On the days in none there is no meeting at all.
type week struct{ none []day.Date }

func (week) Open(d day.Date) bool { return d.Weekday() != 0 }

func (w week) Due(d day.Date) (day.Date, bool, error) {
	for _, n := range w.none {
		if n == d {
			return d, true, nil
		}
	}
	if d.Weekday() == 0 {
		d = d.Add(1)
	}
	return d, false, nil
}

func join(list []planned) string {
	out := make([]string, len(list))
	for n, p := range list {
		out[n] = p.String()[5:]
	}
	return strings.Join(out, " ")
}

func TestDaysOfMeetings(t *testing.T) {
	yes := true
	for name, x := range map[string]struct {
		starts   string
		repeats  coreapi.GroupScheduleRepeats
		every    int
		weekday  *bool
		from, to string
		want     string
	}{
		"every week":                 {"2026-12-02", coreapi.RepeatsWeek, 1, nil, "2026-12-24", "2027-01-15", "12-30 01-06 01-13"},
		"every second week":          {"2026-12-02", coreapi.RepeatsWeek, 2, nil, "2026-12-24", "2027-01-31", "12-30 01-13 01-27"},
		"years later":                {"2016-12-07", coreapi.RepeatsWeek, 3, nil, "2026-12-01", "2026-12-31", "12-09 12-30"},
		"not before the first":       {"2026-12-30", coreapi.RepeatsWeek, 1, nil, "2026-12-01", "2027-01-07", "12-30 01-06"},
		"every third day":            {"2026-12-24", coreapi.RepeatsDay, 3, nil, "2026-12-24", "2027-01-03", "12-24 12-30 01-02"},
		"the same date":              {"2026-10-31", coreapi.RepeatsMonth, 1, nil, "2026-11-01", "2027-03-31", "11-30 12-31 02-01 03-01 03-31"},
		"every second month":         {"2026-10-15", coreapi.RepeatsMonth, 2, nil, "2026-11-01", "2027-07-01", "12-15 02-15 04-15 06-15"},
		"the second Wednesday":       {"2026-12-09", coreapi.RepeatsMonth, 1, &yes, "2026-12-10", "2027-04-30", "01-13 02-10 03-10 04-14"},
		"the last Thursday":          {"2026-12-31", coreapi.RepeatsMonth, 1, &yes, "2027-01-01", "2027-04-30", "01-28 02-25 03-25 04-29"},
		"the first Monday of a term": {"2026-09-07", coreapi.RepeatsMonth, 3, &yes, "2026-09-08", "2027-06-30", "12-07 03-01 06-07"},
	} {
		s := schedule{GroupSchedule: coreapi.GroupSchedule{StartsOn: date(t, x.starts), Repeats: x.repeats, Every: x.every, SameWeekday: x.weekday}, from: date(t, x.starts)}
		got, err := plan{s}.days(week{}, date(t, x.from), date(t, x.to))
		if err != nil || join(got) != x.want {
			t.Errorf("%s: %s, %v, expected %s", name, join(got), err, x.want)
		}
	}
}

// A group with an own schedule for some weeks, and the one of its center
// before and after.
func TestOwnMeetingsBeforeThoseOfTheCenter(t *testing.T) {
	own := schedule{GroupSchedule: coreapi.GroupSchedule{StartsOn: date(t, "2027-01-05"), Repeats: coreapi.RepeatsWeek, Every: 1, Time: "10:00"}, from: date(t, "2027-01-05"), before: ptr(date(t, "2027-01-20"))}
	center := schedule{GroupSchedule: coreapi.GroupSchedule{StartsOn: date(t, "2026-06-01"), Repeats: coreapi.RepeatsWeek, Every: 1, Time: "08:00"}, from: date(t, "2026-12-15"), center: true}
	p := plan{own, center}
	got, err := p.days(week{none: []day.Date{date(t, "2027-01-25")}}, date(t, "2026-12-01"), date(t, "2027-02-03"))
	if err != nil || join(got) != "12-21 12-28 01-04 01-05 01-12 01-19 02-01" {
		t.Errorf("%s, %v", join(got), err)
	}
	if got[2].line.Time != "08:00" || got[3].line.Time != "10:00" {
		t.Errorf("the times: %s, %s", got[2].line.Time, got[3].line.Time)
	}
	next, err := p.next(week{}, date(t, "2027-01-13"), 3)
	if err != nil || join(next) != "01-19 01-25 02-01" {
		t.Errorf("the next ones: %s, %v", join(next), err)
	}
	if later := p.later(date(t, "2027-01-01")); later == nil || later.center || p.later(date(t, "2027-01-05")) != nil {
		t.Errorf("the later one: %v", later)
	}
	if none, err := (plan{own}).next(week{}, date(t, "2027-02-01"), 3); err != nil || len(none) != 0 {
		t.Errorf("after the end: %v, %v", none, err)
	}
	yearly := plan{{GroupSchedule: coreapi.GroupSchedule{StartsOn: date(t, "2026-12-15"), Repeats: coreapi.RepeatsMonth, Every: 12}, from: date(t, "2026-12-15")}}
	if next, err := yearly.next(week{}, date(t, "2026-12-24"), 3); err != nil || join(next) != "12-15 12-15 12-15" {
		t.Errorf("once a year: %s, %v", join(next), err)
	}
}

// A changed plan keeps the rhythm when it begins on one of its days. A holiday
// or a shorter month must not move it.
func TestARhythmGoesOn(t *testing.T) {
	yes := true
	for name, x := range map[string]struct {
		s          coreapi.GroupSchedule
		from, want string
	}{
		"not begun":              {coreapi.GroupSchedule{StartsOn: date(t, "2027-01-05"), Repeats: coreapi.RepeatsWeek, Every: 1}, "2026-12-24", "2027-01-05"},
		"today":                  {coreapi.GroupSchedule{StartsOn: date(t, "2026-12-03"), Repeats: coreapi.RepeatsWeek, Every: 1}, "2026-12-24", "2026-12-24"},
		"every second week":      {coreapi.GroupSchedule{StartsOn: date(t, "2026-12-03"), Repeats: coreapi.RepeatsWeek, Every: 2}, "2026-12-24", "2026-12-31"},
		"every third day":        {coreapi.GroupSchedule{StartsOn: date(t, "2026-12-01"), Repeats: coreapi.RepeatsDay, Every: 3}, "2026-12-24", "2026-12-25"},
		"the 31st, not the 28th": {coreapi.GroupSchedule{StartsOn: date(t, "2026-12-31"), Repeats: coreapi.RepeatsMonth, Every: 1}, "2027-02-01", "2027-03-31"},
		"the last Thursday":      {coreapi.GroupSchedule{StartsOn: date(t, "2026-12-31"), Repeats: coreapi.RepeatsMonth, Every: 1, SameWeekday: &yes}, "2027-01-01", "2027-04-29"},
		"the second Wednesday":   {coreapi.GroupSchedule{StartsOn: date(t, "2026-12-09"), Repeats: coreapi.RepeatsMonth, Every: 1, SameWeekday: &yes}, "2026-12-24", "2027-01-13"},
		"no such day for years":  {coreapi.GroupSchedule{StartsOn: date(t, "2028-02-29"), Repeats: coreapi.RepeatsMonth, Every: 12}, "2028-03-01", "<nil>"},
	} {
		s := schedule{GroupSchedule: x.s, from: x.s.StartsOn}
		if got := fmt.Sprint(s.goesOn(date(t, x.from))); got != x.want {
			t.Errorf("%s: %s, expected %s", name, got, x.want)
		}
	}
}

func TestMeetingsInWords(t *testing.T) {
	yes := true
	for want, s := range map[string]coreapi.GroupSchedule{
		"every week on Wednesday at 09:00 from 2026-12-30, Kebele hall":   {StartsOn: date(t, "2026-12-30"), Repeats: coreapi.RepeatsWeek, Every: 1, Time: "09:00", Place: ptr("Kebele hall")},
		"every 2 days at 07:30 from 2026-12-30":                           {StartsOn: date(t, "2026-12-30"), Repeats: coreapi.RepeatsDay, Every: 2, Time: "07:30"},
		"every month on day 15 at 09:00 from 2026-12-15":                  {StartsOn: date(t, "2026-12-15"), Repeats: coreapi.RepeatsMonth, Every: 1, Time: "09:00"},
		"every 3 months on the second Wednesday at 09:00 from 2026-12-09": {StartsOn: date(t, "2026-12-09"), Repeats: coreapi.RepeatsMonth, Every: 3, Time: "09:00", SameWeekday: &yes},
	} {
		if got := inWords(s); got != want {
			t.Errorf("%s, expected %s", got, want)
		}
	}
}
