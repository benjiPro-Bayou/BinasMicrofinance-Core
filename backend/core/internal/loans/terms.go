package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

// loanNumber: no loan has been paid back here yet, so each one counts as the
// first. The loans that were paid back count here as soon as there are
// accounts.
const loanNumber = 1

// factsOf reads what the product and the rules say today.
func factsOf(ctx context.Context, q database.Querier, today day.Date, a application) (f facts, err error) {
	f.today = today
	if f.policy, err = products.PolicyOf(ctx, q, a.product, today); err != nil {
		return f, err
	}
	if f.currency, err = organisation.Currency(ctx, q, f.policy.Currency); err != nil {
		return f, err
	}
	f.rules, err = Rules(ctx, q)
	return f, err
}

// look reads what is known of the borrowers and the others. Someone who may
// see the application also sees whom it names, from any office.
func (f *facts) look(ctx context.Context, q database.Querier, k *personal.Keys, a *application) error {
	ids := []uuid.UUID{a.client}
	everywhere := reach.Without(ctx)
	f.people, f.things = map[uuid.UUID]coreapi.ClientFull{}, map[uuid.UUID]coreapi.Collateral{}
	for n := range a.parts {
		p := &a.parts[n]
		full, err := clients.Get(everywhere, q, k, f.today, p.client)
		if err != nil {
			return err
		}
		f.people[p.client] = full
		if p.insider, err = worksHere(ctx, q, full); err != nil {
			return err
		}
		ids = append(ids, p.client)
	}
	for _, g := range a.guarantors {
		ids = append(ids, g.client)
	}
	for _, s := range a.security {
		ids = append(ids, s.client)
		thing, err := thingOf(everywhere, q, s.client, s.item)
		if err != nil {
			return err
		}
		if thing != nil {
			f.things[s.item] = *thing
		}
	}
	var err error
	f.who, err = clients.Shorts(ctx, q, ids)
	f.kind = f.who[a.client].Kind
	return err
}

// work makes the terms of each part. field gives the place in the form.
func (f *facts) work(ctx context.Context, q database.Querier, a *application, field func(part int, name string) string) error {
	calendar, err := organisation.ReadCalendar(ctx, q, a.office, a.payoutOn)
	if err != nil {
		return err
	}
	ask := products.LoanAsk{Paid: a.payoutOn, Move: calendar.Due, Rate: a.rate}
	if a.count != nil {
		ask.Count = *a.count
	}
	if a.firstOn != nil {
		if !a.payoutOn.Before(*a.firstOn) {
			return httpapi.Wrong("first_on", "date_wrong", "the first payment comes after the loan is paid out")
		}
		ask.First = *a.firstOn
	}
	if !f.policy.Changeable && (a.count != nil && *a.count != f.policy.CountUsual || a.rate != nil && (f.policy.RateUsual == nil || !a.rate.Equal(*f.policy.RateUsual))) {
		name := "rate"
		if a.count != nil && *a.count != f.policy.CountUsual {
			name = "count"
		}
		return httpapi.Wrong(name, "terms_stay", "this product does not allow other terms for one loan")
	}
	if c := f.policy.Cycle(loanNumber); c != nil {
		if ask.Rate == nil {
			ask.Rate = c.Rate
		}
		if ask.Count == 0 && c.CountMost > 0 {
			ask.Count = min(f.policy.CountUsual, c.CountMost)
		}
	}
	f.terms, f.place = make([]coreapi.LoanAnswer, len(a.parts)), map[uuid.UUID]int{}
	for n := range a.parts {
		p := &a.parts[n]
		f.place[p.client] = n
		ask.Amount = p.amount()
		contract, from, err := products.LoanContract(ctx, q, a.product, 0, f.today, ask)
		if err != nil {
			return at(err, map[string]string{"amount": field(n, "amount"), "sample.amount": field(n, "amount")})
		}
		if err := p.take(contract, from, &f.terms[n]); err != nil {
			return httpapi.Wrong(field(n, "amount"), "sample_impossible", "no loan can be made with these values")
		}
	}
	return nil
}

func (p *part) take(contract calculation.Contract, from products.LoanFrom, terms *coreapi.LoanAnswer) (err error) {
	if *terms, err = products.Explain(contract, from); err != nil {
		return err
	}
	p.monthly, err = inAMonth(contract, *terms)
	p.contract, p.from = &contract, &from
	return err
}

// inAMonth spreads all payments over the time of the loan, so that a loan that
// is paid each week or once after the harvest can be compared with an income.
func inAMonth(c calculation.Contract, t coreapi.LoanAnswer) (decimal.Decimal, error) {
	repaid, err := decimal.NewFromString(t.Repaid)
	if err != nil {
		return repaid, err
	}
	l := c.Terms.Loan
	times := decimal.NewFromInt(int64(l.Count * l.Every)) // days, weeks or months
	perYear := map[calculation.Unit]int64{calculation.Days: 365, calculation.Weeks: 52, calculation.Months: 12}[l.Unit]
	return repaid.Mul(decimal.NewFromInt(perYear)).DivRound(times.Mul(decimal.NewFromInt(12)), l.Decimals), nil
}

// forget takes the terms back out: only an approved part keeps its contract.
func (a *application) forget() {
	for n := range a.parts {
		p := &a.parts[n]
		p.approved, p.contract, p.from = nil, nil, nil
		p.answer, p.answeredOn, p.language, p.readOut, p.facts, p.files = nil, nil, nil, nil, nil, nil
	}
}
