package calculation

import (
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Brought is a loan that ran in another system before. Its contract begins on
// the day on which it came: Terms.Loan has the principal that was not due yet
// and the payments that were still to come. Nothing to come: no principal.
type Brought struct {
	Dues []Arrear // what was due and not paid, the oldest first
	// Accrued is interest of the days before, which comes with the next
	// payment. With flat interest it is a part of FlatInterest.
	Accrued decimal.Decimal
	Held    decimal.Decimal // of the client, for the next payments
}

// Arrear is one payment that was due before the loan came.
type Arrear struct {
	On day.Date
	Amounts
}

func (b *Brought) valid(l Loan) bool {
	if b == nil {
		return true
	}
	if b.Accrued.IsNegative() || b.Held.IsNegative() || len(b.Dues) > 0 && b.Held.IsPositive() || l.Principal.IsZero() && (len(b.Dues) == 0 || b.Accrued.IsPositive()) {
		return false
	}
	for n, d := range b.Dues {
		for _, k := range kinds {
			if d.of(k).IsNegative() {
				return false
			}
		}
		if !d.Total().IsPositive() || l.Paid.Before(d.On) || n > 0 && d.On.Before(b.Dues[n-1].On) {
			return false
		}
	}
	return true
}

// start makes the plan, and takes over what another system had.
func (s *run) start() (err error) {
	loan, b := s.c.Terms.loan(), s.c.Brought
	if b == nil {
		s.p, err = plan(loan, decimal.Zero)
		return err
	}
	// They do not count as payments of this plan, so changes is below that of it.
	for n, a := range b.Dues {
		_, tax := s.r.Taxes(a.Penalty, s.c.Penalty.Taxes)
		s.state.Dues = append(s.state.Dues, Due{Number: n + 1, On: a.On, Amounts: a.Amounts, changes: -1, planned: a.Interest, once: a.Penalty, fined: DaysBetween(a.On, s.at) > s.c.Penalty.After, penaltyTax: tax})
		s.total = s.total.Add(a.Penalty)
	}
	s.number, s.carried, s.state.Held = len(b.Dues), b.Accrued, b.Held
	if loan.Principal.IsZero() {
		s.p = &planner{l: loan, next: 1} // it is over: all is due
		return nil
	}
	waiting := b.Accrued
	if loan.Flat {
		waiting = decimal.Zero
	}
	s.p, err = plan(loan, waiting)
	return err
}
