package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// When a fee is due.
type When string

const (
	AtApproval      When = "approval"
	AtPayout        When = "disbursal"
	EachInstallment When = "installment"
)

// Of is what a fee is a percentage of.
type Of string

const (
	Amount         Of = "amount"      // the loan
	AllInterest    Of = "interest"    // for one installment: its interest
	OneInstallment Of = "installment" // principal and interest
	WhatIsLeft     Of = "left"        // principal before the installment, for an insurance
	NothingElse    Of = "flat"
	PaidApart         = "apart"
	TakenFromLoan     = "deducted"
	AddedToLoan       = "added"
)

// Fee is a cost of a loan. An insurance is one too.
type Fee struct {
	Name        string
	When        When
	Of          Of
	Amount      decimal.Decimal // with "flat"
	Percent     decimal.Decimal
	Least, Most decimal.Decimal
	// How a fee at the start is paid: apart, deducted from the payout, or
	// added to the loan.
	How   string
	Taxes []decimal.Decimal
	// Optional fees are not in the true cost, because the client can say no.
	Optional bool
}

func (f Fee) valid() bool {
	return slices.Contains([]When{AtApproval, AtPayout, EachInstallment}, f.When) && slices.Contains([]Of{NothingElse, Amount, AllInterest, OneInstallment, WhatIsLeft}, f.Of) &&
		(f.When == EachInstallment || slices.Contains([]string{PaidApart, TakenFromLoan, AddedToLoan}, f.How)) &&
		// What is added to the loan changes the interest, so it cannot depend on
		// it. The client pays it back with the loan, so it is a required cost.
		!(f.When != EachInstallment && f.How == AddedToLoan && (f.Optional || f.Of == AllInterest || f.Of == OneInstallment)) &&
		!f.Amount.IsNegative() && !f.Percent.IsNegative() && !f.Least.IsNegative() && !f.Most.IsNegative() && !slices.ContainsFunc(f.Taxes, decimal.Decimal.IsNegative)
}

type Line struct {
	Name     string
	Amount   decimal.Decimal
	Tax      decimal.Decimal
	How      string
	Optional bool
}

func (f Fee) line(r Rounding, on map[Of]decimal.Decimal) Line {
	l := Line{Name: f.Name, Amount: f.Amount, How: f.How, Optional: f.Optional}
	if f.Of != NothingElse {
		l.Amount = r.Percent(on[f.Of], f.Percent)
		if f.Least.IsPositive() {
			l.Amount = decimal.Max(l.Amount, f.Least)
		}
		if f.Most.IsPositive() {
			l.Amount = decimal.Min(l.Amount, f.Most)
		}
	}
	_, l.Tax = r.Taxes(l.Amount, f.Taxes)
	return l
}

// Terms is a whole loan with its costs.
type Terms struct {
	Loan          Loan
	Fees          []Fee
	InterestTaxes []decimal.Decimal
	// Security is money that the client leaves until the loan is paid back,
	// as a percentage of the loan.
	SecurityPercent decimal.Decimal
}

// Offer is what a client must see before signing. The calculator, the
// application and the schedule all take it from here.
type Offer struct {
	Principal decimal.Decimal // with fees that are added to the loan
	Plan      []Installment
	Start     []Line // fees at the start
	Security  decimal.Decimal
	// Payout is what the client gets, after fees that are taken from it and
	// after the security. Apart is what the client pays at the start.
	Payout, Apart decimal.Decimal
	Interest      decimal.Decimal
	Fees          decimal.Decimal // that are required
	Optional      decimal.Decimal // fees that are not
	Tax           decimal.Decimal
	Cost          decimal.Decimal // interest, required fees and their taxes
	Repaid        decimal.Decimal // all installments
	// Rate is the yearly rate of all required costs without interest on
	// interest (APR); Effective counts that too.
	Rate, Effective decimal.Decimal
}

func (t Terms) valid() bool {
	return !slices.ContainsFunc(t.Fees, func(f Fee) bool { return !f.valid() }) && !slices.ContainsFunc(t.InterestTaxes, decimal.Decimal.IsNegative) &&
		!t.SecurityPercent.IsNegative() && t.SecurityPercent.LessThan(hundred)
}

// loan adds the fees that are financed.
func (t Terms) loan() Loan {
	l, r := t.Loan, t.Loan.rounding()
	for _, f := range t.Fees {
		if f.When != EachInstallment && f.How == AddedToLoan {
			line := f.line(r, map[Of]decimal.Decimal{Amount: t.Loan.Principal, WhatIsLeft: t.Loan.Principal})
			l.Principal = l.Principal.Add(line.Amount).Add(line.Tax)
		}
	}
	return l
}

