package reports

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// run is one report on its way to the report program.
type run struct {
	action  action.Name
	what    coreapi.ReportWhat
	report  stored
	choices coreapi.ReportChoices
	where   reach.Reach
	rows    int
	file    string // "excel" or "csv"
	large   bool
	// later: the system makes it in the background, for the person. byTime:
	// nobody asked for it now.
	later, byTime bool
	// Filled while it runs: its key in the list of runs, and whether it shows
	// digits that are hidden for others.
	id     uuid.UUID
	digits bool
}

// Open works out a report for the screen or for paper.
func (m Module) Open(ctx context.Context, i *program.Institution, id uuid.UUID, in coreapi.ReportRunInput) (coreapi.ReportResult, error) {
	r := run{action: see, what: coreapi.ReportSeen, choices: in.Choices, rows: inside.RowsOnScreen}
	if in.Print != nil && *in.Print {
		r.what, r.rows = coreapi.ReportPrinted, inside.RowsInFile
	}
	if err := m.find(ctx, i, id, &r); err != nil {
		return coreapi.ReportResult{}, err
	}
	if r.what == coreapi.ReportPrinted && !r.where.Exports {
		return coreapi.ReportResult{}, errExports
	}
	_, out, err := m.do(ctx, i, &r)
	return out, err
}

var errExports = problem(403, "no_exports", "your role may see this report, but not print it or take it out of the system")

// find reads the report and the offices for which the roles that see it are
// held.
func (m Module) find(ctx context.Context, i *program.Institution, id uuid.UUID, r *run) error {
	found, err := current(ctx, i.Pool, id)
	if err != nil {
		return err
	}
	if found == nil || found.Status != coreapi.ReportActive {
		return record.NotFound
	}
	mine, err := m.Access.RolesOf(ctx, i, see)
	if err != nil {
		return err
	}
	// Who may not see it does not learn that it exists.
	if !found.mayBeSeenBy(mine) {
		return record.NotFound
	}
	r.report = *found
	r.where, err = m.Access.ReachWith(ctx, i, see, found.roles)
	return err
}

var forFileName = regexp.MustCompile(`[^\p{L}\p{M}\p{N}]+`)

func (m Module) File(ctx context.Context, i *program.Institution, id uuid.UUID, in coreapi.ReportFileInput) (coreapi.ReportFile, error) {
	r := run{action: see, what: coreapi.ReportWhat(in.Form), choices: in.Choices, rows: inside.RowsInFile, file: string(in.Form)}
	if err := m.find(ctx, i, id, &r); err != nil {
		return coreapi.ReportFile{}, err
	}
	if !r.where.Exports {
		return coreapi.ReportFile{}, errExports
	}
	table, result, err := m.do(ctx, i, &r)
	if err != nil {
		return coreapi.ReportFile{}, err
	}
	me, err := access.Asks(ctx)
	if err == nil {
		err = m.Access.Exported(ctx, i, me.Actor(), table.Count)
	}
	if err != nil {
		return coreapi.ReportFile{}, err
	}
	out := coreapi.ReportFile{Number: result.Number, Rows: table.Count, Content: table.File}
	out.Name, out.Type = fileName(r.report.Name, result.Number, r.file)
	return out, nil
}

func fileName(report string, number int, form string) (name, kind string) {
	name = strings.Trim(forFileName.ReplaceAllString(report, "-"), "-") + "-RP-" + strconv.Itoa(number)
	switch form {
	case "excel":
		return name + ".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "csv":
		return name + ".csv", "text/csv"
	}
	return name, "application/json"
}

// Try runs a query that is not saved, for the offices of its author.
func (m Module) Try(ctx context.Context, i *program.Institution, in coreapi.ReportTryInput) (coreapi.ReportResult, error) {
	where, err := m.Access.ReachWith(ctx, i, try, nil)
	if err != nil {
		return coreapi.ReportResult{}, err
	}
	r := run{action: try, what: coreapi.ReportTried, choices: in.Choices, where: where, rows: inside.RowsOnTrial}
	r.report.Name = cmp.Or(strings.TrimSpace(in.Name), "New report")
	r.report.Query, r.report.Kind, r.report.Totals = in.Query, in.Kind, in.Totals
	r.report.Letter = in.Letter
	_, out, err := m.do(ctx, i, &r)
	return out, err
}

func text[T interface{ String() string }](v *T) *string {
	if v == nil {
		return nil
	}
	t := (*v).String()
	return &t
}

// check looks at the choices. A new query says itself what it needs.
func (r run) check() error {
	c, d := r.choices, r.report
	if c.From != nil && c.To != nil && c.To.Before(*c.From) {
		return httpapi.Wrong("choices.to", "date_order", "the last day is before the first")
	}
	if r.what == coreapi.ReportTried {
		return nil
	}
	for field, missing := range map[string]bool{"day": d.Dates == coreapi.DatesDay && c.Day == nil, "from": d.Dates == coreapi.DatesPeriod && c.From == nil,
		"to": d.Dates == coreapi.DatesPeriod && c.To == nil, "currency": d.ByCurrency && c.Currency == nil, "account_id": d.ByAccount && c.AccountId == nil,
		"staff_id": d.ByStaff && c.StaffId == nil} {
		if missing {
			return httpapi.Wrong("choices."+field, "field_missing", "choose this first")
		}
	}
	return nil
}

