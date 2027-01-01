package ledger

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// Held is the balance of a client account that nobody else can change until
// the transaction ends.
type Held struct {
	Balance, Held, Least decimal.Decimal
	Open                 bool
}

// HoldCustomers holds client accounts, always in the order of their keys, so
// that two payments never wait for each other. Busy accounts are not for it.
func HoldCustomers(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Held, error) {
	these, keys := database.Among("id", ids)
	rows, err := tx.Query(ctx, `SELECT id, balance, held, coalesce(least, 0), status = 'open' FROM ledger.customer_account WHERE `+these+` AND NOT busy ORDER BY id FOR UPDATE`, keys...)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Held{}
	var id uuid.UUID
	var h Held
	_, err = pgx.ForEachRow(rows, []any{&id, &h.Balance, &h.Held, &h.Least, &h.Open}, func() error { out[id] = h; return nil })
	if err == nil && len(out) != len(ids) {
		return nil, errors.New("ledger: a client account is missing, named twice or busy")
	}
	return out, err
}

// Balances gives what client accounts hold, for lists.
func Balances(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Held, error) {
	rows, err := q.Query(ctx, `SELECT id, balance + coalesce((SELECT sum(amount) FROM ledger.busy_amount WHERE customer_id = c.id), 0), held, coalesce(least, 0), status = 'open'
		FROM ledger.customer_account c WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Held{}
	var id uuid.UUID
	var h Held
	_, err = pgx.ForEachRow(rows, []any{&id, &h.Balance, &h.Held, &h.Least, &h.Open}, func() error { out[id] = h; return nil })
	return out, err
}

// SetLimits says how much of a client account is held and how low it can go.
// The database refuses what does not fit the balance.
func SetLimits(ctx context.Context, tx pgx.Tx, id uuid.UUID, held, least decimal.Decimal) error {
	_, err := tx.Exec(ctx, `UPDATE ledger.customer_account SET held = $2, least = $3 WHERE id = $1`, id, held, least)
	return inWords(err)
}

// CloseCustomer ends a client account that is empty.
func CloseCustomer(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	done, err := tx.Exec(ctx, `UPDATE ledger.customer_account SET status = 'closed', held = 0, least = 0 WHERE id = $1 AND balance = 0 AND status = 'open'`, id)
	if err == nil && done.RowsAffected() == 0 {
		err = errors.New("ledger: only an empty client account can be closed")
	}
	return inWords(err)
}

// Moves tells the rules for checkers how much money a change moves.
func Moves(ctx context.Context, q database.Querier, c change.Record, currency string, amount decimal.Decimal) error {
	return moves(ctx, q, c, currency, amount)
}

// MoveCustomer takes a client account to another office, with its balance.
func MoveCustomer(ctx context.Context, tx pgx.Tx, c change.Record, id, to uuid.UUID) error {
	var from, account uuid.UUID
	var code string
	var credit bool
	var balance decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT office_id, account_id, currency, credit_side, balance FROM ledger.customer_account WHERE id = $1 AND NOT busy FOR UPDATE`, id).
		Scan(&from, &account, &code, &credit, &balance); err != nil {
		return err
	}
	if !balance.IsZero() {
		currency, err := organisation.Currency(ctx, tx, code)
		if err != nil {
			return err
		}
		amount, err := money.FromDecimal(balance.Abs(), currency)
		if err != nil {
			return err
		}
		here, there := Line{Office: from, Account: account, Credit: amount}, Line{Office: to, Account: account, Debit: amount}
		if credit == balance.IsPositive() {
			here, there = Line{Office: from, Account: account, Debit: amount}, Line{Office: to, Account: account, Credit: amount}
		}
		if _, err := Post(ctx, tx, c, Entry{Source: "ledger.office_move", SourceID: id, Office: to, Lines: []Line{here, there}}); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE ledger.customer_account SET office_id = $2 WHERE id = $1`, id, to)
	return inWords(err)
}

// From says whether an entry comes from this source.
func From(ctx context.Context, q database.Querier, entry uuid.UUID, source string) (is bool, err error) {
	return is, q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ledger.entry WHERE id = $1 AND source = $2)`, entry, source).Scan(&is)
}

// Undo books the opposite of an entry that another module booked. That module
// takes back everything else that belongs to it.
func Undo(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) (Booked, error) {
	var e Entry
	var done bool
	err := tx.QueryRow(ctx, `SELECT office_id, coalesce(reference, ''), EXISTS (SELECT FROM ledger.reversal WHERE entry_id = $1) FROM ledger.entry WHERE id = $1 AND kind = 'system'`, id).Scan(&e.Office, &e.Reference, &done)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Booked{}, record.NotFound
	case err != nil:
		return Booked{}, err
	case done:
		return Booked{}, byConstraint["reversed_once"]
	}
	rows, err := tx.Query(ctx, `
		SELECT coalesce(c.office_id, l.office_id), l.account_id, l.customer_id, l.currency, l.debit, l.credit
		FROM ledger.line l LEFT JOIN ledger.customer_account c ON c.id = l.customer_id WHERE l.entry_id = $1 ORDER BY l.number`, id)
	if err != nil {
		return Booked{}, err
	}
	type line struct {
		office, account uuid.UUID
		customer        *uuid.UUID
		currency        string
		debit, credit   decimal.Decimal
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l line, err error) {
		return l, r.Scan(&l.office, &l.account, &l.customer, &l.currency, &l.debit, &l.credit)
	})
	if err != nil {
		return Booked{}, err
	}
	for _, l := range lines {
		currency, err := organisation.Currency(ctx, tx, l.currency)
		if err != nil {
			return Booked{}, err
		}
		n := Line{Office: l.office, Account: l.account}
		if l.customer != nil {
			n.Customer = *l.customer
		}
		if n.Debit, err = money.FromDecimal(l.credit, currency); err != nil {
			return Booked{}, err
		}
		if n.Credit, err = money.FromDecimal(l.debit, currency); err != nil {
			return Booked{}, err
		}
		e.Lines = append(e.Lines, n)
	}
	e.Source, e.SourceID, e.Comment, e.kind = "ledger.undoing", id, reason, reversal
	b, err := Post(ctx, tx, c, e)
	if err != nil {
		return b, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ledger.reversal (entry_id, reversed_by) VALUES ($1, $2)`, id, b.ID)
	return b, inWords(err)
}
