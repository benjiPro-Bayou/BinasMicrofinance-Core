package products

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// LoansBrought makes the contracts of loans that ran in another system before.
// The product is read once for all of them.
type LoansBrought struct {
	From  LoanFrom
	Books LoanBooks
	Flat  bool
	l     loan
	on    day.Date
}

// ToBring is what the other system knew of a loan.
type ToBring struct {
	Agreed    decimal.Decimal // the whole loan
	Principal decimal.Decimal // of it, what is not due yet
	Rate      decimal.Decimal // percent for one year
	Count     int             // payments that are not due yet; zero when all is due
	First     day.Date
	Move      calculation.Move
	// Payment is principal and interest of each payment, or only the principal
	// when the product has equal parts of it. Zero: it is worked out.
	Payment      decimal.Decimal
	OnlyInterest int // payments without principal that are still to come
	// FlatInterest is the interest to come, for a product with flat interest.
	FlatInterest decimal.Decimal
}

func LoansToBring(ctx context.Context, q database.Querier, id uuid.UUID, on day.Date) (p LoansBrought, err error) {
	p.on = on
	if p.l, p.From, err = loanOf(ctx, q, id, 0, on); err != nil {
		return p, err
	}
	p.Flat = p.l.c.text("method") == "flat"
	p.Books, err = LoanBooksOf(ctx, q, id, p.From.Version, on)
	return p, err
}

// Contract gives the rest of a loan. What the product asks of a new loan does
// not count, and what happens at the start of one is over.
func (p LoansBrought) Contract(t ToBring) (calculation.Contract, error) {
	ask := LoanAsk{Amount: t.Agreed, Count: max(t.Count, 1), Rate: nil, Paid: p.on, First: t.First, Move: t.Move}
	if t.Count == 0 {
		ask.First = p.on.Add(1)
	}
	c, err := p.l.contract(ask)
	if err != nil {
		return c, err
	}
	x := &c.Terms.Loan
	x.Principal, x.Rate, x.GracePrincipal, x.GraceInterest, x.InterestFree = t.Principal, t.Rate, t.OnlyInterest, 0, 0
	x.Balloon, x.Down, x.Step, x.StepEvery = decimal.Zero, decimal.Zero, decimal.Zero, 0
	if x.FlatInterest = t.FlatInterest; x.Flat && x.FlatInterest.IsZero() {
		x.Rate = decimal.Zero
	}
	if p.l.c.text("amortization") == "interest" {
		x.GracePrincipal = max(t.Count-1, 0)
	}
	if !x.Flat && !x.AtTheEnd {
		x.Fixed = t.Payment
	}
	r := calculation.Rounding{Decimals: x.Decimals, HalfEven: x.HalfEven}
	for n := range c.Terms.Fees {
		f := &c.Terms.Fees[n]
		switch {
		case f.When != calculation.EachInstallment:
			f.Of, f.Amount, f.Percent, f.How = calculation.NothingElse, decimal.Zero, decimal.Zero, calculation.PaidApart
		case f.Of == calculation.Amount: // of the whole loan, not of the rest
			f.Of, f.Amount = calculation.NothingElse, clamp(r.Percent(t.Agreed, f.Percent), f.Least, f.Most)
		}
	}
	if share := r.Percent(t.Agreed, c.Penalty.MostPercent); share.IsPositive() {
		if c.Penalty.Most.IsZero() || share.LessThan(c.Penalty.Most) {
			c.Penalty.Most = share
		}
		c.Penalty.MostPercent = decimal.Zero
	}
	return c, nil
}
