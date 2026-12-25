package loans

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
)

// checked is a check with the code of the refusal when it stops the yes.
type checked struct {
	coreapi.LoanCheck
	code string
}

var hundred = decimal.NewFromInt(100)

// other is what is promised already, beside the application in question.
type other struct {
	application, product, client uuid.UUID
	currency                     string
	amount, monthly              decimal.Decimal
	guarantee                    bool
}

// looker works through everything that can speak against an application.
type looker struct {
	ctx  context.Context
	q    database.Querier
	a    *application
	f    *facts
	out  []checked
	debt map[uuid.UUID]*coreapi.LoanDebt
	used map[uuid.UUID]decimal.Decimal // of each security, by other loans
}

func (l *looker) say(what coreapi.LoanCheckWhat, result coreapi.LoanCheckResult, client uuid.UUID, code, says string) {
	c := checked{coreapi.LoanCheck{What: what, Result: result, Says: says}, code}
	if client != uuid.Nil {
		c.Client = &coreapi.Named{Id: client, Name: l.f.who[client].Name}
	}
	l.out = append(l.out, c)
}

func (l *looker) money(d decimal.Decimal) string {
	return l.a.currency + " " + d.StringFixed(int32(l.f.currency.Decimals()))
}

func percent(d decimal.Decimal) string { return d.String() + "%" }

// look gives all checks of an application whose terms are worked out.
func look(ctx context.Context, q database.Querier, a *application, f *facts) (*looker, error) {
	l := &looker{ctx: ctx, q: q, a: a, f: f, debt: map[uuid.UUID]*coreapi.LoanDebt{}, used: map[uuid.UUID]decimal.Decimal{}}
	for _, step := range []func() error{l.clients, l.losses, l.replaces, l.product, l.guarantors, l.security, l.income, l.limits} {
		if err := step(); err != nil {
			return l, err
		}
	}
	return l, nil
}

func (l *looker) checks() []coreapi.LoanCheck {
	out := make([]coreapi.LoanCheck, len(l.out))
	for n, c := range l.out {
		out[n] = c.LoanCheck
	}
	return out
}

func (l *looker) has(result coreapi.LoanCheckResult) *checked {
	if n := slices.IndexFunc(l.out, func(c checked) bool { return c.Result == result }); n >= 0 {
		return &l.out[n]
	}
	return nil
}

// clients: a branch must not learn that a name is on a list (rule R35), so a
// client who waits for any reason gets the same words.
func (l *looker) clients() error {
	ids := []uuid.UUID{l.a.client}
	for _, p := range l.a.parts {
		ids = append(ids, p.client)
	}
	for _, g := range l.a.guarantors {
		ids = append(ids, g.client)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return cmp.Compare(a.String(), b.String()) })
	fine := true
	for _, id := range slices.Compact(ids) {
		state, err := watch.StateOf(l.ctx, l.q, id)
		if err != nil {
			return err
		}
		if l.f.who[id].Status != coreapi.ClientActive || state.Open || state.Stopped {
			fine = false
			l.say(coreapi.CheckOfClient, coreapi.CheckStops, id, "compliance_first", "The compliance office must agree to this client before there can be a loan")
		}
	}
	if fine {
		l.say(coreapi.CheckOfClient, coreapi.CheckFine, uuid.Nil, "", "Everybody in this application is an active client")
	}
	return nil
}

