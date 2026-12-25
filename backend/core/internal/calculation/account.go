package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Basis is the balance that earns interest.
type Basis string

const (
	EachDay Basis = "daily"   // the balance at the end of each day
	Average Basis = "average" // the average of all days of the period
	Lowest  Basis = "lowest"  // the lowest balance at the end of a day in the period
)

// Band gives a rate to the balance from an amount on, up to the next band.
type Band struct {
	From decimal.Decimal
	Rate decimal.Decimal // percent for one year
}

// Rule says how an account earns. The day end uses it one day after the other,
// and a correction goes through all days again. Both are the same steps, so
// they come to the same cent.
type Rule struct {
	Bands []Band // from zero upwards; one band is one rate for all
	// InParts: each part of the balance earns the rate of its own band.
	// Otherwise the whole balance earns the rate of the band it reaches.
	InParts bool
	Basis   Basis
	Least   decimal.Decimal // less than this earns nothing
	// Compounded: how often earned interest earns interest itself.
	Compounded Period
	// Posted: how often interest is paid into the account. AtTheEnd: only
	// when the account is closed.
	Posted Period
	// Calendar: periods end with the month, the quarter and the year of the
	// calendar. Otherwise they are counted from the first day of the account.
	Calendar bool
	// PaidOut: interest goes to another account and does not stay here.
	PaidOut       bool
	YearDays      int  // 360, 365, or 0 for the real length of the year
	EvenMonths    bool // every month has 30 days (30E/360)
	Taxes         []decimal.Decimal
	OverdraftRate decimal.Decimal // percent for one year on what is below zero
	Rounding      Rounding
}

func (r Rule) count() count { return count{r.YearDays, r.EvenMonths} }

func (r Rule) valid() bool {
	for n, b := range r.Bands {
		if b.Rate.IsNegative() || n == 0 && !b.From.IsZero() || n > 0 && !b.From.GreaterThan(r.Bands[n-1].From) {
			return false
		}
	}
	return len(r.Bands) > 0 && r.count().valid() && !r.Least.IsNegative() && !r.OverdraftRate.IsNegative() && r.Rounding.Decimals >= 0 &&
		slices.Contains([]Basis{EachDay, Average, Lowest}, r.Basis) &&
		slices.Contains([]Period{Daily, Monthly, Quarterly, Yearly, AtTheEnd}, r.Posted) &&
		slices.Contains([]Period{Daily, Monthly, Quarterly, Yearly, AtTheEnd}, r.Compounded) &&
		!slices.ContainsFunc(r.Taxes, decimal.Decimal.IsNegative)
}

// Earned is what an account has earned since the last posting. It is one row
// for each account. All its numbers are kept exactly as they are.
type Earned struct {
	Began   day.Date // the first day of the account
	Through day.Date // all days before this one are counted
	// Interest that earns interest already, but is not posted.
	Inside decimal.Decimal
	// Brought was earned in another system and is not posted. It begins to earn
	// interest itself when the next such period begins.
	Brought decimal.Decimal
	// Since interest last began to earn interest:
	Numbers decimal.Decimal // balance times percent times units of time
	Days    int
	Units   int
	Sum     decimal.Decimal // balance times units, for the average
	Lowest  decimal.Decimal
	// Of the overdraft, since the last posting.
	Overdrawn decimal.Decimal
	// What the ledger has already of this period.
	Booked, BookedOverdraft decimal.Decimal
}

func Begin(first day.Date) Earned { return Earned{Began: first, Through: first} }

// Arrive is the beginning of an account that comes from another system on a
// later day, with what it had earned there. When a period begins on that day,
// this earns interest from now on.
func (r Rule) Arrive(began, on day.Date, earned decimal.Decimal) Earned {
	e := Earned{Began: began, Through: on}
	if began.Before(on) && r.ends(r.Compounded, e) {
		e.Inside = earned
	} else {
		e.Brought = earned
	}
	e.Booked, _ = r.total(e)
	return e
}

// Counted is what some days bring. The day end books it.
type Counted struct {
	Interest  decimal.Decimal // to add to the interest that the institution owes
	Overdraft decimal.Decimal // to add to the interest that the client owes
	Posting   *Posting        // when a period ended with the last of these days
}

// Day counts the next day with its balance at the end of the day. The amounts
// of all days add up to the posting, because each is the difference between
// two rounded totals. With the lowest balance or the average an amount can be
// negative.
func (r Rule) Day(e Earned, balance decimal.Decimal) (Earned, Counted, error) {
	if !r.valid() {
		return e, Counted{}, errTerms
	}
	e, c := r.stretch(e, balance, e.Through.Add(1))
	return e, c, nil
}

// Close posts what is earned until now, for example when an account is closed.
func (r Rule) Close(e Earned, balance decimal.Decimal) (Earned, Posting, error) {
	if !r.valid() {
		return e, Posting{}, errTerms
	}
	e, p := r.post(e, balance)
	return e, p, nil
}

