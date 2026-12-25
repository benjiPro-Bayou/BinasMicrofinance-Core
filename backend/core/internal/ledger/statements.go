package ledger

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
)

// figure is what one account holds at two moments, for one group of offices.
type figure struct {
	// Debit less credit before the first day, and at the end of the last one.
	start, end decimal.Decimal
	// What moved from the first day to the last one, and which part of it is
	// the entry that ends a year.
	debit, credit decimal.Decimal
	yearEnd       decimal.Decimal // debit less credit
}

// moved is debit less credit of the days, as if no year had ended in them.
func (f figure) moved() decimal.Decimal { return f.end.Sub(f.start).Sub(f.yearEnd) }

// period is a time to look at. Without a first day it goes from the beginning.
type period struct {
	from  *day.Date
	until day.Date
}

type place struct{ group, account uuid.UUID }

// figures reads the periods in one look at the database, so they fit each
// other. groups says to which group an office belongs; without it all are one.
func figures(ctx context.Context, q database.Querier, offices []uuid.UUID, groups map[uuid.UUID]uuid.UUID, currency string, periods ...period) ([]map[place]figure, error) {
	const atStart, atEnd, ends = 0, 1, 2
	var n []int
	var days []day.Date
	var after []*day.Date
	var until []day.Date
	for i, p := range periods {
		n, days = append(n, 3*i+atEnd), append(days, p.until)
		after, until = append(after, nil), append(until, p.until)
		if p.from != nil {
			before := p.from.Add(-1)
			n, days = append(n, 3*i+atStart), append(days, before)
			after[i] = &before
		}
	}
	of, group := slices.Collect(maps.Keys(groups)), []uuid.UUID{}
	for _, o := range of {
		group = append(group, groups[o])
	}
	rows, err := q.Query(ctx, `
		SELECT x.n, coalesce(g.grp, '00000000-0000-0000-0000-000000000000'), x.account_id, sum(x.debit), sum(x.credit) FROM (
			SELECT t.n, s.office_id, s.account_id, s.debit, s.credit FROM unnest($3::int[], $4::date[]) AS t (n, day), LATERAL ledger.sums($1, $2, t.day) s
			UNION ALL
			SELECT ($5::int + 3 * (t.i - 1))::int, m.office_id, m.account_id, m.debit, m.credit
			FROM unnest($6::date[], $7::date[]) WITH ORDINALITY AS t (after, until, i)
				JOIN ledger.year_moved m ON m.business_date > coalesce(t.after, '-infinity') AND m.business_date <= t.until AND m.currency = $2 AND ($1::uuid[] IS NULL OR m.office_id = ANY($1))
		) x LEFT JOIN unnest($8::uuid[], $9::uuid[]) AS g (office, grp) ON g.office = x.office_id
		GROUP BY 1, 2, 3`, offices, currency, n, days, ends, after, until, of, group)
	if err != nil {
		return nil, err
	}
	out := make([]map[place]figure, len(periods))
	for i := range out {
		out[i] = map[place]figure{}
	}
	for rows.Next() {
		var which int
		var at place
		var debit, credit decimal.Decimal
		if err := rows.Scan(&which, &at.group, &at.account, &debit, &credit); err != nil {
			return nil, err
		}
		f := out[which/3][at]
		switch which % 3 {
		case atStart:
			f.start, f.debit, f.credit = debit.Sub(credit), f.debit.Sub(debit), f.credit.Sub(credit)
		case atEnd:
			f.end, f.debit, f.credit = debit.Sub(credit), f.debit.Add(debit), f.credit.Add(credit)
		default:
			f.yearEnd = debit.Sub(credit)
		}
		out[which/3][at] = f
	}
	return out, rows.Err()
}

// look is what every statement starts from.
type look struct {
	offices  []uuid.UUID // nothing: all
	currency money.Currency
	periods  []period // the one that was asked for, and the one to compare with
	open     coreapi.LedgerOpenOffices
}

func (l look) text(d decimal.Decimal) string {
	return d.StringFixed(int32(l.currency.Decimals()))
}