// product looks at what the product asks for.
func (l *looker) product() error {
	a, p := l.a, l.f.policy
	some, fine := false, true
	if p.Type == "group" && l.f.kind != coreapi.ClientGroupKind {
		l.say(coreapi.CheckOfClient, coreapi.CheckStops, a.client, "kind_of_loan", "This product is for groups")
	}
	for _, x := range a.parts {
		if p.Type == "staff" && !x.insider {
			l.say(coreapi.CheckOfClient, coreapi.CheckStops, x.client, "kind_of_loan", "This product is for people who work here")
		}
	}
	for _, x := range a.parts {
		number := l.f.numbers[x.client]
		c := p.Cycle(number)
		if c == nil {
			continue
		}
		some = true
		says := fmt.Sprintf("This is loan number %d of the client. ", number)
		if c.AmountMost != nil && x.amount().GreaterThan(*c.AmountMost) {
			fine = false
			l.say(coreapi.CheckCycle, coreapi.CheckStops, x.client, "above_cycle", says+"The product allows at most "+l.money(*c.AmountMost))
		}
		if c.CountMost > 0 && x.contract.Terms.Loan.Count > c.CountMost {
			fine = false
			l.say(coreapi.CheckCycle, coreapi.CheckStops, x.client, "above_cycle", says+fmt.Sprintf("The product allows at most %d payments", c.CountMost))
		}
		if fine && len(a.parts) == 1 {
			most := []string{}
			if c.AmountMost != nil {
				most = append(most, l.money(*c.AmountMost))
			}
			if c.CountMost > 0 {
				most = append(most, fmt.Sprintf("%d payments", c.CountMost))
			}
			if len(most) > 0 {
				l.say(coreapi.CheckCycle, coreapi.CheckFine, x.client, "", says+"The product allows "+strings.Join(most, " and "))
				some = false
			}
		}
	}
	if some && fine {
		l.say(coreapi.CheckCycle, coreapi.CheckFine, uuid.Nil, "", "Within what the product allows for the number of loans that each client had")
	}
	for _, x := range a.parts {
		here, err := l.others(x.client)
		if err != nil {
			return err
		}
		loans := 0
		for _, o := range here {
			if o.guarantee {
				continue
			}
			loans++
			if slices.Contains(p.Never, o.product) {
				l.say(coreapi.CheckProductMix, coreapi.CheckStops, x.client, "products_apart", "This client has a loan of a product that cannot go together with this one")
			}
		}
		if p.ActiveMost > 0 {
			most := decimal.NewFromInt(int64(p.ActiveMost)).String()
			if loans >= p.ActiveMost {
				l.say(coreapi.CheckActiveLoans, coreapi.CheckStops, x.client, "too_many_loans", "The product allows "+most+" at the same time, and there are "+decimal.NewFromInt(int64(loans)).String()+" already")
			} else {
				l.say(coreapi.CheckActiveLoans, coreapi.CheckFine, x.client, "", decimal.NewFromInt(int64(loans)).String()+" other loans; the product allows "+most+" at the same time")
			}
		}
		person := l.f.people[x.client].Details.Person
		if p.WomenOnly && (person == nil || person.Gender == nil || !strings.EqualFold(*person.Gender, "female")) {
			l.say(coreapi.CheckOfClient, coreapi.CheckStops, x.client, "women_only", "This product is for women")
		}
		if person != nil && (p.AgeLeast > 0 || p.AgeMost > 0 || p.AgeAtTheEnd > 0) {
			now, last := person.BornOn.YearsTo(l.f.today), x.contract.Terms.Loan.Paid
			if n := len(l.f.termsOf(x.client).Installments); n > 0 {
				last = l.f.termsOf(x.client).Installments[n-1].Due
			}
			then := person.BornOn.YearsTo(last)
			says := decimal.NewFromInt(int64(now)).String() + " years old now and " + decimal.NewFromInt(int64(then)).String() + " at the last payment"
			if p.AgeLeast > 0 && now < p.AgeLeast || p.AgeMost > 0 && now > p.AgeMost || p.AgeAtTheEnd > 0 && then > p.AgeAtTheEnd {
				l.say(coreapi.CheckAge, coreapi.CheckStops, x.client, "age_outside", says+"; the product does not allow it")
			} else {
				l.say(coreapi.CheckAge, coreapi.CheckFine, x.client, "", says)
			}
		}
	}
	if p.SavingsPercent.IsPositive() {
		l.say(coreapi.CheckSavings, coreapi.CheckFine, uuid.Nil, "", l.money(savingsFor(a.total(), p.SavingsPercent, int32(l.f.currency.Decimals())))+" of the savings is held until the loan ends, also when it comes in later. Tell the client")
	}
	if p.FromPay {
		if a.employer == nil {
			l.say(coreapi.CheckEmployer, coreapi.CheckStops, uuid.Nil, "employer_missing", "The employer pays this loan from the pay, so the application needs the employer")
		} else {
			l.say(coreapi.CheckEmployer, coreapi.CheckLook, uuid.Nil, "", "Has "+*a.employer+" agreed to pay from the pay?")
		}
	}
	if total := a.total(); p.CommitteeAbove != nil {
		if total.GreaterThan(*p.CommitteeAbove) {
			l.say(coreapi.CheckCommittee, coreapi.CheckHigher, uuid.Nil, "", l.money(total)+" is above "+l.money(*p.CommitteeAbove)+", so the credit committee decides")
		} else {
			l.say(coreapi.CheckCommittee, coreapi.CheckFine, uuid.Nil, "", "The credit committee decides above "+l.money(*p.CommitteeAbove))
		}
	}
	if p.BureauCheck {
		for _, x := range a.parts {
			switch {
			case x.bureauAgreed == nil:
				l.say(coreapi.CheckBureau, coreapi.CheckStops, x.client, "consent_missing", "The product needs a report of the credit bureau, and the client must agree to it first. Write down the day of the yes")
			case x.bureauSays == nil:
				l.say(coreapi.CheckBureau, coreapi.CheckLook, x.client, "", "The client agreed on "+x.bureauAgreed.String()+". There is no connection to the credit bureau yet: get the report by hand, add it to the papers and write down the answer")
			default:
				l.say(coreapi.CheckBureau, coreapi.CheckLook, x.client, "", "The credit bureau answered on "+x.bureauAsked.String()+": "+*x.bureauSays)
			}
		}
	}
	if p.ScoreLeast > 0 {
		l.say(coreapi.CheckScore, coreapi.CheckLook, uuid.Nil, "", "The product needs a score of "+decimal.NewFromInt(int64(p.ScoreLeast)).String()+". There are no scores yet: judge it by hand")
	}
	return nil
}

