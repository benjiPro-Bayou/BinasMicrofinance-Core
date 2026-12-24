// Package calculation works out interest and payments. It knows no database
// and no product: everything comes in as terms. Piece 1K holds the first part,
// for the test of a product; piece 2A adds the rest and the known results of
// an accountant.
package calculation

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// places is how exactly numbers are kept inside a calculation. Money is
// rounded only where it is charged.
const places = 24

var (
	hundred = decimal.NewFromInt(100)
	one     = decimal.NewFromInt(1)
)

type Unit string

const (
	Days   Unit = "days"
	Weeks  Unit = "weeks"
	Months Unit = "months"
)

// Loan holds the terms of a loan that is paid out on one day.
type Loan struct {
	Principal decimal.Decimal
	Rate      decimal.Decimal // percent for one year
	Count     int
	Every     int
	Unit      Unit
	Paid      day.Date // out to the client
	// EqualPrincipal: each installment pays back the same part of the loan.
	// Otherwise all installments are equal.
	EqualPrincipal bool
	Flat           bool // interest on the whole loan until the end
	// YearDays is 360 or 365, or 0 for the real length of the year.
	YearDays int
	// EvenMonths counts each month with 30 days, so twelve months are a year.
	EvenMonths bool
	Decimals   int32
	// Multiple rounds an installment, for example to 10.00. Zero: not.
	Multiple decimal.Decimal
}

type Installment struct {
	Number    int
	Due       day.Date
	Principal decimal.Decimal
	Interest  decimal.Decimal
	Left      decimal.Decimal // principal after this payment
}

func (i Installment) Total() decimal.Decimal { return i.Principal.Add(i.Interest) }

var errTerms = errors.New("calculation: these terms make no loan")

// Schedule gives the installments. The last one takes what rounding left.
func Schedule(l Loan) ([]Installment, error) {
	if !l.Principal.IsPositive() || l.Rate.IsNegative() || l.Count < 1 || l.Every < 1 || l.Decimals < 0 {
		return nil, errTerms
	}
	dues, shares := make([]day.Date, l.Count), make([]decimal.Decimal, l.Count)
	from := l.Paid
	for n := range l.Count {
		dues[n] = After(l.Paid, (n+1)*l.Every, l.Unit)
		shares[n] = l.Rate.Div(hundred).Mul(l.yearPart(from, dues[n])).Round(places)
		from = dues[n]
	}
	round := func(d decimal.Decimal) decimal.Decimal {
		if l.Multiple.IsPositive() {
			return d.DivRound(l.Multiple, 0).Mul(l.Multiple)
		}
		return d.Round(l.Decimals)
	}
	count := decimal.NewFromInt(int64(l.Count))
	out := make([]Installment, l.Count)

	if l.Flat {
		whole := decimal.Zero
		for _, s := range shares {
			whole = whole.Add(l.Principal.Mul(s))
		}
		whole = whole.Round(l.Decimals)
		left, interest := l.Principal, whole
		part := whole.DivRound(count, l.Decimals)
		payment := round(l.Principal.Add(whole).DivRound(count, places))
		if l.EqualPrincipal {
			payment = round(l.Principal.DivRound(count, places)).Add(part)
		}
		for n := range out {
			i := Installment{Number: n + 1, Due: dues[n], Interest: part, Principal: payment.Sub(part)}
			if n == l.Count-1 {
				i.Interest, i.Principal = interest, left
			}
			i.Principal = decimal.Max(decimal.Min(i.Principal, left), decimal.Zero)
			interest, left = interest.Sub(i.Interest), left.Sub(i.Principal)
			i.Left = left
			out[n] = i
		}
		return out, nil
	}

	payment := decimal.Zero
	if !l.EqualPrincipal {
		// The payment whose value today, over all due dates, is the loan.
		factor, sum := one, decimal.Zero
		for _, s := range shares {
			factor = factor.DivRound(one.Add(s), places)
			sum = sum.Add(factor)
		}
		payment = round(l.Principal.DivRound(sum, places))
	}
	part := round(l.Principal.DivRound(count, places))
	left := l.Principal
	for n := range out {
		i := Installment{Number: n + 1, Due: dues[n], Interest: left.Mul(shares[n]).Round(l.Decimals), Principal: part}
		if !l.EqualPrincipal {
			i.Principal = payment.Sub(i.Interest)
		}
		if n == l.Count-1 {
			i.Principal = left
		}
		i.Principal = decimal.Max(decimal.Min(i.Principal, left), decimal.Zero)
		left = left.Sub(i.Principal)
		i.Left = left
		out[n] = i
	}
	return out, nil
}

// yearPart says which part of a year lies between two days.
func (l Loan) yearPart(from, to day.Date) decimal.Decimal {
	if l.EvenMonths && l.Unit == Months {
		return decimal.NewFromInt(int64(l.Every)).DivRound(decimal.NewFromInt(12), places)
	}
	return YearPart(from, to, l.YearDays)
}

// YearPart counts the real days between two dates over a year of 360 or 365
// days, or, with 0, over the year in which each day lies.
func YearPart(from, to day.Date, yearDays int) decimal.Decimal {
	if yearDays > 0 {
		return decimal.NewFromInt(int64(DaysBetween(from, to))).DivRound(decimal.NewFromInt(int64(yearDays)), places)
	}
	sum := decimal.Zero
	for from.Before(to) {
		year := moment(from).Year()
		first, _ := day.Parse(time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
		end := to
		if first.Before(to) {
			end = first
		}
		length := 365
		if time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).YearDay() == 366 {
			length = 366
		}
		sum = sum.Add(decimal.NewFromInt(int64(DaysBetween(from, end))).DivRound(decimal.NewFromInt(int64(length)), places))
		from = end
	}
	return sum
}

func moment(d day.Date) time.Time {
	t, _ := time.Parse(time.DateOnly, d.String())
	return t
}

func DaysBetween(from, to day.Date) int {
	return int(moment(to).Sub(moment(from)).Hours() / 24)
}

// After gives a later day. A month after 31 January is the last of February.
func After(from day.Date, count int, unit Unit) day.Date {
	switch unit {
	case Days:
		return from.Add(count)
	case Weeks:
		return from.Add(7 * count)
	}
	t := moment(from)
	first := time.Date(t.Year(), t.Month()+time.Month(count), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	d, _ := day.Parse(first.AddDate(0, 0, min(t.Day(), last)-1).Format(time.DateOnly))
	return d
}
