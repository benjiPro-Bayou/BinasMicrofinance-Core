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
	"binascore.local/backend/platform/day"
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
// owed. The loan of a client who died is not among them.
func Owed(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Owing, error) {
	rows, err := q.Query(ctx, `
		SELECT id, client_id, office_id, officer_id, application_id, number, currency, late_days, CASE WHEN status = 'active' THEN past ELSE claim END, status <> 'active'
		FROM loans.account WHERE id = ANY($1) AND (status = 'active' AND past > 0 AND stopped_on IS NULL OR status = 'written_off' AND claim > 0)`, ids)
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
	rows, err := q.Query(ctx, `SELECT id FROM loans.account WHERE office_id = $1 AND status = 'active' AND past > 0 AND stopped_on IS NULL AND id > $2 ORDER BY id LIMIT $3`, office, after, limit)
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

// ToCollect is what a client pays for a running loan until a day.
type ToCollect struct {
	ID, Client uuid.UUID
	Number     string
	Due        decimal.Decimal // what is open already, and the next payment if its day has come
	Balance    decimal.Decimal // of the principal
	LateDays   int
}

const toCollect = `SELECT id, client_id, number, owed + CASE WHEN next_on <= $2 THEN next_amount ELSE 0 END AS due, principal, late_days FROM loans.account WHERE status = 'active' AND stopped_on IS NULL AND currency = $3`

func collecting(ctx context.Context, q database.Querier, sql string, args ...any) ([]ToCollect, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ToCollect])
}

// CollectFrom gives the running loans of some clients.
func CollectFrom(ctx context.Context, q database.Querier, who []uuid.UUID, until day.Date, currency string) ([]ToCollect, error) {
	return collecting(ctx, q, toCollect+` AND client_id = ANY($1) ORDER BY id`, who, until, currency)
}

// CollectFor gives the loans of an officer for which something is due.
func CollectFor(ctx context.Context, q database.Querier, officer uuid.UUID, until day.Date, currency string, limit int) ([]ToCollect, error) {
	return collecting(ctx, q, `SELECT * FROM (`+toCollect+` AND officer_id = $1 AND (owed > 0 OR next_on <= $2)) l WHERE due > 0 ORDER BY id LIMIT $4`, officer, until, currency, limit)
}

// CanPay checks what cash a client gives for a loan, without booking it.
func CanPay(ctx context.Context, q database.Querier, id uuid.UUID, text string, step *decimal.Decimal) (decimal.Decimal, error) {
	l, err := one(ctx, q, id)
	if err != nil {
		return decimal.Zero, err
	}
	if err := whole(ctx, q, []*loan{l}); err != nil {
		return decimal.Zero, err
	}
	if l.status != coreapi.LoanRuns {
		return decimal.Zero, errOver
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return decimal.Zero, err
	}
	amount, err := l.asked(text, "amount")
	if err == nil {
		_, _, err = l.triesCash(coreapi.LoanPays, today, today, amount, "", step)
	}
	return amount, err
}
