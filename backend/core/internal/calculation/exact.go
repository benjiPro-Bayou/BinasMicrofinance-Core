package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Rounding is how a currency rounds. A value exactly in the middle goes away
// from zero, or, with HalfEven, to the even neighbour.
type Rounding struct {
	Decimals int32
	HalfEven bool
}

func (r Rounding) Round(d decimal.Decimal) decimal.Decimal {
	if r.HalfEven {
		return d.RoundBank(r.Decimals)
	}
	return d.Round(r.Decimals)
}

// Divide rounds the exact result of a division once. A division that is cut
// somewhere first can turn 0.005 into 0.00499 and lose a cent.
func (r Rounding) Divide(a, b decimal.Decimal) decimal.Decimal {
	q, rest := a.QuoRem(b, r.Decimals)
	step := decimal.New(1, -r.Decimals)
	twice, whole := rest.Abs().Mul(decimal.NewFromInt(2)), b.Abs().Mul(step)
	up := twice.GreaterThan(whole)
	if twice.Equal(whole) {
		up = !r.HalfEven || !q.Shift(r.Decimals).Mod(decimal.NewFromInt(2)).IsZero()
	}
	switch {
	case !up:
		return q
	case a.Sign()*b.Sign() < 0:
		return q.Sub(step)
	}
	return q.Add(step)
}

// Percent takes a percentage of an amount.
func (r Rounding) Percent(of, percent decimal.Decimal) decimal.Decimal {
	return r.Round(of.Mul(percent).Shift(-2))
}

// Taxes works out each tax by itself, so each one is a line of its own.
func (r Rounding) Taxes(on decimal.Decimal, percents []decimal.Decimal) (each []decimal.Decimal, all decimal.Decimal) {
	each = make([]decimal.Decimal, len(percents))
	for n, p := range percents {
		each[n] = r.Percent(on, p)
		all = all.Add(each[n])
	}
	return each, all
}

// Share splits an amount by weights. Every part is rounded down, and the units
// that are left go to the largest remainders, so nothing is lost or made.
func (r Rounding) Share(amount decimal.Decimal, weights []decimal.Decimal) ([]decimal.Decimal, error) {
	all := decimal.Zero
	for _, w := range weights {
		if w.IsNegative() {
			return nil, errTerms
		}
		all = all.Add(w)
	}
	if !all.IsPositive() || amount.IsNegative() || !amount.Equal(amount.Round(r.Decimals)) {
		return nil, errTerms
	}
	out, rests, order := make([]decimal.Decimal, len(weights)), make([]decimal.Decimal, len(weights)), make([]int, len(weights))
	left := amount
	for n, w := range weights {
		out[n], rests[n] = amount.Mul(w).QuoRem(all, r.Decimals)
		left, order[n] = left.Sub(out[n]), n
	}
	slices.SortStableFunc(order, func(a, b int) int { return rests[b].Cmp(rests[a]) })
	step := decimal.New(1, -r.Decimals)
	for n := 0; left.IsPositive(); n++ {
		out[order[n]], left = out[order[n]].Add(step), left.Sub(step)
	}
	return out, nil
}

// count is a way to count days. A part of a year is a whole number of units
// over the units of a year, so it is exact until the money is rounded.
type count struct {
	// yearDays is 360 or 365, or 0 for the real length of each year.
	yearDays int
	// even: every month has 30 days and every year 360 (30E/360).
	even bool
}

func (c count) valid() bool {
	return c.even || c.yearDays == 0 || c.yearDays == 360 || c.yearDays == 365
}

// year gives the units of one year.
func (c count) year() int {
	switch {
	case c.even:
		return 360
	case c.yearDays == 0:
		return 365 * 366
	}
	return c.yearDays
}

// units counts from one day up to another. The later day is not in it.
func (c count) units(from, to day.Date) int {
	switch {
	case c.even:
		return evenDay(to) - evenDay(from)
	case c.yearDays > 0:
		return DaysBetween(from, to)
	}
	return realDay(to) - realDay(from)
}

func evenDay(d day.Date) int {
	t := moment(d)
	return 360*t.Year() + 30*int(t.Month()) + min(t.Day(), 30)
}

// realDay gives a day of an ordinary year 366 units and one of a leap year 365.
func realDay(d day.Date) int {
	t := moment(d)
	weight := 366
	if t.Year()%4 == 0 && (t.Year()%100 != 0 || t.Year()%400 == 0) {
		weight = 365
	}
	return 365*366*t.Year() + weight*(t.YearDay()-1)
}

func whole(n int) decimal.Decimal { return decimal.NewFromInt(int64(n)) }
