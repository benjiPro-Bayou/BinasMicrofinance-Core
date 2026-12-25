package loans

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

const samePerson = "who asked for the yes to this loan cannot pay it out"

// paidParts gives the loans of an application, by client.
func paidParts(ctx context.Context, q database.Querier, application uuid.UUID) (map[uuid.UUID]coreapi.Named, error) {
	rows, err := q.Query(ctx, `SELECT client_id, id, number FROM loans.account WHERE application_id = $1`, application)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]coreapi.Named{}
	var client uuid.UUID
	var x coreapi.Named
	_, err = pgx.ForEachRow(rows, []any{&client, &x.Id, &x.Name}, func() error { out[client] = x; return nil })
	return out, err
}

// allowed says why an application cannot be paid out on this day.
func (a *application) allowed(today day.Date) error {
	if a.stage != coreapi.StageReady {
		return errStage
	}
	if today.Before(a.payoutOn) {
		return problem("payout_early", "the client accepted a loan that is paid out on "+a.payoutOn.String()+" or later")
	}
	for _, p := range a.parts {
		if p.takes() && p.contract != nil {
			if x := p.contract.Terms.Loan; len(x.Dates) > 0 && !today.Before(x.Dates[0].Due) {
				return problem("payout_late", "the first payment would be due already on "+x.Dates[0].Due.String()+"; take the yes back and decide again")
			}
		}
	}
	return nil
}

// again makes the checks of the decision once more, with what is true today.
// The product is the one that the client accepted.
func (a *application) again(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date) (f facts, err error) {
	if f, err = factsOf(ctx, q, *a.approvedOn, *a); err != nil {
		return f, err
	}
	f.today = today
	now := *a
	now.parts = slices.DeleteFunc(slices.Clone(a.parts), func(p part) bool { return !p.takes() })
	if err := f.look(ctx, q, k, &now); err != nil {
		return f, err
	}
	f.place = map[uuid.UUID]int{}
	for n, p := range now.parts {
		terms, err := products.Explain(*p.contract, *p.from)
		if err != nil {
			return f, err
		}
		f.terms, f.place[p.client] = append(f.terms, terms), n
	}
	l, err := look(ctx, q, &now, &f)
	if err != nil {
		return f, err
	}
	if stop := l.has(coreapi.CheckStops); stop != nil {
		says := stop.Says
		if stop.Client != nil {
			says = stop.Client.Name + ": " + says
		}
		return f, problem(stop.code, says)
	}
	if higher := l.has(coreapi.CheckHigher); higher != nil && !a.committee {
		return f, problem("committee_needed", higher.Says)
	}
	return f, nil
}

// asPaid is the contract of a loan that is paid out today. The days of the
// payments stay as the client accepted them, so a later payout costs less, not
// more. What a fee at the start costs is a fixed amount from now on.
func asPaid(c calculation.Contract, today day.Date) (calculation.Contract, calculation.Offer, error) {
	offer, err := c.Terms.Offer()
	if err != nil {
		return c, offer, err
	}
	x := &c.Terms.Loan
	x.Paid = today
	for len(x.Rates) > 0 && !today.Before(x.Rates[0].From) {
		x.Rate, x.Rates = x.Rates[0].Rate, x.Rates[1:]
	}
	c.Terms.Fees = slices.Clone(c.Terms.Fees)
	n := 0
	for i := range c.Terms.Fees {
		if f := &c.Terms.Fees[i]; f.When != calculation.EachInstallment {
			f.Of, f.Amount, f.Percent = calculation.NothingElse, offer.Start[n].Amount, decimal.Zero
			n++
		}
	}
	return c, offer, nil
}