// charge puts fees and taxes on an installment. It says how much of them is
// optional.
func (t Terms) charge(i *Installment) (fees, tax decimal.Decimal) {
	r := t.Loan.rounding()
	if i.Number == 0 || i.Principal.IsZero() && i.Interest.IsZero() {
		return fees, tax
	}
	_, i.Tax = r.Taxes(i.Interest, t.InterestTaxes)
	i.Fees = decimal.Zero
	on := map[Of]decimal.Decimal{Amount: t.Loan.Principal, AllInterest: i.Interest, OneInstallment: i.Principal.Add(i.Interest), WhatIsLeft: i.Left.Add(i.Principal)}
	for _, f := range t.Fees {
		if f.When != EachInstallment {
			continue
		}
		line := f.line(r, on)
		i.Fees, i.Tax = i.Fees.Add(line.Amount), i.Tax.Add(line.Tax)
		if f.Optional {
			fees, tax = fees.Add(line.Amount), tax.Add(line.Tax)
		}
	}
	return fees, tax
}

func (t Terms) Offer() (o Offer, err error) {
	if !t.valid() {
		return o, errTerms
	}
	loan, r := t.loan(), t.Loan.rounding()
	if o.Plan, err = Schedule(loan); err != nil {
		return o, err
	}
	o.Principal = loan.Principal
	var flows []Movement // of what is required, for the true cost
	first := decimal.Zero
	for n := range o.Plan {
		i := &o.Plan[n]
		fees, tax := t.charge(i)
		if first.IsZero() && i.Number > 0 {
			first = i.Principal.Add(i.Interest)
		}
		o.Interest, o.Repaid = o.Interest.Add(i.Interest), o.Repaid.Add(i.Total())
		o.Fees, o.Tax, o.Optional = o.Fees.Add(i.Fees).Sub(fees), o.Tax.Add(i.Tax).Sub(tax), o.Optional.Add(fees).Add(tax)
		flows = append(flows, Movement{i.Due, fees.Add(tax).Sub(i.Total())})
	}
	o.Payout, o.Security = t.Loan.Principal, r.Percent(t.Loan.Principal, t.SecurityPercent)
	for _, m := range loan.Later {
		o.Payout = o.Payout.Sub(m.Amount)
		flows = append(flows, m)
	}
	o.Payout = o.Payout.Sub(o.Security)
	received := o.Payout
	for _, f := range t.Fees {
		if f.When == EachInstallment {
			continue
		}
		line := f.line(r, map[Of]decimal.Decimal{Amount: t.Loan.Principal, WhatIsLeft: t.Loan.Principal, AllInterest: o.Interest, OneInstallment: first})
		o.Start = append(o.Start, line)
		all := line.Amount.Add(line.Tax)
		switch f.How {
		case TakenFromLoan:
			o.Payout = o.Payout.Sub(all)
		case PaidApart:
			o.Apart = o.Apart.Add(all)
		}
		if f.Optional {
			o.Optional = o.Optional.Add(all)
			continue
		}
		o.Fees, o.Tax = o.Fees.Add(line.Amount), o.Tax.Add(line.Tax)
		if f.How != AddedToLoan {
			received = received.Sub(all)
		}
	}
	if o.Payout.IsNegative() {
		return o, errTerms
	}
	o.Cost = o.Interest.Add(o.Fees).Add(o.Tax)
	flows = append(flows, Movement{loan.Paid, received}, Movement{o.Plan[len(o.Plan)-1].Due, o.Security})
	o.Rate, o.Effective, err = TrueCost(flows, loan.Every, loan.Unit)
	return o, err
}

