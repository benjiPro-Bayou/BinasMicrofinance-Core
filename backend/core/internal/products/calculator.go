package products

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// The loan calculator. It keeps nothing. A question about a product takes the
// way of LoanContract, so an application gives the same figures.

// CalculatorProducts lists the loan products that count today.
func CalculatorProducts(ctx context.Context, q database.Querier) (out coreapi.CalculatorProductList, err error) {
	if out.Today, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	currencies, err := organisation.Currencies(ctx, q)
	if err != nil {
		return out, err
	}
	out.Currencies = []string{}
	for _, c := range currencies {
		switch {
		case c.Status != coreapi.CurrencyStatusActive:
		case len(c.BaseOf) > 0:
			out.Currencies = slices.Insert(out.Currencies, 0, c.Code)
		default:
			out.Currencies = append(out.Currencies, c.Code)
		}
	}
	found, err := counting(ctx, q, Loan, out.Today)
	out.Items = []coreapi.CalculatorProduct{}
	for _, f := range found {
		c := content(f.Content)
		if f.Status != coreapi.ItemActive || c.has("close_date") && c.text("close_date") < out.Today.String() {
			continue
		}
		p := coreapi.CalculatorProduct{Id: f.Id, Version: f.Version, Name: f.Name, Currency: c.text("currency"), Every: c.number("every"), Unit: coreapi.LoanUnit(c.text("unit")),
			AmountLeast: c.maybe("amount_least"), AmountUsual: c.text("amount_usual"), AmountMost: c.maybe("amount_most"), CountUsual: c.number("count_usual"),
			RateKind: coreapi.CalculatorProductRateKind(c.text("rate_kind")), RateLeast: c.maybe("rate_least"), RateUsual: c.maybe("rate_usual"), RateMost: c.maybe("rate_most")}
		for name, to := range map[string]**int{"count_least": &p.CountLeast, "count_most": &p.CountMost} {
			if c.has(name) {
				*to = ptr(c.number(name))
			}
		}
		if c.has("rate_per") {
			p.RatePer = ptr(coreapi.CalculatorProductRatePer(c.text("rate_per")))
		}
		r := newReader(ctx, q, false, uuid.Nil)
		r.on = out.Today
		all, _, err := r.merged(c)
		var why httpapi.Problem
		if errors.As(err, &why) {
			continue // its calculation rule does not count yet
		}
		if err != nil {
			return out, err
		}
		p.DownPayment, p.Balloon = all.yes("down_payment"), all.text("amortization") == "balloon"
		out.Items = append(out.Items, p)
	}
	return out, err
}

func (c content) maybe(name string) *string {
	if !c.has(name) {
		return nil
	}
	return ptr(c.text(name))
}

// Calculate answers up to ten questions, to compare amounts, times and ways.
func Calculate(ctx context.Context, q database.Querier, in coreapi.LoanQuestionList) (out coreapi.LoanAnswerList, err error) {
	for n, question := range in.Loans {
		a, err := ask(ctx, q, fmt.Sprintf("loans.%d.", n), question, true)
		if err != nil {
			return out, err
		}
		answer, err := a.answer()
		if err != nil {
			return out, err
		}
		out.Loans = append(out.Loans, answer)
	}
	return out, nil
}

// asked is a question with everything that it needs.
type asked struct {
	path     string
	loan     loan
	from     LoanFrom
	contract calculation.Contract
}