// booksFor fits the books of the product to one loan.
func booksFor(b products.LoanBooks, t calculation.Terms, plan calculation.Offer) (out kept, start []startFee, err error) {
	out.LoanBooks = b
	if len(b.Charges) != len(t.Fees) {
		return out, nil, fmt.Errorf("loans: the product has %d fees and the contract %d", len(b.Charges), len(t.Fees))
	}
	r := calculation.Rounding{Decimals: t.Loan.Decimals, HalfEven: t.Loan.HalfEven}
	n := 0
	for i, f := range t.Fees {
		to := b.Charges[i]
		if f.When != calculation.EachInstallment {
			line := plan.Start[n]
			n++
			fee := startFee{Name: line.Name, Amount: line.Amount, Tax: line.Tax, How: line.How, Optional: line.Optional, Income: to.Income}
			each, _ := r.Taxes(line.Amount, f.Taxes)
			for j, tax := range each {
				if !tax.IsZero() {
					fee.Taxes = append(fee.Taxes, share{to.Taxes[j].To, tax})
				}
			}
			start = append(start, fee)
			continue
		}
		// What this fee alone brings says how much of all fees goes to its account.
		one := t
		f.Taxes, f.Optional = nil, false
		one.Fees, one.InterestTaxes = []calculation.Fee{f}, nil
		alone, err := one.Offer()
		if err != nil {
			return out, nil, err
		}
		out.FeeWeights = append(out.FeeWeights, alone.Fees)
		at := slices.IndexFunc(out.FeeTo, func(s share) bool { return s.Account == to.Income })
		if at < 0 {
			at, out.FeeTo = len(out.FeeTo), append(out.FeeTo, share{Account: to.Income})
		}
		out.FeeTo[at].Weight = out.FeeTo[at].Weight.Add(alone.Fees)
	}
	return out, start, nil
}

// PayOut opens the loan accounts of an accepted application and puts the money
// into savings accounts. Of a group some members can be first.
func (m *Module) PayOut(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.LoanPayoutInput) (int, error) {
	in.Note = text(in.Note)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	before, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	a := *before
	if err := a.allowed(c.BusinessDate); err != nil {
		return 0, err
	}
	var same bool
	if err := tx.QueryRow(ctx, `SELECT user_id = $2 FROM loans.step WHERE application_id = $1 AND stage = 'offer' ORDER BY id DESC LIMIT 1`, id, c.Actor.ID).Scan(&same); err != nil {
		return 0, err
	}
	if same {
		return 0, problem("same_person", samePerson)
	}
	f, err := a.again(ctx, tx, k, c.BusinessDate)
	if err != nil {
		return 0, err
	}
	done, err := paidParts(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	total := decimal.Zero
	for n, x := range in.Members {
		field := fmt.Sprintf("members.%d.", n)
		at := slices.IndexFunc(a.parts, func(p part) bool { return p.client == x.ClientId })
		if at < 0 || !a.parts[at].takes() {
			return 0, httpapi.Wrong(field+"client_id", "not_a_member", "this client did not accept a loan of this application")
		}
		if _, twice := done[x.ClientId]; twice {
			return 0, httpapi.Wrong(field+"client_id", "loan_paid_out", "the loan of this client is paid out already")
		}
		l, err := m.open(ctx, tx, c, &a, &f, a.parts[at], x, field, value2(in.Note))
		if err != nil {
			return 0, err
		}
		done[x.ClientId], total = coreapi.Named{Id: l.id}, total.Add(l.amount)
	}
	if err := worth(ctx, tx, c, f.currency, total); err != nil {
		return 0, err
	}
	if !slices.ContainsFunc(a.parts, func(p part) bool { _, paid := done[p.client]; return p.takes() && !paid }) {
		a.stage, a.stageOn = coreapi.StagePaid, c.BusinessDate
	}
	return a.save(ctx, tx, c, before, nil)
}

func value2(t *string) string {
	if t == nil {
		return ""
	}
	return *t
}

// worth tells the rules for checkers how much money a change is about.
func worth(ctx context.Context, q database.Querier, c change.Record, currency money.Currency, sum decimal.Decimal) error {
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return err
	}
	if currency.Code() == home.GroupCurrency {
		c.Moves(sum)
	} else {
		c.Moves(change.Unvalued)
	}
	return nil
}

// moneyAccounts gives the savings accounts that can get a loan: those of the
// borrower and those of the group.
func moneyAccounts(ctx context.Context, q database.Querier, currency string, clients ...uuid.UUID) (out []accounts.Brief, err error) {
	for _, id := range slices.Compact(clients) {
		list, err := accounts.Savings(ctx, q, id)
		if err != nil {
			return nil, err
		}
		for _, b := range list {
			if b.Currency == currency {
				out = append(out, b)
			}
		}
	}
	return out, nil
}

