package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Deposit is money that stays for a fixed time.
type Deposit struct {
	Amount decimal.Decimal
	From   day.Date
	Until  day.Date // the day on which it ends; no longer earns
	Rule   Rule
}

func (d Deposit) valid() bool {
	return d.Amount.IsPositive() && d.From.Before(d.Until)
}

// Grow gives the postings until a day, the last one on that day.
func (d Deposit) Grow(until day.Date) ([]Posting, error) {
	if !d.valid() {
		return nil, errTerms
	}
	return grow(d.Rule, d.From, until, []Movement{{d.From, d.Amount}})
}

func grow(rule Rule, first, until day.Date, movements []Movement) ([]Posting, error) {
	return GoOn(rule, first, first, until, decimal.Zero, decimal.Zero, movements)
}

// GoOn gives the postings of a deposit from a later day on, as Resume does,
// with the last one on the day of the end.
func GoOn(rule Rule, began, first, until day.Date, opening, brought decimal.Decimal, movements []Movement) ([]Posting, error) {
	list, e, balance, err := Resume([]Version{{first, rule}}, began, first, until, opening, brought, movements)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || list[len(list)-1].Date != until {
		_, last := rule.post(e, balance)
		list = append(list, last)
	}
	return list, nil
}

// Renewal says what happens when a deposit ends.
type Renewal string

const (
	PayOut      Renewal = "pay_out"
	RenewAmount Renewal = "renew_amount" // the interest is paid out
	RenewAll    Renewal = "renew_all"    // together with the interest
)

type Ending struct {
	On       day.Date // moved when the last day is a day off
	Interest decimal.Decimal
	Taxes    []decimal.Decimal
	Tax      decimal.Decimal
	PaidOut  decimal.Decimal // on the day of the end
	Next     *Deposit        // the renewed deposit
}

// End ends a deposit on its last day. Move gives the day on which the money
// can be paid when that is a day off; nil keeps the day. The deposit earns for
// the days of waiting only with earnsOn. A renewed deposit begins on the day
// of the end, with the rule of that day.
func (d Deposit) End(how Renewal, term int, unit Unit, rule Rule, move func(day.Date) day.Date, earnsOn bool) (Ending, error) {
	e := Ending{On: d.Until}
	if move != nil {
		e.On = move(d.Until)
	}
	last := d.Until
	if earnsOn {
		last = e.On
	}
	list, err := d.Grow(last)
	if err != nil {
		return e, err
	}
	all := Correction(nil, list)
	e.Interest, e.Taxes, e.Tax = all.Interest, all.Taxes, all.Tax
	stays := list[len(list)-1].Balance
	if d.Rule.PaidOut {
		p := list[len(list)-1]
		stays = stays.Add(p.Interest).Sub(p.Tax)
	}
	renewed := decimal.Zero
	switch how {
	case PayOut:
	case RenewAmount:
		renewed = d.Amount
	case RenewAll:
		renewed = stays
	default:
		return e, errTerms
	}
	e.PaidOut = stays.Sub(renewed)
	if renewed.IsPositive() {
		if term < 1 {
			return e, errTerms
		}
		e.Next = &Deposit{Amount: renewed, From: e.On, Until: After(e.On, term, unit), Rule: rule}
	}
	return e, nil
}

// Early says what it costs to take a deposit out before its end.
type Early struct {
	// Bands replaces the rate, for example with that of the time it was kept.
	// Empty keeps the rate of the deposit.
	Bands []Band
	Less  decimal.Decimal // taken off the rate, never below zero
	// LeastDays: before so many days there is no interest at all.
	LeastDays  int
	Fee        decimal.Decimal
	FeePercent decimal.Decimal // of the amount that is taken out
	FeeTaxes   []decimal.Decimal
}

type Closing struct {
	Rule     Rule            // with the lower rate
	Interest decimal.Decimal // for the days it was kept
	Posted   decimal.Decimal // of this, posted already
	// Change corrects what was posted: below zero it is taken back.
	Change   decimal.Decimal
	TaxLines []decimal.Decimal // on the change, each by itself
	Tax      decimal.Decimal
	Fee      decimal.Decimal
	FeeTax   decimal.Decimal
	PaidOut  decimal.Decimal // now
}