// stretch counts days with one balance. No period may end inside of them.
func (r Rule) stretch(e Earned, balance decimal.Decimal, to day.Date) (Earned, Counted) {
	units := r.count().units(e.Through, to)
	saved := decimal.Max(balance, decimal.Zero)
	if e.Days == 0 || saved.LessThan(e.Lowest) {
		e.Lowest = saved
	}
	e.Days += DaysBetween(e.Through, to)
	e.Units += units
	e.Sum = e.Sum.Add(saved.Mul(whole(units)))
	switch r.Basis {
	case EachDay:
		e.Numbers = e.Numbers.Add(r.numbers(saved, e.Inside, units))
	case Average:
		e.Numbers = r.numbersOf(e.Sum, e.Inside, e.Units)
	case Lowest:
		e.Numbers = r.numbers(e.Lowest, e.Inside, e.Units)
	}
	e.Overdrawn = e.Overdrawn.Add(saved.Sub(balance).Mul(r.OverdraftRate).Mul(whole(units)))
	e.Through = to
	if r.ends(r.Compounded, e) {
		e.Inside, e.Brought = e.Inside.Add(e.Brought).Mul(r.year()).Add(e.Numbers).DivRound(r.year(), places), decimal.Zero
		e.Numbers, e.Days, e.Units, e.Sum, e.Lowest = decimal.Zero, 0, 0, decimal.Zero, decimal.Zero
	}
	interest, overdraft := r.total(e)
	c := Counted{Interest: interest.Sub(e.Booked), Overdraft: overdraft.Sub(e.BookedOverdraft)}
	e.Booked, e.BookedOverdraft = interest, overdraft
	if r.ends(r.Posted, e) {
		var p Posting
		e, p = r.post(e, balance)
		c.Posting = &p
	}
	return e, c
}

func (r Rule) post(e Earned, balance decimal.Decimal) (Earned, Posting) {
	p := Posting{Date: e.Through}
	p.Interest, p.Overdraft = r.total(e)
	p.Taxes, p.Tax = r.Rounding.Taxes(p.Interest, r.Taxes)
	p.Balance = balance.Sub(p.Overdraft)
	if !r.PaidOut {
		p.Balance = p.Balance.Add(p.Interest).Sub(p.Tax)
	}
	return Earned{Began: e.Began, Through: e.Through}, p
}

// year is what numbers are divided by: a percentage of one year.
func (r Rule) year() decimal.Decimal { return whole(100 * r.count().year()) }

func (r Rule) total(e Earned) (interest, overdraft decimal.Decimal) {
	return r.Rounding.Divide(e.Inside.Add(e.Brought).Mul(r.year()).Add(e.Numbers), r.year()), r.Rounding.Divide(e.Overdrawn, r.year())
}

func (r Rule) numbers(balance, inside decimal.Decimal, units int) decimal.Decimal {
	return r.numbersOf(balance.Mul(whole(units)), inside, units)
}

// numbersOf takes the balance times the units, so that an average is never
// divided before the end. The limits of the bands grow by the same units.
func (r Rule) numbersOf(sum, inside decimal.Decimal, units int) decimal.Decimal {
	by := whole(units)
	if sum.LessThan(r.Least.Mul(by)) {
		return decimal.Zero
	}
	sum = sum.Add(inside.Mul(by))
	out := decimal.Zero
	for n, b := range r.Bands {
		from := b.From.Mul(by)
		if n > 0 && sum.LessThan(from) {
			break
		}
		if !r.InParts {
			out = sum.Mul(b.Rate)
			continue
		}
		part := sum
		if n+1 < len(r.Bands) {
			part = decimal.Min(part, r.Bands[n+1].From.Mul(by))
		}
		out = out.Add(part.Sub(from).Mul(b.Rate))
	}
	return out
}

// ends says whether a period ended when the counted days ended.
func (r Rule) ends(p Period, e Earned) bool {
	if p == Daily || p == AtTheEnd {
		return p == Daily
	}
	began, now := moment(e.Began), moment(e.Through)
	months := 12*(now.Year()-began.Year()) + int(now.Month()-began.Month())
	if r.Calendar {
		return ends(p, int(now.Month())-1, now.Day() == 1)
	}
	return ends(p, months, months > 0 && After(e.Began, months, Months) == e.Through)
}

// next gives the end of the days that can be counted together.
func (r Rule) next(e Earned, until day.Date) day.Date {
	if r.Compounded == Daily || r.Posted == Daily {
		return e.Through.Add(1)
	}
	now := moment(e.Through)
	end := e.Through.Add(1 - now.Day())
	end = After(end, 1, Months)
	if !r.Calendar {
		began := moment(e.Began)
		months := 12*(now.Year()-began.Year()) + int(now.Month()-began.Month())
		if end = After(e.Began, months, Months); !e.Through.Before(end) {
			end = After(e.Began, months+1, Months)
		}
	}
	if until.Before(end) {
		return until
	}
	return end
}