// open makes one loan and pays it out, or the first part of it.
func (m *Module) open(ctx context.Context, tx pgx.Tx, c change.Record, a *application, f *facts, p part, in coreapi.LoanPayoutMemberInput, field, note string) (*loan, error) {
	if err := m.Limits.Opens(ctx, tx, p.client, a.product); err != nil {
		return nil, err
	}
	list, err := moneyAccounts(ctx, tx, a.currency, p.client, a.client)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list, func(b accounts.Brief) bool { return b.ID == in.AccountId && !b.ForLoans }) {
		return nil, httpapi.Wrong(field+"account_id", "savings_wrong", "choose an active savings account of this client in "+a.currency+", and not one that waits for the loan")
	}
	terms, offer, err := asPaid(*p.contract, c.BusinessDate)
	if err != nil {
		return nil, err
	}
	olds, late, err := a.holdOlds(ctx, tx, p.client, c.BusinessDate)
	if err != nil {
		return nil, err
	}
	if terms.LateBefore = late; terms.CureAfter == 0 {
		terms.CureAfter = cureAfter
	}
	b, err := products.LoanBooksOf(ctx, tx, a.product, p.from.Version, *a.approvedOn)
	if err != nil {
		return nil, err
	}
	l := &loan{id: in.LoanId, client: p.client, office: a.office, officer: a.officer, product: a.product, application: &a.id, money: &in.AccountId, control: b.Portfolio, number: "-", currency: f.currency, amount: p.amount(),
		contract: terms, from: *p.from, booked: books{}, status: coreapi.LoanRuns, paidOn: c.BusinessDate, purpose: p.purpose, sector: a.sector, employer: a.employer, insider: p.insider, counts: b.Counts, monthly: p.monthly}
	if a.client != p.client {
		l.group = &a.client
	}
	if l.books, l.start, err = booksFor(b, terms.Terms, offer); err != nil {
		return nil, err
	}
	l.saves(b.SavingsPercent, list)
	if len(in.Later) > 0 {
		if err := l.divided(c.BusinessDate, in.Later, field); err != nil {
			return nil, err
		}
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		if len(in.Later) > 0 {
			return nil, httpapi.Wrong(field+"later", "parts_impossible", "the payments of this loan cannot be worked out with these parts")
		}
		return nil, err
	}
	if err := ledger.OpenCustomer(ctx, tx, c, ledger.CustomerAccount{ID: l.id, Account: l.control, Office: l.office, Currency: a.currency}); err != nil {
		return nil, err
	}
	if !c.Trial() {
		if l.number, err = numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberLoan, Record: l.id, Office: l.office, Product: b.Code, Currency: a.currency}); err != nil {
			return nil, err
		}
	}
	// Fees that are added to the loan stay with the institution; the others
	// are taken from the account.
	gets, fees, tax, own := s.Left, decimal.Zero, decimal.Zero, decimal.Zero
	for _, x := range l.start {
		switch x.How {
		case calculation.AddedToLoan:
			gets = gets.Sub(x.all())
		case calculation.TakenFromLoan:
			own = own.Add(x.all())
			fallthrough
		default:
			fees, tax = fees.Add(x.Amount), tax.Add(x.Tax)
		}
	}
	if gets.LessThan(own) || !gets.IsPositive() {
		return nil, httpapi.Wrong(field+"later", "parts_impossible", "the first part must be more than the fees of the loan")
	}
	booked, _, err := l.entry(ctx, tx, c, m, s, l.start, false, accounts.ForLoan{Money: gets, Fees: fees, Tax: tax, Source: "loan.payout", What: "loan paid out", Note: note})
	if err != nil {
		return nil, onAccount(err, field+"account_id")
	}
	l.stands(s)
	if in.Automatic != nil && *in.Automatic {
		if err := m.agrees(ctx, tx, c, l, in.AccountId, in.SignedBy); err != nil {
			return nil, onAccount(err, field+"account_id")
		}
		l.automatic = true
	}
	if err := l.insert(ctx, tx, c); err != nil {
		return nil, err
	}
	if err := l.moved(ctx, tx, c, movement{entry: booked, account: l.money, kind: coreapi.LoanPaidOut, amount: gets, Amounts: calculation.Amounts{Principal: s.Left.Neg()}, note: note}); err != nil {
		return nil, err
	}
	if err := m.paysBack(ctx, tx, c, l, olds); err != nil {
		return nil, onAccount(err, field+"account_id")
	}
	if err := keeps(ctx, tx, c, l); err != nil {
		return nil, err
	}
	return l, l.told(ctx, tx, c, "Paid out", map[string]any{"amount": l.words(l.amount), "into": gets.StringFixed(int32(l.currency.Decimals())), "account": *l.money})
}

