package loans

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

const clientDied = "The client died"

// ofClient holds the running loans of a client.
func ofClient(ctx context.Context, tx pgx.Tx, client uuid.UUID) ([]*loan, error) {
	list, err := readLoans(ctx, tx, `WHERE a.client_id = $1 AND a.status = 'active' ORDER BY a.id FOR UPDATE`, client)
	if err != nil {
		return nil, err
	}
	return list, whole(ctx, tx, list)
}

// Died makes all that is left of the loans of a client due on the day of the
// death. What was added since then is gone, and nothing is added any more.
func (m *Module) Died(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID, on day.Date) ([]uuid.UUID, error) {
	list, err := ofClient(ctx, tx, client)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, l := range list {
		if err := m.halts(ctx, tx, c, l, on); err != nil {
			return nil, err
		}
		out = append(out, l.id)
	}
	return out, nil
}

func (m *Module) halts(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, on day.Date) error {
	if l.toCome.IsPositive() {
		return problem("parts_wait", "a part of the loan "+l.number+" still comes; say first that it is not needed")
	}
	was, err := l.state(c.BusinessDate)
	if err != nil {
		return err
	}
	// Money that was paid out later, and new terms from a later day, count.
	first := l.since()
	for _, t := range l.parts {
		if t.paidOn != nil && first.Before(*t.paidOn) {
			first = *t.paidOn
		}
	}
	days := []day.Date{}
	for _, e := range l.events {
		if e.undone {
			continue
		}
		if e.Kind == calculation.Change && first.Before(e.Date) {
			first = e.Date
		}
		days = append(days, e.Date)
	}
	if first.Before(on) {
		first = on
	}
	// What somebody let go after the death can be more than there would have
	// been. Then the loan stops on that day.
	days = slices.DeleteFunc(append(days, c.BusinessDate), func(d day.Date) bool { return !first.Before(d) })
	slices.SortFunc(days, func(a, b day.Date) int { return b.DaysTo(a) })
	terms, _ := l.terms(c.BusinessDate)
	var is calculation.State
	var stop calculation.Event
	for _, d := range append([]day.Date{first}, days...) {
		stop = calculation.Event{Date: d, Kind: calculation.Stop}
		if is, err = terms.State(append(l.happened(), stop), c.BusinessDate); err == nil {
			break
		}
	}
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := l.adds(ctx, tx, c, id, stop); err != nil {
		return err
	}
	less := decimal.Max(was.Earned.Total().Sub(is.Earned.Total()), decimal.Zero)
	if err := m.settles(ctx, tx, c, l, id, is, paidIn(was), movement{kind: coreapi.LoanStopped, amount: less, value: stop.Date, note: clientDied}, l.posts(ctx, tx, c, "loan.death", clientDied)); err != nil {
		return err
	}
	return l.told(ctx, tx, c, clientDied, map[string]any{"nothing is added since": stop.Date, "taken off": l.words(less), "to be paid": l.words(l.owed)})
}

// Lives lets the loans of a client run again as if nobody had stopped them.
func (m *Module) Lives(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID) error {
	list, err := ofClient(ctx, tx, client)
	if err != nil {
		return err
	}
	for _, l := range list {
		if l.stopped == nil {
			continue
		}
		was, err := l.state(c.BusinessDate)
		if err != nil {
			return err
		}
		n := 0
		for i, e := range l.events {
			if e.Kind == calculation.Stop && !e.undone {
				n = i
			}
		}
		e := &l.events[n]
		e.undone = true
		if _, err := tx.Exec(ctx, `UPDATE loans.event SET undone = true WHERE id = $1`, e.id); err != nil {
			return err
		}
		is, err := l.state(c.BusinessDate)
		if err != nil {
			return errLater
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		more := decimal.Max(is.Earned.Total().Sub(was.Earned.Total()), decimal.Zero)
		if err := m.settles(ctx, tx, c, l, id, is, paidIn(was), movement{kind: coreapi.LoanUndone, amount: more, undoes: &e.movement, note: "The client lives"}, l.posts(ctx, tx, c, "loan.death", "The client lives")); err != nil {
			return err
		}
		if err := l.told(ctx, tx, c, "The client lives", map[string]any{"added again": l.words(more)}); err != nil {
			return err
		}
	}
	return nil
}

// Insured books what an insurer paid to the institution for a loan. was is
// what it paid with its answer before, which is taken back.
func (m *Module) Insured(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, was *uuid.UUID, text *string, note string) (paid *uuid.UUID, amount decimal.Decimal, err error) {
	l, err := holdLoan(ctx, tx, id, nil)
	if err != nil {
		return nil, amount, err
	}
	if was != nil {
		if _, err := m.takeBack(ctx, tx, c, l, *was, "Another answer of the insurer", nil, true); err != nil {
			return nil, amount, err
		}
	}
	if text == nil {
		return nil, amount, nil
	}
	if amount, err = l.asked(*text, "paid"); err != nil {
		return nil, amount, err
	}
	p, kind, err := l.estate(amount, c.BusinessDate, "paid")
	if err != nil {
		return nil, amount, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return nil, amount, err
	}
	move, err := uuid.NewV7()
	if err != nil {
		return nil, amount, err
	}
	if err := l.adds(ctx, tx, c, move, p.event); err != nil {
		return nil, amount, err
	}
	bank, err := l.line(l.books.FundSource, amount.Neg())
	if err != nil {
		return nil, amount, err
	}
	if err := m.settles(ctx, tx, c, l, move, p.is, paidIn(p.was), movement{kind: kind, amount: amount, note: note}, func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if err != nil {
			return uuid.Nil, err
		}
		b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.insurer", SourceID: l.id, Office: l.office, Comment: note, Lines: append(lines, bank)})
		return b.ID, err
	}); err != nil {
		return nil, amount, err
	}
	return &move, amount, l.told(ctx, tx, c, "Paid by the insurer", map[string]any{"amount": l.words(amount)})
}