func ask(ctx context.Context, q database.Querier, path string, in coreapi.LoanQuestion, needsAmount bool) (a asked, err error) {
	a.path = path
	if (in.ProductId == nil) == (in.Own == nil) {
		return a, wrong(path+"product_id", "field_missing", "choose a product or give the terms")
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return a, err
	}
	if in.Own != nil {
		a.loan, err = ownLoan(ctx, q, path+"own.", *in.Own, today)
		a.from.Currency = in.Own.Currency
	} else {
		a.loan, a.from, err = loanOf(ctx, q, *in.ProductId, 0, today)
		err = at(err, "product_id", path+"product_id")
	}
	if err != nil {
		return a, err
	}
	r := a.loan.r
	question := LoanAsk{Paid: in.Date}
	figures := map[string]*string{"amount": in.Amount, "rate": in.Rate}
	given := map[string]decimal.Decimal{}
	for name, text := range figures {
		if text == nil {
			continue
		}
		f := field{Name: name, Type: coreapi.FieldAmount}
		if name == "rate" {
			f = percent(name, name)
		}
		v, err := r.value(path+name, f, *text)
		if err != nil {
			return a, err
		}
		given[name] = figure(content{name: v}, name)
	}
	if amount, there := given["amount"]; there {
		question.Amount = amount
	} else {
		question.Amount = a.loan.c.decimal("amount_usual")
	}
	if !needsAmount && question.Amount.IsZero() {
		question.Amount = one
	}
	if !question.Amount.IsPositive() {
		return a, wrong(path+"amount", "field_missing", "give an amount")
	}
	if rate, there := given["rate"]; there {
		question.Rate = &rate
	}
	if in.Count != nil {
		question.Count = *in.Count
	} else if in.Own != nil {
		return a, wrong(path+"count", "field_missing", "give the number of installments")
	}
	if in.First != nil {
		question.First = *in.First
	}
	if in.OfficeId != nil {
		calendar, err := organisation.ReadCalendar(ctx, q, *in.OfficeId, in.Date)
		if errors.Is(err, record.NotFound) {
			return a, wrong(path+"office_id", "not_found", "this office does not exist")
		}
		if err != nil {
			return a, err
		}
		question.Move = calendar.Due
	}
	if in.Own == nil {
		if err := limits(a.loan.c, path, question); err != nil {
			return a, err
		}
	}
	a.contract, err = a.loan.contract(question)
	return a, at(err, "sample.amount", path+"amount")
}

var one = decimal.NewFromInt(1)

// at gives a problem the place where the question has the field.
func at(err error, was, is string) error {
	var why httpapi.Problem
	if errors.As(err, &why) && why.Field == was {
		why.Field = is
		return why
	}
	return err
}

// ownLoan reads terms that belong to no product.
func ownLoan(ctx context.Context, q database.Querier, path string, own coreapi.LoanOwnTerms, today day.Date) (l loan, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = today
	currency, err := organisation.ActiveCurrency(ctx, q, path+"currency", own.Currency)
	if err != nil {
		return l, err
	}
	r.takes(currency)
	c := content{"currency": own.Currency, "every": own.Every, "unit": string(own.Unit), "method": string(own.Method), "amortization": string(own.Amortization), "rate_kind": "fixed", "rate_per": "year", "days_year": "360", "days_month": "30",
		"schedule": "cumulative", "order": "penalty_fee_interest_principal", "extra_money": "last", "recount": "daily"}
	if own.Method == coreapi.LoanFlat {
		c["recount"] = "never"
	}
	if own.DaysYear != nil {
		c["days_year"] = string(*own.DaysYear)
	}
	if own.DaysMonth != nil {
		c["days_month"] = string(*own.DaysMonth)
	}
	if own.GracePrincipal != nil {
		c["grace_principal"] = *own.GracePrincipal
	}
	if own.GraceInterest != nil {
		c["grace_interest"] = *own.GraceInterest
	}
	if own.FeeFrom != nil {
		c["fees_from"] = string(*own.FeeFrom)
	}
	if own.Amortization == coreapi.LoanBalloon {
		if own.BalloonPercent == nil {
			return l, wrong(path+"balloon_percent", "field_missing", "say how much is paid at the end")
		}
		v, err := r.value(path+"balloon_percent", percent("balloon_percent", "", between("1", "99")), *own.BalloonPercent)
		if err != nil {
			return l, err
		}
		c["balloon_percent"] = v
	}
	if err := checkWay(c); err != nil {
		return l, at(err, "content.amortization", path+"amortization")
	}
	if l, err = r.loan(c); err != nil {
		return l, err
	}
	if own.Fee != nil {
		v, err := r.value(path+"fee", field{Type: coreapi.FieldAmount}, *own.Fee)
		if err != nil {
			return l, err
		}
		l.fees = []calculation.Fee{{Name: "Fee", When: calculation.AtPayout, Of: calculation.NothingElse, Amount: figure(content{"fee": v}, "fee")}}
	}
	return l, nil
}

