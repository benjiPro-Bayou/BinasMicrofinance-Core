package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// change is money that is paid out later, or, below zero, principal that is
// paid back early.
type change struct {
	Movement
	how how
	// waits: interest notices it only when the period ends.
	waits bool
}

// how says what a change does to the installments.
type how int

const (
	again  how = iota // they are worked out again
	sooner            // they stay as they are and the loan ends sooner
	ahead             // the next ones are paid already, in whole or in part
)

// planner makes one installment after the other. A running loan stops it in
// between, when a client pays more, and lets it go on.
type planner struct {
	l       Loan
	dates   []DueDate
	changes []change // by date
	done    int      // changes that are in left already

	next    int // the installment that comes next
	last    int
	left    decimal.Decimal // principal that is not due yet
	waiting decimal.Decimal // interest that waits for its payment
	ahead   decimal.Decimal // principal that is paid before its installment
	payment decimal.Decimal
	known   int       // changes and rates that the payment knows; -1 before the first
	flat    flatShare // of a loan with flat interest
}

type flatShare struct{ interest, part, payment decimal.Decimal }

// plan begins a plan. Waiting is interest from before it.
func plan(l Loan, waiting decimal.Decimal) (*planner, error) {
	if len(l.Dates) > 0 {
		l.Count, l.Every = len(l.Dates), 1
	}
	last := l.Count - 1
	if l.AtTheEnd {
		l.GracePrincipal, l.GraceInterest = last, last
	}
	ways := 0
	for _, way := range []bool{!l.Step.IsZero(), l.Fixed.IsPositive(), len(l.Own) > 0} {
		if way {
			ways++
		}
	}
	if !l.Principal.IsPositive() || l.Rate.IsNegative() || l.Count < 1 || l.Count > 40000 || l.Every < 1 || l.Decimals < 0 || !l.count().valid() ||
		l.GracePrincipal < 0 || l.GracePrincipal > last || l.GraceInterest < 0 || l.GraceInterest > last || l.InterestFree < 0 || l.InterestFree > last ||
		ways > 1 || l.Balloon.IsNegative() || !l.Balloon.LessThan(l.Principal) || l.Down.IsNegative() || l.Fixed.IsNegative() || l.Multiple.IsNegative() ||
		!l.Step.IsZero() && (l.StepEvery < 1 || l.EqualPrincipal || !l.Step.GreaterThan(hundred.Neg())) || len(l.Own) > 0 && len(l.Own) != last || slices.ContainsFunc(l.Own, decimal.Decimal.IsNegative) ||
		l.Flat && (ways > 0 || len(l.Later) > 0 || l.Balloon.IsPositive() || l.Compound || l.Down.IsPositive()) {
		return nil, errTerms
	}
	p := &planner{l: l, dates: l.Dates, last: last, left: l.Principal.Sub(l.Down), waiting: waiting, known: -1}
	if len(p.dates) == 0 {
		p.dates = make([]DueDate, l.Count)
		for n := range p.dates {
			on := After(l.Paid, (n+1)*l.Every, l.Unit)
			p.dates[n] = DueDate{on, on}
		}
	}
	for n, d := range p.dates {
		if !l.Paid.Before(d.Due) || !l.Paid.Before(d.Nominal) || n > 0 && (d.Due.Before(p.dates[n-1].Due) || d.Nominal.Before(p.dates[n-1].Nominal)) {
			return nil, errTerms
		}
	}
	p.l.Rates = slices.Clone(l.Rates)
	slices.SortStableFunc(p.l.Rates, func(a, b RateChange) int { return DaysBetween(b.From, a.From) })
	for _, r := range l.Rates {
		if r.Rate.IsNegative() {
			return nil, errTerms
		}
	}
	for _, m := range l.Later {
		if !m.Amount.IsPositive() || m.Date.Before(l.Paid) || !m.Date.Before(p.dates[last].Due) {
			return nil, errTerms
		}
		p.left = p.left.Sub(m.Amount)
		p.change(change{Movement: m})
	}
	if !p.left.IsPositive() {
		return nil, errTerms
	}
	if l.Flat {
		p.shareFlat()
		return p, nil
	}
	// The installment is agreed now. A payment that comes before the first due
	// date does not change it.
	_, to := p.span(0)
	if to.Before(p.dates[0].Due) {
		to = p.dates[0].Due
	}
	return p, p.adjust(0, to)
}

