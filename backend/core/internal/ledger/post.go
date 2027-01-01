package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

type kind string

const (
	system   kind = "system"
	manual   kind = "manual"
	opening  kind = "opening"
	reversal kind = "reversal"
	yearEnd  kind = "year_end"
)

// Line is one side of an entry. Exactly one of Debit and Credit is set.
type Line struct {
	Office  uuid.UUID
	Account uuid.UUID
	// Customer is the client account whose balance moves, or nothing.
	Customer      uuid.UUID
	Debit, Credit money.Amount
}

func (l Line) amount() money.Amount {
	if l.Debit.Currency().Valid() && !l.Debit.IsZero() {
		return l.Debit
	}
	return l.Credit
}

// Entry is what a module wants to book.
type Entry struct {
	// Source says what happened, such as "loan.repayment", and SourceID which one.
	Source   string
	SourceID uuid.UUID
	// Office is where it was done. Date is empty for the business date.
	Office             uuid.UUID
	Date               day.Date
	Reference, Comment string
	Lines              []Line

	kind    kind
	rule    *uuid.UUID
	payment any
}

// Booked names a new entry. The number is for people.
type Booked struct {
	ID     uuid.UUID
	Number int64
}

// Post books an entry in the transaction of the change that caused it. When
// its lines lie in different offices, what one office owes the other is added
// on both sides, so the books of every office are equal on their own.
func Post(ctx context.Context, tx pgx.Tx, c change.Record, e Entry) (Booked, error) {
	var b Booked
	if e.kind == "" {
		e.kind = system
	}
	if e.Date.IsZero() {
		e.Date = c.BusinessDate
	}
	lines, err := betweenOffices(ctx, tx, e.Lines)
	if err != nil {
		return b, err
	}
	payment, err := json.Marshal(e.payment)
	if err != nil {
		return b, err
	}
	n := len(lines)
	offices, accounts, customers := make([]uuid.UUID, n), make([]uuid.UUID, n), make([]*uuid.UUID, n)
	currencies, debits, credits := make([]string, n), make([]string, n), make([]string, n)
	for i, l := range lines {
		if l.Debit.IsNegative() || l.Credit.IsNegative() || l.Debit.IsZero() == l.Credit.IsZero() {
			return b, fmt.Errorf("ledger: line %d of %s needs one amount above zero", i+1, e.Source)
		}
		offices[i], accounts[i], currencies[i] = l.Office, l.Account, l.amount().Currency().Code()
		debits[i], credits[i] = l.Debit.Decimal().String(), l.Credit.Decimal().String()
		if l.Customer != uuid.Nil {
			customers[i] = &l.Customer
		}
	}
	// The database gives the key, so it is never older than the transaction.
	if err := tx.QueryRow(ctx, `
		INSERT INTO ledger.entry (change_id, kind, source, source_id, business_date, office_id, rule_id, reference, comment, payment)
		VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, ''), nullif($9, ''), nullif($10::jsonb, 'null')) RETURNING id, number`,
		c.ID, e.kind, e.Source, orNull(e.SourceID), e.Date, e.Office, e.rule, e.Reference, e.Comment, string(payment)).Scan(&b.ID, &b.Number); err != nil {
		return b, inWords(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO ledger.line (entry_id, number, business_date, office_id, account_id, customer_id, currency, debit, credit)
		SELECT $1, l.n, $2, l.office, l.account, l.customer, l.currency, l.debit::numeric, l.credit::numeric
		FROM unnest($3::uuid[], $4::uuid[], $5::uuid[], $6::text[], $7::text[], $8::text[])
			WITH ORDINALITY AS l (office, account, customer, currency, debit, credit, n)`,
		b.ID, e.Date, offices, accounts, customers, currencies, debits, credits)
	return b, inWords(err)
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// betweenOffices adds the lines that make each office equal on its own.
func betweenOffices(ctx context.Context, tx pgx.Tx, lines []Line) ([]Line, error) {
	if len(lines) == 0 {
		return nil, errors.New("ledger: an entry needs lines")
	}
	if !slices.ContainsFunc(lines, func(l Line) bool { return l.Office != lines[0].Office }) {
		return lines, nil
	}
	type place struct {
		office   uuid.UUID
		currency money.Currency
	}
	sums := map[place]decimal.Decimal{} // debit less credit
	var order []place
	for _, l := range lines {
		p := place{l.Office, l.amount().Currency()}
		if _, known := sums[p]; !known {
			order = append(order, p)
		}
		sums[p] = sums[p].Add(l.Debit.Decimal()).Sub(l.Credit.Decimal())
	}
	lines = slices.Clone(lines)
	var account uuid.UUID
	for _, p := range order {
		if sums[p].IsZero() {
			continue
		}
		if account == uuid.Nil {
			var err error
			if account, err = AccountFor(ctx, tx, BetweenOffices); err != nil {
				return nil, err
			}
		}
		owes, err := money.FromDecimal(sums[p].Abs(), p.currency)
		if err != nil {
			return nil, err
		}
		l := Line{Office: p.office, Account: account}
		if sums[p].IsPositive() {
			l.Credit = owes
		} else {
			l.Debit = owes
		}
		lines = append(lines, l)
	}
	return lines, nil
}

// CustomerAccount is the part of a client account that the ledger keeps.
type CustomerAccount struct {
	ID, Account, Office uuid.UUID
	Currency            string
	// Least is how low the balance may go, zero if nothing else is said.
	// Unlimited is for the rare account that may go down without an end.
	Least     decimal.Decimal
	Unlimited bool
	// Busy is for an account that gets many payments a second.
	Busy bool
}

// OpenCustomer makes the balance of a new client account. What is owed to the
// client grows with a credit, what the client owes with a debit; the kind of
// the ledger account says which it is.
func OpenCustomer(ctx context.Context, tx pgx.Tx, c change.Record, a CustomerAccount) error {
	var least *string
	if !a.Unlimited {
		text := a.Least.String()
		least = &text
	}
	done, err := tx.Exec(ctx, `
		INSERT INTO ledger.customer_account (id, account_id, office_id, currency, credit_side, busy, least, business_date)
		SELECT $1, id, $3, $4, kind IN ('liability', 'equity', 'income'), $5, $6::numeric, $7 FROM ledger.account WHERE id = $2 AND NOT header`,
		a.ID, a.Account, a.Office, a.Currency, a.Busy, least, c.BusinessDate)
	if err != nil {
		return inWords(err)
	}
	if done.RowsAffected() == 0 {
		return errors.New("ledger: a client account needs an account of the ledger that is no header")
	}
	return nil
}

// Balance is what a client account holds now.
type Balance struct {
	Currency        string
	Balance, Held   decimal.Decimal
	OfPreviousClose decimal.Decimal
}

func (b Balance) Usable() decimal.Decimal { return b.Balance.Sub(b.Held) }

// CustomerBalance is the one place that reads a balance: a busy account has
// money that is not added yet.
func CustomerBalance(ctx context.Context, q database.Querier, id uuid.UUID) (b Balance, err error) {
	var balance, held, close string
	err = q.QueryRow(ctx, `
		SELECT currency, (balance + coalesce((SELECT sum(amount) FROM ledger.busy_amount WHERE customer_id = c.id), 0))::text, held::text, previous_close::text
		FROM ledger.customer_account c WHERE id = $1`, id).Scan(&b.Currency, &balance, &held, &close)
	if err != nil {
		return b, err
	}
	for _, x := range []struct {
		text string
		to   *decimal.Decimal
	}{{balance, &b.Balance}, {held, &b.Held}, {close, &b.OfPreviousClose}} {
		if *x.to, err = decimal.NewFromString(x.text); err != nil {
			return b, err
		}
	}
	return b, nil
}
