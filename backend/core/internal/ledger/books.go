package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// Books is what all offices together have on every account in one currency.
type Books struct {
	kinds map[uuid.UUID]coreapi.LedgerKind
	// Debit less credit with everything below an account. Income and expenses
	// count only for the period.
	sums   map[uuid.UUID]decimal.Decimal
	equity decimal.Decimal
}

// BooksAt reads the books at the end of a day. Income and expenses count from
// the first day on, as if no year had ended since.
func BooksAt(ctx context.Context, q database.Querier, currency string, from, until day.Date) (b Books, err error) {
	list, err := Accounts(ctx, q)
	if err != nil {
		return b, err
	}
	read, err := figures(ctx, q, nil, nil, currency, period{&from, until})
	if err != nil {
		return b, err
	}
	b.kinds, b.sums = map[uuid.UUID]coreapi.LedgerKind{}, map[uuid.UUID]decimal.Decimal{}
	above := map[uuid.UUID]*uuid.UUID{}
	for _, a := range list {
		b.kinds[a.Id], above[a.Id] = a.Kind, a.ParentId
	}
	for at, f := range read[0] {
		sum := f.end
		switch b.kinds[at.account] {
		case coreapi.Income, coreapi.Expense:
			b.equity = b.equity.Sub(f.end)
			sum = f.moved()
		case coreapi.Equity:
			b.equity = b.equity.Sub(f.end)
		}
		for id := &at.account; id != nil; id = above[*id] {
			b.sums[*id] = b.sums[*id].Add(sum)
		}
	}
	return b, nil
}

// Of is the balance of an account and all below it, positive on the side where
// its kind grows.
func (b Books) Of(account uuid.UUID) decimal.Decimal {
	switch b.kinds[account] {
	case coreapi.Asset, coreapi.Expense:
		return b.sums[account]
	}
	return b.sums[account].Neg()
}

// Equity is the own capital with the result that no year has closed yet.
func (b Books) Equity() decimal.Decimal { return b.equity }

// AllClosed says whether the books of all offices are closed until a day.
func AllClosed(ctx context.Context, q database.Querier, until day.Date) (bool, error) {
	open, err := stillOpen(ctx, q, nil, until)
	return open.Count == 0, err
}

// Base is the currency in which the institution reports.
func Base(ctx context.Context, q database.Querier) (money.Currency, error) {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return money.Currency{}, err
	}
	return organisation.Currency(ctx, q, i.GroupCurrency)
}
