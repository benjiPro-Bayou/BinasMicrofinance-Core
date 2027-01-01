package payments

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// ReportLine is one payment as the partner has it. In and Out are as we see
// it: out is money that the partner got for others.
type ReportLine struct {
	Partner   string // its code
	Reference string // ours or that of the partner
	Date      day.Date
	In, Out   decimal.Decimal
	About     *string
}

// AddReportLine keeps one line of a report, and lays it beside ours.
func AddReportLine(ctx context.Context, tx pgx.Tx, c change.Record, l ReportLine) (id uuid.UUID, err error) {
	w, err := partners.Coded(ctx, tx, l.Partner)
	if err != nil {
		return id, httpapi.Wrong("partner", "partner_unknown", "no partner has this short code")
	}
	side, amount := "out", l.Out
	switch {
	case l.In.IsNegative() || l.Out.IsNegative() || l.In.IsZero() == l.Out.IsZero():
		return id, httpapi.Wrong("in", "amount_wrong", "write one amount above zero, as money in or as money out")
	case c.BusinessDate.Before(l.Date):
		return id, httpapi.Wrong("date", "date_later", "the day is not after the business date")
	case len([]rune(l.Reference)) > 100:
		return id, httpapi.Wrong("reference", "text_long", "the reference has at most 100 signs")
	case l.About != nil && len([]rune(*l.About)) > 300:
		return id, httpapi.Wrong("about", "text_long", "the text has at most 300 signs")
	case l.In.IsPositive():
		side, amount = "in", l.In
	}
	currency, err := organisation.Currency(ctx, tx, w.Settings.Money.Currency)
	if err != nil {
		return id, err
	}
	if _, err := money.FromDecimal(amount, currency); err != nil {
		return id, httpapi.Wrong("in", "amount_wrong", "this currency has fewer decimals")
	}
	var ours *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT (SELECT id FROM payments.ours WHERE partner_id = $1 AND side = $2 AND (reference = $3 OR other = $3) AND amount = $4::numeric ORDER BY id LIMIT 1)`, w.Partner.Id, side, l.Reference, amount.String()).Scan(&ours); err != nil {
		return id, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO payments.report_line (partner_id, side, reference, day, amount, about, compared, change_id) VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8) RETURNING id`,
		w.Partner.Id, side, l.Reference, l.Date, amount.String(), l.About, ours != nil, c.ID).Scan(&id)
	if database.Constraint(err) == "report_line_once" {
		return id, httpapi.Problem{Status: http.StatusConflict, Code: "report_twice", Field: "reference", Message: "this line was loaded already"}
	}
	if err != nil {
		return id, err
	}
	if ours != nil {
		if err := compared(ctx, tx, *ours); err != nil {
			return id, err
		}
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return id, err
	}
	return id, audit.Changed(ctx, tx, c, audit.Line{Record: ReportRecord, ID: id, Office: top, New: map[string]any{"name": l.Reference, "partner": w.Partner.Name, "day": l.Date, "side": side, "amount": currency.Code() + " " + amount.StringFixed(int32(currency.Decimals()))}})
}

// compared: nobody has to look at it any more.
func compared(ctx context.Context, tx pgx.Tx, ours uuid.UUID) error {
	for _, table := range []string{"payment", "arrival", "given_back"} {
		done, err := tx.Exec(ctx, `UPDATE payments.`+table+` SET compared = true WHERE id = $1 AND NOT compared`, ours)
		if err != nil || done.RowsAffected() > 0 {
			return err
		}
	}
	return gone // somebody else at the same moment
}

var gone = problem("difference_gone", "this difference is not there any more")

