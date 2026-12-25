package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func (m Module) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// times says when a report is sent, on the clock of the institution.
type times struct {
	every    coreapi.ReportEvery
	weekday  *int // 1 is Monday
	monthDay *int
	at       string
}

// next gives the first time after a moment.
func (t times) next(after time.Time, zone *time.Location) (time.Time, error) {
	clock, err := time.Parse("15:04", t.at)
	if err != nil {
		return time.Time{}, err
	}
	y, m, d := after.In(zone).Date()
	for n := range 63 {
		on := time.Date(y, m, d+n, clock.Hour(), clock.Minute(), 0, 0, zone)
		fits := t.every == coreapi.EveryDay
		switch t.every {
		case coreapi.EveryWeek:
			fits = (int(on.Weekday())+6)%7+1 == *t.weekday
		case coreapi.EveryMonth:
			last := time.Date(on.Year(), on.Month()+1, 0, 0, 0, 0, 0, zone).Day()
			fits = on.Day() == min(*t.monthDay, last)
		}
		if fits && on.After(after) {
			return on, nil
		}
	}
	return time.Time{}, fmt.Errorf("reports: no time fits %v", t)
}

var weekdays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

func (t times) String() string {
	switch t.every {
	case coreapi.EveryWeek:
		return "Every week on " + weekdays[*t.weekday-1] + " at " + t.at
	case coreapi.EveryMonth:
		return fmt.Sprintf("Every month on day %d at %s", *t.monthDay, t.at)
	}
	return "Every day at " + t.at
}

// covers fills in the days of a report: those that are over on the last day.
func (t times) covers(dates coreapi.ReportDates, last day.Date) (c coreapi.ReportChoices) {
	from := last
	switch t.every {
	case coreapi.EveryWeek:
		from = last.Add(-6)
	case coreapi.EveryMonth:
		// The last month that is over as a whole.
		_, _, passed := last.Add(1).Parts()
		last = last.Add(1 - passed)
		_, _, days := last.Parts()
		from = last.Add(1 - days)
	}
	switch dates {
	case coreapi.DatesDay:
		c.Day = &last
	case coreapi.DatesPeriod:
		c.From, c.To = &from, &last
	}
	return c
}

type schedule struct {
	id       uuid.UUID
	version  int
	report   uuid.UUID
	office   *uuid.UUID
	choices  coreapi.ReportChoices
	when     times
	form     coreapi.ReportForm
	large    bool
	people   []uuid.UUID
	roles    []uuid.UUID
	status   coreapi.ReportStatus
	nextAt   *time.Time
	reported string
}

func schedules(ctx context.Context, q database.Querier, rest string, args ...any) ([]schedule, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.version, s.report_id, s.office_id, s.choices, s.every, s.weekday, s.month_day, s.at, s.form, s.large, s.people, s.roles, s.status, s.next_at, r.name
		FROM reports.schedule s JOIN reports.report r ON r.id = s.report_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s schedule, err error) {
		var choices []byte
		if err := r.Scan(&s.id, &s.version, &s.report, &s.office, &choices, &s.when.every, &s.when.weekday, &s.when.monthDay, &s.when.at, &s.form, &s.large, &s.people, &s.roles, &s.status, &s.nextAt, &s.reported); err != nil {
			return s, err
		}
		return s, json.Unmarshal(choices, &s.choices)
	})
}

