package groups

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// schedule is one line of a plan. It counts from a day on until another one
// does; its rhythm begins with StartsOn.
type schedule struct {
	coreapi.GroupSchedule
	from   day.Date
	before *day.Date
	center bool // it is the one of the center
}

func (s schedule) covers(d day.Date) bool {
	return !d.Before(s.StartsOn) && !d.Before(s.from) && (s.before == nil || d.Before(*s.before))
}

// plan is when a group meets. The first line that covers a day counts: its own
// ones stand before those of its center.
type plan []schedule

func (p plan) at(d day.Date) *schedule {
	for n := range p {
		if p[n].covers(d) {
			return &p[n]
		}
	}
	return nil
}

// later gives the first own line that begins after a day.
func (p plan) later(d day.Date) (first *schedule) {
	for n := range p {
		if s := &p[n]; !s.center && d.Before(s.StartsOn) && s.covers(s.StartsOn) && (first == nil || s.StartsOn.Before(first.StartsOn)) {
			first = s
		}
	}
	return first
}

// around: a day off can move a meeting by some weeks at most.
const around = 40

// workdays knows the days off, such as the calendar of an office.
type workdays interface {
	Open(d day.Date) bool
	Due(d day.Date) (due day.Date, withNext bool, err error)
}

// planned is one meeting with the line of the plan that it comes from.
type planned struct {
	day.Date
	line *schedule
}

func dates(list []planned) []day.Date {
	out := make([]day.Date, len(list))
	for n, m := range list {
		out[n] = m.Date
	}
	return out
}

// days gives the meetings from one day to another, both included. A day off
// moves a meeting like an installment; a daily one falls away.
func (p plan) days(c workdays, from, to day.Date) ([]planned, error) {
	out := []planned{}
	first, last := from.Add(-around), to.Add(around)
	for n := range p {
		s := &p[n]
		for i := s.turn(first); ; i++ {
			d := s.nth(i)
			if last.Before(d) || s.before != nil && !d.Before(*s.before) {
				break
			}
			if d.Before(first) || p.at(d) != s {
				continue
			}
			if s.Repeats == coreapi.RepeatsDay {
				if !c.Open(d) {
					continue
				}
			} else if moved, none, err := c.Due(d); err != nil {
				return nil, err
			} else if none {
				continue
			} else {
				d = moved
			}
			if !d.Before(from) && !to.Before(d) && !slices.ContainsFunc(out, func(m planned) bool { return m.Date == d }) {
				out = append(out, planned{d, s})
			}
		}
	}
	slices.SortFunc(out, func(a, b planned) int { return b.DaysTo(a.Date) })
	return out, nil
}

// next gives the first meetings from a day on. A plan that has ended has fewer.
func (p plan) next(c workdays, from day.Date, most int) ([]planned, error) {
	out := []planned{}
	for step := 60; len(p) > 0 && len(out) < most && step < 1000; step *= 2 {
		list, err := p.days(c, from, from.Add(step-1))
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
		from = from.Add(step)
	}
	return out[:min(len(out), most)], nil
}

// turn gives the number of a meeting that is not after a day, and close to it.
func (s *schedule) turn(d day.Date) int {
	if !s.StartsOn.Before(d) {
		return 0
	}
	if s.Repeats == coreapi.RepeatsMonth {
		y1, m1, _ := s.StartsOn.Parts()
		y2, m2, _ := d.Parts()
		return max(0, ((y2-y1)*12+m2-m1)/s.Every-1)
	}
	step := s.Every
	if s.Repeats == coreapi.RepeatsWeek {
		step *= 7
	}
	return s.StartsOn.DaysTo(d) / step
}

// goesOn gives the first day from which the same rhythm can begin again. In
// months that is the same place of the month, so no shorter month counts. When
// there is none within a year, somebody chooses a day.
func (s *schedule) goesOn(from day.Date) *day.Date {
	place := func(d day.Date) int {
		_, _, date := d.Parts()
		if value(s.SameWeekday) {
			return (date - 1) / 7
		}
		return date
	}
	for i := s.turn(from); ; i++ {
		switch d := s.nth(i); {
		case from.Add(366).Before(d):
			return nil
		case !d.Before(from) && (s.Repeats != coreapi.RepeatsMonth || place(d) == place(s.StartsOn)):
			return &d
		}
	}
}