// ReportFound counts lines of a file and adds them up.
func ReportFound(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, in, out decimal.Decimal, err error) {
	err = q.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount) FILTER (WHERE side = 'in'), 0)::numeric, coalesce(sum(amount) FILTER (WHERE side = 'out'), 0)::numeric FROM payments.report_line WHERE id = ANY($1)`, ids).Scan(&n, &in, &out)
	return n, in, out, err
}

// What is missing in the reports up to their last day, what they have and we do
// not, and amounts that are not the same. A payment that ended after its report
// came finds its line here too. Days before the first report are not asked.
const differences = `
	WITH days AS (SELECT min(day) AS first, max(day) AS last FROM payments.report_line WHERE partner_id = $1),
	theirs AS (SELECT l.id, l.side, l.reference, l.day, l.amount, l.about, o.id AS ours, o.kind, o.reference AS our_reference, o.amount AS our_amount, o.about AS payment
		FROM payments.report_line l LEFT JOIN LATERAL (SELECT * FROM payments.ours x WHERE x.partner_id = l.partner_id AND x.side = l.side AND (x.reference = l.reference OR x.other = l.reference) ORDER BY x.amount = l.amount DESC, x.id LIMIT 1) o ON true
		WHERE l.partner_id = $1 AND NOT l.compared),
	found AS (
		SELECT CASE WHEN ours IS NULL THEN 'extra' ELSE 'different' END AS what, id AS line, ours, kind, payment, side, reference, our_reference, day, amount AS theirs, our_amount AS our_sum, about FROM theirs WHERE our_amount IS DISTINCT FROM amount
		UNION ALL
		SELECT 'missing', NULL, o.id, o.kind, o.about, o.side, coalesce(o.other, o.reference), o.reference, o.day, NULL, o.amount, NULL FROM payments.ours o, days
		WHERE o.partner_id = $1 AND o.day BETWEEN days.first AND days.last AND o.id NOT IN (SELECT ours FROM theirs WHERE ours IS NOT NULL))`

func countDifferences(ctx context.Context, q database.Querier, partner uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, differences+` SELECT count(*) FROM found`, partner).Scan(&n)
}

// mostDifferences are shown at once. With more, the wrong file was loaded.
const mostDifferences = 200

// Differences lays the reports of a partner beside our payments.
func Differences(ctx context.Context, q database.Querier, partner uuid.UUID) (out coreapi.PartnerDifferences, err error) {
	w, err := partners.Newest(ctx, q, partner)
	if err != nil {
		return out, err
	}
	out.Currency = w.Settings.Money.Currency
	currency, err := organisation.Currency(ctx, q, out.Currency)
	if err != nil {
		return out, err
	}
	text := func(d *decimal.Decimal) *string {
		if d == nil {
			return nil
		}
		return ptr(d.StringFixed(int32(currency.Decimals())))
	}
	if err := q.QueryRow(ctx, `SELECT min(day), max(day), count(*) FROM payments.report_line WHERE partner_id = $1`, partner).Scan(&out.First, &out.Last, &out.Lines); err != nil {
		return out, err
	}
	if out.Count, err = countDifferences(ctx, q, partner); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, differences+` SELECT what, line, ours, kind, payment, side, reference, our_reference, day, theirs::numeric, our_sum::numeric, about,
			CASE WHEN what = 'extra' THEN (SELECT state FROM payments.payment p WHERE p.partner_id = $1 AND (p.reference = found.reference OR p.partner_reference = found.reference) ORDER BY p.id DESC LIMIT 1) END
		FROM found ORDER BY day, reference, what LIMIT $2`, partner, mostDifferences)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (d coreapi.PartnerDifference, err error) {
		var line, ours *uuid.UUID
		var theirs, sum *decimal.Decimal
		err = r.Scan(&d.What, &line, &ours, &d.Kind, &d.Payment, &d.Side, &d.Reference, &d.OurReference, &d.Day, &theirs, &sum, &d.About, &d.State)
		if d.Theirs, d.Ours = text(theirs), text(sum); line != nil {
			d.Id = *line
		} else {
			d.Id = value(ours)
		}
		return d, err
	})
	if err != nil {
		return out, err
	}
	rows, err = q.Query(ctx, `SELECT s.id, s.kind, s.note, s.user_id, coalesce(l.reference, p.reference, a.reference, g.reference, '') FROM payments.solved s LEFT JOIN payments.report_line l ON l.id = s.line_id
		LEFT JOIN payments.payment p ON p.id = s.ours_id LEFT JOIN payments.arrival a ON a.id = s.ours_id LEFT JOIN payments.given_back g ON g.id = s.ours_id
		WHERE s.partner_id = $1 ORDER BY s.id DESC LIMIT 20`, partner)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	out.Solved, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.PartnerDifferenceSolved, err error) {
		var user uuid.UUID
		err = r.Scan(&s.Id, &s.What, &s.Note, &user, &s.Reference)
		s.At, users = made(s.Id), append(users, user)
		return s, err
	})
	if err != nil {
		return out, err
	}
	names, err := access.Names(ctx, q, users)
	for n := range out.Solved {
		out.Solved[n].By = names[users[n]]
	}
	return out, err
}

// Solve writes down what somebody found out about a difference. It moves no
// money.
func Solve(ctx context.Context, tx pgx.Tx, c change.Record, partner uuid.UUID, in coreapi.PartnerDifferenceInput) error {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, differences+` SELECT line, ours, reference FROM found WHERE what = $2 AND coalesce(line, ours) = $3`, partner, in.What, in.Id)
	if err != nil {
		return err
	}
	type pair struct {
		Line, Ours *uuid.UUID
		Reference  string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pair])
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return gone
	}
	x := list[0]
	if x.Line != nil {
		done, err := tx.Exec(ctx, `UPDATE payments.report_line SET compared = true WHERE id = $1 AND NOT compared`, *x.Line)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 { // somebody else at the same moment
			return gone
		}
	}
	if x.Ours != nil {
		if err := compared(ctx, tx, *x.Ours); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO payments.solved (partner_id, kind, ours_id, line_id, note, user_id, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`, partner, in.What, x.Ours, x.Line, in.Note, c.Actor.ID, c.ID); err != nil {
		return err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	c.AskedOf(top)
	return audit.Changed(ctx, tx, c, audit.Line{Record: DifferenceRecord, ID: in.Id, Office: top, New: map[string]any{"name": x.Reference, "difference": in.What, "what it was": in.Note}})
}
