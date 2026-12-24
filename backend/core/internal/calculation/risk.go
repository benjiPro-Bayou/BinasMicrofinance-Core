package calculation

import (
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Spread gives how much of a fee is income until a day, when it is earned over
// the life of a loan. The amounts of all days add up to the fee.
func Spread(fee decimal.Decimal, from, until, on day.Date, r Rounding) (decimal.Decimal, error) {
	if !from.Before(until) {
		return decimal.Zero, errTerms
	}
	days, all := DaysBetween(from, on), DaysBetween(from, until)
	return r.Divide(fee.Mul(whole(min(max(days, 0), all))), whole(all)), nil
}

// Group is a range of late days, with what the authority wants to be put aside.
type Group struct {
	Name string
	From int
	Rate decimal.Decimal // percent
}

// GroupOf finds the group of a loan. Groups go from few late days to many.
func GroupOf(groups []Group, late int) (Group, error) {
	for n := len(groups) - 1; n >= 0; n-- {
		if late >= groups[n].From && (n == 0 || groups[n-1].From < groups[n].From) {
			return groups[n], nil
		}
	}
	return Group{}, errTerms
}

// Provision is what the rule of the authority puts aside for one loan.
// SecurityShare is how many percent of the value of a security count.
func (g Group) Provision(left, security, securityShare decimal.Decimal, r Rounding) decimal.Decimal {
	risk := decimal.Max(left.Sub(security.Mul(securityShare).Shift(-2)), decimal.Zero)
	return r.Percent(risk, g.Rate)
}

// Exposure is one loan in a list of loans.
type Exposure struct {
	Left decimal.Decimal // the whole principal, not only the late part
	Late int
}

// AtRisk is the principal of all loans that are late for more than so many
// days, and its percentage of all loans.
func AtRisk(loans []Exposure, days int) (amount, percent decimal.Decimal) {
	all := decimal.Zero
	for _, l := range loans {
		if all = all.Add(l.Left); l.Late > days {
			amount = amount.Add(l.Left)
		}
	}
	if all.IsPositive() {
		percent = Rounding{Decimals: 2}.Divide(amount.Mul(hundred), all)
	}
	return amount, percent
}

// Stages of IFRS 9. Thirty and ninety days are the usual limits.
type Stages struct{ Two, Three int }

// Of gives the stage. Worse: something else than late days says that the risk
// grew, such as changed terms. Lost: the client will not pay.
func (s Stages) Of(late int, worse, lost bool) int {
	switch {
	case lost || late >= s.Three:
		return 3
	case worse || late >= s.Two:
		return 2
	}
	return 1
}

// Loss holds what is expected of loans of one kind.
type Loss struct {
	// Default is how many percent of the loans that are still good fail in
	// the first year, the second year and so on. The last one goes on.
	Default []decimal.Decimal
	// Given is how many percent are lost when a loan fails.
	Given decimal.Decimal
	// Rate is the effective interest rate, which makes a later loss smaller.
	Rate decimal.Decimal
}

// Expected gives the expected credit loss. Left holds what the client will owe
// at the start of each year from now on. A loss counts at the end of its year.
// Stage 1 looks one year ahead, stage 2 until the end of the loan, and in
// stage 3 the loan has failed already.
func (l Loss) Expected(stage int, left []decimal.Decimal, r Rounding) (decimal.Decimal, error) {
	if stage < 1 || stage > 3 || len(left) == 0 || len(l.Default) == 0 && stage < 3 || l.Given.IsNegative() || l.Given.GreaterThan(hundred) || l.Rate.IsNegative() {
		return decimal.Zero, errTerms
	}
	if stage == 3 {
		return r.Percent(left[0], l.Given), nil
	}
	if stage == 1 {
		left = left[:1]
	}
	good, worth, sum := one, one, decimal.Zero
	year := one.Add(l.Rate.Shift(-2))
	for n, owed := range left {
		fails := l.Default[min(n, len(l.Default)-1)].Shift(-2)
		if fails.IsNegative() || fails.GreaterThan(one) || owed.IsNegative() {
			return decimal.Zero, errTerms
		}
		worth = worth.DivRound(year, places)
		sum = sum.Add(owed.Mul(good).Mul(fails).Mul(worth).Round(places))
		good = good.Mul(one.Sub(fails)).Round(places)
	}
	return r.Percent(sum, l.Given), nil
}