// TrueCost finds the yearly rate at which all that the client gets is worth as
// much as all that the client pays. Flows are seen from the client: what comes
// in is above zero. Time is counted in whole months and then in days of a year
// with 365, as the rules of the European Union do. The first rate is that of
// one payment period times the periods of a year.
func TrueCost(flows []Movement, every int, unit Unit) (rate, effective decimal.Decimal, err error) {
	const exact = 30
	if len(flows) < 2 || every < 1 {
		return rate, effective, errTerms
	}
	all := slices.Clone(flows)
	slices.SortStableFunc(all, func(a, b Movement) int { return DaysBetween(b.Date, a.Date) })
	// What moves on one day is one flow, such as a payout and a down payment.
	flows = nil
	for _, f := range all {
		if n := len(flows) - 1; n >= 0 && flows[n].Date == f.Date {
			flows[n].Amount = flows[n].Amount.Add(f.Amount)
			continue
		}
		flows = append(flows, f)
	}
	type time struct{ months, days int }
	times, sum, monthsMost, daysMost := make([]time, len(flows)), decimal.Zero, 0, 0
	for n, f := range flows {
		a, b := moment(flows[0].Date), moment(f.Date)
		months := 12*(b.Year()-a.Year()) + int(b.Month()-a.Month())
		if f.Date.Before(After(flows[0].Date, months, Months)) {
			months--
		}
		if unit != Months {
			months = 0
		}
		times[n] = time{months, DaysBetween(After(flows[0].Date, months, Months), f.Date)}
		monthsMost, daysMost = max(monthsMost, times[n].months), max(daysMost, times[n].days)
		sum = sum.Add(f.Amount)
	}
	switch {
	case sum.IsZero():
		return rate, effective, nil
	case sum.IsPositive() || !flows[0].Amount.IsPositive():
		return rate, effective, errTerms
	}
	year := whole(365 * 12)
	of := func(t time) decimal.Decimal { return whole(365*t.months+12*t.days).DivRound(year, exact) }
	powers := func(q decimal.Decimal, most int) []decimal.Decimal {
		out := make([]decimal.Decimal, most+1)
		out[0] = one
		for n := 1; n <= most; n++ {
			out[n] = out[n-1].Mul(q).Round(exact)
		}
		return out
	}
	// Newton's way for the force of interest. The sum bends one way only, so
	// it comes from one side and does not jump over the answer.
	force := decimal.Zero
	for range 200 {
		month, err := force.Neg().DivRound(whole(12), exact).ExpTaylor(exact)
		if err != nil {
			return rate, effective, err
		}
		oneDay, err := force.Neg().DivRound(whole(365), exact).ExpTaylor(exact)
		if err != nil {
			return rate, effective, err
		}
		byMonth, byDay := powers(month, monthsMost), powers(oneDay, daysMost)
		value, slope := decimal.Zero, decimal.Zero
		for n, f := range flows {
			now := f.Amount.Mul(byMonth[times[n].months]).Round(exact).Mul(byDay[times[n].days]).Round(exact)
			value, slope = value.Add(now), slope.Sub(now.Mul(of(times[n])).Round(exact))
		}
		if !slope.IsPositive() {
			return rate, effective, errTerms
		}
		change := value.DivRound(slope, exact)
		force = force.Sub(change)
		if change.Abs().LessThan(decimal.New(1, -14)) {
			break
		}
		if force.GreaterThan(whole(50)) {
			return rate, effective, errTerms
		}
	}
	grown, err := force.ExpTaylor(exact)
	if err != nil {
		return rate, effective, err
	}
	period, year1 := whole(every), whole(12)
	switch unit {
	case Days:
		year1 = whole(365)
	case Weeks:
		period, year1 = whole(7*every), whole(365)
	}
	inPeriod, err := force.Mul(period).DivRound(year1, exact).ExpTaylor(exact)
	if err != nil {
		return rate, effective, err
	}
	rate = inPeriod.Sub(one).Mul(year1).Mul(hundred).DivRound(period, 6)
	return rate, grown.Sub(one).Mul(hundred).Round(6), nil
}

// Means is what a client has, for one month.
type Means struct {
	Income, Expenses decimal.Decimal
	OtherLoans       decimal.Decimal // installments that the client pays already
	// ShareOfFree: so many percent of what is left after the expenses and the
	// other loans can go into this one. ShareOfIncome: all loans together at
	// most take so many percent of the income. Zero does not count.
	ShareOfFree, ShareOfIncome decimal.Decimal
	Security                   decimal.Decimal // its value
	SecurityShare              decimal.Decimal // percent of it that can be lent; zero: no security needed
	Most                       decimal.Decimal // of the product; zero: no limit
	Step                       decimal.Decimal // amounts are multiples of it, for example 100
}

type Capacity struct {
	Room       decimal.Decimal // for the installments of one month
	ByIncome   decimal.Decimal // the largest loan that the client can pay back
	BySecurity decimal.Decimal
	Amount     decimal.Decimal // the lowest of all
}

