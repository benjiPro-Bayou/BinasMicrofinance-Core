package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"

	"github.com/jackc/pgx/v5"
)

// Exposure is what the institution can lose with one loan, for provisions.
type Exposure struct {
	Loan, Office, Product uuid.UUID
	Number                string
	Currency              money.Currency
	Principal             decimal.Decimal
	// Owed begins with what the books carry of the loan, with interest and
	// fees. Then comes the principal that is left after one year, two years
	// and so on, as the plan says.
	Owed []decimal.Decimal
	// Security is the part of the securities of the application that belongs
	// to this loan.
	Security decimal.Decimal
	// LateDays are those that decide the risk group.
	LateDays  int
	ChangedOn *day.Date // the last new terms
	Lost      bool      // charged off: nobody expects the rest
	Rate      decimal.Decimal
}

// Exposed gives the running loans of an office, in the order of their keys.
func Exposed(ctx context.Context, q database.Querier, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id FROM loans.account WHERE office_id = $1 AND status = 'active' AND id > $2 ORDER BY id LIMIT $3`, office, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Exposures tells how running loans stand after the end of a day.
func Exposures(ctx context.Context, q database.Querier, ids []uuid.UUID, on day.Date) ([]Exposure, error) {
	list, err := readLoans(ctx, q, `WHERE a.id = ANY($1) AND a.status = 'active' ORDER BY a.id`, ids)
	if err != nil {
		return nil, err
	}
	if err := whole(ctx, q, list); err != nil {
		return nil, err
	}
	secured, err := securities(ctx, q, list)
	if err != nil {
		return nil, err
	}
	out := make([]Exposure, 0, len(list))
	for _, l := range list {
		carried := decimal.Zero
		for _, id := range []uuid.UUID{l.control, l.books.Interest, l.books.Fees, l.books.Penalties} {
			carried = carried.Sub(l.booked[id])
		}
		x := Exposure{Loan: l.id, Office: l.office, Product: l.product, Number: l.number, Currency: l.currency, Principal: l.principal, Security: secured[l.id],
			LateDays: l.groupDays, Lost: l.chargedOff != nil, Rate: l.plan().Rate, Owed: []decimal.Decimal{decimal.Max(carried, decimal.Zero)}}
		for n := range l.events {
			if e := l.events[n]; e.Kind == calculation.Change && !e.undone && (x.ChangedOn == nil || x.ChangedOn.Before(e.Date)) {
				x.ChangedOn = &l.events[n].Date
			}
		}
		// Most loans end within a year, and then the plan is not needed.
		if l.lastOn != nil && on.AddMonths(12).Before(*l.lastOn) {
			s, err := l.state(on.Add(1))
			if err != nil {
				return nil, err
			}
			left := l.principal
			n := 0
			for year := 1; ; year++ {
				for until := on.AddMonths(12 * year); n < len(s.Future) && !until.Before(s.Future[n].On); n++ {
					left = left.Sub(s.Future[n].Principal)
				}
				if n == len(s.Future) || !left.IsPositive() {
					break
				}
				x.Owed = append(x.Owed, left)
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// securities divides what secures an application among its loans by what each
// one still owes, never more than there is.
func securities(ctx context.Context, q database.Querier, list []*loan) (map[uuid.UUID]decimal.Decimal, error) {
	var ids []uuid.UUID
	for _, l := range list {
		if l.application != nil {
			ids = append(ids, *l.application)
		}
	}
	rows, err := q.Query(ctx, `
		SELECT s.application_id, sum(s.amount)::numeric, (SELECT sum(a.principal)::numeric FROM loans.account a WHERE a.application_id = s.application_id AND a.status = 'active')
		FROM loans.security s WHERE s.application_id = ANY($1) GROUP BY 1`, ids)
	if err != nil {
		return nil, err
	}
	type both struct{ worth, owed decimal.Decimal }
	of := map[uuid.UUID]both{}
	var id uuid.UUID
	var b both
	if _, err := pgx.ForEachRow(rows, []any{&id, &b.worth, &b.owed}, func() error { of[id] = b; return nil }); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]decimal.Decimal{}
	for _, l := range list {
		if l.application == nil {
			continue
		}
		if b := of[*l.application]; b.owed.IsPositive() {
			out[l.id] = b.worth.Mul(l.principal).DivRound(b.owed, 12).Truncate(int32(l.currency.Decimals()))
		}
	}
	return out, nil
}
