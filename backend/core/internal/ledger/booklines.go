package ledger

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// BookLine is a line of the ledger for whoever compares it with a statement
// from outside. The amount is above zero for a debit.
type BookLine struct {
	Entry       uuid.UUID
	Line        int
	Number      int64
	Date        day.Date
	Office      uuid.UUID
	Amount      decimal.Decimal
	Reference   *string
	Description string
}

// LinesSince gives what was booked on an account at some offices after a
// moment, in the order of the keys and after the last line of the page before.
// An entry begins to exist before its transaction ends, so the caller goes
// back a little and leaves out what it has.
func LinesSince(ctx context.Context, q database.Querier, account uuid.UUID, offices []uuid.UUID, currency string, from day.Date, since time.Time, last *BookLine, limit int) ([]BookLine, error) {
	var after BookLine
	if last != nil {
		after = *last
	}
	rows, err := q.Query(ctx, bookLines+`l.account_id = $1 AND l.office_id = ANY($2) AND l.currency = $3 AND l.business_date >= $4
			AND l.entry_id >= platform.first_key_of($5) AND (l.entry_id, l.number) > ($6::uuid, $7::int) ORDER BY l.entry_id, l.number LIMIT $8`,
		account, offices, currency, from, since, after.Entry, after.Line, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[BookLine])
}

// LinesOf gives the lines of one entry on an account.
func LinesOf(ctx context.Context, q database.Querier, entry, account uuid.UUID) ([]BookLine, error) {
	rows, err := q.Query(ctx, bookLines+`l.entry_id = $1 AND l.account_id = $2 ORDER BY l.number`, entry, account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[BookLine])
}

const bookLines = `SELECT l.entry_id, l.number::int, e.number, l.business_date, l.office_id, (l.debit - l.credit)::numeric, e.reference, coalesce(e.comment, e.source)
	FROM ledger.line l JOIN ledger.entry e ON e.id = l.entry_id WHERE `

// BalanceAt is debit less credit of an account at the end of a day.
func BalanceAt(ctx context.Context, q database.Querier, account uuid.UUID, offices []uuid.UUID, currency string, at day.Date) (sum decimal.Decimal, err error) {
	err = q.QueryRow(ctx, `SELECT coalesce(sum(debit - credit), 0) FROM ledger.sums($1, $2, $3) WHERE account_id = $4`, offices, currency, at, account).Scan(&sum)
	return sum, err
}
