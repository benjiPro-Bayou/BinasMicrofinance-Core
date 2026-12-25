package loans

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Loans gives loans, the newest first.
func Loans(ctx context.Context, q database.Querier, p coreapi.ListLoansParams) (out coreapi.LoanList, err error) {
	out.Items = []coreapi.Loan{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices, err := within(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	if p.Status != nil && !p.Status.Valid() {
		return out, httpapi.Wrong("status", "field_wrong", "there is no such status")
	}
	// Only what is asked for is in the query, so that each question finds its
	// index among millions of loans.
	where, args := `WHERE true`, []any{}
	put := func(sql string, v any) {
		args = append(args, v)
		where += " AND " + sql + place(len(args)) + ")"
	}
	if offices != nil {
		put("a.office_id = ANY(", offices)
	}
	if p.Status != nil {
		put("a.status = (", *p.Status)
	}
	if p.Late != nil && *p.Late {
		where += " AND a.status = 'active' AND a.past > 0"
	}
	if p.DaysFrom != nil {
		put("a.late_days >= (", *p.DaysFrom)
	}
	if p.DaysTo != nil {
		put("a.late_days <= (", *p.DaysTo)
	}
	if p.Currency != nil {
		put("a.currency = (", *p.Currency)
	}
	if p.Officer != nil {
		put("a.officer_id = (", *p.Officer)
	}
	if p.Client != nil {
		args = append(args, *p.Client)
		at := place(len(args))
		where += ` AND (a.client_id = ` + at + ` OR a.group_id = ` + at + ` OR a.application_id IN (SELECT application_id FROM loans.guarantor WHERE client_id = ` + at + ` AND answer = 'yes'))`
	}
	if p.Product != nil {
		put("a.product_id = (", *p.Product)
	}
	if t := text(p.Search); t != nil {
		found, who, err := accounts.Search(ctx, q, *t, coreapi.NumberLoan)
		if err != nil {
			return out, err
		}
		args = append(args, found, who)
		where += ` AND (a.id = ANY(` + place(len(args)-1) + `) OR a.client_id = ANY(` + place(len(args)) + `) OR a.group_id = ANY(` + place(len(args)) + `))`
	}
	if after != nil {
		put("a.id < (", *after)
	}
	limit := listing.Limit(p.Limit)
	args = append(args, limit+1)
	list, err := readLoans(ctx, q, where+` ORDER BY a.id DESC LIMIT `+place(len(args)), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = shown(ctx, q, list)
	return out, err
}

// place is where a value goes in a query.
func place(n int) string { return "$" + strconv.Itoa(n) }

// shown gives loans as a list has them.
func shown(ctx context.Context, q database.Querier, list []*loan) ([]coreapi.Loan, error) {
	out := make([]coreapi.Loan, len(list))
	var who, places, kinds []uuid.UUID
	for _, l := range list {
		who, places, kinds = append(who, l.client), append(places, l.office, l.officer), append(kinds, l.product)
		if l.group != nil {
			who = append(who, *l.group)
		}
	}
	known, err := clients.Shorts(ctx, q, who)
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, places)
	if err != nil {
		return nil, err
	}
	items, err := products.Names(ctx, q, kinds)
	if err != nil {
		return nil, err
	}
	for n, l := range list {
		x := coreapi.Loan{Id: l.id, Number: l.number, Client: coreapi.Named{Id: l.client, Name: known[l.client].Name}, Office: coreapi.Named{Id: l.office, Name: names[l.office]}, Officer: coreapi.Named{Id: l.officer, Name: names[l.officer]},
			Product: coreapi.Named{Id: l.product, Name: items[l.product]}, Currency: l.currency.Code(), Status: l.status, Amount: l.text(l.amount), Balance: l.text(l.principal), Late: l.text(l.past), LateDays: l.lateDays, GroupDays: l.groupDays,
			PaidOn: l.paidOn, ClosedOn: l.closedOn, NextOn: l.nextOn}
		if l.group != nil {
			x.Group = &coreapi.Named{Id: *l.group, Name: known[*l.group].Name}
		}
		if l.nextAmount != nil {
			x.NextAmount = ptr(l.text(*l.nextAmount))
		}
		out[n] = x
	}
	return out, nil
}

func (l *loan) amounts(a calculation.Amounts) coreapi.LoanAmounts {
	return coreapi.LoanAmounts{Principal: l.text(a.Principal), Interest: l.text(a.Interest), Fees: l.text(a.Fee), Penalties: l.text(a.Penalty), Tax: l.text(a.Tax), Total: l.text(a.Total())}
}

// one gives a loan of an office that the person may see.
func one(ctx context.Context, q database.Querier, id uuid.UUID) (*loan, error) {
	list, err := readLoans(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, record.NotFound
	}
	return list[0], reach.Check(ctx, list[0].office)
}

// Loan gives everything about one loan as it stands today.
func Loan(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.LoanFull, err error) {
	l, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if err := whole(ctx, q, []*loan{l}); err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	rules, err := Rules(ctx, q)
	if err != nil {
		return out, err
	}
	on := today
	if l.status != coreapi.LoanRuns {
		on = l.through
	}
	s, err := l.state(on)
	if err != nil {
		return out, err
	}
	if l.status == coreapi.LoanCancelled {
		s = calculation.State{On: on}
	}
	if l.status == coreapi.LoanRuns {
		l.stands(s)
	}
	list, err := shown(ctx, q, []*loan{l})
	if err != nil {
		return out, err
	}
	x := l.plan()
	first := coreapi.LoanAnswer{Installments: []coreapi.LoanInstallment{}}
	if l.contract.Terms.Loan.Principal.IsPositive() { // or all was late when it came
		if first, err = products.Explain(l.contract, l.from); err != nil {
			return out, err
		}
	}
	out = coreapi.LoanFull{Loan: list[0], Version: l.version, Purpose: l.purpose, Sector: l.sector, Employer: l.employer, Rate: rateOn(x, on).String(), Every: x.Every, Unit: coreapi.LoanUnit(x.Unit), Accrued: l.text(s.Accrued), Held: l.text(l.held), Automatic: l.automatic,
		ToCome: l.text(l.toCome), StoppedOn: l.stopped, IncomeStopped: l.status == coreapi.LoanRuns && l.lateIncome(s), Reason: l.reason, FirstPlan: first.Installments, Plan: []coreapi.LoanSchedulePayment{}, StartFees: []coreapi.LoanStartFee{}, Parts: []coreapi.LoanPart{},
		Guarantors: []coreapi.LoanGuarantor{}, Security: []coreapi.LoanCover{}, Waits: []coreapi.Waits{}}
	if until := l.cancelUntil(rules); until != nil && !until.Before(today) && len(l.happened()) == 0 {
		out.CancelUntil = until
	}
	var charged, paid, waived, open calculation.Amounts
	for _, part := range [][]calculation.Due{s.Dues, s.Future} {
		for _, d := range part {
			charged, paid, waived, open = charged.Add(d.Amounts).Sub(d.Moved), paid.Add(d.Paid), waived.Add(d.Waived), open.Add(d.Open())
			if d.Number > 0 {
				if out.Payments++; !d.Done.IsZero() {
					out.PaidPayments++
				}
			}
			p := coreapi.LoanSchedulePayment{Number: d.Number, Due: d.On, Amounts: l.amounts(d.Amounts), Open: l.text(d.Open().Total())}
			until := on
			if !d.Done.IsZero() {
				p.DoneOn, until = &d.Done, d.Done
			}
			if d.On.Before(until) {
				p.LateDays = d.On.DaysTo(until)
			}
			out.Plan = append(out.Plan, p)
		}
	}
	out.Charged, out.Paid, out.Waived, out.Open, out.Late = l.amounts(charged), l.amounts(paid), l.amounts(waived), l.amounts(open), l.amounts(past(s))
	for _, f := range l.start {
		out.StartFees = append(out.StartFees, coreapi.LoanStartFee{Name: f.Name, Amount: l.text(f.Amount), Tax: l.text(f.Tax), How: coreapi.LoanStartFeeHow(f.How), Optional: f.Optional})
	}
	if l.money != nil {
		known, err := accounts.Names(ctx, q, []uuid.UUID{*l.money})
		if err != nil {
			return out, err
		}
		out.Account = &coreapi.Named{Id: *l.money, Name: known[*l.money]}
	}
	if l.contract.Brought != nil {
		out.BroughtOn = ptr(l.since())
	}
	if err := errors.Join(l.papers(ctx, q, &out), l.story(ctx, q, &out)); err != nil {
		return out, err
	}
	return out, l.covers(ctx, q, &out)
}

// rateOn is the yearly rate of a day.
func rateOn(x calculation.Loan, on day.Date) decimal.Decimal {
	rate := x.Rate
	for _, r := range x.Rates {
		if !on.Before(r.From) {
			rate = r.Rate
		}
	}
	return rate
}

// story adds what the loan was before and what became of it.
func (l *loan) story(ctx context.Context, q database.Querier, out *coreapi.LoanFull) error {
	if out.ChargedOffOn = l.chargedOff; l.status == coreapi.LoanWrittenOff {
		out.Claim = ptr(l.text(l.claim))
	}
	rows, err := q.Query(ctx, `SELECT id, number, replaced_by IS DISTINCT FROM $1 FROM loans.account WHERE replaced_by = $1 OR id = $2 ORDER BY id`, l.id, l.replacedBy)
	if err != nil {
		return err
	}
	var x coreapi.Named
	var newer bool
	var older []coreapi.Named
	if _, err := pgx.ForEachRow(rows, []any{&x.Id, &x.Name, &newer}, func() error {
		if y := x; newer {
			out.ReplacedBy = &y
		} else {
			older = append(older, y)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(older) > 0 {
		out.Replaces = &older
	}
	var ids []uuid.UUID
	for _, e := range l.events {
		ids = append(ids, e.files...)
	}
	known, err := files.Facts(ctx, q, ids)
	if err != nil {
		return err
	}
	var changed []coreapi.LoanChanged
	for n := len(l.events) - 1; n >= 0; n-- {
		e := l.events[n]
		if e.Kind != calculation.Change || e.undone {
			continue
		}
		c := coreapi.LoanChanged{On: e.Date, Payments: e.New.Loan.Count, Rate: e.New.Loan.Rate.String(), Reason: e.reason}
		if len(e.files) > 0 {
			papers := make([]coreapi.File, len(e.files))
			for i, id := range e.files {
				papers[i] = known[id]
			}
			c.Files = &papers
		}
		changed = append(changed, c)
	}
	if len(changed) > 0 {
		out.Changed = &changed
	}
	return nil
}

// papers adds the parts with the papers that were looked at.
func (l *loan) papers(ctx context.Context, q database.Querier, out *coreapi.LoanFull) error {
	var ids []uuid.UUID
	for _, t := range l.parts {
		ids = append(ids, t.files...)
	}
	known, err := files.Facts(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, t := range l.parts {
		p := coreapi.LoanPart{Number: t.number, On: t.planned, Amount: l.text(t.amount), Status: t.status, PaidOn: t.paidOn, Note: t.note, Files: []coreapi.File{}}
		for _, id := range t.files {
			p.Files = append(p.Files, known[id])
		}
		out.Parts = append(out.Parts, p)
	}
	return nil
}

// covers adds the application with its guarantors and securities.
func (l *loan) covers(ctx context.Context, q database.Querier, out *coreapi.LoanFull) error {
	if l.application == nil {
		return nil
	}
	a, err := load(ctx, q, *l.application)
	if err != nil || a == nil {
		return err
	}
	names, err := Names(ctx, q, []uuid.UUID{a.id})
	if err != nil {
		return err
	}
	out.Application = &coreapi.Named{Id: a.id, Name: names[a.id]}
	var ids []uuid.UUID
	for _, g := range a.guarantors {
		ids = append(ids, g.client)
	}
	for _, s := range a.security {
		ids = append(ids, s.client)
	}
	who, err := clients.Shorts(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, g := range a.guarantors {
		if g.answer == coreapi.GuarantorYes {
			out.Guarantors = append(out.Guarantors, coreapi.LoanGuarantor{Client: coreapi.Named{Id: g.client, Name: who[g.client].Name}, Number: who[g.client].Number, Amount: l.text(g.amount), Relationship: g.relationship, Answer: g.answer})
		}
	}
	for _, s := range a.security {
		out.Security = append(out.Security, coreapi.LoanCover{Owner: coreapi.Named{Id: s.client, Name: who[s.client].Name}, ItemId: s.item, Name: s.name, Amount: l.text(s.amount)})
	}
	return nil
}

// LoanMovements gives what was booked on a loan, the newest first.
func LoanMovements(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListLoanMovementsParams) (out coreapi.LoanMovementList, err error) {
	out.Items = []coreapi.LoanMovement{}
	l, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `SELECT id, entry_id, kind, amount, principal, interest, fees, penalties, tax, balance, business_date, value_on, account_id, receipt, note, EXISTS (SELECT FROM loans.movement u WHERE u.loan_id = m.loan_id AND u.undoes = m.id) FROM loans.movement m
		WHERE loan_id = $1 AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, id, after, limit+1)
	if err != nil {
		return out, err
	}
	var from []uuid.UUID
	if out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (m coreapi.LoanMovement, err error) {
		var amount, balance decimal.Decimal
		var a calculation.Amounts
		var account *uuid.UUID
		if err := r.Scan(&m.Id, &m.EntryId, &m.Kind, &amount, &a.Principal, &a.Interest, &a.Fee, &a.Penalty, &a.Tax, &balance, &m.Date, &m.ValueOn, &account, &m.Receipt, &m.Note, &m.Undone); err != nil {
			return m, err
		}
		if m.Amount, m.Amounts, m.Balance = l.text(amount), l.amounts(a), l.text(balance); account != nil {
			m.Account = &coreapi.Named{Id: *account}
			from = append(from, *account)
		}
		return m, nil
	}); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	names, err := accounts.Names(ctx, q, from)
	for n := range out.Items {
		if a := out.Items[n].Account; a != nil {
			a.Name = names[a.Id]
		}
	}
	return out, err
}

// LoanHasFile says whether a paper belongs to a loan that the person may see.
func LoanHasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (bool, error) {
	if _, err := one(ctx, q, id); err != nil {
		return false, err
	}
	return files.Belongs(ctx, q, AccountRecord, id, file)
}

// Payout says what is paid out for an application, and into which accounts it
// can go.
func Payout(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (out coreapi.LoanPayout, err error) {
	a, err := seen(ctx, q, id)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	out = coreapi.LoanPayout{Version: a.version, Currency: a.currency, PlannedOn: a.payoutOn, PartsMost: 1, Members: []coreapi.LoanPayoutMember{}}
	if a.stage != coreapi.StageReady && a.stage != coreapi.StagePaid {
		out.Problem = ptr("The client must accept the facts of the loan first")
		return out, nil
	}
	done, err := paidParts(ctx, q, id)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, a.currency)
	if err != nil {
		return out, err
	}
	var ids []uuid.UUID
	for _, p := range a.parts {
		ids = append(ids, p.client)
	}
	who, err := clients.Shorts(ctx, q, append(ids, a.client))
	if err != nil {
		return out, err
	}
	m := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	for _, p := range a.parts {
		if !p.takes() || p.contract == nil {
			continue
		}
		terms, err := products.Explain(*p.contract, *p.from)
		if err != nil {
			return out, err
		}
		x := coreapi.LoanPayoutMember{Client: coreapi.Named{Id: p.client, Name: who[p.client].Name}, Number: who[p.client].Number, Amount: m(p.amount()), Gets: terms.Payout, Apart: terms.Apart, StartFees: terms.StartFees, Accounts: []coreapi.LoanMoneyAccount{}}
		if len(terms.Installments) > 0 {
			x.FirstOn = &terms.Installments[0].Due
		}
		if l, paid := done[p.client]; paid {
			x.Loan = &l
		} else {
			if out.PartsMost == 1 {
				b, err := products.LoanBooksOf(ctx, q, a.product, p.from.Version, *a.approvedOn)
				if err != nil {
					return out, err
				}
				out.PartsMost = partsMost(*p.contract, b.PartsMost)
			}
			list, err := moneyAccounts(ctx, q, a.currency, p.client, a.client)
			if err != nil {
				return out, err
			}
			for _, b := range list {
				if b.ForLoans {
					continue
				}
				x.Accounts = append(x.Accounts, coreapi.LoanMoneyAccount{Id: b.ID, Number: b.Number, Product: b.Product, Owner: who[b.Client].Name})
			}
		}
		out.Members = append(out.Members, x)
	}
	if a.stage != coreapi.StageReady {
		return out, nil
	}
	why := a.allowed(today)
	if why == nil {
		_, why = a.again(ctx, q, k, today)
	}
	var says httpapi.Problem
	if errors.As(why, &says) {
		out.Problem, why = &says.Message, nil
	}
	return out, why
}
