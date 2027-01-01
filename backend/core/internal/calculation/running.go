package calculation

import (
	"slices"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// Kind is a part of what a client owes.
type Kind string

const (
	OfPenalty   Kind = "penalty"
	OfFee       Kind = "fee"
	OfTax       Kind = "tax"
	OfInterest  Kind = "interest"
	OfPrincipal Kind = "principal"
)

var kinds = []Kind{OfPenalty, OfTax, OfFee, OfInterest, OfPrincipal}

type Amounts struct{ Penalty, Fee, Tax, Interest, Principal decimal.Decimal }

func (a *Amounts) of(k Kind) *decimal.Decimal {
	switch k {
	case OfPenalty:
		return &a.Penalty
	case OfFee:
		return &a.Fee
	case OfTax:
		return &a.Tax
	case OfInterest:
		return &a.Interest
	}
	return &a.Principal
}

func (a Amounts) Total() decimal.Decimal {
	return a.Penalty.Add(a.Fee).Add(a.Tax).Add(a.Interest).Add(a.Principal)
}

func (a Amounts) Add(b Amounts) Amounts {
	for _, k := range kinds {
		*a.of(k) = a.of(k).Add(*b.of(k))
	}
	return a
}

func (a Amounts) Sub(b Amounts) Amounts {
	for _, k := range kinds {
		*a.of(k) = a.of(k).Sub(*b.of(k))
	}
	return a
}

// Slot is a place in the order of payment.
type Slot struct {
	Kind Kind
	// When: "past" for late amounts, "due" for those of today, empty for both.
	When string
}

// Extra says where money goes that is more than what is due.
type Extra string

const (
	ExtraNext   Extra = "next"   // pays the next installments
	ExtraLast   Extra = "last"   // the loan ends sooner
	ExtraAll    Extra = "all"    // smaller installments
	ExtraHold   Extra = "hold"   // waits for the next due dates
	ExtraRefund Extra = "refund" // goes back to the client
)

// Recount says what a late or an early payment does to the interest.
type Recount string

const (
	Never      Recount = "never"       // interest stays as it was agreed
	ByDay      Recount = "daily"       // from the day of the payment on
	ByPayments Recount = "installment" // from the next due date on; late money costs from the day on which it was due
)

// Penalty is what late money costs. It is never counted on penalties or on the
// interest that late principal goes on to earn.
type Penalty struct {
	Amount decimal.Decimal // once for each late installment
	// Percent of On, once for each late installment, between two amounts. Zero
	// as the highest one: no limit.
	Percent, OnceLeast, OnceMost decimal.Decimal
	Rate                         decimal.Decimal // percent for one year on On
	On                           PenaltyOn
	// After so many days; with FromDue they count too when they are over.
	After   int
	FromDue bool
	// The highest total of a loan, as an amount and as a percentage of the
	// loan. Zero does not count.
	Most, MostPercent decimal.Decimal
	YearDays          int // 360 or 365
	Taxes             []decimal.Decimal
}

type PenaltyOn string

const (
	OnPrincipal PenaltyOn = "principal"
	OnInterest  PenaltyOn = "interest"
	OnBoth      PenaltyOn = "principal_interest"
	OnAll       PenaltyOn = "all"  // with fees
	OnLoan      PenaltyOn = "loan" // all principal, also what is not due yet
)

// Closing the loan early.
type EarlyEnd struct {
	Amount, Percent decimal.Decimal // of the principal that is not due yet
	Taxes           []decimal.Decimal
	// AllInterest: the client pays the interest until the agreed end.
	AllInterest bool
}

// Contract is a loan with its rules. A loan keeps the contract it began with.
type Contract struct {
	Terms Terms
	Order []Slot
	// OldestFirst pays everything of the oldest installment and then goes on.
	// Otherwise the first slot is paid for all installments, then the next.
	OldestFirst bool
	Extra       Extra
	Recount     Recount
	Penalty     Penalty
	Early       EarlyEnd
	// CureAfter: a loan with changed terms keeps its late days until so many
	// installments in a row are paid on time.
	CureAfter int
	// LateBefore are late days of older loans that this one paid back. They
	// count like those from before new terms.
	LateBefore int
	// Brought is how the loan stood when it came from another system.
	Brought *Brought `json:",omitempty"`
}

// EventKind is what happened to a loan.
type EventKind string

const (
	Pay    EventKind = "pay"
	Close  EventKind = "close"  // pays everything
	Change EventKind = "change" // new terms for what is left
	Charge EventKind = "charge" // a fee or a penalty by hand
	Waive  EventKind = "waive"
	Excuse EventKind = "excuse" // days that are our own delay
	Return EventKind = "return" // money that was too much goes back to the client
	// Stop is the death of the client. All that is left is due, and nothing is
	// added any more until somebody agrees to new terms.
	Stop EventKind = "stop"
)

// Event has the day on which it really happened, also when it is entered
// later. Events of one day count in the order in which they are given.
type Event struct {
	Date   day.Date
	Kind   EventKind
	Amount decimal.Decimal
	Of     Kind      // of a charge or a waiver
	Extra  Extra     // in place of that of the contract
	Until  day.Date  // of an excuse: the first day that counts again
	New    *NewTerms // of a change
}

// NewTerms is a new plan for a running loan: more time, another rate, a pause
// or more money. Loan.Principal and Loan.Paid are filled in here.
type NewTerms struct {
	Loan Loan
	// Everything puts late amounts and waiting interest into the new plan.
	// Otherwise they stay due.
	Everything bool
	TopUp      decimal.Decimal
}

// Due is an amount with its day.
type Due struct {
	Number int // zero for a charge by hand, the down payment and the closing
	On     day.Date
	Amounts
	Paid   Amounts
	Waived Amounts
	Moved  Amounts // into new terms
	Done   day.Date

	numbers, late decimal.Decimal // of penalties and of interest on late principal
	planned       decimal.Decimal // interest without that on late principal
	once          decimal.Decimal // the part of the penalty that does not grow
	fined         bool
	penaltyTax    decimal.Decimal
	changes       int // of terms, before it
}

func (d Due) Open() Amounts { return d.Amounts.Sub(d.Paid).Sub(d.Waived).Sub(d.Moved) }

// base is what makes a client late: all but penalties and their taxes.
func (d Due) base() decimal.Decimal {
	o := d.Open()
	return o.Principal.Add(o.Interest).Add(o.Fee)
}

// Applied says what became of one payment.
type Applied struct {
	Event int // its place in the list of events, -1 for money that was here already
	On    day.Date
	Paid  Amounts
	Early decimal.Decimal // principal before its day
	Held  decimal.Decimal
	Back  decimal.Decimal // to the client
}

// State is a loan in the morning of a day, with all events of that day. To
// know the interest of a day that ends, ask for the morning after it.
type State struct {
	On     day.Date
	Dues   []Due // until today
	Future []Due
	// Left is all principal that the client has, late, due or not due.
	Left decimal.Decimal
	// Accrued is interest that belongs to the days until now and is not due.
	Accrued decimal.Decimal
	// Earned is all that the institution has earned until now: what was due,
	// less what was waived, with the accrued interest. The difference between
	// two states of one loan is what must be booked.
	Earned   Amounts
	Held     decimal.Decimal // of the client, for the next due dates
	Back     decimal.Decimal // of the client, more than the loan needed and not given back yet
	Payments []Applied
	Ended    day.Date

	Late   int // days since the oldest open amount, without excused days
	OnTime int // installments paid on time in a row since the terms changed
	Kept   int // late days that the loan keeps until it is paid well again
}

// Owed is what is due now.
func (s State) Owed() (a Amounts) {
	for _, d := range s.Dues {
		a = a.Add(d.Open())
	}
	return a
}

// GroupDays are the late days that decide the risk group.
func (s State) GroupDays() int { return max(s.Late, s.Kept) }

// Income divides what was earned. When a loan is late for so many days, only
// what the client really paid is income; the rest waits outside of it.
func (s State) Income(stopAfter int) (income, suspended Amounts) {
	income = s.Earned
	income.Principal = decimal.Zero
	if stopAfter < 1 || s.GroupDays() < stopAfter {
		return income, suspended
	}
	paid := Amounts{}
	for _, p := range s.Payments {
		paid = paid.Add(p.Paid)
	}
	paid.Principal = decimal.Zero
	return paid, income.Sub(paid)
}

// Outlook is what a client must see before saying yes to a payment or to new
// terms: the plan before it and the plan after it.
type Outlook struct {
	Interest decimal.Decimal // of the whole loan, paid and to come
	Count    int             // installments to come
	Next     day.Date
	NextPay  decimal.Decimal
	Last     day.Date
}

func (s State) Outlook() (o Outlook) {
	for _, d := range s.Dues {
		o.Interest = o.Interest.Add(d.Interest).Sub(d.Waived.Interest).Sub(d.Moved.Interest)
	}
	for _, d := range s.Future {
		o.Interest = o.Interest.Add(d.Interest)
		if open := d.Open().Total(); open.IsPositive() {
			if o.Count++; o.Count == 1 {
				o.Next, o.NextPay = d.On, open
			}
			o.Last = d.On
		}
	}
	return o
}

type run struct {
	c       Contract
	r       Rounding
	p       *planner
	at      day.Date
	state   State
	excused [][2]day.Date
	number  int // installments before the terms changed
	changes int
	stopped bool            // since the death of the client
	total   decimal.Decimal // of penalties
	carried decimal.Decimal // interest from before the terms changed
}

func (c Contract) valid() bool {
	order := map[Slot]bool{}
	for _, s := range c.Order {
		if !slices.Contains(kinds, s.Kind) || !slices.Contains([]string{"", "past", "due"}, s.When) || order[s] {
			return false
		}
		order[s] = true
	}
	for _, k := range []Kind{OfPenalty, OfFee, OfInterest, OfPrincipal} {
		if !order[Slot{k, ""}] && !(order[Slot{k, "past"}] && order[Slot{k, "due"}]) {
			return false
		}
	}
	p, l := c.Penalty, c.Terms.Loan
	return c.Terms.valid() && c.Brought.valid(c.Terms.Loan) && c.Extra.valid() && c.LateBefore >= 0 && slices.Contains([]Recount{Never, ByDay, ByPayments}, c.Recount) && !(l.Flat && c.Recount != Never) &&
		!p.Amount.IsNegative() && !p.Rate.IsNegative() && !p.Percent.IsNegative() && !p.OnceLeast.IsNegative() && !p.OnceMost.IsNegative() && p.After >= 0 && !p.Most.IsNegative() && !p.MostPercent.IsNegative() &&
		(p.Rate.IsZero() && p.Percent.IsZero() || slices.Contains([]PenaltyOn{OnPrincipal, OnInterest, OnBoth, OnAll, OnLoan}, p.On)) && (p.Rate.IsZero() || p.YearDays == 360 || p.YearDays == 365) &&
		!c.Early.Amount.IsNegative() && !c.Early.Percent.IsNegative()
}

func (e Extra) valid() bool {
	return slices.Contains([]Extra{ExtraNext, ExtraLast, ExtraAll, ExtraHold, ExtraRefund}, e)
}

// State goes through the whole life of a loan. Nothing of an earlier answer is
// used, so a payment with an earlier date, a payment that is taken back or a
// waiver gives the same as if it had been known on its day.
func (c Contract) State(events []Event, on day.Date) (State, error) {
	s, err := c.run(events, on)
	if err != nil {
		return State{}, err
	}
	return s.finish()
}

func (c Contract) run(events []Event, on day.Date) (*run, error) {
	if !c.valid() || on.Before(c.Terms.Loan.Paid) {
		return nil, errTerms
	}
	s := &run{c: c, r: c.Terms.Loan.rounding(), at: c.Terms.Loan.Paid}
	s.state.Kept = c.LateBefore
	taxed := false
	for _, o := range c.Order {
		taxed = taxed || o.Kind == OfTax
	}
	if !taxed { // taxes go with what they belong to, before the fees
		n := slices.IndexFunc(c.Order, func(o Slot) bool { return o.Kind == OfFee || o.Kind == OfInterest })
		s.c.Order = slices.Insert(slices.Clone(c.Order), n, Slot{Kind: OfTax})
	}
	order := make([]int, 0, len(events))
	for n, e := range events {
		if e.Date.Before(c.Terms.Loan.Paid) {
			return nil, errTerms
		}
		if on.Before(e.Date) {
			continue
		}
		if order = append(order, n); e.Kind == Excuse {
			if !e.Date.Before(e.Until) {
				return nil, errTerms
			}
			s.excused = append(s.excused, [2]day.Date{e.Date, e.Until})
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return DaysBetween(events[b].Date, events[a].Date) })
	for n, at := range order {
		if events[at].Kind != Stop {
			continue
		}
		// Nobody is late from here on.
		until := on.Add(1)
		for _, later := range order[n:] {
			if e := events[later]; e.Kind == Change {
				until = e.Date
				break
			}
		}
		if events[at].Date.Before(until) {
			s.excused = append(s.excused, [2]day.Date{events[at].Date, until})
		}
	}
	slices.SortFunc(s.excused, func(a, b [2]day.Date) int { return DaysBetween(b[0], a[0]) })
	if err := s.start(); err != nil {
		return nil, err
	}
	if down := s.p.l.Down; down.IsPositive() {
		s.state.Dues = []Due{{On: s.at, Amounts: Amounts{Principal: down}}}
	}
	if err := s.agree(); err != nil {
		return nil, err
	}
	for _, n := range order {
		if err := s.to(events[n].Date); err != nil {
			return nil, err
		}
		if err := s.do(n, events[n]); err != nil {
			return nil, err
		}
	}
	return s, s.to(on)
}

func (s *run) due(i Installment) Due {
	s.c.Terms.charge(&i)
	number := i.Number
	if number > 0 {
		number += s.number
	}
	return Due{Number: number, On: i.Due, Amounts: Amounts{Fee: i.Fees, Tax: i.Tax, Interest: i.Interest, Principal: i.Principal}, planned: i.Interest, changes: s.changes}
}

// agree writes down the whole plan when interest never changes.
func (s *run) agree() error {
	if s.c.Recount != Never {
		return nil
	}
	list, err := s.p.rest()
	for _, i := range list {
		if i.Number > 0 {
			s.state.Future = append(s.state.Future, s.due(i))
		}
	}
	return err
}

// next gives the day of the next installment.
func (s *run) next() (day.Date, bool) {
	if s.c.Recount == Never {
		if len(s.state.Future) == 0 {
			return day.Date{}, false
		}
		return s.state.Future[0].On, true
	}
	if !s.state.Ended.IsZero() || s.stopped || s.p.over() {
		return day.Date{}, false
	}
	return s.p.dates[s.p.next].Due, true
}

// to goes on to the morning of a day. Installments of that day are due then.
func (s *run) to(on day.Date) error {
	for {
		due, more := s.next()
		if !more || on.Before(due) {
			break
		}
		s.count(due)
		if s.c.Recount == Never {
			s.state.Dues, s.state.Future = append(s.state.Dues, s.state.Future[0]), s.state.Future[1:]
			d := &s.state.Dues[len(s.state.Dues)-1]
			if d.Open().Total().IsZero() && d.Done.IsZero() {
				d.Done = d.On
			}
		} else {
			i, err := s.p.step()
			if err != nil {
				return err
			}
			if d := s.due(i); d.Total().IsPositive() {
				s.payAhead(&d)
				s.state.Dues = append(s.state.Dues, d)
			}
		}
		if s.state.Held.IsPositive() {
			paid := s.pay(&s.state.Held, s.state.Dues)
			s.state.Payments = append(s.state.Payments, Applied{Event: -1, On: s.at, Paid: paid})
		}
	}
	s.count(on)
	return nil
}

// payAhead lets money that came before its installment pay also the interest
// and the fees of it. Until now it lowered the principal and saved interest.
func (s *run) payAhead(d *Due) {
	money := s.p.ahead
	if !money.IsPositive() {
		return
	}
	one := []Due{*d}
	paid := s.pay(&money, one)
	*d = one[0]
	used := s.p.ahead.Sub(money)
	s.p.left, s.p.ahead = s.p.left.Add(used), money
	paid.Principal = paid.Principal.Sub(used)
	s.state.Payments = append(s.state.Payments, Applied{Event: -1, On: s.at, Paid: paid})
}

// real counts days without the excused ones.
func (s *run) real(from, to day.Date) int {
	if !from.Before(to) {
		return 0
	}
	days, at := DaysBetween(from, to), from
	for _, e := range s.excused {
		a, b := e[0], e[1]
		if a.Before(at) {
			a = at
		}
		if to.Before(b) {
			b = to
		}
		if a.Before(b) {
			days, at = days-DaysBetween(a, b), b
		}
	}
	return days
}

// most is the highest total of penalties; zero is no limit.
func (s *run) most() decimal.Decimal {
	p := s.c.Penalty
	share := s.r.Percent(s.c.Terms.Loan.Principal, p.MostPercent)
	if p.Most.IsZero() || share.IsPositive() && share.LessThan(p.Most) {
		return share
	}
	return p.Most
}

// count adds what late money costs for the days until a day.
func (s *run) count(until day.Date) {
	for _, r := range s.p.l.Rates {
		if s.at.Before(r.From) && r.From.Before(until) {
			s.countWith(r.From)
		}
	}
	// Two late installments reach a highest total together. Day by day it does
	// not matter when somebody looks.
	for s.most().IsPositive() && s.total.LessThan(s.most()) && s.at.Before(until) && s.owes() {
		s.countWith(s.at.Add(1))
	}
	s.countWith(until)
}

func (s *run) owes() bool {
	return slices.ContainsFunc(s.state.Dues, func(d Due) bool { return d.base().IsPositive() })
}

func (s *run) countWith(until day.Date) {
	p := s.c.Penalty
	from := s.at
	if s.at = until; !from.Before(until) || s.stopped {
		return
	}
	loan, first := s.left(from), true
	for n := range s.state.Dues {
		d := &s.state.Dues[n]
		if !d.base().IsPositive() {
			continue
		}
		open := d.Open()
		// What late money costs does not cost something again.
		agreed := decimal.Max(open.Interest.Sub(d.Interest.Sub(d.planned)), decimal.Zero)
		if s.c.Recount != Never {
			c := s.p.l.count()
			d.late = d.late.Add(open.Principal.Mul(s.p.rate(from, until)).Mul(whole(c.units(from, until))))
			interest := d.planned.Add(s.r.Divide(d.late, s.p.year()))
			_, before := s.r.Taxes(d.Interest, s.c.Terms.InterestTaxes)
			_, now := s.r.Taxes(interest, s.c.Terms.InterestTaxes)
			d.Interest, d.Tax = interest, d.Tax.Add(now).Sub(before)
		}
		if d.Number == 0 {
			continue // no penalty on a charge by hand
		}
		on := map[PenaltyOn]decimal.Decimal{OnPrincipal: open.Principal, OnInterest: agreed, OnBoth: open.Principal.Add(agreed), OnAll: open.Principal.Add(agreed).Add(open.Fee)}[p.On]
		if p.On == OnLoan && first {
			on, first = loan, false
		}
		was, is := s.real(d.On, from), s.real(d.On, until)
		if days := is - max(was, p.After); p.FromDue {
			d.numbers = d.numbers.Add(on.Mul(p.Rate).Mul(whole(is - was)))
		} else if days > 0 {
			d.numbers = d.numbers.Add(on.Mul(p.Rate).Mul(whole(days)))
		}
		if is > p.After {
			if !d.fined {
				d.fined, d.once = true, d.once.Add(p.Amount)
				if p.Percent.IsPositive() {
					share := decimal.Max(s.r.Percent(on, p.Percent), p.OnceLeast)
					if p.OnceMost.IsPositive() {
						share = decimal.Min(share, p.OnceMost)
					}
					d.once = d.once.Add(share)
				}
			}
			s.penalise(d)
		}
	}
}

func (s *run) penalise(d *Due) {
	p := s.c.Penalty
	penalty := decimal.Zero
	if p.Rate.IsPositive() {
		penalty = s.r.Divide(d.numbers, whole(100*p.YearDays))
	}
	more := penalty.Add(d.once).Sub(d.Penalty)
	if most := s.most(); most.IsPositive() {
		more = decimal.Min(more, most.Sub(s.total))
	}
	if !more.IsPositive() {
		return
	}
	d.Penalty, s.total = d.Penalty.Add(more), s.total.Add(more)
	_, tax := s.r.Taxes(d.Penalty, p.Taxes)
	d.Tax, d.penaltyTax = d.Tax.Add(tax).Sub(d.penaltyTax), tax
}

// left gives all principal that the client has on a day.
func (s *run) left(on day.Date) decimal.Decimal {
	sum := s.notDue(on)
	for _, d := range s.state.Dues {
		sum = sum.Add(d.Open().Principal)
	}
	return sum
}

// notDue gives the principal that is paid out and not due yet.
func (s *run) notDue(on day.Date) decimal.Decimal {
	if !s.state.Ended.IsZero() || s.stopped {
		return decimal.Zero
	}
	if s.c.Recount == Never {
		sum := decimal.Zero
		for _, d := range s.state.Future {
			sum = sum.Add(d.Open().Principal)
		}
		for _, m := range s.p.l.Later {
			if on.Before(m.Date) {
				sum = sum.Sub(m.Amount)
			}
		}
		return sum
	}
	sum := s.p.left
	for _, c := range s.p.changes[s.p.done:] {
		if !on.Before(c.Date) {
			sum = sum.Add(c.Amount)
		}
	}
	return sum
}

// accrued gives the interest of the days that belong to the next installment.
func (s *run) accrued() decimal.Decimal {
	if s.c.Recount == Never {
		return s.accruedAsAgreed()
	}
	if !s.state.Ended.IsZero() || s.stopped || s.p.next > s.p.last {
		return decimal.Zero
	}
	from, _ := s.p.span(s.p.next)
	if !from.Before(s.at) {
		return s.p.waiting
	}
	numbers, _, _ := s.p.interest(s.p.next, s.p.left, s.p.waiting, s.p.done, s.at.Add(1), s.at)
	return s.p.waiting.Add(s.r.Divide(numbers, s.p.year()))
}

// accruedAsAgreed divides the interest of the next installment that has some
// evenly over the days since the last one that had some.
func (s *run) accruedAsAgreed() decimal.Decimal {
	n := slices.IndexFunc(s.state.Future, func(d Due) bool { return d.Interest.IsPositive() })
	if n < 0 {
		return decimal.Zero
	}
	next, from, carried := s.state.Future[n], s.p.l.Paid, s.carried
	for _, d := range s.state.Dues {
		if d.Number > 0 && d.changes == s.changes && d.planned.IsPositive() {
			from, carried = d.On, decimal.Zero
		}
	}
	days := DaysBetween(from, s.at)
	if days <= 0 {
		return carried
	}
	return carried.Add(s.r.Divide(next.Interest.Sub(carried).Mul(whole(days)), whole(DaysBetween(from, next.On))))
}

// pay pays what is due, in the order of the contract.
func (s *run) pay(money *decimal.Decimal, dues []Due) (paid Amounts) {
	give := func(d *Due, slot Slot) {
		if slot.When == "past" && !d.On.Before(s.at) || slot.When == "due" && d.On.Before(s.at) {
			return
		}
		open := d.Open()
		x := decimal.Min(*money, *open.of(slot.Kind))
		if !x.IsPositive() {
			return
		}
		*money = money.Sub(x)
		*d.Paid.of(slot.Kind) = d.Paid.of(slot.Kind).Add(x)
		*paid.of(slot.Kind) = paid.of(slot.Kind).Add(x)
		if d.Open().Total().IsZero() {
			d.Done = s.at
		}
	}
	if s.c.OldestFirst {
		for n := range dues {
			for _, slot := range s.c.Order {
				give(&dues[n], slot)
			}
		}
		return paid
	}
	for _, slot := range s.c.Order {
		for n := range dues {
			give(&dues[n], slot)
		}
	}
	return paid
}

func (s *run) do(n int, e Event) error {
	if e.Kind == Excuse {
		return nil
	}
	if !s.state.Ended.IsZero() && e.Kind != Pay && e.Kind != Return || e.Amount.IsNegative() || !e.Amount.Equal(e.Amount.Round(s.r.Decimals)) || e.Extra != "" && !e.Extra.valid() {
		return errTerms
	}
	switch e.Kind {
	case Pay, Close:
		if !e.Amount.IsPositive() {
			return errTerms
		}
		if e.Kind == Close {
			if err := s.end(); err != nil {
				return err
			}
		}
		money, a := e.Amount, Applied{Event: n, On: s.at}
		a.Paid = s.pay(&money, s.state.Dues)
		if e.Kind == Close && s.state.Owed().Total().IsPositive() {
			return errTooLittle
		}
		if money.IsPositive() {
			how := s.c.Extra
			if e.Extra != "" {
				how = e.Extra
			}
			s.extra(&money, how, &a)
			a.Back, s.state.Back = money, s.state.Back.Add(money)
		}
		s.state.Payments = append(s.state.Payments, a)
		s.allPaid()
		return nil
	case Charge:
		d := Due{On: e.Date, changes: s.changes}
		if e.Of != OfFee && e.Of != OfPenalty || !e.Amount.IsPositive() {
			return errTerms
		}
		*d.of(e.Of) = e.Amount
		s.state.Dues = append(s.state.Dues, d)
		return nil
	case Waive:
		money := e.Amount
		for n := range s.state.Dues {
			d := &s.state.Dues[n]
			open := d.Open()
			if e.Of == "" {
				return errTerms
			}
			if x := decimal.Min(money, *open.of(e.Of)); x.IsPositive() {
				*d.Waived.of(e.Of) = d.Waived.of(e.Of).Add(x)
				if money = money.Sub(x); d.Open().Total().IsZero() {
					d.Done = s.at
				}
			}
		}
		if money.IsPositive() {
			return errTooLittle // there is not so much to waive
		}
		return nil
	case Change:
		return s.renew(e)
	case Stop:
		if err := s.allDue(false); err != nil {
			return err
		}
		s.stopped = true
		return nil
	case Return:
		money := e.Amount
		for _, from := range []*decimal.Decimal{&s.state.Back, &s.state.Held} {
			x := decimal.Min(money, *from)
			money, *from = money.Sub(x), from.Sub(x)
		}
		if money.IsPositive() || !e.Amount.IsPositive() {
			return errTooLittle // there is not so much to give back
		}
		return nil
	}
	return errTerms
}

// allPaid ends a loan whose agreed installments are all paid before their day.
func (s *run) allPaid() {
	if s.c.Recount != Never || len(s.state.Future) == 0 || slices.ContainsFunc(s.state.Future, func(d Due) bool { return d.Open().Total().IsPositive() }) {
		return
	}
	s.state.Dues, s.state.Future, s.state.Ended = append(s.state.Dues, s.state.Future...), nil, s.at
}

// extra puts money in its place that is more than what is due.
func (s *run) extra(money *decimal.Decimal, how Extra, a *Applied) {
	if !s.state.Ended.IsZero() {
		return
	}
	switch how {
	case ExtraRefund:
		return
	case ExtraHold:
		if _, more := s.next(); more {
			a.Held, s.state.Held = *money, s.state.Held.Add(*money)
			*money = decimal.Zero
		}
		return
	}
	if s.c.Recount == Never {
		s.extraAsAgreed(money, how, a)
		return
	}
	x := decimal.Min(*money, s.notDue(s.at))
	if !x.IsPositive() {
		return
	}
	c := change{Movement: Movement{s.at, x.Neg()}, waits: s.c.Recount == ByPayments}
	switch how {
	case ExtraNext:
		c.how = ahead
	case ExtraLast:
		c.how = sooner
	}
	s.p.change(c)
	a.Early, a.Paid.Principal, *money = x, a.Paid.Principal.Add(x), money.Sub(x)
}

// extraAsAgreed pays installments that are not due yet, with their interest.
func (s *run) extraAsAgreed(money *decimal.Decimal, how Extra, a *Applied) {
	future := s.state.Future
	take := func(some *decimal.Decimal, d []Due) {
		paid := s.pay(some, d)
		a.Early, a.Paid = a.Early.Add(paid.Principal), a.Paid.Add(paid)
	}
	switch how {
	case ExtraNext:
		for n := range future {
			take(money, future[n:n+1])
		}
	case ExtraLast:
		for n := len(future) - 1; n >= 0; n-- {
			take(money, future[n:n+1])
		}
	case ExtraAll:
		weights, all := make([]decimal.Decimal, len(future)), decimal.Zero
		for n, d := range future {
			weights[n] = d.Open().Total()
			all = all.Add(weights[n])
		}
		parts, err := s.r.Share(decimal.Min(*money, all), weights)
		if err != nil {
			return
		}
		for n := range future {
			*money = money.Sub(parts[n])
			take(&parts[n], future[n:n+1])
			*money = money.Add(parts[n])
		}
	}
}

// credit gives what was paid for interest, fees and taxes of installments that
// are not due yet.
func (s *run) credit() (sum Amounts) {
	for _, d := range s.state.Future {
		sum = sum.Add(d.Paid)
	}
	sum.Principal = decimal.Zero
	return sum
}

// end makes everything due now: the principal, the interest until today and
// the fee for the early end.
func (s *run) end() error {
	if err := s.allDue(!s.stopped); err != nil {
		return err
	}
	s.state.Ended = s.at
	return nil
}

// allDue makes what is left due now. Whoever ends a loan early pays for it.
func (s *run) allDue(early bool) error {
	for _, m := range s.p.l.Later {
		if s.at.Before(m.Date) {
			return errTerms // a part is still to be paid out
		}
	}
	d := Due{On: s.at, changes: s.changes}
	d.Principal, d.Interest = s.notDue(s.at), s.accrued()
	if early && s.c.Early.AllInterest {
		d.Interest = decimal.Zero
		if s.c.Recount == Never {
			for _, f := range s.state.Future {
				d.Interest = d.Interest.Add(f.Interest)
			}
		} else {
			list, err := s.p.rest()
			if err != nil {
				return err
			}
			for _, i := range list {
				d.Interest = d.Interest.Add(i.Interest)
			}
		}
	}
	_, d.Tax = s.r.Taxes(d.Interest, s.c.Terms.InterestTaxes)
	if early && d.Principal.IsPositive() {
		var tax decimal.Decimal
		d.Fee = s.c.Early.Amount.Add(s.r.Percent(d.Principal, s.c.Early.Percent))
		_, tax = s.r.Taxes(d.Fee, s.c.Early.Taxes)
		d.Tax = d.Tax.Add(tax)
	}
	credit := s.credit()
	money := credit.Total().Add(s.state.Held)
	s.state.Dues = append(s.state.Dues, d)
	s.state.Future, s.state.Held = nil, decimal.Zero
	if money.IsPositive() {
		s.state.Payments = append(s.state.Payments, Applied{Event: -1, On: s.at, Paid: s.pay(&money, s.state.Dues).Sub(credit)})
		s.state.Held = money
	}
	return nil
}

// renew gives a running loan new terms.
func (s *run) renew(e Event) error {
	if e.New == nil || e.New.TopUp.IsNegative() || e.New.Loan.Flat && s.c.Recount != Never || len(s.p.l.Later) > 0 && s.at.Before(s.p.l.Later[len(s.p.l.Later)-1].Date) {
		return errTerms
	}
	s.state.Kept = max(s.kept(), s.lateDays())
	loan := e.New.Loan
	loan.Paid, loan.Decimals, loan.HalfEven = s.at, s.r.Decimals, s.r.HalfEven
	waiting := s.accrued()
	loan.Principal = s.notDue(s.at).Add(e.New.TopUp)
	if credit := s.credit(); credit.Total().IsPositive() {
		// What was paid ahead for interest that is no longer planned pays
		// back principal.
		loan.Principal = loan.Principal.Sub(credit.Total())
		moved := Amounts{Principal: credit.Total()}
		s.state.Payments = append(s.state.Payments, Applied{Event: -1, On: s.at, Paid: moved.Sub(credit), Early: moved.Principal})
	}
	if e.New.Everything {
		if waiting.IsPositive() {
			_, tax := s.r.Taxes(waiting, s.c.Terms.InterestTaxes)
			s.state.Dues = append(s.state.Dues, Due{On: s.at, Amounts: Amounts{Interest: waiting, Tax: tax}, changes: s.changes})
			waiting = decimal.Zero
		}
		for n := range s.state.Dues {
			d := &s.state.Dues[n]
			loan.Principal = loan.Principal.Add(d.Open().Total())
			if d.Moved = d.Moved.Add(d.Open()); d.Done.IsZero() {
				d.Done = s.at
			}
		}
	}
	p, err := plan(loan, waiting)
	if err != nil {
		return err
	}
	for _, d := range s.state.Dues {
		s.number = max(s.number, d.Number)
	}
	s.carried = waiting
	s.p, s.state.Future, s.stopped = p, nil, false
	s.changes++
	return s.agree()
}

func (s *run) lateDays() int {
	for _, d := range s.state.Dues {
		if d.On.Before(s.at) && d.base().IsPositive() {
			return s.real(d.On, s.at)
		}
	}
	return 0
}

// kept gives the late days from before the terms changed, until the loan is
// paid well again.
func (s *run) kept() int {
	if s.onTime() >= s.c.CureAfter {
		return 0
	}
	return s.state.Kept
}

func (s *run) onTime() (count int) {
	for _, d := range s.state.Dues {
		if d.Number == 0 || d.changes < s.changes {
			continue
		}
		switch {
		case !d.Done.IsZero() && !d.On.Before(d.Done):
			count++
		case s.real(d.On, s.at) > 0 && (d.Done.IsZero() || s.real(d.On, d.Done) > 0):
			count = 0
		}
	}
	return count
}

func (s *run) finish() (State, error) {
	out := &s.state
	out.On = s.at
	if s.c.Recount != Never && out.Ended.IsZero() && !s.stopped {
		list, err := s.p.rest()
		if err != nil {
			return *out, err
		}
		for _, i := range list {
			if i.Number == 0 {
				continue
			}
			if d := s.due(i); d.Total().IsPositive() {
				out.Future = append(out.Future, d)
			}
		}
	}
	out.Left, out.Accrued = s.left(s.at), s.accrued()
	for _, d := range out.Dues {
		out.Earned = out.Earned.Add(d.Amounts).Sub(d.Waived)
	}
	out.Earned.Principal = decimal.Zero
	out.Earned.Interest = out.Earned.Interest.Add(out.Accrued)
	if len(out.Future) == 0 && out.Ended.IsZero() && out.Owed().Total().IsZero() {
		for _, d := range out.Dues {
			if out.Ended.Before(d.Done) {
				out.Ended = d.Done
			}
		}
	}
	out.Late, out.OnTime, out.Kept = s.lateDays(), s.onTime(), s.kept()
	return *out, nil
}

// Settlement says what it costs to end a loan on a day. The client sees it
// before saying yes.
type Settlement struct {
	Due   Amounts         // already due
	Early Amounts         // because it ends now: the rest of the loan, interest until today, the fee
	Total decimal.Decimal // to pay, less money that is here already
	Saved decimal.Decimal // interest that will not be paid
}

func (c Contract) Settle(events []Event, on day.Date) (Settlement, error) {
	was, err := c.State(events, on)
	if err != nil {
		return Settlement{}, err
	}
	s, err := c.run(events, on)
	if err != nil {
		return Settlement{}, err
	}
	if !was.Ended.IsZero() {
		return Settlement{}, errTerms
	}
	if err = s.end(); err != nil {
		return Settlement{}, err
	}
	out := Settlement{Due: was.Owed(), Early: s.state.Dues[len(s.state.Dues)-1].Amounts}
	out.Total = s.state.Owed().Total()
	out.Saved = was.Outlook().Interest.Sub(s.state.Outlook().Interest)
	return out, nil
}