func oneSchedule(ctx context.Context, q database.Querier, id uuid.UUID) (*schedule, error) {
	list, err := schedules(ctx, q, `WHERE s.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// scheduleKept is a sending as the second person and the audit trail read it.
type scheduleKept struct {
	Version int                  `json:"version"`
	Report  string               `json:"report"`
	When    string               `json:"when"`
	Choices []coreapi.ReportFact `json:"choices"`
	People  []string             `json:"people"`
	Roles   []string             `json:"roles"`
	Form    string               `json:"form"`
	Large   bool                 `json:"more_than_20000_rows"`
	Status  string               `json:"status"`
}

func sorted(names map[uuid.UUID]string) []string {
	out := []string{}
	for _, name := range names {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func (s schedule) words(ctx context.Context, q database.Querier) (*scheduleKept, error) {
	// Everywhere, because the offices of each reader are looked at one by one.
	facts, err := run{choices: s.choices, where: reach.Reach{Everywhere: true}}.facts(ctx, q)
	if err != nil {
		return nil, err
	}
	if s.choices.OfficeId == nil {
		facts[0].Value = "The offices of each person"
	}
	people, err := access.Names(ctx, q, s.people)
	if err != nil {
		return nil, err
	}
	roles, err := access.RecordNames(ctx, q, s.roles)
	return &scheduleKept{s.version, s.reported, s.when.String(), facts, sorted(people), sorted(roles), string(s.form), s.large, string(s.status)}, err
}

func empty[T any](p *T) bool { return p == nil }

// SaveSchedule says which report goes to whom at what time. The second person
// who agrees to it agrees to large files too.
func (m Module) SaveSchedule(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, id uuid.UUID, in coreapi.ReportScheduleInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	when := times{in.Every, in.Weekday, in.MonthDay, in.At}
	if (in.Every == coreapi.EveryWeek) == empty(in.Weekday) {
		return 0, httpapi.Wrong("weekday", "field_missing", "choose the day of the week")
	}
	if (in.Every == coreapi.EveryMonth) == empty(in.MonthDay) {
		return 0, httpapi.Wrong("month_day", "field_missing", "choose the day of the month")
	}
	if len(in.People)+len(in.Roles) == 0 {
		return 0, httpapi.Wrong("people", "field_missing", "choose who gets it")
	}
	slices.SortFunc(in.People, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	in.People = slices.Compact(in.People)
	r := run{action: see, choices: coreapi.ReportChoices{OfficeId: in.OfficeId, Currency: in.Currency, AccountId: in.AccountId, StaffId: in.StaffId}}
	if err := m.find(ctx, i, in.ReportId, &r); err != nil {
		return 0, err
	}
	complete := r
	complete.choices.Day, complete.choices.From, complete.choices.To = &c.BusinessDate, &c.BusinessDate, &c.BusinessDate
	if err := complete.check(); err != nil {
		return 0, err
	}
	if _, err := r.offices(ctx, tx); err != nil {
		return 0, err
	}
	if _, err := r.facts(ctx, tx); err != nil {
		return 0, err
	}
	before, err := oneSchedule(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	// Who does not work for the whole institution sends only to the own office
	// and those below it.
	var office *uuid.UUID
	if before != nil {
		office = before.office
	} else if where, ok := reach.Of(ctx); ok && !where.Everywhere {
		me, err := access.Asks(ctx)
		if err != nil {
			return 0, err
		}
		office = &me.Office
	}
	if err := m.mayGet(ctx, tx, i, office, r, in); err != nil {
		return 0, err
	}
	var next *time.Time
	if in.Status == coreapi.ReportActive {
		_, zoneName, err := access.Clock(ctx, tx)
		if err != nil {
			return 0, err
		}
		zone, err := time.LoadLocation(zoneName)
		if err != nil {
			return 0, err
		}
		t, err := when.next(m.now(), zone)
		if err != nil {
			return 0, err
		}
		next = &t
	}
	if in.Roles == nil {
		in.Roles = []uuid.UUID{}
	}
	if in.People == nil {
		in.People = []uuid.UUID{}
	}
	line := audit.Line{Record: "reports.schedule", ID: id}
	if office != nil {
		line.Office = *office
	}
	return record.Save(ctx, tx, c, line, in.Version, map[string]error{"schedule_pkey": record.Changed},
		func() (*scheduleKept, error) {
			s, err := oneSchedule(ctx, tx, id)
			if err != nil || s == nil {
				return nil, err
			}
			return s.words(ctx, tx)
		},
		func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO reports.schedule (id, report_id, office_id, choices, every, weekday, month_day, at, form, large, people, roles, status, next_at, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16::integer + 1)`, `
				UPDATE reports.schedule SET report_id = $2, office_id = $3, choices = $4, every = $5, weekday = $6, month_day = $7, at = $8, form = $9, large = $10, people = $11, roles = $12,
					status = $13, next_at = $14, change_id = $15, version = version + 1 WHERE id = $1 AND version = $16`,
				id, in.ReportId, office, r.choices, in.Every, in.Weekday, in.MonthDay, in.At, in.Form, in.Large && in.Form != coreapi.FormScreen, in.People, in.Roles, in.Status, next, c.ID)
		})
}

