package organisation

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Calendar knows the working days and holidays of one office. It is read once
// and then answers for a whole payment plan without the database.
type Calendar struct {
	from     day.Date
	rules    coreapi.CountryRules
	holidays []coreapi.Holiday // those of the office itself first
}

// ReadCalendar reads the calendar of an office for days from a date on. The
// office has the holidays of the offices above it on the business date.
func ReadCalendar(ctx context.Context, q database.Querier, id uuid.UUID, from day.Date) (Calendar, error) {
	o, err := Office(ctx, q, id)
	if err != nil {
		return Calendar{}, err
	}
	c, err := country(ctx, q, o.CountryCode)
	if err != nil {
		return Calendar{}, err
	}
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return Calendar{}, err
	}
	// Going back to a working day can reach before the first date.
	list, err := store.Holidays(ctx, q, store.HolidayFilter{From: from.Add(-200), Office: &id, Date: date}, 10_000)
	return Calendar{from, c.Rules, list}, err
}

func (c Calendar) holiday(d day.Date) *coreapi.Holiday {
	for i, h := range c.holidays {
		if !d.Before(h.FirstDay) && !h.LastDay.Before(d) {
			return &c.holidays[i]
		}
	}
	return nil
}

// Works says whether the office works on this day of the week.
func (c Calendar) Works(d day.Date) bool {
	return c.rules.WorkingDays[(int(d.Weekday())+6)%7] // the list starts on Monday
}

// Open says whether the office works on a day.
func (c Calendar) Open(d day.Date) bool { return c.Works(d) && c.holiday(d) == nil }

// Due says on which day a payment is due that falls on d. With the second
// result the payment goes together with the next installment instead.
func (c Calendar) Due(d day.Date) (due day.Date, withNext bool, err error) {
	if d.Before(c.from) {
		return d, false, fmt.Errorf("calendar: it starts on %s, not on %s", c.from, d)
	}
	step := 1
	if h := c.holiday(d); h != nil {
		switch h.MovesTo {
		case coreapi.HolidayMoveNextInstallment:
			return d, true, nil
		case coreapi.HolidayMoveChosenDate:
			d = *h.ChosenDate
		}
	} else if !c.Works(d) {
		switch c.rules.DayOff {
		case coreapi.CountryRulesDayOffSameDay:
			return d, false, nil
		case coreapi.CountryRulesDayOffPreviousWorkingDay:
			step = -1
		}
	}
	for range 190 {
		if c.Open(d) {
			return d, false, nil
		}
		d = d.Add(step)
	}
	return d, false, fmt.Errorf("calendar: no working day near %s", d)
}

// After counts working days of an office, beginning on the next day.
func After(ctx context.Context, q database.Querier, office uuid.UUID, from day.Date, days int) (day.Date, error) {
	calendar, err := ReadCalendar(ctx, q, office, from)
	if err != nil {
		return from, err
	}
	d := from
	for tries := 0; days > 0 && tries < 400; tries++ {
		if d = d.Add(1); calendar.Open(d) {
			days--
		}
	}
	return d, nil
}
