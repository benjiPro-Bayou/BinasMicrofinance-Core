package calculation

import (
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Dividend is what an institution pays for shares over a time.
type Dividend struct {
	From, Until day.Date        // the day after the last one
	Each        decimal.Decimal // for one share held all the time, or empty ...
	Pool        decimal.Decimal // ... and this whole amount is paid out
	Taxes       []decimal.Decimal
	Rounding    Rounding
}

type Payout struct {
	ShareDays int64
	Gross     decimal.Decimal
	Taxes     []decimal.Decimal
	Tax       decimal.Decimal
	Net       decimal.Decimal
}

// ShareDays counts a share once for every day on which it is held. Shares
// count from the day they are bought and no longer on the day they are given
// back. Movements hold numbers of shares.
func (d Dividend) ShareDays(movements []Movement) (int64, error) {
	all := decimal.Zero
	for _, m := range movements {
		from := m.Date
		if from.Before(d.From) {
			from = d.From
		}
		if !m.Amount.IsInteger() {
			return 0, errTerms
		}
		if from.Before(d.Until) {
			all = all.Add(m.Amount.Mul(whole(DaysBetween(from, d.Until))))
		}
	}
	if all.IsNegative() || !all.BigInt().IsInt64() {
		return 0, errTerms
	}
	return all.IntPart(), nil
}

// Pay gives the dividend of each holder. The parts of a pool add up to the
// pool; a rate for one share is rounded for each holder.
func (d Dividend) Pay(shareDays []int64) ([]Payout, error) {
	if !d.From.Before(d.Until) || d.Each.IsPositive() == d.Pool.IsPositive() || d.Each.IsNegative() || d.Pool.IsNegative() {
		return nil, errTerms
	}
	days, weights := whole(DaysBetween(d.From, d.Until)), make([]decimal.Decimal, len(shareDays))
	for n, s := range shareDays {
		if s < 0 {
			return nil, errTerms
		}
		weights[n] = decimal.NewFromInt(s)
	}
	gross := weights
	if d.Pool.IsPositive() {
		var err error
		if gross, err = d.Rounding.Share(d.Pool, weights); err != nil {
			return nil, err
		}
	}
	out := make([]Payout, len(shareDays))
	for n, g := range gross {
		if d.Each.IsPositive() {
			g = d.Rounding.Divide(d.Each.Mul(g), days)
		}
		p := Payout{ShareDays: shareDays[n], Gross: g}
		p.Taxes, p.Tax = d.Rounding.Taxes(g, d.Taxes)
		p.Net = g.Sub(p.Tax)
		out[n] = p
	}
	return out, nil
}