func (l look) before(value func(n int) decimal.Decimal) *string {
	if len(l.periods) < 2 {
		return nil
	}
	t := l.text(value(1))
	return &t
}

func begin(ctx context.Context, q database.Querier, below *uuid.UUID, currency string, needsFrom bool, from *day.Date, until day.Date, compareFrom, compareUntil *day.Date) (l look, err error) {
	if l.offices, err = offices(ctx, q, below); err != nil {
		return l, err
	}
	if l.currency, err = organisation.ActiveCurrency(ctx, q, "currency", currency); err != nil {
		return l, err
	}
	add := func(field string, from *day.Date, until day.Date) error {
		if needsFrom && from == nil {
			return httpapi.Wrong(field, "date_missing", "choose the first day")
		}
		if from != nil && until.Before(*from) {
			return httpapi.Wrong(field, "date_order", "the first day comes after the last one")
		}
		l.periods = append(l.periods, period{from, until})
		return nil
	}
	if err = add("from", from, until); err == nil && compareUntil != nil {
		err = add("compare_from", compareFrom, *compareUntil)
	}
	if err != nil {
		return l, err
	}
	l.open, err = stillOpen(ctx, q, l.offices, until)
	return l, err
}

// TrialBalance shows every account. Debit and credit are equal, for one
// office as for all.
func TrialBalance(ctx context.Context, q database.Querier, p coreapi.GetTrialBalanceParams) (coreapi.LedgerTrialBalance, error) {
	out := coreapi.LedgerTrialBalance{Lines: []coreapi.LedgerTrialLine{}}
	l, err := begin(ctx, q, p.Below, p.Currency, false, p.From, p.Until, p.CompareFrom, p.CompareUntil)
	if err != nil {
		return out, err
	}
	out.Open = l.open
	accounts, sums, err := l.read(ctx, q)
	if err != nil {
		return out, err
	}
	between, err := Chosen(ctx, q, BetweenOffices)
	if err != nil {
		return out, err
	}
	var start, debit, credit, left, right, leftBefore, rightBefore decimal.Decimal
	for _, a := range accounts {
		f := sums[0][place{account: a.Id}]
		if a.Id == between && len(l.offices) != 1 {
			// What the offices of this statement owe each other is no money of
			// theirs together; only the rest, towards other offices, counts.
			net := f.end.Sub(f.start)
			f.debit, f.credit = positive(net), positive(net.Neg())
		}
		var was figure
		if len(sums) > 1 {
			was = sums[1][place{account: a.Id}]
		}
		if f.start.IsZero() && f.debit.IsZero() && f.credit.IsZero() && f.end.IsZero() && was.end.IsZero() {
			continue
		}
		start, debit, credit = start.Add(f.start), debit.Add(f.debit), credit.Add(f.credit)
		left, right = left.Add(positive(f.end)), right.Add(positive(f.end.Neg()))
		leftBefore, rightBefore = leftBefore.Add(positive(was.end)), rightBefore.Add(positive(was.end.Neg()))
		out.Lines = append(out.Lines, coreapi.LedgerTrialLine{Account: short(a), Start: l.text(f.start), Debit: l.text(f.debit), Credit: l.text(f.credit),
			EndDebit: l.text(positive(f.end)), EndCredit: l.text(positive(f.end.Neg())),
			BeforeDebit: l.before(func(int) decimal.Decimal { return positive(was.end) }), BeforeCredit: l.before(func(int) decimal.Decimal { return positive(was.end.Neg()) })})
	}
	out.Total = coreapi.LedgerTrialTotal{Start: l.text(start), Debit: l.text(debit), Credit: l.text(credit), EndDebit: l.text(left), EndCredit: l.text(right),
		BeforeDebit: l.before(func(int) decimal.Decimal { return leftBefore }), BeforeCredit: l.before(func(int) decimal.Decimal { return rightBefore })}
	return out, nil
}

func positive(d decimal.Decimal) decimal.Decimal {
	if d.IsNegative() {
		return decimal.Zero
	}
	return d
}