func (f *facts) termsOf(client uuid.UUID) coreapi.LoanAnswer { return f.terms[f.place[client]] }

// others gives the loans and guarantees of somebody beside this application.
func (l *looker) others(clients ...uuid.UUID) ([]other, error) {
	olds, gone := l.f.without()
	rows, err := l.q.Query(l.ctx, `SELECT application_id, product_id, client_id, currency, amount, monthly, guarantee FROM loans.promised WHERE client_id = ANY($1) AND application_id <> $2`+fmt.Sprintf(notReplaced, 3, 4), clients, l.a.id, olds, gone)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o other, err error) {
		return o, r.Scan(&o.application, &o.product, &o.client, &o.currency, &o.amount, &o.monthly, &o.guarantee)
	})
}

func (l *looker) guarantors() error {
	var sum decimal.Decimal
	for _, g := range l.a.guarantors {
		switch g.answer {
		case coreapi.GuarantorYes:
			sum = sum.Add(g.amount)
		case coreapi.GuarantorNo:
			l.say(coreapi.CheckGuarantors, coreapi.CheckLook, g.client, "", "Said no and does not count")
		default:
			l.say(coreapi.CheckGuarantors, coreapi.CheckLook, g.client, "", "Has not answered yet and does not count")
		}
	}
	needs := l.a.total().Mul(l.f.policy.GuaranteePercent).DivRound(hundred, int32(l.f.currency.Decimals()))
	switch {
	case sum.LessThan(needs):
		l.say(coreapi.CheckGuarantors, coreapi.CheckStops, uuid.Nil, "guarantee_missing", "Guarantors for "+l.money(needs)+" are needed, and "+l.money(sum)+" is there")
	case needs.IsPositive() || sum.IsPositive():
		l.say(coreapi.CheckGuarantors, coreapi.CheckFine, uuid.Nil, "", "Guarantors for "+l.money(sum)+" said yes; "+l.money(needs)+" is needed")
	}
	return nil
}