func (p *planner) change(c change) {
	at := len(p.changes)
	for at > p.done && c.Date.Before(p.changes[at-1].Date) {
		at--
	}
	p.changes = slices.Insert(p.changes, at, c)
	if c.how == ahead {
		p.ahead = p.ahead.Sub(c.Amount)
	}
}

func (p *planner) clone() *planner {
	c := *p
	c.changes = slices.Clone(p.changes)
	return &c
}

// rest gives all installments that are still to come.
func (p *planner) rest() ([]Installment, error) {
	p = p.clone()
	var out []Installment
	if p.next == 0 && p.l.Down.IsPositive() {
		out = append(out, Installment{Due: p.l.Paid, Principal: p.l.Down, Left: p.left})
	}
	for !p.over() {
		i, err := p.step()
		if err != nil {
			return nil, err
		}
		if p.l.AtTheEnd {
			i.Number = 1
			if !p.over() {
				continue
			}
		}
		if i.Total().IsPositive() { // nothing is due while everything waits
			out = append(out, i)
		}
	}
	return out, nil
}

func (p *planner) over() bool {
	return p.next > p.last || p.next > 0 && p.left.IsZero() && p.waiting.IsZero() && p.done == len(p.changes)
}

// span gives the days whose interest belongs to an installment.
func (p *planner) span(n int) (from, to day.Date) {
	pick := func(d DueDate) day.Date {
		if p.l.NominalInterest || p.l.count().even {
			return d.Nominal
		}
		return d.Due
	}
	if n == 0 {
		return p.l.Paid, pick(p.dates[0])
	}
	return pick(p.dates[n-1]), pick(p.dates[n])
}

func lastOfMonth(d day.Date) bool { return moment(d.Add(1)).Day() == 1 }

// units counts the time between two days. With even months, from the end of a
// month to the end of another is whole months.
func (c count) months(from, to day.Date) int {
	a, b := moment(from), moment(to)
	if c.even && from.Before(to) && (a.Day() == b.Day() || lastOfMonth(to) && a.Day() > b.Day() || lastOfMonth(from) && b.Day() > a.Day()) {
		return 30 * (12*(b.Year()-a.Year()) + int(b.Month()-a.Month()))
	}
	return c.units(from, to)
}

// rate gives the rate of a day, as it is known before another day.
func (p *planner) rate(on, before day.Date) decimal.Decimal {
	rate := p.l.Rate
	for _, r := range p.l.Rates {
		if !on.Before(r.From) && r.From.Before(before) {
			rate = r.Rate
		}
	}
	return rate
}

// interest counts one period. It gives principal times percent times units,
// and the principal at its end. Only what is known before a day counts. With
// an earlier end it counts a part of the period.
func (p *planner) interest(n int, left, waiting decimal.Decimal, done int, before, end day.Date) (numbers, after decimal.Decimal, next int) {
	from, to := p.span(n)
	if to.Before(end) || end.IsZero() {
		end = to
	}
	after = decimal.Zero
	c := p.l.count()
	all, used, at := c.months(from, to), 0, from
	count := func(until day.Date) {
		units := all - used
		if until.Before(to) {
			units = min(c.units(from, until), all) - used
		}
		if used += units; n < p.l.InterestFree || units <= 0 {
			return
		}
		on := left
		if p.l.Compound {
			on = on.Add(waiting)
		}
		numbers = numbers.Add(on.Mul(p.rate(at, before)).Mul(whole(units)))
	}
	turn := func(until day.Date) { // counts to a day, and stops where the rate changes
		for _, r := range p.l.Rates {
			if at.Before(r.From) && r.From.Before(until) && r.From.Before(before) {
				count(r.From)
				at = r.From
			}
		}
		count(until)
		at = until
	}
	for ; done < len(p.changes) && p.changes[done].Date.Before(before) && p.changes[done].Date.Before(end); done++ {
		c := p.changes[done]
		if c.waits && !c.Date.Before(from) {
			after = after.Add(c.Amount)
			continue
		}
		if at.Before(c.Date) {
			turn(c.Date)
		}
		left = left.Add(c.Amount)
	}
	if at.Before(end) {
		turn(end)
	}
	// What happened after the interest ended and before the payment, because a
	// day off moved it, counts from the next period on.
	return numbers, left.Add(after), done
}