// onAccount puts what is wrong with a sum onto the choice of the account.
func onAccount(err error, field string) error { return at(err, map[string]string{"amount": field}) }

// entry books the difference between a state and what is booked, together with
// money of the savings account and fees.
func (l *loan) entry(ctx context.Context, tx pgx.Tx, c change.Record, m *Module, s calculation.State, fees []startFee, back bool, o accounts.ForLoan) (uuid.UUID, books, error) {
	now, err := l.target(s)
	if err != nil {
		return uuid.Nil, nil, err
	}
	diff := now.without(l.booked)
	id, err := l.post(ctx, tx, c, m, diff, fees, back, o)
	l.booked = now
	return id, diff, err
}

func (l *loan) post(ctx context.Context, tx pgx.Tx, c change.Record, m *Module, diff books, fees []startFee, back bool, o accounts.ForLoan) (uuid.UUID, error) {
	lines, err := l.lines(diff)
	if err != nil {
		return uuid.Nil, err
	}
	more, err := l.feeLines(fees, back)
	if err != nil {
		return uuid.Nil, err
	}
	o.Account, o.SourceID, o.Lines = *l.money, l.id, append(lines, more...)
	done, err := m.Accounts.BookLoan(ctx, tx, c, o)
	return done.ID, err
}

// divided puts the parts of a loan down that are paid out later.
func (l *loan) divided(today day.Date, later []coreapi.LoanPayoutPart, field string) error {
	if l.contract.Terms.Loan.Flat || len(later) >= l.books.PartsMost {
		return httpapi.Wrong(field+"later", "too_many_parts", fmt.Sprintf("this product pays a loan out in at most %d parts", partsMost(l.contract, l.books.PartsMost)))
	}
	rest := l.amount
	last := today
	l.parts = []tranche{{number: 1, planned: today, status: coreapi.PartPaid, paidOn: &today}}
	for n, x := range later {
		at := fmt.Sprintf("%slater.%d.", field, n)
		sum, err := money.Parse(x.Amount, l.currency)
		if err != nil {
			return httpapi.Wrong(at+"amount", "too_many_decimals", fmt.Sprintf("at most %d digits after the point", l.currency.Decimals()))
		}
		if !sum.Decimal().IsPositive() {
			return httpapi.Wrong(at+"amount", "field_wrong", "this must be more than zero")
		}
		if !last.Before(x.On) || !x.On.Before(l.end()) {
			return httpapi.Wrong(at+"on", "date_wrong", "each part comes after the one before it, and before the last payment on "+l.end().String())
		}
		rest, last = rest.Sub(sum.Decimal()), x.On
		if !rest.IsPositive() {
			return httpapi.Wrong(at+"amount", "above_loan", "all parts together are the loan of "+l.words(l.amount)+", and something must be paid out today")
		}
		l.parts = append(l.parts, tranche{number: n + 2, amount: sum.Decimal(), planned: x.On, status: coreapi.PartWaits})
	}
	l.parts[0].amount = rest
	return nil
}

// partsMost: flat interest is for the whole loan from the first day, so such a
// loan cannot come in parts.
func partsMost(c calculation.Contract, most int) int {
	if c.Terms.Loan.Flat {
		return 1
	}
	return max(most, 1)
}

