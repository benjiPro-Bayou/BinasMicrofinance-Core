package bulk

import (
	"context"
	"encoding/json"
	"time"
	_ "time/tzdata" // the servers have no time zones of their own

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// fields are what a text can name, for each event.
var fields = map[coreapi.AutomaticWhen][]string{coreapi.BeforePayment: {"amount", "date", "loan"}, coreapi.BeforeDepositEnd: {"date", "account"}}

// self is a message that goes out by itself.
type self struct {
	ID         uuid.UUID
	In         coreapi.AutomaticMessageInput
	StoppedWhy *string
	through    *day.Date
}

func selves(ctx context.Context, q database.Querier, rest string, args ...any) ([]self, error) {
	rows, err := q.Query(ctx, `SELECT id, content, active, stopped_why, through, version FROM bulk.automatic `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s self, err error) {
		var content []byte
		var active bool
		var version int
		if err = r.Scan(&s.ID, &content, &active, &s.StoppedWhy, &s.through, &version); err != nil {
			return s, err
		}
		err = json.Unmarshal(content, &s.In)
		s.In.Active, s.In.Version = active, version
		return s, err
	})
}

func oneSelf(ctx context.Context, q database.Querier, id uuid.UUID) (*self, error) {
	list, err := selves(ctx, q, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// content is what one sending of it is.
func (s self) content() coreapi.BulkContent {
	return coreapi.BulkContent{Name: s.In.Name, Purpose: s.In.Purpose, To: coreapi.BulkEveryone, Offices: []uuid.UUID{}, Groups: []uuid.UUID{}, Ways: s.In.Ways, Texts: s.In.Texts}
}

// Automatic lists them with what went out in the last thirty days.
func Automatic(ctx context.Context, q database.Querier) ([]coreapi.AutomaticMessage, error) {
	list, err := selves(ctx, q, `ORDER BY content->>'name', id`)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.AutomaticMessage, len(list))
	for n, s := range list {
		in := s.In
		a := coreapi.AutomaticMessage{Id: s.ID, Version: in.Version, Name: in.Name, When: in.When, Days: in.Days, Weekday: in.Weekday, Day: in.Day, Month: in.Month, At: in.At,
			Purpose: in.Purpose, Ways: in.Ways, Texts: in.Texts, Active: in.Active, StoppedWhy: s.StoppedWhy, Results: []coreapi.BulkResult{}}
		rows, err := q.Query(ctx, `SELECT event_on, reached, results FROM bulk.message WHERE automatic_id = $1 AND start_at > now() - interval '30 days' ORDER BY event_on`, s.ID)
		if err != nil {
			return nil, err
		}
		var on day.Date
		var reached int
		var results []byte
		at := map[coreapi.BulkResultWay]int{}
		if _, err := pgx.ForEachRow(rows, []any{&on, &reached, &results}, func() error {
			if reached == 0 {
				return nil
			}
			last := on
			a.LastOn, a.Reached = &last, a.Reached+reached
			var some []coreapi.BulkResult
			if err := json.Unmarshal(results, &some); err != nil {
				return err
			}
			for _, r := range some {
				n, there := at[r.Way]
				if !there {
					n = len(a.Results)
					at[r.Way], a.Results = n, append(a.Results, coreapi.BulkResult{Way: r.Way})
				}
				sum := &a.Results[n]
				sum.Waiting, sum.Sent, sum.Arrived, sum.Opened, sum.Failed = sum.Waiting+r.Waiting, sum.Sent+r.Sent, sum.Arrived+r.Arrived, sum.Opened+r.Opened, sum.Failed+r.Failed
			}
			return nil
		}); err != nil {
			return nil, err
		}
		out[n] = a
	}
	return out, nil
}

func SaveAutomatic(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AutomaticMessageInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if !in.When.Valid() {
		return 0, httpapi.Wrong("when", "not_in_list", "this is not one of the choices")
	}
	needs := map[coreapi.AutomaticWhen][3]bool{coreapi.EachWeek: {true, false, false}, coreapi.EachMonth: {false, true, false}, coreapi.EachYear: {false, true, true}}[in.When]
	for n, f := range []struct {
		name string
		v    *int
	}{{"weekday", in.Weekday}, {"day", in.Day}, {"month", in.Month}} {
		if needs[n] && f.v == nil {
			return 0, httpapi.Wrong(f.name, "field_missing", "this field is empty")
		}
		if !needs[n] && f.v != nil {
			return 0, httpapi.Wrong(f.name, "field_wrong", "this field does not fit to the choice")
		}
	}
	if in.When != coreapi.BeforePayment && in.When != coreapi.BeforeDepositEnd && in.When != coreapi.AfterJoining {
		in.Days = 0
	}
	content := self{In: in}.content()
	if err := check(ctx, tx, &content, fields[in.When]); err != nil {
		return 0, err
	}
	in.Name, in.Texts = content.Name, content.Texts
	if _, err := tx.Exec(ctx, `SELECT FROM bulk.automatic WHERE id = $1 FOR UPDATE`, id); err != nil {
		return 0, err
	}
	old, err := oneSelf(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	// Where it begins anew it starts with today and makes up for nothing.
	anew := old == nil || !old.In.Active || old.In.When != in.When
	b, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: RecordAutomatic, ID: id}, in.Version, map[string]error{"automatic_pkey": record.Changed},
		func() (*self, error) { return oneSelf(ctx, tx, id) }, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO bulk.automatic (id, content, active, change_id, through, version) VALUES ($1, $2, $3, $4, CASE WHEN $5 THEN NULL::date END, $6 + 1)`,
				`UPDATE bulk.automatic SET content = $2, active = $3, stopped_why = CASE WHEN $3 THEN NULL ELSE stopped_why END, change_id = $4, through = CASE WHEN $5 THEN NULL ELSE through END, version = version + 1 WHERE id = $1 AND version = $6`,
				id, b, in.Active, c.ID, anew)
		})
}

// StopAutomatic ends it at once, with what waits of it.
func StopAutomatic(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &reason}); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM bulk.automatic WHERE id = $1 FOR UPDATE`, id); err != nil {
		return 0, err
	}
	s, err := oneSelf(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if s == nil {
		return 0, record.NotFound
	}
	if !s.In.Active {
		return 0, problem("bulk_over", "this message is stopped already")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: RecordAutomatic, ID: id}, s.In.Version, nil, func() (*self, error) { return oneSelf(ctx, tx, id) }, func() error {
		if _, err := tx.Exec(ctx, `UPDATE bulk.automatic SET active = false, stopped_why = $2, change_id = $3, version = version + 1 WHERE id = $1`, id, reason, c.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE bulk.message SET state = 'stopped', reason = $2, ended_at = clock_timestamp(), change_id = $3, version = version + 1
			WHERE automatic_id = $1 AND (state IN ('waiting', 'sending') OR state = 'done' AND ended_at > now() - interval '2 days')`, id, reason, c.ID)
		return err
	})
}

// falls says whether a day is one of those on which it goes out.
func (s self) falls(on day.Date) bool {
	_, month, date := on.Parts()
	last := on.Add(1)
	_, _, first := last.Parts()
	onDay := func(want int) bool { return date == want || first == 1 && want > date }
	switch s.In.When {
	case coreapi.EachWeek:
		return (int(on.Weekday())+6)%7+1 == *s.In.Weekday
	case coreapi.EachMonth:
		return onDay(*s.In.Day)
	case coreapi.EachYear:
		return month == *s.In.Month && onDay(*s.In.Day)
	}
	return true
}

// dates gives the events that come next, until the newest one of today.
func (s self) dates(today day.Date) (from, until day.Date) {
	from, until = today.Add(-7), today // a closed day or a server that was away is made up for
	switch s.In.When {
	case coreapi.BeforePayment, coreapi.BeforeDepositEnd:
		from, until = today, today.Add(s.In.Days)
	case coreapi.AfterJoining:
		from, until = today.Add(-s.In.Days-7), today.Add(-s.In.Days)
	}
	if s.through == nil {
		return until, until
	}
	if after := s.through.Add(1); from.Before(after) {
		from = after
	}
	return from, until
}

// Plan makes a sending for each event of today. An event and a date have one
// sending for ever, whatever is changed later.
func Plan(ctx context.Context, i Institution, now time.Time) error {
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		list, err := selves(ctx, tx, `WHERE active ORDER BY id FOR UPDATE SKIP LOCKED`)
		if err != nil || len(list) == 0 {
			return err
		}
		today, err := organisation.BusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		_, _, name, err := organisation.Languages(ctx, tx)
		if err != nil {
			return err
		}
		zone, err := time.LoadLocation(name)
		if err != nil {
			return err
		}
		local := now.In(zone)
		// In the evening the day of the books can be tomorrow already.
		real, err := day.Parse(local.Format(time.DateOnly))
		if err != nil {
			return err
		}
		for _, s := range list {
			from, until := s.dates(today)
			if real.Before(today) || real == today && local.Format("15:04") < s.In.At || until.Before(from) {
				continue
			}
			content, err := json.Marshal(s.content())
			if err != nil {
				return err
			}
			for on := from; !until.Before(on); on = on.Add(1) {
				if !s.falls(on) {
					continue
				}
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO bulk.message (id, automatic_id, event_on, content, state, people, sms, cost, currency, start_at, change_id, version)
					SELECT $1, $2, $3, $4, 'waiting', 0, 0, 0, '', clock_timestamp(), change_id, 1 FROM bulk.automatic WHERE id = $2 ON CONFLICT (automatic_id, event_on) DO NOTHING`, id, s.ID, on, content); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE bulk.automatic SET through = $2 WHERE id = $1`, s.ID, until); err != nil {
				return err
			}
		}
		return nil
	})
}