func (p *planner) year() decimal.Decimal { return whole(100 * p.l.count().year()) }

// step makes the next installment.
func (p *planner) step() (i Installment, err error) {
	n := p.next
	i = Installment{Number: n + 1, Due: p.dates[n].Due}
	p.next++
	if p.l.Flat {
		return p.stepFlat(i), nil
	}
	_, to := p.span(n)
	if to.Before(i.Due) {
		to = i.Due
	}
	if err = p.adjust(n, to); err != nil {
		return i, err
	}
	numbers, left, done := p.interest(n, p.left, p.waiting, p.done, to, to)
	p.done = done
	left = left.Add(p.ahead) // as if nothing was paid ahead
	r := p.l.rounding()
	owed := p.waiting.Add(r.Divide(numbers, p.year()))
	payment := p.round(p.payment.Mul(p.weight(n)))
	if len(p.l.Own) > 0 && n < p.last {
		payment = p.l.Own[n]
	}
	switch {
	case n == p.last:
		i.Interest, i.Principal = owed, left
	case n < p.l.GracePrincipal && n < p.l.GraceInterest:
	case n < p.l.GracePrincipal:
		i.Interest = owed
	case p.l.EqualPrincipal || n < p.l.GraceInterest:
		i.Principal = payment
		if n >= p.l.GraceInterest {
			i.Interest = owed
		}
	default:
		i.Interest = decimal.Min(owed, payment)
		i.Principal = payment.Sub(i.Interest)
	}
	i.Principal = decimal.Max(decimal.Min(i.Principal, left), decimal.Zero)
	left = left.Sub(i.Principal)
	paid := decimal.Min(p.ahead, i.Principal)
	i.Principal, p.ahead = i.Principal.Sub(paid), p.ahead.Sub(paid)
	p.left, p.waiting = left.Sub(p.ahead), owed.Sub(i.Interest)
	i.Left = p.left
	return i, nil
}

func (p *planner) round(d decimal.Decimal) decimal.Decimal {
	if p.l.Multiple.IsPositive() {
		return Rounding{0, p.l.HalfEven}.Divide(d, p.l.Multiple).Mul(p.l.Multiple)
	}
	return p.l.rounding().Round(d)
}

// weight makes installments grow or fall.
func (p *planner) weight(n int) decimal.Decimal {
	w := one
	if p.l.StepEvery > 0 && !p.l.Step.IsZero() {
		factor := one.Add(p.l.Step.Shift(-2))
		for range max(n-p.l.GracePrincipal, 0) / p.l.StepEvery {
			w = w.Mul(factor).Round(places)
		}
	}
	return w
}

// adjust works out the payment when something is new: a part was paid out, the
// rate changed, or the client paid more. It looks at what happened before the
// day of the payment and not at what is planned for later.
func (p *planner) adjust(n int, before day.Date) error {
	known, shorter := 0, false
	for at, c := range p.changes {
		if c.Date.Before(before) {
			if c.how == again {
				known++
			}
			shorter = shorter || c.how == sooner && at >= p.done
		}
	}
	if !p.l.EqualPrincipal {
		for _, r := range p.l.Rates {
			if r.From.Before(before) {
				known++
			}
		}
	}
	if shorter && p.known >= 0 {
		p.shorten(n, before)
	}
	if known == p.known {
		return nil
	}
	p.known = known
	switch {
	case len(p.l.Own) > 0:
		return nil
	case p.l.Fixed.IsPositive():
		p.payment = p.l.Fixed
		return nil
	}
	first := max(n, p.l.GracePrincipal)
	if p.l.EqualPrincipal {
		_, left, _ := p.interest(n, p.left, p.waiting, p.done, before, day.Date{})
		p.payment = left.Add(p.ahead).Sub(p.l.Balloon).DivRound(whole(p.last-first+1), places)
		return nil
	}
	return p.solve(n, before)
}