// Close says what the client gets when the deposit ends on a day before its
// last one. The client sees this before saying yes.
func (d Deposit) Close(on day.Date, e Early) (Closing, error) {
	posted, balance, err := d.posted(on)
	if err != nil {
		return Closing{}, err
	}
	return d.close(on, e, posted, balance)
}

// posted gives what the account has on a day, without what is not posted yet.
func (d Deposit) posted(on day.Date) (Posting, decimal.Decimal, error) {
	if !d.valid() || on.Before(d.From) || !on.Before(d.Until) {
		return Posting{}, decimal.Zero, errTerms
	}
	list, _, balance, err := Statement([]Version{{d.From, d.Rule}}, d.From, on, []Movement{{d.From, d.Amount}})
	if on == d.From {
		balance = d.Amount
	}
	return Correction(nil, list), balance, err
}

func (d Deposit) close(on day.Date, e Early, posted Posting, balance decimal.Decimal) (c Closing, err error) {
	if e.Less.IsNegative() || e.Fee.IsNegative() || e.FeePercent.IsNegative() {
		return c, errTerms
	}
	c.Rule = d.Rule
	if len(e.Bands) > 0 {
		c.Rule.Bands = e.Bands
	}
	c.Rule = c.Rule.lower(e.Less)
	if DaysBetween(d.From, on) < e.LeastDays {
		c.Rule.Bands = []Band{{}}
	}
	if !c.Rule.valid() {
		return c, errTerms
	}
	var kept []Posting
	if d.From.Before(on) {
		if kept, err = grow(c.Rule, d.From, on, []Movement{{d.From, d.Amount}}); err != nil {
			return c, err
		}
	}
	change := Correction([]Posting{posted}, kept)
	c.Interest, c.Posted = Correction(nil, kept).Interest, posted.Interest
	c.Change, c.TaxLines, c.Tax = change.Interest, change.Taxes, change.Tax
	r := d.Rule.Rounding
	c.Fee = e.Fee.Add(r.Percent(d.Amount, e.FeePercent))
	_, c.FeeTax = r.Taxes(c.Fee, e.FeeTaxes)
	c.PaidOut = balance.Add(c.Change).Sub(c.Tax).Sub(c.Fee).Sub(c.FeeTax)
	return c, nil
}

// Take takes a part out before the end. That part is closed like a deposit of
// its own, and the rest goes on with its old terms. What was posted is divided
// between the two without losing a cent.
func (d Deposit) Take(on day.Date, amount, least decimal.Decimal, e Early) (c Closing, rest Deposit, err error) {
	posted, balance, err := d.posted(on)
	if err != nil {
		return c, d, err
	}
	part := d
	part.Amount = amount
	// The rate of the whole deposit was agreed, so a part does not fall into
	// a lower band, and the smallest balance is about the whole.
	part.Rule.Bands, part.Rule.Least = []Band{{Rate: d.Rule.rate(d.Amount)}}, decimal.Zero
	rest = part
	rest.Amount = d.Amount.Sub(amount)
	if !amount.IsPositive() || !rest.Amount.IsPositive() || rest.Amount.LessThan(least) {
		return c, d, errTerms
	}
	stays, left, err := rest.posted(on)
	if err != nil {
		return c, d, err
	}
	c, err = part.close(on, e, Correction([]Posting{stays}, []Posting{posted}), balance.Sub(left))
	return c, rest, err
}

// lower takes percent points off every rate.
func (r Rule) lower(less decimal.Decimal) Rule {
	r.Bands = slices.Clone(r.Bands)
	for n, b := range r.Bands {
		r.Bands[n].Rate = decimal.Max(b.Rate.Sub(less), decimal.Zero)
	}
	return r
}

// rate gives the rate of an amount.
func (r Rule) rate(amount decimal.Decimal) decimal.Decimal {
	if !r.InParts || !amount.IsPositive() {
		return RateFor(r.Bands, amount)
	}
	return r.numbersOf(amount, decimal.Zero, 1).DivRound(amount, places)
}