// nth gives a day of the rhythm, without a look at days off.
func (s *schedule) nth(n int) day.Date {
	switch s.Repeats {
	case coreapi.RepeatsDay:
		return s.StartsOn.Add(n * s.Every)
	case coreapi.RepeatsWeek:
		return s.StartsOn.Add(n * s.Every * 7)
	}
	d := s.StartsOn.AddMonths(n * s.Every)
	if s.SameWeekday == nil || !*s.SameWeekday {
		return d
	}
	// Such as the second Wednesday. A fifth one is the last of the month.
	_, _, start := s.StartsOn.Parts()
	_, month, date := d.Parts()
	first := d.Add(1 - date)
	d = first.Add((int(s.StartsOn.Weekday()-first.Weekday())+7)%7 + (start-1)/7*7)
	if _, m, _ := d.Parts(); m != month {
		d = d.Add(-7)
	}
	return d
}

// plans reads when groups and centers meet.
func plans(ctx context.Context, q database.Querier, ids ...uuid.UUID) (map[uuid.UUID]plan, error) {
	in, err := placeOf(ctx, q, ids...)
	if err != nil {
		return nil, err
	}
	all := slices.Clone(ids)
	for _, m := range in {
		if !slices.Contains(all, m.group) {
			all = append(all, m.group)
		}
	}
	rows, err := q.Query(ctx, `SELECT group_id, starts_on, before_on, at, repeats, every, same_weekday, place FROM groups.schedule
		WHERE group_id = ANY($1) AND (before_on IS NULL OR before_on > starts_on) ORDER BY group_id, starts_on`, all)
	if err != nil {
		return nil, err
	}
	own := map[uuid.UUID]plan{}
	var id uuid.UUID
	var s schedule
	var weekday bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &s.StartsOn, &s.before, &s.Time, &s.Repeats, &s.Every, &weekday, &s.Place}, func() error {
		line := s
		if line.from = s.StartsOn; weekday {
			line.SameWeekday = &weekday
		}
		own[id] = append(own[id], line)
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]plan{}
	for _, id := range ids {
		p := slices.Clone(own[id])
		if m, there := in[id]; there {
			for _, line := range own[m.group] {
				line.center = true
				if line.from.Before(m.from) {
					line.from = m.from
				}
				p = append(p, line)
			}
		}
		out[id] = p
	}
	return out, nil
}

// check refuses a schedule that cannot be right. Only the first one may begin
// in the past, because its first day also gives the rhythm.
func check(ctx context.Context, q database.Querier, r change.Record, b clients.Base, first bool, s *coreapi.GroupSchedule) error {
	if s.Place != nil && strings.TrimSpace(*s.Place) == "" {
		s.Place = nil
	}
	if s.Place != nil {
		if err := record.Texts(map[string]*string{"schedule.place": s.Place}); err != nil {
			return err
		}
	}
	weekday := value(s.SameWeekday)
	switch {
	case !s.Repeats.Valid():
		return httpapi.Wrong("schedule.repeats", "field_wrong", "choose day, week or month")
	case weekday && s.Repeats != coreapi.RepeatsMonth:
		return httpapi.Wrong("schedule.same_weekday", "field_wrong", "this only goes with months")
	case !first && s.StartsOn.Before(r.BusinessDate):
		return httpapi.Wrong("schedule.starts_on", "date_past", "past meetings stay as they were; choose a day from today on")
	case s.StartsOn.Before(r.BusinessDate.Add(-366)) || r.BusinessDate.Add(366).Before(s.StartsOn):
		return httpapi.Wrong("schedule.starts_on", "date_wrong", "this day cannot be right")
	}
	c, err := organisation.ReadCalendar(ctx, q, b.Office, s.StartsOn)
	if err == nil && !c.Works(s.StartsOn) && (weekday || s.Repeats == coreapi.RepeatsWeek) {
		err = httpapi.Wrong("schedule.starts_on", "day_off", "the office does not work on a "+s.StartsOn.Weekday().String())
	}
	return err
}