// running holds a loan that somebody wants to change.
func running(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*loan, error) {
	l, err := holdLoan(ctx, tx, id, &version)
	if err == nil && l.status != coreapi.LoanRuns {
		err = errOver
	}
	return l, err
}

// PayPart pays the next part of a loan out after somebody looked, or says that
// it and all after it are not needed any more.
func (m *Module) PayPart(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanPartInput) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	n := slices.IndexFunc(l.parts, func(t tranche) bool { return t.status == coreapi.PartWaits })
	if in.What == coreapi.DropParts {
		n = slices.IndexFunc(l.parts, func(t tranche) bool { return t.status == coreapi.PartWaits && t.number == in.Number })
	}
	if n < 0 || l.parts[n].number != in.Number {
		return 0, httpapi.Wrong("number", "part_wrong", "this part does not wait, or another one comes first")
	}
	if err := files.Attach(ctx, tx, c, "files", AccountRecord, l.id, in.Files); err != nil {
		return 0, err
	}
	l.version++
	p := &l.parts[n]
	p.note, p.files = &in.Note, in.Files
	what, more := "Part paid out", map[string]any{"part": in.Number, "amount": l.words(p.amount), "note": in.Note, "files": in.Files}
	if in.What == coreapi.DropParts {
		what = "Parts not paid out any more"
		dropped := decimal.Zero
		for i := n; i < len(l.parts); i++ {
			dropped = dropped.Add(l.parts[i].amount)
			l.parts[i].status = coreapi.PartDropped
		}
		more["amount"] = l.words(dropped)
	} else {
		if err := m.partAllowed(ctx, tx, c, l); err != nil {
			return 0, err
		}
		p.status, p.paidOn = coreapi.PartPaid, &c.BusinessDate
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return 0, httpapi.Wrong("number", "parts_impossible", "the payments of this loan cannot be worked out with these parts")
	}
	if in.What == coreapi.DropParts {
		if err := l.adjust(ctx, tx, c, s, "loan.part"); err != nil {
			return 0, err
		}
	} else if err := m.pays(ctx, tx, c, l, s, *p, in.Note); err != nil {
		return 0, err
	}
	for _, t := range l.parts[n:] {
		if t.status != coreapi.PartWaits {
			if _, err := tx.Exec(ctx, `UPDATE loans.tranche SET status = $3, paid_on = $4, note = $5, files = $6, change_id = $7 WHERE loan_id = $1 AND number = $2`, l.id, t.number, t.status, t.paidOn, t.note, append([]uuid.UUID{}, t.files...), c.ID); err != nil {
				return 0, err
			}
		}
	}
	l.stands(s)
	if err := l.ends(ctx, tx, c, s); err != nil {
		return 0, err
	}
	if err := write(ctx, tx, c, l); err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, what, more)
}

// partAllowed: more money only for a client who pays and whom nobody stops.
func (m *Module) partAllowed(ctx context.Context, tx pgx.Tx, c change.Record, l *loan) error {
	if err := m.Limits.Opens(ctx, tx, l.client, l.product); err != nil {
		return err
	}
	state, err := watch.StateOf(ctx, tx, l.client)
	if err != nil {
		return err
	}
	if state.Open || state.Stopped {
		return problem("compliance_first", "the compliance office must agree to this client first")
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return err
	}
	if late := past(s).Total(); late.IsPositive() {
		return problem("loan_late", l.words(late)+" of this loan is late; it must be paid before the next part")
	}
	if !c.BusinessDate.Before(l.end()) {
		return problem("payout_late", "the last payment of this loan is due already")
	}
	return nil
}