// taken reads how much of each security is for other loans already. Only what
// is approved counts: before that nobody has a right to it.
func (l *looker) taken() error {
	ids := []uuid.UUID{}
	for _, s := range l.a.security {
		ids = append(ids, s.item)
	}
	_, gone := l.f.without()
	rows, err := l.q.Query(l.ctx, `
		SELECT s.item_id, sum(s.amount) FROM loans.security s JOIN loans.application a ON a.id = s.application_id
		WHERE s.item_id = ANY($1) AND a.id <> $2 AND a.id <> ALL($3) AND a.id IN (SELECT application_id FROM loans.binding) GROUP BY s.item_id`, ids, l.a.id, gone)
	if err != nil {
		return err
	}
	var item uuid.UUID
	var amount decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&item, &amount}, func() error { l.used[item] = amount; return nil })
	return err
}

func (l *looker) security() error {
	if err := l.taken(); err != nil {
		return err
	}
	var sum decimal.Decimal
	for _, s := range l.a.security {
		thing, there := l.f.things[s.item]
		if !there || thing.Status != coreapi.CollateralHere {
			l.say(coreapi.CheckSecurity, coreapi.CheckStops, s.client, "security_gone", s.name+" is not among the securities any more")
			continue
		}
		lending, err := decimal.NewFromString(thing.Lending)
		if err != nil {
			return err
		}
		left := decimal.Max(lending.Sub(l.used[s.item]), decimal.Zero)
		switch {
		case s.amount.GreaterThan(left):
			l.say(coreapi.CheckSecurity, coreapi.CheckStops, s.client, "security_used", thing.Name+": "+l.money(left)+" of "+l.money(lending)+" is free, and this loan takes "+l.money(s.amount))
			continue
		case thing.ValueOver:
			l.say(coreapi.CheckSecurity, coreapi.CheckStops, s.client, "value_old", thing.Name+" must be valued again")
			continue
		case thing.InsuredUntil != nil && thing.InsuredUntil.Before(l.f.today):
			l.say(coreapi.CheckSecurity, coreapi.CheckLook, s.client, "", "The insurance of "+thing.Name+" is over")
		}
		sum = sum.Add(s.amount)
	}
	needs := l.a.total().Mul(l.f.policy.SecurityPercent).DivRound(hundred, int32(l.f.currency.Decimals()))
	switch {
	case sum.LessThan(needs):
		l.say(coreapi.CheckSecurity, coreapi.CheckStops, uuid.Nil, "security_missing", "Security for "+l.money(needs)+" is needed, and "+l.money(sum)+" is there")
	case needs.IsPositive() || sum.IsPositive():
		l.say(coreapi.CheckSecurity, coreapi.CheckFine, uuid.Nil, "", "Security for "+l.money(sum)+" is there; "+l.money(needs)+" is needed")
	}
	return nil
}

// income compares all loans of each borrower with the income.
func (l *looker) income() error {
	places := int32(l.f.currency.Decimals())
	most := figure(l.f.rules.DebtMost)
	for _, p := range l.a.parts {
		if p.income == nil {
			if most != nil {
				l.say(coreapi.CheckIncome, coreapi.CheckStops, p.client, "income_missing", "Without the income nobody can say how much debt this client can have")
			}
			continue
		}
		others, err := l.others(p.client)
		if err != nil {
			return err
		}
		x := struct{ expenses, others, here decimal.Decimal }{value(p.expenses), value(p.others), decimal.Zero}
		for _, o := range others {
			if o.guarantee {
				continue
			}
			if o.currency != l.a.currency {
				l.say(coreapi.CheckDebt, coreapi.CheckLook, p.client, "", "This client also has a loan in "+o.currency+", which is not in the share")
				continue
			}
			x.here = x.here.Add(o.monthly)
		}
		debt := x.others.Add(x.here).Add(p.monthly)
		d := &coreapi.LoanDebt{Income: p.income.StringFixed(places), Expenses: x.expenses.StringFixed(places), Others: x.others.StringFixed(places), Here: x.here.StringFixed(places), ThisLoan: p.monthly.StringFixed(places),
			Left: p.income.Sub(x.expenses).Sub(debt).StringFixed(places)}
		l.debt[p.client] = d
		if !p.income.IsPositive() {
			d.Share = ""
			l.say(coreapi.CheckIncome, coreapi.CheckStops, p.client, "income_missing", "A client without an income cannot pay a loan back")
			continue
		}
		share := debt.Mul(hundred).DivRound(*p.income, 2)
		d.Share = share.StringFixed(2)
		says := "All loans take " + percent(share) + " of the income"
		switch {
		case most == nil:
			l.say(coreapi.CheckDebt, coreapi.CheckFine, p.client, "", says)
		case !share.GreaterThan(*most):
			d.Most = ptr(most.String())
			l.say(coreapi.CheckDebt, coreapi.CheckFine, p.client, "", says+"; "+percent(*most)+" is allowed")
		case l.f.rules.DebtAbove == coreapi.DebtCommittee:
			d.Most = ptr(most.String())
			l.say(coreapi.CheckDebt, coreapi.CheckHigher, p.client, "", says+". Above "+percent(*most)+" the credit committee decides")
		default:
			d.Most = ptr(most.String())
			l.say(coreapi.CheckDebt, coreapi.CheckStops, p.client, "debt_too_high", says+", and at most "+percent(*most)+" is allowed")
		}
		if p.income.LessThan(x.expenses.Add(debt)) {
			l.say(coreapi.CheckDebt, coreapi.CheckLook, p.client, "", "Expenses and loans are more than the income")
		}
	}
	return nil
}