// solve finds the installment that leaves nothing, or only the balloon. What
// is left falls evenly when the installment grows, except where a payment is
// smaller than the interest that waits, so a few tries reach it.
func (p *planner) solve(n int, before day.Date) error {
	left := func(x decimal.Decimal) decimal.Decimal {
		l, _ := p.try(n, x, before)
		return l
	}
	a := p.l.Principal
	fa, fb := left(a), left(a.Mul(two))
	x, step := a, a
	fx, fy := fa, fb
	near := decimal.New(1, -places/2)
	for range 100 {
		if slope := fx.Sub(fy); slope.IsPositive() {
			x = decimal.Max(x.Add(fx.Mul(step).DivRound(slope, places)), decimal.Zero)
		} else {
			return errTerms
		}
		if fx = left(x); fx.Abs().LessThan(near) {
			p.payment = x
			return nil
		}
		step = one
		fy = left(x.Add(step))
	}
	return errTerms
}

var two = decimal.NewFromInt(2)

// try goes to the end without rounding. It gives what is left, and at which
// installment the loan is paid back.
func (p *planner) try(n int, payment decimal.Decimal, before day.Date) (end decimal.Decimal, over int) {
	left, waiting, done, first := p.left, p.waiting, p.done, n
	w, weightOf := one, -1
	over = -1
	for ; n <= p.last; n++ {
		var numbers decimal.Decimal
		numbers, left, done = p.interest(n, left, waiting, done, before, day.Date{})
		if n == first {
			left = left.Add(p.ahead)
		}
		waiting = waiting.Add(numbers.DivRound(p.year(), places))
		if n < p.l.GracePrincipal {
			if n >= p.l.GraceInterest {
				waiting = decimal.Zero
			}
			continue
		}
		if at := (n - p.l.GracePrincipal) / max(p.l.StepEvery, 1); at != weightOf {
			w, weightOf = p.weight(n), at
		}
		x := payment.Mul(w).Round(places)
		switch {
		case n < p.l.GraceInterest || p.l.EqualPrincipal:
			left = left.Sub(x)
			if n >= p.l.GraceInterest {
				waiting = decimal.Zero
			}
		case x.LessThan(waiting):
			waiting = waiting.Sub(x)
		default:
			left, waiting = left.Sub(x.Sub(waiting)), decimal.Zero
		}
		if over < 0 && !left.Add(waiting).IsPositive() {
			over = n
		}
	}
	return left.Add(waiting).Sub(p.l.Balloon), over
}

// shorten finds the new end when the installments stay as they are.
func (p *planner) shorten(n int, before day.Date) {
	if len(p.l.Own) > 0 {
		return
	}
	if _, over := p.try(n, p.payment, before); over >= 0 {
		p.last = min(p.last, over)
	}
}

// Flat interest is worked out once, for the whole loan until its end, and
// divided over the installments.
func (p *planner) shareFlat() {
	l, r := p.l, p.l.rounding()
	numbers := decimal.Zero
	for n := range l.Count {
		_, to := p.span(n)
		x, _, _ := p.interest(n, l.Principal, decimal.Zero, 0, to, to)
		numbers = numbers.Add(x)
	}
	count := whole(l.Count - l.GracePrincipal)
	if p.flat.interest = r.Divide(numbers, p.year()); l.FlatInterest.IsPositive() {
		p.flat.interest = l.FlatInterest
	}
	p.flat.part = r.Divide(p.flat.interest, whole(l.Count-l.GraceInterest))
	p.flat.payment = p.round(l.Principal.Add(p.flat.interest).DivRound(count, places)).Sub(p.flat.part)
	if l.EqualPrincipal || l.GracePrincipal != 0 || l.GraceInterest != 0 {
		p.flat.payment = p.round(l.Principal.DivRound(count, places))
	}
}

func (p *planner) stepFlat(i Installment) Installment {
	n := i.Number - 1
	if n >= p.l.GraceInterest {
		i.Interest = p.flat.part
	}
	if n >= p.l.GracePrincipal {
		i.Principal = p.flat.payment
	}
	if n == p.last {
		i.Interest, i.Principal = p.flat.interest, p.left
	}
	i.Interest = decimal.Min(i.Interest, p.flat.interest)
	i.Principal = decimal.Max(decimal.Min(i.Principal, p.left), decimal.Zero)
	p.flat.interest, p.left = p.flat.interest.Sub(i.Interest), p.left.Sub(i.Principal)
	if n >= p.l.GraceInterest {
		i.Interest, p.waiting = i.Interest.Add(p.waiting), decimal.Zero
	}
	i.Left = p.left
	return i
}