// pays brings one more part to the client, with the charges for a part.
func (m *Module) pays(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, s calculation.State, p tranche, note string) error {
	charges, err := products.PartFees(ctx, tx, l.product, c.BusinessDate, p.amount, l.rounding())
	if err != nil {
		return err
	}
	var fees []startFee
	fee, tax := decimal.Zero, decimal.Zero
	for _, x := range charges {
		percents := make([]decimal.Decimal, len(x.Taxes))
		for n, t := range x.Taxes {
			percents[n] = t.Percent
		}
		each, all := l.rounding().Taxes(x.Amount, percents)
		one := startFee{Name: x.Name, Amount: x.Amount, Tax: all, How: calculation.PaidApart, Income: x.Income}
		for n, d := range each {
			if !d.IsZero() {
				one.Taxes = append(one.Taxes, share{x.Taxes[n].To, d})
			}
		}
		fees, fee, tax = append(fees, one), fee.Add(x.Amount), tax.Add(all)
	}
	entry, _, err := l.entry(ctx, tx, c, m, s, fees, false, accounts.ForLoan{Money: p.amount, Fees: fee, Tax: tax, Source: "loan.part", What: "loan paid out", Note: note})
	if err != nil {
		return err
	}
	l.start = append(l.start, fees...)
	l.principal = s.Left
	if err := worth(ctx, tx, c, l.currency, p.amount); err != nil {
		return err
	}
	return l.moved(ctx, tx, c, movement{entry: entry, account: l.money, kind: coreapi.LoanPartPaidOut, amount: p.amount, Amounts: calculation.Amounts{Principal: p.amount.Neg()}, note: note})
}

// adjust books what changed in a loan without any money of an account.
func (l *loan) adjust(ctx context.Context, tx pgx.Tx, c change.Record, s calculation.State, source string) error {
	now, err := l.target(s)
	if err != nil {
		return err
	}
	diff := now.without(l.booked)
	if l.booked = now; len(diff) == 0 {
		return nil
	}
	lines, err := l.lines(diff)
	if err != nil {
		return err
	}
	_, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: l.id, Office: l.office, Lines: lines})
	return err
}

// Cancel takes a loan back in the first days. The client gives back what came
// into the account, and it costs nothing.
func (m *Module) Cancel(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanCancelInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	rules, err := Rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	if until := l.cancelUntil(rules); until == nil || until.Before(c.BusinessDate) {
		return 0, problem("days_over", "the days in which the client can give this loan back are over")
	}
	if len(l.happened()) > 0 {
		return 0, problem("paid_already", "something was paid on this loan already")
	}
	got, fees, tax := decimal.Zero, decimal.Zero, decimal.Zero
	got = l.principal
	for _, x := range l.start {
		if x.How == calculation.AddedToLoan {
			got = got.Sub(x.all())
		} else {
			fees, tax = fees.Add(x.Amount), tax.Add(x.Tax)
		}
	}
	was := l.principal
	entry, err := l.post(ctx, tx, c, m, books{}.without(l.booked), l.start, true, accounts.ForLoan{Money: got.Neg(), Fees: fees.Neg(), Tax: tax.Neg(), Source: "loan.cancel", What: "loan given back", Ends: true, Note: in.Reason, Signed: in.SignedBy})
	if err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, got); err != nil {
		return 0, err
	}
	l.booked, l.status, l.closedOn, l.reason = books{}, coreapi.LoanCancelled, &c.BusinessDate, &in.Reason
	l.stands(calculation.State{On: c.BusinessDate})
	l.toCome = decimal.Zero
	l.version++
	if _, err := tx.Exec(ctx, `UPDATE loans.tranche SET status = 'dropped', change_id = $2 WHERE loan_id = $1 AND status = 'waiting'`, l.id, c.ID); err != nil {
		return 0, err
	}
	if err := l.moved(ctx, tx, c, movement{entry: entry, account: l.money, kind: coreapi.LoanGivenBack, amount: got, Amounts: calculation.Amounts{Principal: was}, note: in.Reason}); err != nil {
		return 0, err
	}
	if err := ledger.CloseCustomer(ctx, tx, l.id); err != nil {
		return 0, err
	}
	if err := write(ctx, tx, c, l); err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, "Given back", map[string]any{"amount": l.words(got), "reason": in.Reason})
}

// cancelUntil is the last day on which the client can give the loan back.
func (l *loan) cancelUntil(r coreapi.LoanRules) *day.Date {
	if r.CoolingOffDays == 0 || l.application == nil || l.status != coreapi.LoanRuns {
		return nil
	}
	return ptr(l.paidOn.Add(r.CoolingOffDays))
}