// RateFor gives the rate of the band that an amount reaches.
func RateFor(bands []Band, amount decimal.Decimal) decimal.Decimal {
	rate := decimal.Zero
	for n, b := range bands {
		if n == 0 || !amount.LessThan(b.From) {
			rate = b.Rate
		}
	}
	return rate
}

// Recurring is a deposit that is paid in parts.
type Recurring struct {
	Each  decimal.Decimal
	Count int
	Every int
	Unit  Unit
	First day.Date // the first payment
	Until day.Date
	Rule  Rule
}

// Missed says what follows when a part is paid late or not at all.
type Missed struct {
	Days       int             // a part is late after so many days
	Fee        decimal.Decimal // for each late part
	FeePercent decimal.Decimal // of the missing amount
	Longer     bool            // the deposit ends later by one period for each late part
	Less       decimal.Decimal // taken off the rate ...
	LessFrom   int             // ... from so many late parts on
}

type Part struct {
	Number int
	Due    day.Date
	Paid   decimal.Decimal
	On     day.Date // fully paid; empty when it is not
	Late   bool
	Fee    decimal.Decimal
}

type Standing struct {
	Parts []Part
	Late  int
	Fees  decimal.Decimal
	Ahead decimal.Decimal // paid for parts that are not due yet
	Until day.Date
	Rule  Rule
}

// Look compares what was paid with what was agreed, as it is on a day. Money
// pays the oldest open part first.
func (r Recurring) Look(paid []Movement, on day.Date, m Missed) (s Standing, err error) {
	if !r.Each.IsPositive() || r.Count < 1 || r.Every < 1 || !r.Rule.valid() || !r.First.Before(r.Until) || m.Days < 0 || m.Fee.IsNegative() || m.FeePercent.IsNegative() || m.Less.IsNegative() {
		return s, errTerms
	}
	paid = slices.Clone(paid)
	slices.SortStableFunc(paid, func(a, b Movement) int { return DaysBetween(b.Date, a.Date) })
	next, money, date := 0, decimal.Zero, day.Date{}
	s.Until, s.Rule = r.Until, r.Rule
	for n := range r.Count {
		p := Part{Number: n + 1, Due: After(r.First, n*r.Every, r.Unit)}
		last := p.Due.Add(m.Days)
		onTime := decimal.Zero // paid when the part became late
		for p.Paid.LessThan(r.Each) {
			if money.IsZero() {
				if next == len(paid) || on.Before(paid[next].Date) {
					break
				}
				money, date = paid[next].Amount, paid[next].Date
				next++
				if money.IsNegative() {
					return s, errTerms
				}
				continue
			}
			some := decimal.Min(money, r.Each.Sub(p.Paid))
			p.Paid, money = p.Paid.Add(some), money.Sub(some)
			if !last.Before(date) {
				onTime = p.Paid
			}
			if p.Paid.Equal(r.Each) {
				p.On = date
			}
		}
		if missing := r.Each.Sub(onTime); last.Before(on) && missing.IsPositive() {
			p.Late, p.Fee = true, m.Fee.Add(r.Rule.Rounding.Percent(missing, m.FeePercent))
			s.Late, s.Fees = s.Late+1, s.Fees.Add(p.Fee)
		}
		if on.Before(p.Due) {
			s.Ahead = s.Ahead.Add(p.Paid)
		}
		s.Parts = append(s.Parts, p)
	}
	s.Ahead = s.Ahead.Add(money)
	for _, more := range paid[next:] {
		if !on.Before(more.Date) {
			s.Ahead = s.Ahead.Add(more.Amount)
		}
	}
	if m.Longer {
		s.Until = After(r.Until, s.Late*r.Every, r.Unit)
	}
	if m.LessFrom > 0 && s.Late >= m.LessFrom {
		s.Rule = s.Rule.lower(m.Less)
	}
	return s, nil
}

// Grow gives the postings with the payments that came, until the end or until
// an earlier day.
func (s Standing) Grow(first day.Date, paid []Movement, until day.Date) ([]Posting, error) {
	if s.Until.Before(until) {
		until = s.Until
	}
	return grow(s.Rule, first, until, paid)
}
