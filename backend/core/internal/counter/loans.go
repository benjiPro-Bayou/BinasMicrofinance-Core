package counter

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/reach"
)

// PayLoan takes a loan payment in cash. Every branch takes it for every loan,
// and no limit or block stops it.
func (m *Module) PayLoan(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CounterLoanPayment) (out coreapi.CounterDone, err error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	return m.payLoan(ctx, tx, c, d, in)
}

func (m *Module) payLoan(ctx context.Context, tx pgx.Tx, c change.Record, d at, in coreapi.CounterLoanPayment) (out coreapi.CounterDone, err error) {
	if err := words(map[string]**string{"person": &in.Person, "note": &in.Note}); err != nil {
		return out, err
	}
	ctx = reach.Without(ctx)
	step, err := stepOf(ctx, tx, in.LoanId)
	if err != nil {
		return out, err
	}
	done, err := m.Loans.TakeCash(ctx, tx, c, in.LoanId, loans.CashIn{Office: d.Office, Amount: in.Amount, Closes: in.What == coreapi.LoanCloses, Extra: value(in.Extra), Note: in.Note, Step: step})
	if err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, ofLoan(in.LoanId, done, payment{amount: done.Amount, rounded: done.Rounded, person: in.Person, note: in.Note}))
}

// stepOf is the smallest amount that cash can pay in the currency of a loan.
func stepOf(ctx context.Context, q database.Querier, loan uuid.UUID) (*decimal.Decimal, error) {
	l, err := loans.Brief(ctx, q, loan)
	if err != nil {
		return nil, err
	}
	return cash.Step(ctx, q, l.Currency)
}

// ofLoan fills in what the loan knows about its payment.
func ofLoan(id uuid.UUID, done loans.CashDone, p payment) payment {
	p.kind, p.cash = coreapi.CounterLoanPaid, true
	p.brief = accounts.Brief{ID: id, Number: done.Number, Client: done.Client, Office: done.Office, Currency: done.Currency}
	p.booked = coreapi.AccountBooked{EntryId: done.Entry, Receipt: &done.Receipt, Balance: done.Left}
	return p
}

// giveBack gives a loan payment back out of the drawer.
func (m *Module) giveBack(ctx context.Context, tx pgx.Tx, c change.Record, d at, first row, reason string) (out coreapi.CounterDone, err error) {
	if first.UndoneBy != nil {
		return out, errUndone
	}
	done, err := m.Loans.GiveCashBack(ctx, tx, c, first.Account, first.ID, d.Office, reason)
	if err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO counter.undone (payment_id, by_id, change_id) VALUES ($1, $2, $3)`, first.ID, done.Entry, c.ID); err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, ofLoan(first.Account, done, payment{amount: first.Amount.Neg(), rounded: first.Rounded.Neg(), note: &reason, undoes: &first}))
}

// FindLoans looks for a loan that somebody wants to pay. As with accounts, one
// of another branch is found only by a whole number and at an open drawer.
func FindLoans(ctx context.Context, q database.Querier, me uuid.UUID, text string) (out coreapi.CounterLoans, err error) {
	out.Items = []coreapi.CounterLoanChoice{}
	desk, err := cash.DeskOf(ctx, q, me)
	if err != nil {
		return out, err
	}
	list, err := loans.ToServe(ctx, q, strings.TrimSpace(text))
	if err != nil {
		return out, err
	}
	for _, l := range list {
		if desk == nil && reach.Check(ctx, l.Office.Id) != nil {
			continue
		}
		out.Items = append(out.Items, coreapi.CounterLoanChoice{Loan: l, Elsewhere: isAway(desk, l.Office.Id)})
	}
	return out, nil
}

// Loan says what a loan needs today, and what a payment in cash would do.
// Whose savings could pay it is not for the counter.
func Loan(ctx context.Context, q database.Querier, me, id uuid.UUID, p coreapi.GetCounterLoanParams) (out coreapi.CounterLoan, err error) {
	desk, err := cash.DeskOf(ctx, q, me)
	if err != nil {
		return out, err
	}
	free := reach.Without(ctx)
	if out.Loan, err = loans.Brief(free, q, id); err != nil {
		return out, err
	}
	if desk == nil && reach.Check(ctx, out.Loan.Office.Id) != nil {
		return out, cash.ErrNoDrawer
	}
	out.Elsewhere = isAway(desk, out.Loan.Office.Id)
	step, err := cash.Step(ctx, q, out.Loan.Currency)
	if err != nil {
		return out, err
	}
	if step != nil {
		text := step.String()
		out.CashStep = &text
	}
	out.Payment, err = loans.Payment(free, q, id, coreapi.PreviewLoanPaymentParams{What: p.What, Amount: p.Amount, Extra: p.Extra}, step)
	out.Payment.Accounts = []coreapi.LoanPayerAccount{}
	return out, err
}
