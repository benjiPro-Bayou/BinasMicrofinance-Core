// Package authority holds what the authority wants to know of the institution:
// ratios that may not pass a limit, and reports with a last day. The figures come
// from the ledger and from ready reports. Nothing leaves from here by itself: a
// person takes the file out, sends it, and writes down the receipt.
package authority

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

// The names of the records in the audit trail.
const (
	RatioRecord  = "authority.ratio"
	FormRecord   = "authority.form"
	ReportRecord = "authority.report"
)

const (
	savesRatios action.Name = "authority.ratio.save"
	makes       action.Name = "authority.report.make"
)

const (
	soon      = "authority.soon"
	late      = "authority.late"
	ratioNear = "authority.ratio_near"
	ratioPast = "authority.ratio_past"
)

func Actions() []action.Definition {
	accounts := []action.Name{"ledger.account.view"}
	report := []action.Name{"authority.report.view"}
	return []action.Definition{
		{Name: "authority.ratio.view", Kind: action.View, Text: "See the ratios that the authority limits"},
		{Name: savesRatios, Kind: action.Change, Text: "Change ratios and their limits", Needs: append([]action.Name{"authority.ratio.view"}, accounts...)},
		{Name: "authority.form.view", Kind: action.View, Text: "See which reports the authority wants"},
		{Name: "authority.form.save", Kind: action.Change, Text: "Change which reports the authority wants, and how they are made", Needs: append([]action.Name{"authority.form.view", "authority.ratio.view", "reports.report.view"}, accounts...)},
		{Name: "authority.report.view", Kind: action.View, Text: "See reports for the authority, with their last days and receipts"},
		{Name: "authority.report.file", Kind: action.View, Text: "Take out the file of a report for the authority", Needs: report},
		// The approval of the finished file has its own second person.
		{Name: makes, Kind: action.Change, Check: action.Apart, Text: "Make the file of a report for the authority, before anybody approves it", Needs: append([]action.Name{"authority.report.file"}, report...)},
		{Name: "authority.report.approve", Kind: action.Change, Text: "Approve a report for the authority", Needs: append([]action.Name{"authority.report.file"}, report...)},
		{Name: "authority.report.receipt", Kind: action.Change, Text: "Write down that the authority has a report", Needs: report},
	}
}

func Messages() []messages.Kind {
	report := messages.Field{Name: "report", Text: "Name of the report", Sample: "Balance sheet of the month"}
	last := messages.Field{Name: "last_day", Text: "The last day", Sample: "15 Jan 2027"}
	ratio := messages.Field{Name: "ratio", Text: "Name of the ratio", Sample: "Cash to savings"}
	percent := messages.Field{Name: "percent", Text: "The ratio", Sample: "21.40"}
	limit := messages.Field{Name: "limit", Text: "The limit", Sample: "20.00"}
	kind := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Compliance", Class: inside.SecurityClass, Fields: fields, First: []string{inside.Email}, Title: title, Body: body}
	}
	return []messages.Kind{
		kind(soon, "A report for the authority is due soon", "A report is due soon", "The authority must have the report [report] by [last_day]. Look under Compliance in the office portal.", report, last),
		kind(late, "A report for the authority is late", "A report is late", "The authority should have had the report [report] by [last_day]. Look under Compliance in the office portal.", report, last),
		kind(ratioNear, "A ratio is close to its limit", "A ratio is close to its limit", "[ratio] is at [percent]%. The limit is [limit]%.", ratio, percent, limit),
		kind(ratioPast, "A ratio is past its limit", "A ratio is past its limit", "[ratio] is at [percent]%, past its limit of [limit]%.", ratio, percent, limit),
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

type Module struct {
	Reports *reports.Module
	// Staff sends a message to users.
	Staff func(ctx context.Context, tx pgx.Tx, k *personal.Keys, users []uuid.UUID, kind string, values map[string]string) error
	// Made tells who asked for changes and who approved them.
	Made func(ctx context.Context, q database.Querier, changes []uuid.UUID) (map[uuid.UUID]coreapi.LimitMade, error)
	// Clock is the day on the calendar, which goes on when a day end waits.
	Clock func(ctx context.Context, q database.Querier) (day.Date, string, error)
}

// whole refuses who sees only some offices: all figures here are of the
// whole institution.
func whole(ctx context.Context) error {
	if reach.List(ctx) != nil {
		return reach.ErrOutside
	}
	return nil
}

// tell sends a message to all who can do something at the head office.
func (m Module) tell(ctx context.Context, tx pgx.Tx, k *personal.Keys, who action.Name, kind string, values map[string]string) error {
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	users, err := access.WhoMakes(ctx, tx, who, top)
	if err != nil || len(users) == 0 {
		return err
	}
	return m.Staff(ctx, tx, k, users, kind, values)
}

// yearOf gives the first day of the business year in which a day lies.
func yearOf(ctx context.Context, q database.Querier, d day.Date) (day.Date, error) {
	top, err := organisation.TopOffice(ctx, q)
	if err != nil {
		return d, err
	}
	codes, err := organisation.CountryCodes(ctx, q, []uuid.UUID{top})
	if err != nil {
		return d, err
	}
	country, err := organisation.CountryOf(ctx, q, codes[top])
	if err != nil {
		return d, err
	}
	starts, err := day.Parse(fmt.Sprintf("%04d-%s", d.Year(), country.Rules.YearStart))
	if err == nil && d.Before(starts) {
		starts = starts.AddMonths(-12)
	}
	return starts, err
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// checkParts looks at the parts of one sum.
func checkParts(ctx context.Context, q database.Querier, field string, parts []coreapi.AuthorityPart, ofLoans bool) error {
	list, err := ledger.Accounts(ctx, q)
	if err != nil {
		return err
	}
	known := map[uuid.UUID]bool{}
	for _, a := range list {
		known[a.Id] = true
	}
	for n, p := range parts {
		at := fmt.Sprintf("%s.%d", field, n)
		if (p.AccountId != nil) != (p.Source == coreapi.FromAccount) || p.AccountId != nil && !known[*p.AccountId] {
			return httpapi.Wrong(at+".account_id", "account_unknown", "choose an account of the ledger")
		}
		if (p.Days != nil) != (p.Source == coreapi.FromLateLoans) {
			return httpapi.Wrong(at+".days", "field_missing", "say after how many days a loan counts as late")
		}
		if (p.RatioId != nil) != (p.Source == coreapi.FromRatio) {
			return httpapi.Wrong(at+".ratio_id", "field_missing", "choose a ratio")
		}
		if p.RatioId != nil {
			var there bool
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM authority.ratio WHERE id = $1)`, *p.RatioId).Scan(&there); err != nil {
				return err
			}
			if !there || len(parts) > 1 || ofLoans {
				return httpapi.Wrong(at+".source", "source_wrong", "a ratio stands alone in a line of a report")
			}
		}
		if !ofLoans && (p.Source == coreapi.FromLoans || p.Source == coreapi.FromLateLoans || p.Source == coreapi.FromLargestClient) {
			return httpapi.Wrong(at+".source", "source_wrong", "the past of loans is not kept; take an account or a ratio")
		}
	}
	return nil
}
