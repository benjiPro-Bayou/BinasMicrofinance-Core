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
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/record"
)

// What a client does and sees in the app.

// Vouches is how a guarantor answers.
const Vouches action.Name = "loans.own.guarantee"

// Stages says how far applications are.
func Stages(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.LoanStage, error) {
	rows, err := q.Query(ctx, `SELECT id, stage FROM loans.application WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]coreapi.LoanStage{}
	var id uuid.UUID
	var s coreapi.LoanStage
	_, err = pgx.ForEachRow(rows, []any{&id, &s}, func() error { out[id] = s; return nil })
	return out, err
}

// version reads which version an application has now and keeps others waiting.
func version(ctx context.Context, tx pgx.Tx, id uuid.UUID) (n int, err error) {
	err = tx.QueryRow(ctx, `SELECT version FROM loans.application WHERE id = $1 FOR UPDATE`, id).Scan(&n)
	if err == pgx.ErrNoRows {
		err = record.NotFound
	}
	return n, err
}

// TakeBack withdraws an application that a client asked for alone.
func TakeBack(ctx context.Context, tx pgx.Tx, c change.Record, id, client uuid.UUID) error {
	now, err := version(ctx, tx, id)
	if err != nil {
		return err
	}
	a, err := held(ctx, tx, id, now)
	if err != nil {
		return err
	}
	if a.client != client || len(a.parts) != 1 {
		return record.NotFound
	}
	_, err = End(ctx, tx, c, id, coreapi.LoanApplicationEnd{Version: now, How: coreapi.LoanApplicationEndHow(coreapi.StageWithdrawn), Reason: "The client took it back in the app"})
	return err
}

// Asked is an application for which a client is asked to guarantee.
type Asked struct {
	ID           uuid.UUID
	Borrower     string
	Product      string
	Currency     string
	Loan, Amount decimal.Decimal // the whole loan, and what this client stands for
	Places       int32
	Answer       coreapi.LoanGuarantorAnswer
	MayAnswer    bool // nobody has decided yet
	Relationship string
}

// GuaranteesOf gives the open applications that name a client as guarantor.
func GuaranteesOf(ctx context.Context, q database.Querier, client uuid.UUID) ([]Asked, error) {
	rows, err := q.Query(ctx, `SELECT a.id FROM loans.application a JOIN loans.guarantor g ON g.application_id = a.id WHERE g.client_id = $1 AND a.stage = ANY($2) ORDER BY a.id DESC LIMIT 50`, client, open)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	out := []Asked{}
	for _, id := range ids {
		a, err := seen(ctx, q, id)
		if err != nil {
			return nil, err
		}
		short, err := show(ctx, q, []application{*a})
		if err != nil {
			return nil, err
		}
		currency, err := organisation.Currency(ctx, q, a.currency)
		if err != nil {
			return nil, err
		}
		g := a.guarantors[slices.IndexFunc(a.guarantors, func(g guarantor) bool { return g.client == client })]
		out = append(out, Asked{ID: id, Borrower: short[0].Client.Name, Product: short[0].Product.Name, Currency: a.currency, Loan: a.total(), Amount: g.amount, Places: int32(currency.Decimals()), Answer: g.answer, MayAnswer: !a.decided(), Relationship: g.relationship})
	}
	return out, nil
}

// GuarantorSays keeps the answer of a guarantor. It can change until somebody
// has decided about the loan.
func GuarantorSays(ctx context.Context, tx pgx.Tx, c change.Record, id, client uuid.UUID, yes bool) error {
	now, err := version(ctx, tx, id)
	if err != nil {
		return err
	}
	before, err := held(ctx, tx, id, now)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(before.guarantors, func(g guarantor) bool { return g.client == client })
	if n < 0 {
		return record.NotFound
	}
	if before.decided() {
		return errDecided
	}
	if _, err := clients.Open(ctx, tx, client); err != nil {
		return err
	}
	a := *before
	a.guarantors = slices.Clone(before.guarantors)
	if a.guarantors[n].answer = coreapi.GuarantorNo; yes {
		a.guarantors[n].answer = coreapi.GuarantorYes
	}
	if a.guarantors[n].answer == before.guarantors[n].answer {
		return record.Same
	}
	_, err = a.save(ctx, tx, c, before, nil)
	return err
}

// OwnLoans gives the loans that a client still pays back. With an id it gives
// this one, also when it is over, or nothing.
func OwnLoans(ctx context.Context, q database.Querier, client uuid.UUID, id *uuid.UUID) ([]coreapi.Loan, error) {
	list, err := readLoans(ctx, q, `WHERE a.client_id = $1 AND ($2::uuid IS NULL AND a.status IN ('active', 'written_off') OR a.id = $2) ORDER BY a.id LIMIT 200`, client, id)
	if err != nil {
		return nil, err
	}
	return shown(ctx, q, list)
}

// Line is one movement of a loan. Amount is what it changed of the loan itself:
// above zero the client owes more.
type Line struct {
	ID                     uuid.UUID
	Date                   day.Date
	Kind                   string
	Amount, Whole, Balance decimal.Decimal
	Undone, Undoes         bool
}

// Lines gives what was booked on a loan between two days, the oldest first,
// with what was owed before and after.
func Lines(ctx context.Context, q database.Querier, id uuid.UUID, from, until day.Date) (start, end decimal.Decimal, out []Line, err error) {
	var now, since, after decimal.Decimal
	if err := q.QueryRow(ctx, `
		SELECT (SELECT principal FROM loans.account WHERE id = $1), coalesce(sum(principal) FILTER (WHERE business_date >= $2), 0), coalesce(sum(principal) FILTER (WHERE business_date > $3), 0)
		FROM loans.movement WHERE loan_id = $1`, id, from, until).Scan(&now, &since, &after); err != nil {
		return start, end, nil, err
	}
	start, end = now.Add(since), now.Add(after)
	rows, err := q.Query(ctx, `
		SELECT m.id, m.business_date, m.kind, -m.principal, m.amount, m.undoes IS NOT NULL, EXISTS (SELECT FROM loans.movement u WHERE u.loan_id = m.loan_id AND u.undoes = m.id)
		FROM loans.movement m WHERE m.loan_id = $1 AND m.business_date BETWEEN $2 AND $3 ORDER BY m.business_date, m.id LIMIT $4`, id, from, until, accounts.Most+1)
	if err != nil {
		return start, end, nil, err
	}
	balance := start
	out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (l Line, err error) {
		err = r.Scan(&l.ID, &l.Date, &l.Kind, &l.Amount, &l.Whole, &l.Undoes, &l.Undone)
		balance = balance.Add(l.Amount)
		l.Balance = balance
		return l, err
	})
	return start, end, out, err
}

// OwnPay pays a loan of a client as the client asked without staff. It gives
// the entry.
func (m *Module) OwnPay(ctx context.Context, tx pgx.Tx, c change.Record, client, id, account uuid.UUID, amount string, note *string) (entry uuid.UUID, err error) {
	var now int
	err = tx.QueryRow(ctx, `SELECT version FROM loans.account WHERE id = $1 AND client_id = $2 FOR UPDATE`, id, client).Scan(&now)
	if err == pgx.ErrNoRows {
		err = record.NotFound
	}
	if err != nil {
		return entry, err
	}
	if _, err := m.Pay(ctx, tx, c, id, coreapi.LoanPaymentInput{Version: now, What: coreapi.LoanPays, On: c.BusinessDate, Amount: amount, AccountId: account, Note: note}); err != nil {
		return entry, err
	}
	return entry, tx.QueryRow(ctx, `SELECT entry_id FROM loans.movement WHERE loan_id = $1 ORDER BY id DESC LIMIT 1`, id).Scan(&entry)
}
