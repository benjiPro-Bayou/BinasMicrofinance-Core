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

// Loan holds the terms of a loan. What is empty does not count.
type Loan struct {
	Principal decimal.Decimal // all that is paid out, also later
	Rate      decimal.Decimal // percent for one year
	Count     int
	Every     int
	Unit      Unit
	Paid      day.Date // out to the client
	// EqualPrincipal: each installment pays back the same part of the loan.
	// Otherwise all installments are equal.
	EqualPrincipal bool
	Flat           bool // interest on the whole loan until the end
	// FlatInterest is all interest of a flat loan when it is known already.
	FlatInterest decimal.Decimal
	// YearDays is 360 or 365, or 0 for the real length of the year.
	YearDays int
	// EvenMonths counts each month with 30 days, so twelve months are a year.
	EvenMonths bool
	Decimals   int32
	HalfEven   bool
	// Multiple rounds an installment, for example to 10.00. Zero: not.
	Multiple decimal.Decimal

	// Later parts of the loan. Interest runs only on what is paid out, and the
	// installments grow with each part.
	Later []Movement
	// Dates in place of Count and Every; Dating makes them.
	Dates []DueDate
	// NominalInterest: a payment that moves for a day off costs the same.
	// Otherwise interest runs to the day on which it is really due.
	NominalInterest bool
	// Rates that begin later: a base rate that moves, or a lower rate at the
	// start. Each one changes the installments from its day on.
	Rates []RateChange

	// Step lets installments grow by a percentage, or fall when it is below
	// zero, after every StepEvery installments.
	Step      decimal.Decimal
	StepEvery int
	// Balloon is paid with the last installment, on top of it.
	Balloon decimal.Decimal
	// Fixed is an agreed installment, or, with EqualPrincipal, an agreed part.
	// The loan ends when it is paid, and Count is the largest number.
	Fixed decimal.Decimal
	// Own is an agreed payment for each installment except the last.
	Own []decimal.Decimal
	// AtTheEnd: nothing is paid before the last date. Interest is added up for
	// each period.
	AtTheEnd bool
	// Compound: interest that waits for its payment earns interest too.
	Compound bool

	// For so many of the first installments:
	GracePrincipal int // only interest is paid
	GraceInterest  int // interest waits for the next installment after them
	InterestFree   int // there is no interest at all
	// Down is paid back on the day of the payout.
	Down decimal.Decimal
}

type RateChange struct {
	From day.Date
	Rate decimal.Decimal // percent for one year
}

func (l Loan) rounding() Rounding { return Rounding{l.Decimals, l.HalfEven} }

func (l Loan) count() count {
	return count{l.YearDays, l.EvenMonths && l.Unit == Months}
}

type Installment struct {
	Number    int // zero is the down payment
	Due       day.Date
	Principal decimal.Decimal
	Interest  decimal.Decimal
	Fees      decimal.Decimal
	Tax       decimal.Decimal
	Left      decimal.Decimal // principal after this payment
}

func (i Installment) Total() decimal.Decimal {
	return i.Principal.Add(i.Interest).Add(i.Fees).Add(i.Tax)
}

var (
	errTerms = errors.New("calculation: these terms are not possible")
	// errTooLittle: a payment that must pay everything does not, or a waiver is
	// larger than what is open.
	errTooLittle = errors.New("calculation: the amount does not fit")
)

// Schedule gives the installments. The last one takes what rounding left. A
// loan that is paid back sooner, because of rounding or of an agreed
// installment, has fewer.
func Schedule(l Loan) ([]Installment, error) {
	p, err := plan(l, decimal.Zero)
	if err != nil {
		return nil, err
	}
	return p.rest()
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
