// Package reports keeps what each report is and who may see it, and writes
// down who opened it. The report program works the reports out. A report
// never says which offices it shows: the core opens the offices of the role
// for each run, and the database shows no others.
package reports

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

const (
	see action.Name = "reports.report.view"
	try action.Name = "reports.query.try"
	// digits: account numbers and the like are read whole.
	digits action.Name = "reports.digits.view"
)

func Actions() []action.Definition {
	return []action.Definition{
		{Name: see, Kind: action.View, Text: "Open reports", Needs: []action.Name{"organisation.office.view", "organisation.currency.view"}},
		{Name: "reports.definition.view", Kind: action.View, Text: "See how reports are made", Needs: []action.Name{see}},
		{Name: "reports.definition.save", Kind: action.Change, Text: "Add and change reports", Needs: []action.Name{see}},
		{Name: try, Kind: action.View, Text: "Try the query of a new report", Needs: []action.Name{"reports.definition.view"}},
		{Name: "reports.run.view", Kind: action.View, Text: "See who opened, printed and exported reports"},
		{Name: digits, Kind: action.View, Text: "See whole numbers in reports that hide their digits", Needs: []action.Name{see}},
		{Name: askLarge, Kind: action.Change, Text: "Take a file with more than 20,000 rows out of the system", Needs: []action.Name{see}},
		{Name: "reports.schedule.view", Kind: action.View, Text: "See which reports are sent by time"},
		// Who chooses the people sees the list of users.
		{Name: "reports.schedule.save", Kind: action.Change, Text: "Send reports by time", Needs: []action.Name{see, "access.user.view"}},
	}
}

// Module asks the report program.
type Module struct {
	Access *access.Module
	Other  *inside.Other
	Files  files.Module
	// Now is the clock. Tests set their own.
	Now func() time.Time
}

const columns = `v.report_id, v.version, v.name, v.description, v.area, v.kind, v.on_home, v.dates, v.by_currency, v.by_account, v.by_staff, v.totals, v.hidden, v.query, v.letter, v.roles, v.status`

type stored struct {
	coreapi.ReportDefinition
	roles []uuid.UUID
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]stored, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM reports.version v JOIN reports.report r ON r.id = v.report_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (d stored, err error) {
		return d, r.Scan(&d.Id, &d.Version, &d.Name, &d.Description, &d.Area, &d.Kind, &d.OnHome, &d.Dates, &d.ByCurrency, &d.ByAccount, &d.ByStaff, &d.Totals, &d.Hidden, &d.Query, &d.Letter, &d.roles, &d.Status)
	})
}