// Movement is money that comes in, or, below zero, goes out. It counts from
// the end of its day.
type Movement struct {
	Date   day.Date
	Amount decimal.Decimal
}

// Version is a rule from its day on.
type Version struct {
	From day.Date
	Rule Rule
}

// Statement goes through all days of an account, from its first day until the
// last one, which is not counted. It gives the postings, what is earned and
// not yet posted, and the balance. Movements hold no interest or tax, because
// those are worked out again: so a payment that is entered late, with its real
// date, gives the same as one that was entered on time. With an average or a
// lowest balance, the rule at the end of a period counts for all of it.
func Statement(versions []Version, first, until day.Date, movements []Movement) (list []Posting, e Earned, balance decimal.Decimal, err error) {
	return Resume(versions, first, first, until, decimal.Zero, decimal.Zero, movements)
}

// Resume is a statement that does not begin with the first day of the
// account, but with a day on which interest was posted. The balance holds that
// posting and everything from before that day. Brought is only for an account
// that comes from another system on the first day: what it had earned there and
// not got yet.
func Resume(versions []Version, began, first, until day.Date, opening, brought decimal.Decimal, movements []Movement) (list []Posting, e Earned, balance decimal.Decimal, err error) {
	balance = opening
	if len(versions) == 0 || first.Before(began) || first.Before(versions[0].From) || until.Before(first) || DaysBetween(first, until) > longest {
		return nil, e, balance, errTerms
	}
	for n, v := range versions {
		if !v.Rule.valid() || n > 0 && !versions[n-1].From.Before(v.From) {
			return nil, e, balance, errTerms
		}
	}
	movements = slices.Clone(movements)
	slices.SortStableFunc(movements, func(a, b Movement) int { return DaysBetween(b.Date, a.Date) })
	if len(movements) > 0 && movements[0].Date.Before(first) {
		return nil, e, balance, errTerms
	}
	e = Earned{Began: began, Through: first}
	if brought.IsPositive() {
		e = versions[0].Rule.Arrive(began, first, brought)
	}
	for e.Through.Before(until) {
		for len(versions) > 1 && !e.Through.Before(versions[1].From) {
			versions = versions[1:]
		}
		for len(movements) > 0 && !e.Through.Before(movements[0].Date) {
			balance, movements = balance.Add(movements[0].Amount), movements[1:]
		}
		to := versions[0].Rule.next(e, until)
		if len(versions) > 1 && versions[1].From.Before(to) {
			to = versions[1].From
		}
		if len(movements) > 0 && movements[0].Date.Before(to) {
			to = movements[0].Date
		}
		var c Counted
		if e, c = versions[0].Rule.stretch(e, balance, to); c.Posting != nil {
			balance, list = c.Posting.Balance, append(list, *c.Posting)
		}
	}
	return list, e, balance, nil
}

// LastPosting gives the last day until another one on which interest was
// posted, or the first day of the account. On that day nothing is open, so a
// statement can begin there.
func LastPosting(versions []Version, began, until day.Date) day.Date {
	for d := until; began.Before(d); d = d.Add(-1) {
		n := len(versions) - 1
		for n > 0 && !versions[n].From.Before(d) { // the rule of the day before
			n--
		}
		if r := versions[n].Rule; r.ends(r.Posted, Earned{Began: began, Through: d}) {
			return d
		}
	}
	return began
}

// Correction is what a payment with an earlier date changes in the interest
// that was posted already. It is posted now, never in the old period. What is
// earned but not posted is corrected by the difference of Earned.Booked.
func Correction(posted, right []Posting) (change Posting) {
	add := func(list []Posting, sign int) {
		for _, p := range list {
			s := whole(sign)
			change.Interest = change.Interest.Add(p.Interest.Mul(s))
			change.Tax = change.Tax.Add(p.Tax.Mul(s))
			change.Overdraft = change.Overdraft.Add(p.Overdraft.Mul(s))
			for n, t := range p.Taxes {
				if n == len(change.Taxes) {
					change.Taxes = append(change.Taxes, decimal.Zero)
				}
				change.Taxes[n] = change.Taxes[n].Add(t.Mul(s))
			}
		}
	}
	add(right, 1)
	add(posted, -1)
	return change
}

// Money is what decides how much a client can take out.
type Money struct {
	Balance   decimal.Decimal
	Holds     decimal.Decimal // promised to payments that are on their way
	Least     decimal.Decimal // must stay in the account
	Locked    decimal.Decimal // compulsory savings and guarantees
	Overdraft decimal.Decimal // may be used below zero
}

// Usable is the only place that says how much can be taken out, so every
// channel shows the same.
func (m Money) Usable() decimal.Decimal {
	return decimal.Max(m.Balance.Sub(m.Holds).Sub(m.Least).Sub(m.Locked).Add(m.Overdraft), decimal.Zero)
}
