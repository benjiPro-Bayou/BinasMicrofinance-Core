package reports

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/program"
)

// Ready gives the name of a report that can be made for one period without
// asking anything else. ok is false for all others.
func Ready(ctx context.Context, q database.Querier, id uuid.UUID) (name string, ok bool, err error) {
	d, err := current(ctx, q, id)
	if err != nil || d == nil {
		return "", false, err
	}
	return d.Name, d.Status == coreapi.ReportActive && !d.ByAccount && !d.ByStaff && d.Kind != coreapi.KindLetter, nil
}

// Called gives the report with a name, for the start file of another module.
func Called(ctx context.Context, q database.Querier, name string) (id uuid.UUID, err error) {
	return id, q.QueryRow(ctx, `SELECT id FROM reports.report WHERE lower(name) = lower($1)`, name).Scan(&id)
}

var errPart = problem(403, "report_only_part", "your role sees this report only for some offices, and this needs all of them")

// Whole makes the file of a report for all offices and one period. It is made
// as the one who asks, who must be allowed to see it everywhere.
func (m Module) Whole(ctx context.Context, i *program.Institution, id uuid.UUID, from, until day.Date, currency string, form coreapi.ReportFileInputForm) (coreapi.ReportFile, error) {
	r := run{}
	if err := m.find(ctx, i, id, &r); err != nil {
		return coreapi.ReportFile{}, err
	}
	if !r.where.Everywhere {
		return coreapi.ReportFile{}, errPart
	}
	var c coreapi.ReportChoices
	switch r.report.Dates {
	case coreapi.DatesDay:
		c.Day = &until
	case coreapi.DatesPeriod:
		c.From, c.To = &from, &until
	}
	if r.report.ByCurrency {
		c.Currency = &currency
	}
	return m.File(ctx, i, id, coreapi.ReportFileInput{Choices: c, Form: form})
}