// offices gives nothing for the whole institution, else a list, which may be
// empty.
func (r run) offices(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	var offices []uuid.UUID
	if !r.where.Everywhere {
		offices = append([]uuid.UUID{}, r.where.Offices...)
	}
	if top := r.choices.OfficeId; top != nil {
		if !r.where.Covers(*top) {
			return nil, reach.ErrOutside
		}
		below, err := organisation.OfficesBelow(ctx, q, *top)
		if err != nil {
			return nil, err
		}
		offices = []uuid.UUID{}
		for _, id := range below {
			if r.where.Covers(id) {
				offices = append(offices, id)
			}
		}
	}
	return offices, nil
}

func (m Module) do(ctx context.Context, i *program.Institution, r *run) (table inside.ReportTable, out coreapi.ReportResult, err error) {
	if err := r.check(); err != nil {
		return table, out, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return table, out, err
	}
	date, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return table, out, err
	}
	offices, err := r.offices(ctx, i.Pool)
	if err != nil {
		return table, out, err
	}
	facts, err := r.facts(ctx, i.Pool)
	if err != nil {
		return table, out, err
	}
	openDay := r.choices.Day != nil && !r.choices.Day.Before(date) || r.choices.To != nil && !r.choices.To.Before(date) || r.choices.Day == nil && r.choices.To == nil

	if len(r.report.Hidden) > 0 {
		roles, err := m.Access.RolesOf(ctx, i, digits)
		if err != nil {
			return table, out, err
		}
		r.digits = len(roles) > 0
	}
	name, actor := me.FirstName+" "+me.LastName, me.Actor()
	if r.byTime {
		name, actor = "the system, for "+name, change.Actor{Kind: change.System}
	}

	var key uuid.UUID
	var report *uuid.UUID
	var version *int
	if r.report.Version > 0 {
		report, version = &r.report.Id, &r.report.Version
	}
	if err := i.Pool.QueryRow(ctx, `
		INSERT INTO reports.run (report_id, version, name, user_id, user_office_id, what, office_id, offices, choices)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id, number, key, started_at`,
		report, version, r.report.Name, me.ID, me.Office, r.what, r.choices.OfficeId, offices, facts).Scan(&r.id, &out.Number, &key, &out.MadeAt); err != nil {
		return table, out, err
	}
	kept := map[string]any{"number": out.Number, "report": r.report.Name, "what": r.what}
	for _, f := range facts {
		kept[f.Name] = f.Value
	}
	if r.what == coreapi.ReportTried {
		kept["query"] = r.report.Query
	}
	if r.later {
		kept["for"] = me.ID
	}
	line := audit.Line{Record: "reports.run", ID: r.id, New: kept}
	if r.choices.OfficeId != nil {
		line.Office = *r.choices.OfficeId
	}
	if err := audit.Noted(ctx, i.Pool, audit.Look, r.action, actor, line); err != nil {
		return table, out, err
	}

	order := inside.ReportOrder{Key: key, Query: r.report.Query, Rows: r.rows, Totals: r.report.Totals, File: r.file, Large: r.large,
		Choices: inside.ReportChoices{Day: text(r.choices.Day), From: text(r.choices.From), To: text(r.choices.To), Currency: r.choices.Currency, Account: r.choices.AccountId, Staff: r.choices.StaffId}}
	if !r.digits {
		order.Hidden = r.report.Hidden
	}
	if order.File != "" {
		_, _, zoneName, err := organisation.Languages(ctx, i.Pool)
		if err != nil {
			return table, out, err
		}
		zone, err := time.LoadLocation(zoneName)
		if err != nil {
			return table, out, err
		}
		order.Heading = []inside.ReportFact{{Name: "Report", Value: r.report.Name}}
		for _, f := range facts {
			order.Heading = append(order.Heading, inside.ReportFact(f))
		}
		order.Heading = append(order.Heading, inside.ReportFact{Name: "Number", Value: "RP-" + strconv.Itoa(out.Number)},
			inside.ReportFact{Name: "Made by", Value: name}, inside.ReportFact{Name: "Made at", Value: out.MadeAt.In(zone).Format("2006-01-02 15:04")})
		if openDay {
			order.Heading = append(order.Heading, inside.ReportFact{Name: "Open", Value: "The last day is still open, so the figures can change"})
		}
	}
	asked, cancel := context.WithTimeout(ctx, inside.ReportLimit+15*time.Second)
	defer cancel()
	table, err = inside.Ask[inside.ReportTable](asked, m.Other, i, "POST", "/reports", order)
	why := ""
	var no inside.Refusal
	switch {
	case errors.As(err, &no):
		why, err = no.Message, httpapi.Problem{Status: no.Status, Code: no.Code, Message: no.Message}
	case errors.Is(err, inside.ErrAway):
		why, err = "no answer", errors.Join(errAway, err)
	case err != nil:
		why = "error"
	}
	// Written also when the person closed the page meanwhile.
	last, cancelLast := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelLast()
	if _, err2 := i.Pool.Exec(last, `UPDATE reports.run SET ended_at = clock_timestamp(), rows = $2, problem = nullif($3, '') WHERE id = $1`, r.id, table.Count, why); err2 != nil {
		return table, out, errors.Join(err, err2)
	}
	if err != nil {
		return table, out, err
	}
	out.Name, out.Kind, out.MadeBy, out.Facts, out.OpenDay, out.MayExport = r.report.Name, r.report.Kind, name, facts, openDay, r.where.Exports
	out.Rows, out.Count, out.More = table.Rows, table.Count, table.More
	if table.Totals != nil {
		out.Totals = &table.Totals
	}
	out.Columns = []coreapi.ReportColumn{}
	for _, c := range table.Columns {
		out.Columns = append(out.Columns, coreapi.ReportColumn{Name: c.Name, Type: coreapi.ReportColumnType(c.Type)})
	}
	if out.Kind == coreapi.KindLetter && r.report.Letter != nil {
		out.Letter = r.report.Letter
		for _, found := range places.FindAllStringSubmatch(*out.Letter, -1) {
			if !slices.ContainsFunc(out.Columns, func(c coreapi.ReportColumn) bool { return c.Name == found[1] }) {
				return table, out, httpapi.Wrong("letter", "letter_field", "the query has no column "+found[1])
			}
		}
	}
	return table, out, nil
}