func current(ctx context.Context, q database.Querier, id uuid.UUID) (*stored, error) {
	list, err := read(ctx, q, `WHERE r.id = $1 AND v.version = r.version`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// List gives the reports that the one who asks may open.
func (m Module) List(ctx context.Context, i *program.Institution) (out coreapi.ReportList, err error) {
	mine, err := m.Access.RolesOf(ctx, i, see)
	if err != nil {
		return out, err
	}
	if out.BusinessDate, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	in, err := organisation.Institution(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	out.BaseCurrency = in.GroupCurrency
	list, err := read(ctx, i.Pool, `WHERE v.version = r.version AND v.status = 'active' ORDER BY lower(v.name)`)
	if err != nil {
		return out, err
	}
	out.Items = []coreapi.Report{}
	for _, d := range list {
		if d.mayBeSeenBy(mine) {
			out.Items = append(out.Items, coreapi.Report{Id: d.Id, Name: d.Name, Description: d.Description, Area: d.Area, Kind: d.Kind, OnHome: d.OnHome,
				Dates: d.Dates, ByCurrency: d.ByCurrency, ByAccount: d.ByAccount, ByStaff: d.ByStaff})
		}
	}
	return out, nil
}

func (d stored) mayBeSeenBy(roles []uuid.UUID) bool {
	return len(d.roles) == 0 || slices.ContainsFunc(roles, func(r uuid.UUID) bool { return r == uuid.Nil || slices.Contains(d.roles, r) })
}

func named(list []stored, names map[uuid.UUID]string) []coreapi.ReportDefinition {
	out := []coreapi.ReportDefinition{}
	for _, d := range list {
		d.Roles = []coreapi.Named{}
		for _, r := range d.roles {
			d.Roles = append(d.Roles, coreapi.Named{Id: r, Name: names[r]})
		}
		out = append(out, d.ReportDefinition)
	}
	return out
}

func (m Module) withNames(ctx context.Context, q database.Querier, list []stored) ([]coreapi.ReportDefinition, []coreapi.Named, error) {
	var ids []uuid.UUID
	for _, d := range list {
		ids = append(ids, d.roles...)
	}
	names, err := access.RecordNames(ctx, q, ids)
	if err != nil {
		return nil, nil, err
	}
	roles, err := m.Access.RolesWith(ctx, q, see)
	return named(list, names), roles, err
}

func (m Module) Definitions(ctx context.Context, q database.Querier) (out coreapi.ReportDefinitionList, err error) {
	list, err := read(ctx, q, `WHERE v.version = r.version ORDER BY v.status, lower(v.name)`)
	if err != nil {
		return out, err
	}
	out.Items, out.Roles, err = m.withNames(ctx, q, list)
	return out, err
}

func (m Module) Definition(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.ReportDefinitionFull, err error) {
	list, err := read(ctx, q, `WHERE r.id = $1 ORDER BY v.version DESC LIMIT 200`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	out.Versions, out.Roles, err = m.withNames(ctx, q, list)
	return out, err
}

var asks = regexp.MustCompile(`(?:^|[^:]):(day|from|to|currency|account|staff)\b`)

// fits refuses a report that asks for one thing and uses another.
func fits(in coreapi.ReportDefinitionInput) error {
	uses := map[string]bool{}
	for _, found := range asks.FindAllStringSubmatch(in.Query, -1) {
		uses[found[1]] = true
	}
	for name, asked := range map[string]bool{"day": in.Dates == coreapi.DatesDay, "from": in.Dates == coreapi.DatesPeriod, "to": in.Dates == coreapi.DatesPeriod,
		"currency": in.ByCurrency, "account": in.ByAccount, "staff": in.ByStaff} {
		if uses[name] && !asked {
			return httpapi.Wrong("query", "choice_missing", "the query uses :"+name+", but the report does not ask for it")
		}
		if !uses[name] && asked {
			return httpapi.Wrong("query", "choice_unused", "the report asks for :"+name+", but the query does not use it")
		}
	}
	if in.Hidden != nil && slices.ContainsFunc(*in.Hidden, func(name string) bool { return slices.Contains(in.Totals, name) }) {
		return httpapi.Wrong("hidden", "hidden_total", "a column with hidden digits has no total")
	}
	if (in.Kind == coreapi.KindLetter) != (in.Letter != nil) {
		return httpapi.Wrong("letter", "field_missing", "a letter needs its text")
	}
	return nil
}

// kept is a version as the second person and the audit trail read it.
type kept struct {
	Version     int      `json:"version"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Area        string   `json:"area"`
	Kind        string   `json:"kind"`
	OnHome      bool     `json:"on_home"`
	Choices     []string `json:"choices"`
	Totals      []string `json:"totals"`
	Hidden      []string `json:"hidden,omitempty"`
	Roles       []string `json:"roles"`
	Query       string   `json:"query"`
	Letter      *string  `json:"letter,omitempty"`
	Status      string   `json:"status"`
}

func (m Module) Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ReportDefinitionInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	in.Description, in.Query = strings.TrimSpace(in.Description), strings.TrimSpace(in.Query)
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	if in.Letter != nil {
		if *in.Letter = strings.TrimSpace(*in.Letter); *in.Letter == "" {
			in.Letter = nil
		}
	}
	if in.Query == "" {
		return 0, httpapi.Wrong("query", "field_missing", "this field is empty")
	}
	if err := fits(in); err != nil {
		return 0, err
	}
	for _, role := range in.Roles {
		if name, err := access.RoleName(ctx, tx, role); err != nil {
			return 0, err
		} else if name == "" {
			return 0, httpapi.Wrong("roles", "role_unknown", "this role does not exist or is switched off")
		}
	}
	return save(ctx, tx, c, id, in)
}

func save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ReportDefinitionInput) (int, error) {
	if in.Totals == nil {
		in.Totals = []string{}
	}
	if in.Roles == nil {
		in.Roles = []uuid.UUID{}
	}
	if in.Hidden == nil {
		in.Hidden = &[]string{}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "reports.definition", ID: id}, in.Version,
		map[string]error{"report_pkey": record.Changed, "report_name": httpapi.Wrong("name", "name_used", "another report has this name")},
		func() (*kept, error) {
			d, err := current(ctx, tx, id)
			if err != nil || d == nil {
				return nil, err
			}
			out := kept{d.Version, d.Name, d.Description, string(d.Area), string(d.Kind), d.OnHome, []string{}, d.Totals, d.Hidden, []string{}, d.Query, d.Letter, string(d.Status)}
			for text, asked := range map[string]bool{"day": d.Dates == coreapi.DatesDay, "period": d.Dates == coreapi.DatesPeriod, "currency": d.ByCurrency, "account": d.ByAccount, "member of staff": d.ByStaff} {
				if asked {
					out.Choices = append(out.Choices, text)
				}
			}
			slices.Sort(out.Choices)
			names, err := access.RecordNames(ctx, tx, d.roles)
			for _, name := range names {
				out.Roles = append(out.Roles, name)
			}
			slices.Sort(out.Roles)
			return &out, err
		},
		func() error {
			if err := record.Write(ctx, tx, in.Version, `INSERT INTO reports.report (id, name, version) VALUES ($1, $2, $3::integer + 1)`,
				`UPDATE reports.report SET name = $2, version = version + 1 WHERE id = $1 AND version = $3`, id, in.Name); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO reports.version (report_id, version, name, description, area, kind, on_home, dates, by_currency, by_account, by_staff, totals, query, letter, roles, status, change_id, hidden)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
				id, in.Version+1, in.Name, in.Description, in.Area, in.Kind, in.OnHome, in.Dates, in.ByCurrency, in.ByAccount, in.ByStaff, in.Totals, in.Query, in.Letter, in.Roles, in.Status, c.ID, *in.Hidden)
			return err
		})
}

// Start lists the reports of a new institution. Every role that may open
// reports sees them, each for its own offices.
type Start []struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Area        coreapi.ReportArea  `json:"area"`
	Kind        coreapi.ReportKind  `json:"kind"`
	OnHome      bool                `json:"on_home"`
	Dates       coreapi.ReportDates `json:"dates"`
	ByCurrency  bool                `json:"by_currency"`
	ByAccount   bool                `json:"by_account"`
	ByStaff     bool                `json:"by_staff"`
	Totals      []string            `json:"totals"`
	Hidden      []string            `json:"hidden"` // columns whose digits are hidden
	Letter      []string            `json:"letter"`
	Query       []string            `json:"query"` // its lines
}

func Install(ctx context.Context, tx pgx.Tx, date day.Date, s Start) error {
	if len(s) == 0 {
		return nil
	}
	c, err := change.OnServer(ctx, tx, "reports.definition.install", date, change.Installation)
	if err != nil {
		return err
	}
	for _, r := range s {
		in := coreapi.ReportDefinitionInput{Name: r.Name, Description: r.Description, Area: r.Area, Kind: r.Kind, OnHome: r.OnHome, Dates: r.Dates,
			ByCurrency: r.ByCurrency, ByAccount: r.ByAccount, ByStaff: r.ByStaff, Totals: r.Totals, Query: strings.Join(r.Query, "\n"), Status: coreapi.ReportActive}
		if r.Letter != nil {
			letter := strings.Join(r.Letter, "\n")
			in.Letter = &letter
		}
		if r.Hidden != nil {
			in.Hidden = &r.Hidden
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := fits(in); err != nil {
			return errors.Join(errors.New("start file: "+r.Name), err)
		}
		if _, err := save(ctx, tx, c, id, in); err != nil {
			return errors.Join(errors.New("start file: "+r.Name), err)
		}
	}
	return nil
}

// Names gives the names of the reports among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM reports.report WHERE id = ANY($1)`, ids)
}

func problem(status int, code, message string) error {
	return httpapi.Problem{Status: status, Code: code, Message: message}
}

var errAway = problem(http.StatusServiceUnavailable, "reports_away", "the report program does not answer; everything else works on, so try the report again in a moment")
