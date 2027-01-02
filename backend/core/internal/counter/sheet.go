package counter

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

// Collected is money that somebody took from a client outside the office, for
// a loan or into an account.
type Collected struct {
	Client uuid.UUID
	Loan   *uuid.UUID
	Into   *uuid.UUID
	Amount string
	Called string // for whoever reads why it was refused
}

// PaidOut is cash that the officer gave to clients from what was collected. It
// was booked then; now the drawer gives it.
type PaidOut struct {
	Sheet, Office uuid.UUID
	Currency      string
	Amount        decimal.Decimal
}

// settle takes what was paid out from the drawer, after everything came in.
func (p PaidOut) settle(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if !p.Amount.IsPositive() {
		return nil
	}
	currency, err := organisation.Currency(ctx, tx, p.Currency)
	if err != nil {
		return err
	}
	amount, err := money.FromDecimal(p.Amount, currency)
	if err != nil {
		return err
	}
	const source = "collections.paid_out"
	paid, err := cash.Pay(ctx, tx, c, cash.Payment{Amount: amount, Source: source, SourceID: p.Sheet})
	if err != nil {
		return err
	}
	waits, err := ledger.AccountFor(ctx, tx, ledger.FieldPayouts)
	if err != nil {
		return err
	}
	_, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: p.Sheet, Office: paid.Office,
		Lines: []ledger.Line{{Office: p.Office, Account: waits, Debit: amount}, {Office: paid.Office, Account: paid.Account, Credit: amount}}})
	return err
}

// TakeSheet books everything that was collected at the open drawer of whoever
// asks, or nothing. It gives the payments in the order of the lines.
func (m *Module) TakeSheet(ctx context.Context, tx pgx.Tx, c change.Record, person, note string, lines []Collected, paid PaidOut) ([]uuid.UUID, error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	// Loans before accounts, as a loan does that takes its money from an
	// account, and always in the same order: so nobody waits for each other.
	order := make([]int, len(lines))
	for n := range lines {
		order[n] = n
	}
	slices.SortFunc(order, func(a, b int) int {
		x, y := lines[a], lines[b]
		switch {
		case x.Loan != nil && y.Loan != nil:
			return slices.Compare(x.Loan[:], y.Loan[:])
		case x.Loan != nil:
			return -1
		case y.Loan != nil:
			return 1
		}
		return cmp.Or(slices.Compare(x.Client[:], y.Client[:]), slices.Compare(x.Into[:], y.Into[:]))
	})
	out := make([]uuid.UUID, len(lines))
	for _, n := range order {
		l := lines[n]
		var done coreapi.CounterDone
		if l.Loan != nil {
			done, err = m.payLoan(ctx, tx, c, d, coreapi.CounterLoanPayment{LoanId: *l.Loan, What: coreapi.LoanPays, Amount: l.Amount, Person: &person, Note: &note})
		} else {
			done, err = d.deposit(ctx, tx, nil, c, coreapi.CounterDeposit{AccountId: l.Into, Amount: l.Amount, Person: &person, Note: &note})
		}
		var why httpapi.Problem
		if errors.As(err, &why) {
			return nil, problem("line_refused", l.Called+": "+why.Message)
		} else if err != nil {
			return nil, err
		}
		out[n] = done.Id
	}
	return out, paid.settle(ctx, tx, c)
}