func short(a coreapi.LedgerAccount) coreapi.LedgerAccountShort {
	return coreapi.LedgerAccountShort{Id: a.Id, Code: a.Code, Name: a.Name, Kind: a.Kind}
}

func (l look) read(ctx context.Context, q database.Querier) ([]coreapi.LedgerAccount, []map[place]figure, error) {
	accounts, err := Accounts(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	sums, err := figures(ctx, q, l.offices, nil, l.currency.Code(), l.periods...)
	return accounts, sums, err
}

// Statement makes the balance sheet, the income statement or the cash flow
// statement. What offices owe each other falls out by itself: over all
// offices it adds up to nothing.
func Statement(ctx context.Context, q database.Querier, p coreapi.GetLedgerStatementParams) (coreapi.LedgerStatement, error) {
	out := coreapi.LedgerStatement{Parts: []coreapi.LedgerStatementPart{}}
	l, err := begin(ctx, q, p.Below, p.Currency, p.Kind != coreapi.GetLedgerStatementParamsKindStatementBalance, p.From, p.Until, p.CompareFrom, p.CompareUntil)
	if err != nil {
		return out, err
	}
	out.Open = l.open
	accounts, sums, err := l.read(ctx, q)
	if err != nil {
		return out, err
	}
	// value gives the amount of an account in one of the periods.
	type value func(figure) decimal.Decimal
	atEnd := value(func(f figure) decimal.Decimal { return f.end })
	owed := value(func(f figure) decimal.Decimal { return f.end.Neg() })
	came := value(func(f figure) decimal.Decimal { return f.moved().Neg() })
	went := value(func(f figure) decimal.Decimal { return f.moved() })
	part := func(name coreapi.LedgerStatementPartPart, of value, fits func(coreapi.LedgerAccount) bool, more ...namedAmounts) {
		x := coreapi.LedgerStatementPart{Part: name, Lines: []coreapi.LedgerStatementLine{}}
		total := make([]decimal.Decimal, len(sums))
		add := func(account *coreapi.LedgerAccountShort, name string, amounts []decimal.Decimal) {
			if !slices.ContainsFunc(amounts, func(d decimal.Decimal) bool { return !d.IsZero() }) {
				return
			}
			for n := range total {
				total[n] = total[n].Add(amounts[n])
			}
			x.Lines = append(x.Lines, coreapi.LedgerStatementLine{Account: account, Name: name, Amount: l.text(amounts[0]), Before: l.before(func(n int) decimal.Decimal { return amounts[n] })})
		}
		// The result begins the cash flow and ends the own capital.
		added := func(here bool) {
			for _, m := range more {
				if here {
					add(nil, m.name, m.amounts)
				}
			}
		}
		added(name != coreapi.PartEquity)
		for _, a := range accounts {
			if a.Header || !fits(a) {
				continue
			}
			amounts := make([]decimal.Decimal, len(sums))
			for n := range sums {
				amounts[n] = of(sums[n][place{account: a.Id}])
			}
			s := short(a)
			add(&s, a.Name, amounts)
		}
		added(name == coreapi.PartEquity)
		x.Total, x.Before = l.text(total[0]), l.before(func(n int) decimal.Decimal { return total[n] })
		out.Parts = append(out.Parts, x)
	}
	kind := func(k coreapi.LedgerKind) func(coreapi.LedgerAccount) bool {
		return func(a coreapi.LedgerAccount) bool { return a.Kind == k }
	}
	earns := func(a coreapi.LedgerAccount) bool { return a.Kind == coreapi.Income || a.Kind == coreapi.Expense }
	results := func(of value) []decimal.Decimal {
		r := make([]decimal.Decimal, len(sums))
		for n := range sums {
			for _, a := range accounts {
				if earns(a) {
					r[n] = r[n].Add(of(sums[n][place{account: a.Id}]))
				}
			}
		}
		return r
	}
	result := results(came)
	switch p.Kind {
	case coreapi.GetLedgerStatementParamsKindStatementBalance:
		result = results(owed)
		part(coreapi.PartAssets, atEnd, kind(coreapi.Asset))
		part(coreapi.PartLiabilities, owed, kind(coreapi.Liability))
		part(coreapi.PartEquity, owed, kind(coreapi.Equity), namedAmounts{"Result that is not closed yet", result})
	case coreapi.GetLedgerStatementParamsKindStatementIncome:
		part(coreapi.PartIncome, came, kind(coreapi.Income))
		part(coreapi.PartExpense, went, kind(coreapi.Expense))
	default:
		flow := func(f coreapi.LedgerCashFlow) func(coreapi.LedgerAccount) bool {
			return func(a coreapi.LedgerAccount) bool { return a.CashFlow == f && !earns(a) }
		}
		part(coreapi.PartStart, func(f figure) decimal.Decimal { return f.start }, flow(coreapi.CashFlowCash))
		part(coreapi.PartOperating, came, flow(coreapi.CashFlowOperating), namedAmounts{"Result of the days", result})
		part(coreapi.PartInvesting, came, flow(coreapi.CashFlowInvesting))
		part(coreapi.PartFinancing, came, flow(coreapi.CashFlowFinancing))
		part(coreapi.PartEnd, atEnd, flow(coreapi.CashFlowCash))
	}
	out.Result, out.ResultBefore = l.text(result[0]), l.before(func(n int) decimal.Decimal { return result[n] })
	return out, nil
}

// namedAmounts is a line that is no account.
type namedAmounts struct {
	name    string
	amounts []decimal.Decimal
}

// branches puts each office in reach under the office directly below the
// chosen one, so 800 branches become a few districts. The chosen office
// itself is a group too: what is booked there and nowhere below.
type branches struct {
	groups map[uuid.UUID]uuid.UUID
	list   []coreapi.Named // the chosen one first, then by name
	below  map[uuid.UUID]int
}

func divide(ctx context.Context, q database.Querier, below *uuid.UUID) (branches, error) {
	b := branches{groups: map[uuid.UUID]uuid.UUID{}, below: map[uuid.UUID]int{}}
	names, above := map[uuid.UUID]string{}, map[uuid.UUID]uuid.UUID{}
	most := 200
	ask := coreapi.ListOfficesParams{Below: below, Limit: &most}
	for {
		found, err := organisation.Offices(ctx, q, ask)
		if err != nil {
			return b, err
		}
		for _, o := range found.Items {
			names[o.Id] = o.Name
			if o.BelongsTo != nil {
				above[o.Id] = o.BelongsTo.Id
			}
		}
		if ask.Cursor = found.Next; ask.Cursor == nil {
			break
		}
	}
	top := uuid.Nil
	if below != nil {
		top = *below
	} else if reach.List(ctx) == nil {
		var err error
		if top, err = organisation.TopOffice(ctx, q); err != nil {
			return b, err
		}
	}
	for id := range names {
		at := id
		for range len(names) {
			up, known := above[at]
			if at == top || !known || up == top || names[up] == "" {
				break
			}
			at = up
		}
		b.groups[id] = at
		if at != id {
			b.below[at]++
		}
	}
	for id, at := range b.groups {
		if id == at {
			b.list = append(b.list, coreapi.Named{Id: id, Name: names[id]})
		}
	}
	slices.SortFunc(b.list, func(x, y coreapi.Named) int {
		if (x.Id == top) != (y.Id == top) {
			if x.Id == top {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Name)+x.Id.String(), strings.ToLower(y.Name)+y.Id.String())
	})
	return b, nil
}

// Results is the income statement in one line for each part of an office.
func Results(ctx context.Context, q database.Querier, p coreapi.ListLedgerResultsParams) (coreapi.LedgerResultList, error) {
	out := coreapi.LedgerResultList{Items: []coreapi.LedgerResult{}}
	l, err := begin(ctx, q, p.Below, p.Currency, true, p.From, p.Until, p.CompareFrom, p.CompareUntil)
	if err != nil {
		return out, err
	}
	out.Open = l.open
	b, err := divide(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	accounts, err := Accounts(ctx, q)
	if err != nil {
		return out, err
	}
	sums, err := figures(ctx, q, l.offices, b.groups, l.currency.Code(), l.periods...)
	if err != nil {
		return out, err
	}
	type numbers struct{ income, expense, before decimal.Decimal }
	all := map[uuid.UUID]numbers{}
	var total numbers
	for n, of := range sums {
		for at, f := range of {
			i := slices.IndexFunc(accounts, func(a coreapi.LedgerAccount) bool { return a.Id == at.account })
			if i < 0 {
				continue
			}
			came := f.moved().Neg()
			for _, x := range []*numbers{&total, ptr(all[at.group])} {
				switch kind := accounts[i].Kind; {
				case kind != coreapi.Income && kind != coreapi.Expense:
				case n == 1:
					x.before = x.before.Add(came)
				case kind == coreapi.Income:
					x.income = x.income.Add(came)
				default:
					x.expense = x.expense.Sub(came)
				}
				if x != &total {
					all[at.group] = *x
				}
			}
		}
	}
	write := func(x numbers) coreapi.LedgerResult {
		return coreapi.LedgerResult{Income: l.text(x.income), Expense: l.text(x.expense), Result: l.text(x.income.Sub(x.expense)), Before: l.before(func(int) decimal.Decimal { return x.before })}
	}
	for _, o := range b.list {
		r := write(all[o.Id])
		below := b.below[o.Id]
		r.Office, r.Below = &o, &below
		out.Items = append(out.Items, r)
	}
	out.Total = write(total)
	return out, nil
}

func ptr[T any](v T) *T { return &v }

// Between shows what the offices owe each other now. Over all offices it is
// nothing; only while the opening balances come in one after the other it is
// not.
func Between(ctx context.Context, q database.Querier, p coreapi.ListBetweenOfficesParams) (coreapi.LedgerBetweenList, error) {
	out := coreapi.LedgerBetweenList{Items: []coreapi.LedgerBetween{}}
	l := look{}
	var err error
	if l.offices, err = offices(ctx, q, p.Below); err != nil {
		return out, err
	}
	if l.currency, err = organisation.ActiveCurrency(ctx, q, "currency", p.Currency); err != nil {
		return out, err
	}
	b, err := divide(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	account, err := Chosen(ctx, q, BetweenOffices)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `
		SELECT office_id, sum(debit - credit) FROM (SELECT office_id, debit, credit FROM ledger.account_total WHERE account_id = $1 AND currency = $2
			UNION ALL SELECT office_id, debit, credit FROM ledger.uncounted WHERE account_id = $1 AND currency = $2) x
		WHERE $3::uuid[] IS NULL OR office_id = ANY($3) GROUP BY 1`, account, p.Currency, l.offices)
	if err != nil {
		return out, err
	}
	type numbers struct{ gets, owes decimal.Decimal }
	all := map[uuid.UUID]numbers{}
	var total numbers
	for rows.Next() {
		var office uuid.UUID
		var net decimal.Decimal
		if err := rows.Scan(&office, &net); err != nil {
			return out, err
		}
		x := all[b.groups[office]]
		x.gets, x.owes = x.gets.Add(positive(net)), x.owes.Add(positive(net.Neg()))
		all[b.groups[office]] = x
		total.gets, total.owes = total.gets.Add(positive(net)), total.owes.Add(positive(net.Neg()))
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	write := func(x numbers) coreapi.LedgerBetween {
		return coreapi.LedgerBetween{Gets: l.text(x.gets), Owes: l.text(x.owes), Net: l.text(x.gets.Sub(x.owes))}
	}
	for _, o := range b.list {
		r := write(all[o.Id])
		below := b.below[o.Id]
		r.Office, r.Below = &o, &below
		out.Items = append(out.Items, r)
	}
	out.Total = write(total)
	if l.offices == nil && !total.gets.Equal(total.owes) {
		var opened decimal.Decimal
		if err := q.QueryRow(ctx, `SELECT ledger.opened_between($1, $2)`, account, p.Currency).Scan(&opened); err != nil {
			return out, err
		}
		t := l.text(opened)
		out.Opening = &t
	}
	return out, nil
}
