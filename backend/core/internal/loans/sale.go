package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/record"
)

// Pledged is something that somebody gave as security for a loan.
type Pledged struct {
	Item, Owner uuid.UUID
	Name        string
	Amount      decimal.Decimal
}

// Securities gives what stands for a loan.
func Securities(ctx context.Context, q database.Querier, loan uuid.UUID) ([]Pledged, error) {
	rows, err := q.Query(ctx, `SELECT s.item_id, s.client_id, s.name, s.amount FROM loans.security s JOIN loans.account a ON a.application_id = s.application_id WHERE a.id = $1 ORDER BY s.position`, loan)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p Pledged, err error) {
		return p, r.Scan(&p.Item, &p.Owner, &p.Name, &p.Amount)
	})
}

// PayAccounts gives the accounts of a client that can get and pay money in a
// currency.
func PayAccounts(ctx context.Context, q database.Querier, currency string, client uuid.UUID) ([]accounts.Brief, error) {
	return moneyAccounts(ctx, q, currency, client)
}

// needs says how much of some money the loan takes, and how: all of it, or
// what ends the loan.
func (l *loan) needs(money decimal.Decimal, today day.Date) (decimal.Decimal, coreapi.LoanPaymentWhat, error) {
	if l.status == coreapi.LoanWrittenOff {
		return decimal.Min(money, l.claim), coreapi.LoanPays, nil
	}
	s, err := l.ending(today)
	if err != nil {
		return decimal.Zero, "", err
	}
	if s.Total.LessThanOrEqual(money) {
		return s.Total, coreapi.LoanCloses, nil
	}
	return money, coreapi.LoanPays, nil
}

// Takes says how much of the money from a security a loan would take today.
func Takes(ctx context.Context, q database.Querier, id uuid.UUID, money decimal.Decimal, today day.Date) (decimal.Decimal, error) {
	list, err := readLoans(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return decimal.Zero, err
	}
	if len(list) == 0 {
		return decimal.Zero, record.NotFound
	}
	if err := whole(ctx, q, list); err != nil {
		return decimal.Zero, err
	}
	takes, _, err := list[0].needs(money, today)
	return takes, err
}

// Sold brings the money from a security to an account of its owner and pays
// the loan from there. The rest stays with the owner. Nobody signs for it: the
// client agreed to it when the security was given.
func (m *Module) Sold(ctx context.Context, tx pgx.Tx, c change.Record, id, account uuid.UUID, price, money decimal.Decimal, note string) error {
	l, err := holdLoan(ctx, tx, id, nil)
	if err != nil {
		return err
	}
	if err := worth(ctx, tx, c, l.currency, price); err != nil {
		return err
	}
	from, err := l.line(l.books.FundSource, money.Neg())
	if err != nil {
		return err
	}
	if _, err := m.Accounts.Book(ctx, tx, c, accounts.Other{Account: account, Kind: coreapi.MoveSecuritySale, Amount: money, Source: "loan.security", SourceID: l.id, Lines: []ledger.Line{from}, Owed: true, What: "money from a security", Note: note}); err != nil {
		return onAccount(err, "account_id")
	}
	takes, what, err := l.needs(money, c.BusinessDate)
	if err != nil {
		return err
	}
	if l.status == coreapi.LoanWrittenOff {
		_, err := m.recovers(ctx, tx, c, l, account, takes, note, nil, true)
		return err
	}
	var extra coreapi.LoanExtra
	kind, said := coreapi.LoanClosing, "Paid back with the money from a security"
	if what == coreapi.LoanPays {
		extra, kind, said = coreapi.LoanExtra(calculation.ExtraLast), coreapi.LoanPayment, "Payment with the money from a security"
	}
	p, err := l.tries(what, c.BusinessDate, c.BusinessDate, takes, extra)
	if err != nil {
		return err
	}
	if err := m.takes(ctx, tx, c, l, p, account, kind, note, nil, true); err != nil {
		return onAccount(err, "account_id")
	}
	return l.told(ctx, tx, c, said, map[string]any{"amount": l.words(takes)})
}
