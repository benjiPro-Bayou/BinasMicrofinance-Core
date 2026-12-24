package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// CreditLine is money that a client can use, pay back and use again. Interest
// runs on what is used, day by day. An overdraft on a savings account is part
// of Rule; this is a line with a bill.
type CreditLine struct {
	Limit decimal.Decimal
	// Rule counts interest on what is used. It is billed when the rule posts,
	// and is part of the line from then on.
	Rule Rule
	// The smallest payment: a percentage of what is used, with all interest,
	// what the last bill left open and what is above the limit; at least
	// Least, but never more than all.
	LeastPercent decimal.Decimal
	Least        decimal.Decimal
	Days         int // to pay a bill
}

type Bill struct {
	Date     day.Date
	Used     decimal.Decimal // with the interest
	Interest decimal.Decimal
	Tax      decimal.Decimal
	Late     decimal.Decimal // that the last bill left open
	Smallest decimal.Decimal
	Due      day.Date
}

// Bills goes through all days. Movements above zero are money that the client
// used, below zero what came back. It gives the bills, what is earned since
// the last one, what is used, and what can still be used.
func (c CreditLine) Bills(first, until day.Date, movements []Movement) (bills []Bill, e Earned, used, free decimal.Decimal, err error) {
	rule := c.Rule
	taxes := rule.Taxes
	rule.Taxes, rule.PaidOut = nil, false // the client pays the tax on top
	if c.Limit.IsNegative() || c.LeastPercent.IsNegative() || c.LeastPercent.GreaterThan(hundred) || c.Least.IsNegative() || c.Days < 0 || slices.ContainsFunc(taxes, decimal.Decimal.IsNegative) {
		return nil, e, used, free, errTerms
	}
	movements = slices.Clone(movements)
	slices.SortStableFunc(movements, func(a, b Movement) int { return DaysBetween(b.Date, a.Date) })
	// The tax of a bill is used money like the interest, so each bill is put
	// between the movements before the next one is counted.
	for {
		var list []Posting
		if list, e, used, err = Statement([]Version{{first, rule}}, first, until, movements); err != nil {
			return nil, e, used, free, err
		}
		if len(list) == len(bills) {
			break
		}
		p := list[len(bills)]
		_, tax := c.Rule.Rounding.Taxes(p.Interest, taxes)
		b := Bill{Date: p.Date, Used: p.Balance.Add(tax), Interest: p.Interest, Tax: tax, Due: p.Date.Add(c.Days)}
		if n := len(bills); n > 0 {
			last := bills[n-1]
			paid := decimal.Zero
			for _, m := range movements {
				if m.Amount.IsNegative() && !m.Date.Before(last.Date) && m.Date.Before(p.Date) {
					paid = paid.Sub(m.Amount)
				}
			}
			b.Late = decimal.Max(last.Smallest.Sub(paid), decimal.Zero)
		}
		money := decimal.Max(b.Used.Sub(b.Interest).Sub(b.Tax).Sub(b.Late), decimal.Zero)
		part := c.Rule.Rounding.Percent(money, c.LeastPercent)
		if above := b.Used.Sub(c.Limit); above.GreaterThan(part) {
			part = above
		}
		b.Smallest = decimal.Max(part.Add(b.Interest).Add(b.Tax).Add(b.Late), c.Least)
		b.Smallest = decimal.Max(decimal.Min(b.Smallest, b.Used), decimal.Zero)
		bills = append(bills, b)
		if tax.IsPositive() {
			at := slices.IndexFunc(movements, func(m Movement) bool { return !m.Date.Before(p.Date) })
			if at < 0 {
				at = len(movements)
			}
			movements = slices.Insert(movements, at, Movement{p.Date, tax})
		}
	}
	if n := len(bills); n > 0 && bills[n-1].Date == until {
		used = bills[n-1].Used
	}
	return bills, e, used, decimal.Max(c.Limit.Sub(used), decimal.Zero), nil
}
