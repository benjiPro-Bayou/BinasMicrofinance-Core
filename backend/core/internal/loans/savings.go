package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// saved are the savings that a loan holds until it ends.
type saved struct {
	Account uuid.UUID       `json:"account"`
	Amount  decimal.Decimal `json:"amount"`
}

// saves says which savings the loan holds: those of an account that is there
// for loans, or else of the one that gets the money.
func (l *loan) saves(percent decimal.Decimal, own []accounts.Brief) {
	if !percent.IsPositive() {
		return
	}
	s := &saved{Account: *l.money, Amount: savingsFor(l.amount, percent, int32(l.currency.Decimals()))}
	for _, b := range own {
		if b.ForLoans && b.Client == l.client {
			s.Account = b.ID
			break
		}
	}
	l.books.Savings = s
}

func savingsFor(amount, percent decimal.Decimal, places int32) decimal.Decimal {
	return amount.Mul(percent).DivRound(hundred, places)
}

// keeps brings the savings that loans hold in line with the loans. After a
// loss it is never more than what the client still owes.
func keeps(ctx context.Context, tx pgx.Tx, c change.Record, list ...*loan) error {
	var out []accounts.Kept
	for _, l := range list {
		s := l.books.Savings
		if s == nil {
			continue
		}
		k := accounts.Kept{Loan: l.id, Account: s.Account, Number: l.number}
		switch l.status {
		case coreapi.LoanRuns:
			k.Amount = s.Amount
		case coreapi.LoanWrittenOff:
			k.Amount = decimal.Min(s.Amount, l.claim)
		}
		out = append(out, k)
	}
	return accounts.KeepForLoans(ctx, tx, c, out)
}

// Needing gives the numbers of the loans for which the savings of a client
// wait, also the loans that members have through their group.
func Needing(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT number FROM loans.account WHERE (client_id = $1 OR group_id = $1) AND (status = 'active' OR status = 'written_off' AND claim > 0) ORDER BY id LIMIT 5`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