func (a asked) answer() (out coreapi.LoanAnswer, err error) {
	if out, err = Explain(a.contract, a.from); err != nil {
		return out, wrong(a.path+"amount", "sample_impossible", "no loan can be made with these values")
	}
	return out, nil
}

// Explain shows a contract with all its payments and what it costs.
func Explain(contract calculation.Contract, from LoanFrom) (out coreapi.LoanAnswer, err error) {
	o, err := contract.Terms.Offer()
	if err != nil {
		return out, err
	}
	x := contract.Terms.Loan
	m := func(d decimal.Decimal) string { return d.StringFixed(x.Decimals) }
	out = coreapi.LoanAnswer{Currency: from.Currency, Rate: x.Rate.String(), Every: x.Every, Unit: coreapi.LoanUnit(x.Unit), Principal: m(o.Principal), Payout: m(o.Payout), Apart: m(o.Apart), Interest: m(o.Interest),
		Fees: m(o.Fees), Tax: m(o.Tax), Optional: m(o.Optional), Cost: m(o.Cost), Repaid: m(o.Repaid), TrueRate: o.Rate.StringFixed(2), EffectiveRate: o.Effective.StringFixed(2),
		Installments: make([]coreapi.LoanInstallment, len(o.Plan)), StartFees: make([]coreapi.LoanStartFee, len(o.Start)), Later: append([]string{}, from.Later...)}
	if from.Version > 0 {
		out.Product, out.Version = &from.Name, &from.Version
	}
	if from.RuleVersion > 0 {
		out.RuleVersion = &from.RuleVersion
	}
	for n, i := range o.Plan {
		out.Installments[n] = coreapi.LoanInstallment{Number: i.Number, Due: i.Due, Principal: m(i.Principal), Interest: m(i.Interest), Fees: m(i.Fees), Tax: m(i.Tax), Payment: m(i.Total()), Left: m(i.Left)}
	}
	for n, f := range o.Start {
		out.StartFees[n] = coreapi.LoanStartFee{Name: f.Name, Amount: m(f.Amount), Tax: m(f.Tax), How: coreapi.LoanStartFeeHow(f.How), Optional: f.Optional}
	}
	return out, nil
}

// amounts reads texts of money in a question.
func (r *reader) amounts(list map[string]*string) (out map[string]decimal.Decimal, err error) {
	out = map[string]decimal.Decimal{}
	for name, text := range list {
		if text == nil {
			continue
		}
		f := field{Type: coreapi.FieldAmount}
		if name == "share_of_free" || name == "share_of_income" || name == "security_share" {
			f = percent(name, name, between("0", "100"))
		}
		v, err := r.value(name, f, *text)
		if err != nil {
			return nil, err
		}
		out[name] = figure(content{name: v}, name)
	}
	return out, nil
}