// begin lets a schedule count from its first day on.
func begin(ctx context.Context, tx pgx.Tx, r change.Record, group uuid.UUID, s coreapi.GroupSchedule) error {
	if _, err := end(ctx, tx, group, s.StartsOn); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO groups.schedule (group_id, starts_on, at, repeats, every, same_weekday, place, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		group, s.StartsOn, s.Time, s.Repeats, s.Every, value(s.SameWeekday), s.Place, r.ID)
	return err
}

// end lets no schedule count from a day on.
func end(ctx context.Context, tx pgx.Tx, group uuid.UUID, from day.Date) (bool, error) {
	done, err := tx.Exec(ctx, `UPDATE groups.schedule SET before_on = greatest(starts_on, $2) WHERE group_id = $1 AND (before_on IS NULL OR before_on > greatest(starts_on, $2))`, group, from)
	return done.RowsAffected() > 0, err
}

// SaveSchedule says when a group or a center meets. Without a schedule a group
// meets when its center does.
func (m *Module) SaveSchedule(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.GroupScheduleInput) (int, error) {
	b, err := clients.HoldBase(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	var before, now []string
	rows, err := tx.Query(ctx, `SELECT starts_on, before_on, at, repeats, every, same_weekday, place FROM groups.schedule WHERE group_id = $1 ORDER BY starts_on`, id)
	if err != nil {
		return 0, err
	}
	first := true
	var s coreapi.GroupSchedule
	var ends *day.Date
	if _, err := pgx.ForEachRow(rows, []any{&s.StartsOn, &ends, &s.Time, &s.Repeats, &s.Every, &s.SameWeekday, &s.Place}, func() error {
		if first = false; ends == nil || r.BusinessDate.Before(*ends) && s.StartsOn.Before(*ends) {
			before = append(before, inWords(s))
		}
		return nil
	}); err != nil {
		return 0, err
	}
	if in.Schedule != nil {
		if err := check(ctx, tx, r, b, first, in.Schedule); err != nil {
			return 0, err
		}
		if err := begin(ctx, tx, r, id, *in.Schedule); err != nil {
			return 0, err
		}
		now = append(now, inWords(*in.Schedule))
	} else if ended, err := end(ctx, tx, id, r.BusinessDate); err != nil {
		return 0, err
	} else if !ended {
		return 0, httpapi.Wrong("schedule", "same", "nothing would change")
	}
	return clients.Touch(ctx, tx, k, r, id, map[string]any{"meets": before}, map[string]any{"meets": now})
}

// inWords gives a schedule for a person who decides.
func inWords(s coreapi.GroupSchedule) string {
	text := "every " + string(s.Repeats)
	if s.Every > 1 {
		text = fmt.Sprintf("every %d %ss", s.Every, s.Repeats)
	}
	_, _, date := s.StartsOn.Parts()
	switch {
	case s.Repeats == coreapi.RepeatsWeek:
		text += " on " + s.StartsOn.Weekday().String()
	case value(s.SameWeekday):
		text += " on the " + []string{"first", "second", "third", "fourth", "last"}[(date-1)/7] + " " + s.StartsOn.Weekday().String()
	case s.Repeats == coreapi.RepeatsMonth:
		text += fmt.Sprintf(" on day %d", date)
	}
	text += " at " + s.Time + " from " + s.StartsOn.String()
	if s.Place != nil {
		text += ", " + *s.Place
	}
	return text
}

// calendars reads the calendar of each office once.
type calendars struct {
	from day.Date
	read map[uuid.UUID]organisation.Calendar
}

func calendarsFrom(d day.Date) calendars {
	return calendars{d.Add(-around - 10), map[uuid.UUID]organisation.Calendar{}}
}

func (c calendars) of(ctx context.Context, q database.Querier, office uuid.UUID) (organisation.Calendar, error) {
	now, there := c.read[office]
	if there {
		return now, nil
	}
	now, err := organisation.ReadCalendar(ctx, q, office, c.from)
	c.read[office] = now
	return now, err
}