// Capacity gives the largest loan with these terms. Terms hold the time and
// the rate; their amount does not matter.
func (t Terms) Capacity(m Means) (c Capacity, err error) {
	if m.Income.IsNegative() || m.Expenses.IsNegative() || m.OtherLoans.IsNegative() || !m.Step.IsPositive() || m.ShareOfFree.IsZero() && m.ShareOfIncome.IsZero() ||
		m.ShareOfFree.IsNegative() || m.ShareOfIncome.IsNegative() || len(t.Loan.Later) > 0 || t.Loan.Fixed.IsPositive() || len(t.Loan.Own) > 0 || t.Loan.Balloon.IsPositive() || t.Loan.Down.IsPositive() {
		return c, errTerms
	}
	free := m.Income.Sub(m.Expenses).Sub(m.OtherLoans)
	if m.ShareOfFree.IsPositive() {
		free = free.Mul(m.ShareOfFree).Shift(-2)
	}
	if m.ShareOfIncome.IsPositive() {
		free = decimal.Min(free, m.Income.Mul(m.ShareOfIncome).Shift(-2).Sub(m.OtherLoans))
	}
	c.Room = decimal.Max(free, decimal.Zero).RoundFloor(t.Loan.Decimals)
	fits := func(steps int64) (bool, error) {
		x := t
		x.Loan.Principal = m.Step.Mul(decimal.NewFromInt(steps))
		plan, err := Schedule(x.loan())
		if err != nil {
			return false, err
		}
		from := t.Loan.Paid
		for _, i := range plan {
			x.charge(&i)
			if i.Total().Mul(whole(365)).GreaterThan(c.Room.Mul(monthsTimes365(from, i.Due))) {
				return false, nil
			}
			from = i.Due
		}
		return true, nil
	}
	if !t.valid() {
		return c, errTerms
	}
	low, high := int64(0), int64(1)
	for {
		ok, err := fits(high)
		if err != nil {
			return c, err
		}
		if !ok {
			break
		}
		if low, high = high, high*2; high > 1<<40 {
			return c, errTerms
		}
	}
	for high-low > 1 {
		middle := (low + high) / 2
		ok, err := fits(middle)
		if err != nil {
			return c, err
		}
		if ok {
			low = middle
		} else {
			high = middle
		}
	}
	c.ByIncome = m.Step.Mul(decimal.NewFromInt(low))
	c.Amount = c.ByIncome
	down := func(d decimal.Decimal) decimal.Decimal {
		q, _ := d.QuoRem(m.Step, 0)
		return q.Mul(m.Step)
	}
	if m.SecurityShare.IsPositive() {
		c.BySecurity = down(m.Security.Mul(m.SecurityShare).Shift(-2))
		c.Amount = decimal.Min(c.Amount, c.BySecurity)
	}
	if m.Most.IsPositive() {
		c.Amount = decimal.Min(c.Amount, down(m.Most))
	}
	return c, nil
}

// monthsTimes365 gives the months between two days, times 365.
func monthsTimes365(from, to day.Date) decimal.Decimal {
	a, b := moment(from), moment(to)
	if months := 12*(b.Year()-a.Year()) + int(b.Month()-a.Month()); After(from, months, Months) == to || lastOfMonth(from) && lastOfMonth(to) {
		return whole(365 * months)
	}
	return whole(12 * DaysBetween(from, to))
}

// Floating adds a margin to a base rate and keeps it between two limits. The
// result goes into Loan.Rates. Zero as the highest rate: no limit.
func Floating(base []RateChange, margin, least, most decimal.Decimal) []RateChange {
	out := slices.Clone(base)
	for n := range out {
		out[n].Rate = decimal.Max(out[n].Rate.Add(margin), least)
		if most.IsPositive() {
			out[n].Rate = decimal.Min(out[n].Rate, most)
		}
	}
	return out
}

// Indexed links a plan to an index such as the price of food. Every amount
// grows as the index did since the payout. Values holds the index on the day
// of each installment, or the last known one. With floor an index that falls
// does not make the loan smaller.
func Indexed(plan []Installment, base decimal.Decimal, values []decimal.Decimal, floor bool, r Rounding) ([]Installment, error) {
	if !base.IsPositive() || len(values) != len(plan) {
		return nil, errTerms
	}
	out := slices.Clone(plan)
	for n := range out {
		v := values[n]
		if !v.IsPositive() {
			return nil, errTerms
		}
		if floor {
			v = decimal.Max(v, base)
		}
		i := &out[n]
		for _, d := range []*decimal.Decimal{&i.Principal, &i.Interest, &i.Fees, &i.Tax, &i.Left} {
			*d = r.Divide(d.Mul(v), base)
		}
	}
	return out, nil
}
