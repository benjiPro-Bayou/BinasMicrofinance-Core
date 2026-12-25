package authority

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

type form struct {
	id uuid.UUID
	coreapi.AuthorityFormInput
}

func forms(ctx context.Context, q database.Querier, rest string, args ...any) ([]form, error) {
	rows, err := q.Query(ctx, `SELECT id, name, goes_to, active, every, days, remind_days, first_on, report_id, file, lines, closed, equal, questions, basis, version FROM authority.form `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (f form, err error) {
		return f, r.Scan(&f.id, &f.Name, &f.GoesTo, &f.Active, &f.Every, &f.Days, &f.RemindDays, &f.FirstOn, &f.ReportId, &f.File, &f.Lines, &f.Closed, &f.Equal, &f.Questions, &f.Basis, &f.Version)
	})
}

func Forms(ctx context.Context, q database.Querier) (out coreapi.AuthorityFormList, err error) {
	out.Items = []coreapi.AuthorityForm{}
	if err := whole(ctx); err != nil {
		return out, err
	}
	list, err := forms(ctx, q, `ORDER BY active DESC, lower(name)`)
	if err != nil {
		return out, err
	}
	for _, f := range list {
		x := coreapi.AuthorityForm{Id: f.id, Content: f.AuthorityFormInput}
		if f.ReportId != nil {
			name, _, err := reports.Ready(ctx, q, *f.ReportId)
			if err != nil {
				return out, err
			}
			x.Report = &name
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

func SaveForm(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AuthorityFormInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	texts := map[string]*string{"name": &in.Name, "goes_to": &in.GoesTo, "basis": &in.Basis}
	for n := range in.Lines {
		texts[fmt.Sprintf("lines.%d.text", n)] = &in.Lines[n].Text
	}
	for n := range in.Questions {
		texts[fmt.Sprintf("questions.%d", n)] = &in.Questions[n]
	}
	if err := record.Texts(texts); err != nil {
		return 0, err
	}
	if (in.ReportId == nil) == (len(in.Lines) == 0) {
		return 0, httpapi.Wrong("report_id", "report_or_lines", "choose a ready report, or write the lines")
	}
	if in.ReportId != nil {
		if _, ok, err := reports.Ready(ctx, tx, *in.ReportId); err != nil || !ok {
			if err == nil {
				err = httpapi.Wrong("report_id", "report_not_fit", "this report needs an account or a person, or is a letter, or is switched off")
			}
			return 0, err
		}
	}
	for n, l := range in.Lines {
		if err := checkParts(ctx, tx, fmt.Sprintf("lines.%d.parts", n), l.Parts, false); err != nil {
			return 0, err
		}
	}
	for n, e := range in.Equal {
		if e.First > len(in.Lines) || e.Second > len(in.Lines) || e.First == e.Second {
			return 0, httpapi.Wrong(fmt.Sprintf("equal.%d", n), "line_unknown", "choose two different lines of this report")
		}
	}
	taken := httpapi.Wrong("name", "name_used", "there is a report with this name already")
	version, err := record.Save(ctx, tx, c, audit.Line{Record: FormRecord, ID: id}, in.Version, map[string]error{"form_pkey": record.Changed, "form_name": taken}, func() (*map[string]any, error) {
		list, err := forms(ctx, tx, `WHERE id = $1`, id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		f := list[0]
		values := map[string]any{"name": f.Name, "goes_to": f.GoesTo, "active": f.Active, "every": f.Every, "days": f.Days, "remind_days": f.RemindDays, "first_on": f.FirstOn,
			"file": f.File, "lines": f.Lines, "closed": f.Closed, "equal": f.Equal, "questions": f.Questions, "basis": f.Basis}
		if f.ReportId != nil {
			if values["report"], _, err = reports.Ready(ctx, tx, *f.ReportId); err != nil {
				return nil, err
			}
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO authority.form (id, name, goes_to, active, every, days, remind_days, first_on, report_id, file, lines, closed, equal, questions, basis, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17 + 1)`,
			`UPDATE authority.form SET name = $2, goes_to = $3, active = $4, every = $5, days = $6, remind_days = $7, first_on = $8, report_id = $9, file = $10, lines = $11, closed = $12, equal = $13, questions = $14, basis = $15,
				change_id = $16, version = version + 1 WHERE id = $1 AND version = $17`,
			id, in.Name, in.GoesTo, in.Active, in.Every, in.Days, in.RemindDays, in.FirstOn, in.ReportId, in.File, in.Lines, in.Closed, in.Equal, in.Questions, in.Basis, c.ID)
	})
	if err != nil {
		return 0, err
	}
	// The last day of what the authority does not have yet moves too.
	if _, err := tx.Exec(ctx, `UPDATE authority.report SET due_on = until_day + $2::int WHERE form_id = $1 AND state <> 'sent'`, id, in.Days); err != nil {
		return 0, err
	}
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil || !in.Active {
		return version, err
	}
	return version, addPeriods(ctx, tx, form{id: id, AuthorityFormInput: in}, today)
}

// periodOf gives the period in which a day lies. year is the first day of
// its business year.
func periodOf(every coreapi.AuthorityFormInputEvery, d, year day.Date) (from, until day.Date) {
	switch every {
	case coreapi.OfWeek:
		from = d.Add(-(int(d.Weekday()) + 6) % 7) // weeks begin on Monday
		return from, from.Add(6)
	case coreapi.OfMonth:
		_, _, n := d.Parts()
		from = d.Add(1 - n)
		return from, from.AddMonths(1).Add(-1)
	case coreapi.OfQuarter:
		for n := 0; n < 3; n++ {
			if next := year.AddMonths(3 * (n + 1)); d.Before(next) {
				return year.AddMonths(3 * n), next.Add(-1)
			}
		}
		return year.AddMonths(9), year.AddMonths(12).Add(-1)
	}
	return year, year.AddMonths(12).Add(-1)
}

// addPeriods writes one row for each period until the one of today.
func addPeriods(ctx context.Context, tx pgx.Tx, f form, today day.Date) error {
	var last *day.Date
	if err := tx.QueryRow(ctx, `SELECT max(until_day) FROM authority.report WHERE form_id = $1`, f.id).Scan(&last); err != nil {
		return err
	}
	next := f.FirstOn
	if last != nil {
		next = last.Add(1)
	}
	for n := 0; n < 200 && !today.Before(next); n++ {
		year, err := yearOf(ctx, tx, next)
		if err != nil {
			return err
		}
		from, until := periodOf(f.Every, next, year)
		if last != nil && from.Before(next) {
			from = next // it comes more or less often than before
		}
		if _, err := tx.Exec(ctx, `INSERT INTO authority.report (form_id, from_day, until_day, due_on) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, f.id, from, until, until.Add(f.Days)); err != nil {
			return err
		}
		next = until.Add(1)
	}
	return nil
}