func value(d *decimal.Decimal) decimal.Decimal {
	if d == nil {
		return decimal.Zero
	}
	return *d
}

func figure(t *string) *decimal.Decimal {
	if t == nil {
		return nil
	}
	d, err := decimal.NewFromString(*t)
	if err != nil {
		return nil // the agreement has checked it
	}
	return &d
}

// limits compares what is promised with the own capital in the books.
func (l *looker) limits() error {
	r := l.f.rules
	one, joint, staff, sector := figure(r.OneClient), figure(r.Connected), figure(r.Staff), figure(r.Sector)
	if one == nil && joint == nil && staff == nil && sector == nil {
		return nil
	}
	home, err := organisation.Institution(l.ctx, l.q)
	if err != nil {
		return err
	}
	if l.a.currency != home.GroupCurrency {
		l.say(coreapi.CheckCapital, coreapi.CheckStops, uuid.Nil, "no_exchange_rate", "The lending limits are in "+home.GroupCurrency+", and there are no exchange rates yet")
		return nil
	}
	if one != nil || joint != nil || staff != nil {
		capital, err := ledger.Capital(l.ctx, l.q, home.GroupCurrency)
		if err != nil {
			return err
		}
		if !capital.IsPositive() {
			l.say(coreapi.CheckCapital, coreapi.CheckStops, uuid.Nil, "no_capital", "The books have no own capital, so nothing can be lent")
			return nil
		}
		if err := l.persons(capital, one, joint, staff); err != nil {
			return err
		}
	}
	if sector != nil {
		return l.sector(*sector, value(figure(r.SectorFrom)))
	}
	return nil
}