// mayGet refuses people and roles who do not see the report. It is asked again
// each time that the report is made.
func (m Module) mayGet(ctx context.Context, tx pgx.Tx, i *program.Institution, office *uuid.UUID, r run, in coreapi.ReportScheduleInput) error {
	roles, err := m.Access.RolesWith(ctx, tx, see)
	if err != nil {
		return err
	}
	for _, id := range in.Roles {
		if !slices.ContainsFunc(roles, func(n coreapi.Named) bool { return n.Id == id }) || !r.report.mayBeSeenBy([]uuid.UUID{id}) {
			return httpapi.Wrong("roles", "role_no_report", "a role does not see this report")
		}
	}
	var offices []uuid.UUID
	if office != nil {
		if offices, err = organisation.OfficesBelow(ctx, tx, *office); err != nil {
			return err
		}
	}
	today, _, err := access.Clock(ctx, tx)
	if err != nil {
		return err
	}
	there, err := access.Those(ctx, tx, today, in.People, nil, offices)
	if err != nil {
		return err
	}
	names, err := access.Names(ctx, tx, in.People)
	if err != nil {
		return err
	}
	for _, person := range in.People {
		name := names[person]
		if !slices.Contains(there, person) {
			return httpapi.Wrong("people", "person_outside", strings.TrimSpace(name+" does not work in your offices now"))
		}
		as, _, err := m.Access.For(ctx, i, person)
		if err != nil {
			return err
		}
		theirs := r
		// Any no of the roles means that the person does not get it.
		if err := m.find(as, i, in.ReportId, &theirs); err != nil {
			return httpapi.Wrong("people", "person_no_report", name+" has no role that sees this report")
		}
		if o := r.choices.OfficeId; o != nil && !theirs.where.Covers(*o) {
			return httpapi.Wrong("people", "person_no_office", name+" does not see this office")
		}
	}
	return nil
}