var places = regexp.MustCompile(`\{([^{}\n]+)\}`)

// facts are the choices in words, for the head of the report and the list.
func (r run) facts(ctx context.Context, q database.Querier) ([]coreapi.ReportFact, error) {
	c := r.choices
	where := "All offices of the role"
	if r.where.Everywhere {
		where = "All offices"
	}
	if c.OfficeId != nil {
		names, err := organisation.OfficeNames(ctx, q, []uuid.UUID{*c.OfficeId})
		if err != nil {
			return nil, err
		}
		where = names[*c.OfficeId]
	}
	out := []coreapi.ReportFact{{Name: "Office", Value: where}}
	for _, f := range []struct {
		name  string
		value *string
	}{{"Day", text(c.Day)}, {"From", text(c.From)}, {"To", text(c.To)}, {"Currency", c.Currency}} {
		if f.value != nil {
			out = append(out, coreapi.ReportFact{Name: f.name, Value: *f.value})
		}
	}
	if c.AccountId != nil {
		names, err := ledger.Names(ctx, q, []uuid.UUID{*c.AccountId})
		if err != nil {
			return nil, err
		}
		name, known := names[*c.AccountId]
		if !known {
			return nil, httpapi.Wrong("choices.account_id", "account_unknown", "this ledger account does not exist")
		}
		out = append(out, coreapi.ReportFact{Name: "Account", Value: name})
	}
	if c.StaffId != nil {
		name, office, err := organisation.EmployeePlace(ctx, q, *c.StaffId)
		if err != nil {
			return nil, err
		}
		if name == "" || !r.where.Covers(office) {
			return nil, httpapi.Wrong("choices.staff_id", "employee_unknown", "this member of staff does not exist in your offices")
		}
		out = append(out, coreapi.ReportFact{Name: "Member of staff", Value: name})
	}
	return out, nil
}

// Sources lists what a query can read.
func (m Module) Sources(ctx context.Context, i *program.Institution) (out coreapi.ReportSourceList, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	list, err := inside.Ask[[]coreapi.ReportSource](ctx, m.Other, i, "GET", "/sources", nil)
	if errors.Is(err, inside.ErrAway) {
		err = errors.Join(errAway, err)
	}
	if list == nil {
		list = []coreapi.ReportSource{}
	}
	return coreapi.ReportSourceList{Items: list}, err
}

// Runs shows what users of the own offices did.
func Runs(ctx context.Context, q database.Querier, p coreapi.ListReportRunsParams) (out coreapi.ReportRunList, err error) {
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT id, number, name, user_id, what, choices, started_at, rows, problem FROM reports.run
		WHERE ($1::uuid IS NULL OR id < $1) AND ($2::text IS NULL OR what = $2) AND ($3::uuid[] IS NULL OR user_office_id = ANY($3))
			AND NOT EXISTS (SELECT FROM unnest($4::text[]) w WHERE position(w IN lower(name)) = 0)
		ORDER BY id DESC LIMIT $5`, before, p.What, reach.List(ctx), listing.Words(p.Search), limit+1)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r coreapi.ReportRun, err error) {
		var user uuid.UUID
		var choices []byte
		if err := row.Scan(&r.Id, &r.Number, &r.Report, &user, &r.What, &choices, &r.StartedAt, &r.Rows, &r.Problem); err != nil {
			return r, err
		}
		users = append(users, user)
		return r, json.Unmarshal(choices, &r.Choices)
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