// persons looks at the limits of one client, of connected ones and of staff.
func (l *looker) persons(capital decimal.Decimal, one, joint, staff *decimal.Decimal) error {
	places := int32(l.f.currency.Decimals())
	part := func(p decimal.Decimal) decimal.Decimal { return capital.Mul(p).DivRound(hundred, places) }
	// say is one limit against what is used with this application.
	say := func(what coreapi.LoanCheckWhat, client uuid.UUID, code, who string, used, limit, p decimal.Decimal) {
		says := who + " " + l.money(used) + "; the limit is " + l.money(limit) + ", " + percent(p) + " of the own capital of " + l.money(capital)
		if used.GreaterThan(limit) {
			l.say(what, coreapi.CheckStops, client, code, says)
		} else {
			l.say(what, coreapi.CheckFine, client, "", says)
		}
	}
	takes := []uuid.UUID{}
	mine := map[uuid.UUID]decimal.Decimal{}
	insiders := decimal.Zero
	for _, p := range l.a.parts {
		takes, mine[p.client] = append(takes, p.client), p.amount()
		if p.insider {
			insiders = insiders.Add(p.amount())
		}
	}
	for _, g := range l.a.guarantors {
		if g.answer != coreapi.GuarantorNo {
			takes, mine[g.client] = append(takes, g.client), g.amount
		}
	}
	for _, id := range takes {
		if one != nil {
			others, err := l.owes(id)
			if err != nil {
				return err
			}
			sum := mine[id]
			for _, o := range others {
				if o.currency == l.a.currency {
					sum = sum.Add(o.amount)
				}
			}
			say(coreapi.CheckOneClient, id, "above_one_client", "With this application the client has loans and guarantees of", sum, part(*one), *one)
		}
	}
	if joint != nil {
		seen := map[uuid.UUID]bool{}
		for _, id := range takes {
			if seen[id] {
				continue
			}
			all, err := together(l.ctx, l.q, id)
			if err != nil {
				return err
			}
			if len(all) < 2 {
				continue
			}
			others, err := l.owes(all...)
			if err != nil {
				return err
			}
			var sum decimal.Decimal
			loans := map[uuid.UUID]bool{} // a guarantee inside of them is the same money
			for _, p := range l.a.parts {
				if slices.Contains(all, p.client) {
					seen[p.client], loans[l.a.id], sum = true, true, sum.Add(p.amount())
				}
			}
			for _, o := range others {
				if !o.guarantee && o.currency == l.a.currency {
					loans[o.application], sum = true, sum.Add(o.amount)
				}
			}
			for _, g := range l.a.guarantors {
				if slices.Contains(all, g.client) {
					if seen[g.client] = true; !loans[l.a.id] && g.answer != coreapi.GuarantorNo {
						sum = sum.Add(g.amount)
					}
				}
			}
			for _, o := range others {
				if o.guarantee && o.currency == l.a.currency && !loans[o.application] {
					sum = sum.Add(o.amount)
				}
			}
			say(coreapi.CheckConnected, id, "above_connected", "With this application the connected clients have", sum, part(*joint), *joint)
		}
	}
	if staff != nil && insiders.IsPositive() {
		var sum decimal.Decimal
		olds, gone := l.f.without()
		if err := l.q.QueryRow(l.ctx, `SELECT coalesce(sum(amount), 0) FROM loans.promised WHERE insider AND currency = $1 AND application_id <> $2`+fmt.Sprintf(notReplaced, 3, 4), l.a.currency, l.a.id, olds, gone).Scan(&sum); err != nil {
			return err
		}
		say(coreapi.CheckStaff, uuid.Nil, "above_staff", "With this application staff and directors have", sum.Add(insiders), part(*staff), *staff)
	}
	return nil
}

func (l *looker) sector(most, from decimal.Decimal) error {
	var all, same decimal.Decimal
	olds, gone := l.f.without()
	if err := l.q.QueryRow(l.ctx, `
		SELECT coalesce(sum(amount), 0), coalesce(sum(amount) FILTER (WHERE sector = $3), 0) FROM loans.promised WHERE NOT guarantee AND currency = $1 AND application_id <> $2`+fmt.Sprintf(notReplaced, 4, 5),
		l.a.currency, l.a.id, l.a.sector, olds, gone).Scan(&all, &same); err != nil {
		return err
	}
	all, same = all.Add(l.a.total()), same.Add(l.a.total())
	switch {
	case !all.GreaterThan(from):
		return nil
	case l.a.sector == nil:
		l.say(coreapi.CheckSector, coreapi.CheckStops, uuid.Nil, "sector_missing", "There is a limit for each business sector, so the application needs one")
		return nil
	}
	share := same.Mul(hundred).DivRound(all, 2)
	says := "With this application " + *l.a.sector + " has " + percent(share) + " of all loans; " + percent(most) + " is allowed"
	if share.GreaterThan(most) {
		l.say(coreapi.CheckSector, coreapi.CheckStops, uuid.Nil, "above_sector", says)
	} else {
		l.say(coreapi.CheckSector, coreapi.CheckFine, uuid.Nil, "", says)
	}
	return nil
}
