package calculation

import (
	"time"

	"binascore.local/backend/platform/day"
)

// DueDate is the agreed day of a payment and the day on which it is really
// due, because the agreed one can be a day off.
type DueDate struct{ Nominal, Due day.Date }

// Move finds the working day for a payment. It has the form of the calendar
// of an office. With the second result the payment waits for the next one.
type Move func(day.Date) (due day.Date, withNext bool, err error)

// YearDay is a day in every year, for a harvest.
type YearDay struct {
	Month time.Month
	Day   int
}

// Dating says when payments are due.
type Dating struct {
	Paid  day.Date
	Count int
	Every int
	Unit  Unit
	// First is the first payment. Empty: one period after the payout, on the
	// day that is asked for below.
	First day.Date
	// OnDay is a fixed day of the month, 31 for the last one.
	OnDay int
	// OnWeekday is the day of the group meeting, 1 for Monday to 7 for Sunday.
	OnWeekday int
	// Week goes with OnWeekday and months: 1 to 4 for the first to the fourth
	// one of the month, 5 for the last.
	Week int
	// Seasons gives the days of each year in place of a period.
	Seasons []YearDay
	Move    Move
}

func (d Dating) Dates() ([]DueDate, error) {
	if d.Count < 1 || d.Count > 40000 || len(d.Seasons) == 0 && d.Every < 1 || d.OnDay < 0 || d.OnDay > 31 || d.OnWeekday < 0 || d.OnWeekday > 7 ||
		d.OnDay > 0 && (d.OnWeekday > 0 || d.Unit != Months) || d.OnWeekday > 0 && (d.Unit == Days || (d.Unit == Months) != (d.Week > 0)) || d.Week < 0 || d.Week > 5 {
		return nil, errTerms
	}
	nominal, err := d.nominal(d.Count + 1) // one more, for a last payment that waits
	if err != nil {
		return nil, err
	}
	out := make([]DueDate, len(nominal))
	for n := len(nominal) - 1; n >= 0; n-- {
		out[n] = DueDate{nominal[n], nominal[n]}
		if d.Move == nil {
			continue
		}
		due, withNext, err := d.Move(nominal[n])
		if err != nil {
			return nil, err
		}
		out[n].Due = due
		if withNext && n < len(nominal)-1 {
			out[n].Due = out[n+1].Due
		}
	}
	if !d.Paid.Before(out[0].Due) || !d.Paid.Before(out[0].Nominal) {
		return nil, errTerms
	}
	return out[:d.Count], nil
}

func (d Dating) nominal(count int) ([]day.Date, error) {
	var out []day.Date
	if len(d.Seasons) > 0 {
		from := d.Paid.Add(1)
		if !d.First.IsZero() {
			from = d.First
		}
		for year := moment(from).Year(); len(out) < count; year++ {
			before := day.Date{}
			for _, s := range d.Seasons {
				if s.Month < 1 || s.Month > 12 || s.Day < 1 || s.Day > 31 {
					return nil, errTerms
				}
				on := monthDay(year, s.Month, s.Day)
				if !before.IsZero() && !before.Before(on) {
					return nil, errTerms
				}
				if before = on; !on.Before(from) && len(out) < count {
					out = append(out, on)
				}
			}
		}
		return out, nil
	}
	first := d.First
	if first.IsZero() {
		first = After(d.Paid, d.Every, d.Unit)
		for range 62 {
			if d.fits(first) {
				break
			}
			first = first.Add(1)
		}
	}
	if !d.fits(first) {
		return nil, errTerms
	}
	for n := range count {
		on := After(first, n*d.Every, d.Unit)
		t := moment(on)
		switch {
		case d.OnDay > 0:
			on = monthDay(t.Year(), t.Month(), d.OnDay)
		case d.Week > 0:
			on = inWeek(t.Year(), t.Month(), d.Week, d.OnWeekday)
		case d.First.IsZero() && d.Unit == Months:
			on = After(d.Paid, (n+1)*d.Every, Months)
		}
		out = append(out, on)
	}
	return out, nil
}

func (d Dating) fits(on day.Date) bool {
	t := moment(on)
	switch {
	case d.OnDay > 0:
		return on == monthDay(t.Year(), t.Month(), d.OnDay)
	case d.Week > 0:
		return on == inWeek(t.Year(), t.Month(), d.Week, d.OnWeekday)
	case d.OnWeekday > 0:
		return int(t.Weekday()) == d.OnWeekday%7
	}
	return true
}

// monthDay gives a day of a month, or the last one when the month is shorter.
func monthDay(year int, month time.Month, wanted int) day.Date {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	d, _ := day.Parse(first.AddDate(0, 0, min(wanted, first.AddDate(0, 1, -1).Day())-1).Format(time.DateOnly))
	return d
}

func inWeek(year int, month time.Month, week, weekday int) day.Date {
	first := monthDay(year, month, 1)
	on := first.Add((weekday - int(moment(first).Weekday()) + 7) % 7)
	if week < 5 {
		return on.Add(7 * (week - 1))
	}
	last := monthDay(year, month, 31)
	return on.Add(DaysBetween(on, last) / 7 * 7)
}
