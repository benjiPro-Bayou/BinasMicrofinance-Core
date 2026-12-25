package loans

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/money"
)

// Owing is a loan of a client who pays too late, for those who look after it.
type Owing struct {
	ID, Client, Office, Officer uuid.UUID
	Application                 *uuid.UUID
	Number                      string
	Currency                    money.Currency
	Days                        int             // late
	Due                         decimal.Decimal // past its day, or after it was written off all that is owed
	Lost                        bool            // written off
}

// Words gives an amount of the loan as a client reads it.
func (o Owing) Words(d decimal.Decimal) string {
	return o.Currency.Code() + " " + d.StringFixed(int32(o.Currency.Decimals()))
}

// Owed gives those of some loans that are late, or are written off and still
// owed.
func Owed(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Owing, error) {
	rows, err := q.Query(ctx, `
		SELECT id, client_id, office_id, officer_id, application_id, number, currency, late_days, CASE WHEN status = 'active' THEN past ELSE claim END, status <> 'active'
		FROM loans.account WHERE id = ANY($1) AND (status = 'active' AND past > 0 OR status = 'written_off' AND claim > 0)`, ids)
	if err != nil {
		return nil, err
	}
	var codes []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (o Owing, err error) {
		var code string
		err = r.Scan(&o.ID, &o.Client, &o.Office, &o.Officer, &o.Application, &o.Number, &code, &o.Days, &o.Due, &o.Lost)
		codes = append(codes, code)
		return o, err
	})
	if err != nil {
		return nil, err
	}
	out, known := map[uuid.UUID]Owing{}, map[string]money.Currency{}
	for n, o := range list {
		c, there := known[codes[n]]
		if !there {
			if c, err = organisation.Currency(ctx, q, codes[n]); err != nil {
				return nil, err
			}
			known[codes[n]] = c
		}
		o.Currency = c
		out[o.ID] = o
	}
	return out, nil
}

// LateAt gives the late loans of an office, after one.
func LateAt(ctx context.Context, q database.Querier, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id FROM loans.account WHERE office_id = $1 AND status = 'active' AND past > 0 AND id > $2 ORDER BY id LIMIT $3`, office, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Since names a loan and a moment: the key of something that was written then.
type Since struct{ Loan, After uuid.UUID }

// PaidSince gives what clients paid for loans after a moment each. What was
// taken back does not count.
func PaidSince(ctx context.Context, q database.Querier, list []Since) (map[uuid.UUID]decimal.Decimal, error) {
	var ids, after []uuid.UUID
	for _, s := range list {
		ids, after = append(ids, s.Loan), append(after, s.After)
	}
	rows, err := q.Query(ctx, `
		SELECT s.loan, sum(m.amount) FROM unnest($1::uuid[], $2::uuid[]) s(loan, after) JOIN loans.movement m ON m.loan_id = s.loan AND m.id > s.after
		WHERE m.kind IN ('payment', 'closing', 'recovery') AND NOT EXISTS (SELECT FROM loans.movement u WHERE u.loan_id = m.loan_id AND u.id > m.id AND u.undoes = m.id)
		GROUP BY 1`, ids, after)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]decimal.Decimal{}
	var id uuid.UUID
	var sum decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&id, &sum}, func() error { out[id] = sum; return nil })
	return out, err
}

// Shown gives loans as the lists have them.
func Shown(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.Loan, error) {
	list, err := readLoans(ctx, q, `WHERE a.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	items, err := shown(ctx, q, list)
	out := map[uuid.UUID]coreapi.Loan{}
	for _, l := range items {
		out[l.Id] = l
	}
	return out, err
}

// Found gives the loans with a number or of clients with a name.
func Found(ctx context.Context, q database.Querier, words string) (loans, of []uuid.UUID, err error) {
	return accounts.Search(ctx, q, words, coreapi.NumberLoan)
}

// Guarantors gives who said yes to stand for a loan.
func Guarantors(ctx context.Context, q database.Querier, o Owing) ([]coreapi.Named, error) {
	out := []coreapi.Named{}
	if o.Application == nil {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT client_id FROM loans.guarantor WHERE application_id = $1 AND answer = 'yes' ORDER BY client_id`, *o.Application)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	names, err := clients.Names(ctx, q, ids)
	for _, id := range slices.Compact(ids) {
		out = append(out, coreapi.Named{Id: id, Name: names[id]})
	}
	return out, err
}

// Numbers gives the numbers of some loans.
func Numbers(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, number FROM loans.account WHERE id = ANY($1)`, ids)
}