// FromEstate pays a loan with the savings of the client who died.
func (m *Module) FromEstate(ctx context.Context, tx pgx.Tx, c change.Record, id, account uuid.UUID, text string) (decimal.Decimal, error) {
	l, err := holdLoan(ctx, tx, id, nil)
	if err != nil {
		return decimal.Zero, err
	}
	amount, err := l.asked(text, "amount")
	if err != nil {
		return amount, err
	}
	p, kind, err := l.estate(amount, c.BusinessDate, "amount")
	if err != nil {
		return amount, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return amount, err
	}
	if err := m.takes(ctx, tx, c, l, p, account, kind, "Paid with the savings of the client who died", nil, true); err != nil {
		return amount, onAccount(err, "account_id")
	}
	return amount, l.told(ctx, tx, c, "Payment with the savings of the client who died", map[string]any{"amount": l.words(amount), "account": account})
}

// estate works out a payment for a loan that stopped. All of it ends the loan.
func (l *loan) estate(amount decimal.Decimal, today day.Date, field string) (p pay, kind coreapi.LoanMovementKind, err error) {
	if l.status != coreapi.LoanRuns {
		return p, kind, errOver
	}
	s, err := l.ending(today)
	if err != nil {
		return p, kind, err
	}
	what := coreapi.LoanPays
	switch amount.Cmp(s.Total) {
	case 0:
		what, kind = coreapi.LoanCloses, coreapi.LoanClosing
	case 1:
		return p, kind, httpapi.Wrong(field, "too_much", "only "+l.words(s.Total)+" is left to pay")
	default:
		kind = coreapi.LoanPayment
	}
	p, err = l.tries(what, today, today, amount, "")
	var why httpapi.Problem
	if errors.As(err, &why) && field != "amount" {
		return p, kind, problem(why.Code, why.Message)
	}
	return p, kind, err
}

// Stopped is a loan of a client who died.
type Stopped struct {
	On   day.Date
	Owed string
	Runs bool
	// Places are the digits of the currency.
	Places int32
	Over   Owing // for its guarantors
}

// StoppedLoans says how some loans of clients who died stand.
func StoppedLoans(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Stopped, error) {
	list, err := readLoans(ctx, q, `WHERE a.id = ANY($1)`, ids)
	out := map[uuid.UUID]Stopped{}
	for _, l := range list {
		s := Stopped{Owed: l.text(l.owed), Runs: l.status == coreapi.LoanRuns, Places: int32(l.currency.Decimals()), Over: Owing{ID: l.id, Client: l.client, Application: l.application}}
		if s.On = l.paidOn; l.stopped != nil {
			s.On = *l.stopped
		}
		out[l.id] = s
	}
	return out, err
}

// Guarantee is a running loan of somebody else that a client stands for.
type Guarantee struct {
	Loan, Client uuid.UUID
	Number       string
}

func Guarantees(ctx context.Context, q database.Querier, client uuid.UUID) ([]Guarantee, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT l.id, l.client_id, l.number FROM loans.guarantor g JOIN loans.account l ON l.application_id = g.application_id WHERE g.client_id = $1 AND g.answer = 'yes' AND l.status = 'active' ORDER BY l.id LIMIT 50`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Guarantee])
}