func (m Module) Schedules(ctx context.Context, q database.Querier, p coreapi.ListReportSchedulesParams) (out coreapi.ReportScheduleList, err error) {
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := schedules(ctx, q, `WHERE ($1::uuid IS NULL OR s.id < $1) AND ($2::uuid[] IS NULL OR s.office_id = ANY($2))
		AND NOT EXISTS (SELECT FROM unnest($3::text[]) w WHERE position(w IN lower(r.name)) = 0) ORDER BY s.id DESC LIMIT $4`, before, reach.List(ctx), listing.Words(p.Search), limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	if out.Items, err = shownSchedules(ctx, q, list); err != nil {
		return out, err
	}
	out.Roles, err = m.Access.RolesWith(ctx, q, see)
	return out, err
}

func (m Module) Schedule(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.ReportSchedule, err error) {
	s, err := visibleSchedule(ctx, q, id)
	if err != nil {
		return out, err
	}
	list, err := shownSchedules(ctx, q, []schedule{*s})
	if err != nil {
		return out, err
	}
	return list[0], nil
}

func visibleSchedule(ctx context.Context, q database.Querier, id uuid.UUID) (*schedule, error) {
	s, err := oneSchedule(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, record.NotFound
	}
	office := uuid.Nil
	if s.office != nil {
		office = *s.office
	}
	if reach.Check(ctx, office) != nil {
		return nil, record.NotFound
	}
	return s, nil
}

func shownSchedules(ctx context.Context, q database.Querier, list []schedule) ([]coreapi.ReportSchedule, error) {
	out := []coreapi.ReportSchedule{}
	var ids, people, roles, offices, staff []uuid.UUID
	for _, s := range list {
		ids, people, roles = append(ids, s.id), append(people, s.people...), append(roles, s.roles...)
		for _, o := range []*uuid.UUID{s.office, s.choices.OfficeId} {
			if o != nil {
				offices = append(offices, *o)
			}
		}
		if s.choices.StaffId != nil {
			staff = append(staff, *s.choices.StaffId)
		}
	}
	names, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	roleNames, err := access.RecordNames(ctx, q, roles)
	if err != nil {
		return nil, err
	}
	officeNames, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	staffNames := map[uuid.UUID]string{}
	for _, id := range staff {
		if staffNames[id], _, err = organisation.EmployeePlace(ctx, q, id); err != nil {
			return nil, err
		}
	}
	rows, err := q.Query(ctx, `
		SELECT s.id, l.due_at, l.open, l.ready, l.failed, l.stopped FROM unnest($1::uuid[]) s(id)
		CROSS JOIN LATERAL (SELECT due_at, count(*) FILTER (WHERE state IN ('waiting', 'running')) AS open, count(*) FILTER (WHERE state IN ('ready', 'removed')) AS ready,
				count(*) FILTER (WHERE state = 'failed') AS failed, count(*) FILTER (WHERE state = 'stopped') AS stopped
			FROM reports.kept WHERE schedule_id = s.id AND due_at = (SELECT max(due_at) FROM reports.kept WHERE schedule_id = s.id) GROUP BY due_at) l`, ids)
	if err != nil {
		return nil, err
	}
	last := map[uuid.UUID]*coreapi.ReportSending{}
	var id uuid.UUID
	var l coreapi.ReportSending
	if _, err := pgx.ForEachRow(rows, []any{&id, &l.DueAt, &l.Open, &l.Ready, &l.Failed, &l.Stopped}, func() error { one := l; last[id] = &one; return nil }); err != nil {
		return nil, err
	}
	named := func(ids []uuid.UUID, names map[uuid.UUID]string) []coreapi.Named {
		out := []coreapi.Named{}
		for _, id := range ids {
			out = append(out, coreapi.Named{Id: id, Name: names[id]})
		}
		return out
	}
	one := func(id *uuid.UUID, names map[uuid.UUID]string) *coreapi.Named {
		if id == nil {
			return nil
		}
		return &coreapi.Named{Id: *id, Name: names[*id]}
	}
	for _, s := range list {
		out = append(out, coreapi.ReportSchedule{Id: s.id, Version: s.version, Report: coreapi.Named{Id: s.report, Name: s.reported}, ForOffice: one(s.office, officeNames),
			Office: one(s.choices.OfficeId, officeNames), Currency: s.choices.Currency, AccountId: s.choices.AccountId, Staff: one(s.choices.StaffId, staffNames),
			Every: s.when.every, Weekday: s.when.weekday, MonthDay: s.when.monthDay, At: s.when.at, Form: s.form, Large: s.large,
			People: named(s.people, names), Roles: named(s.roles, roleNames), Status: s.status, NextAt: s.nextAt, Last: last[s.id]})
	}
	return out, nil
}

// Sent shows for whom a report by time was made, and why not.
func (m Module) Sent(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListReportsSentParams) (out coreapi.ReportSentList, err error) {
	if _, err := visibleSchedule(ctx, q, id); err != nil {
		return out, err
	}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT k.id, k.user_id, k.due_at, k.state, k.tries, k.ready_at, r.rows, k.problem FROM reports.kept k LEFT JOIN reports.run r ON r.id = k.run_id
		WHERE k.schedule_id = $1 AND ($2::uuid IS NULL OR k.id < $2) ORDER BY k.id DESC LIMIT $3`, id, before, limit+1)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (s coreapi.ReportSent, err error) {
		var user uuid.UUID
		if err := row.Scan(&s.Id, &user, &s.DueAt, &s.State, &s.Tries, &s.ReadyAt, &s.Rows, &s.Problem); err != nil {
			return s, err
		}
		users = append(users, user)
		return s, nil
	})
	if err != nil {
		return out, err
	}
	names, err := access.Names(ctx, q, users)
	for n := range out.Items {
		out.Items[n].Who = names[users[n]]
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, err
}

// SendDue writes down who gets a report now. A time that passed while the
// system stood still is made up for once.
func (m Module) SendDue(ctx context.Context, i *program.Institution) error {
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		now := m.now()
		list, err := schedules(ctx, tx, `WHERE s.next_at <= $1 ORDER BY s.next_at LIMIT 20 FOR UPDATE OF s SKIP LOCKED`, now)
		if err != nil || len(list) == 0 {
			return err
		}
		today, zoneName, err := access.Clock(ctx, tx)
		if err != nil {
			return err
		}
		zone, err := time.LoadLocation(zoneName)
		if err != nil {
			return err
		}
		for _, s := range list {
			var offices []uuid.UUID
			if s.office != nil {
				if offices, err = organisation.OfficesBelow(ctx, tx, *s.office); err != nil {
					return err
				}
			}
			users, err := access.Those(ctx, tx, today, s.people, s.roles, offices)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO reports.kept (schedule_id, due_at, report_id, user_id, choices, form, large, next_at)
				SELECT $1, $2, $3, u, $4, $5, $6, $2 FROM unnest($7::uuid[]) u ON CONFLICT DO NOTHING`, s.id, s.nextAt, s.report, s.choices, s.form, s.large, users); err != nil {
				return err
			}
			next, err := s.when.next(now, zone)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE reports.schedule SET next_at = $2 WHERE id = $1`, s.id, next); err != nil {
				return err
			}
		}
		return nil
	})
}