// Capacity says how much a client can borrow.
func Capacity(ctx context.Context, q database.Querier, in coreapi.LoanCapacityQuestion) (out coreapi.LoanCapacityAnswer, err error) {
	in.Loan.Amount = nil
	a, err := ask(ctx, q, "loan.", in.Loan, false)
	if err != nil {
		return out, err
	}
	r := a.loan.r
	x, err := r.amounts(map[string]*string{"income": &in.Income, "expenses": &in.Expenses, "other_loans": &in.OtherLoans, "share_of_free": &in.ShareOfFree, "share_of_income": in.ShareOfIncome, "security": in.Security, "security_share": in.SecurityShare})
	if err != nil {
		return out, err
	}
	if !x["share_of_free"].IsPositive() {
		return out, wrong("share_of_free", "out_of_range", "give more than 0")
	}
	if (in.Security == nil) != (in.SecurityShare == nil) {
		return out, wrong("security_share", "field_missing", "give the value of the security and how much of it can be lent")
	}
	c, err := a.contract.Terms.Capacity(calculation.Means{Income: x["income"], Expenses: x["expenses"], OtherLoans: x["other_loans"], ShareOfFree: x["share_of_free"], ShareOfIncome: x["share_of_income"],
		Security: x["security"], SecurityShare: x["security_share"], Most: a.loan.c.decimal("amount_most"), Step: one})
	if err != nil {
		return out, wrong("loan.product_id", "sample_impossible", "this cannot be worked out for a loan with a balloon, a down payment or no payments before its end")
	}
	m := r.money
	out = coreapi.LoanCapacityAnswer{Currency: a.from.Currency, Free: m(x["income"].Sub(x["expenses"]).Sub(x["other_loans"])), Room: m(c.Room), ByIncome: m(c.ByIncome), Amount: m(c.Amount)}
	if in.Security != nil {
		out.BySecurity = ptr(m(c.BySecurity))
	}
	if !c.Amount.IsPositive() || c.Amount.LessThan(a.loan.c.decimal("amount_least")) {
		return out, nil // no loan of this product
	}
	in.Loan.Amount = ptr(c.Amount.String())
	if a, err = ask(ctx, q, "loan.", in.Loan, true); err != nil {
		return out, err
	}
	answer, err := a.answer()
	out.Loan = &answer
	return out, err
}

// EarlyPayment says what an extra payment changes, when everything before it
// was paid on its day.
func EarlyPayment(ctx context.Context, q database.Querier, in coreapi.EarlyPaymentQuestion) (out coreapi.EarlyPaymentAnswer, err error) {
	a, err := ask(ctx, q, "loan.", in.Loan, true)
	if err != nil {
		return out, err
	}
	r, c := a.loan.r, a.contract
	x, err := r.amounts(map[string]*string{"amount": &in.Amount})
	if err != nil {
		return out, err
	}
	if !x["amount"].IsPositive() {
		return out, wrong("amount", "field_missing", "give an amount")
	}
	o, err := c.Terms.Offer()
	if err != nil {
		return out, wrong("loan.amount", "sample_impossible", "no loan can be made with these values")
	}
	if last := o.Plan[len(o.Plan)-1].Due; in.Date.Before(c.Terms.Loan.Paid) || !in.Date.Before(last) {
		return out, wrong("date", "out_of_range", "take a day between the payout and the last payment")
	}
	var events []calculation.Event
	for _, i := range o.Plan {
		if in.Date.Before(i.Due) {
			break
		}
		events = append(events, calculation.Event{Date: i.Due, Kind: calculation.Pay, Amount: i.Total()})
	}
	before, err := c.State(events, in.Date)
	if err != nil {
		return out, err
	}
	close, err := c.Settle(events, in.Date)
	if err != nil {
		return out, err
	}
	after, err := c.State(append(events, calculation.Event{Date: in.Date, Kind: calculation.Pay, Amount: x["amount"], Extra: calculation.Extra(in.Then)}), in.Date)
	if err != nil {
		return out, err
	}
	look := func(s calculation.State) coreapi.LoanOutlook {
		v := s.Outlook()
		l := coreapi.LoanOutlook{Count: v.Count, Interest: r.money(v.Interest), Left: r.money(s.Left)}
		if v.Count > 0 {
			l.Payment, l.Next, l.Last = ptr(r.money(v.NextPay)), &v.Next, &v.Last
		}
		return l
	}
	back := decimal.Zero
	if n := len(after.Payments); n > 0 {
		back = after.Payments[n-1].Back
	}
	return coreapi.EarlyPaymentAnswer{Currency: a.from.Currency, Before: look(before), After: look(after), Saved: r.money(before.Outlook().Interest.Sub(after.Outlook().Interest)), Back: r.money(back), Close: r.money(close.Total)}, nil
}
