package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/requests"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// The pages of the client app. Their form is the agreement of the client
// program, which only hands them on. Each one looks at the client of the token
// and never at a client that the app names.

// own is a question of somebody who is signed in.
type own[In any] struct {
	Token string `json:"token"`
	In    In     `json:"in"`
}

type about struct {
	ID uuid.UUID `json:"id"`
}

type nothing struct{}

var done = clientapi.Done{Done: true}

// mine opens an address that reads something of the client of a token.
func mine[In, Out any](a *App, d *inside.Door, address string, do func(ctx context.Context, i *program.Institution, client uuid.UUID, in In) (Out, error)) {
	opens(d, address, func(ctx context.Context, i *program.Institution, in own[In]) (out Out, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		return do(reach.Without(ctx), i, client, in.In)
	})
}

// does opens an address with which a client changes something.
func does[In any](a *App, d *inside.Door, address string, name action.Name, pin func(In) *string, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, in In) error) {
	opens(d, address, func(ctx context.Context, i *program.Institution, in own[In]) (clientapi.Done, error) {
		var secret *string
		if pin != nil {
			secret = pin(in.In)
		}
		err := a.devices.Changes(ctx, i, in.Token, secret, name, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
			return work(ctx, tx, k, c, in.In)
		})
		if errors.Is(err, record.Same) {
			err = nil
		}
		return done, err
	})
}

func (a *App) pageDoor(d *inside.Door) {
	mine(a, d, "POST /phones/accounts", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (clientapi.Accounts, error) {
		return ownAccounts(ctx, i, client)
	})
	mine(a, d, "POST /phones/accounts/one", accountPage)
	mine(a, d, "POST /phones/loans/one", loanPage)
	mine(a, d, "POST /phones/statement", statement)
	mine(a, d, "POST /phones/products", func(ctx context.Context, i *program.Institution, _ uuid.UUID, _ nothing) (clientapi.Products, error) {
		return asked(ctx, i)
	})
	mine(a, d, "POST /phones/loan-cost", loanCost)
	mine(a, d, "POST /phones/requests", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.Requests, err error) {
		out.Items = []clientapi.Request{}
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		list, err := requests.OfClient(ctx, i.Pool, k, client)
		for _, r := range list {
			x := clientapi.Request{Id: r.Id, Number: r.Number, What: clientapi.RequestWhat(r.What), AskedAt: r.AskedAt, State: clientapi.RequestState(r.State), Answer: r.Answer, AnsweredOn: r.AnsweredOn,
				Details: clientapi.RequestDetails{Amount: r.Details.Amount, Count: r.Details.Count, Shares: r.Details.Shares, Purpose: r.Details.Purpose, Income: r.Details.Income, Expenses: r.Details.Expenses, Note: r.Details.Note}}
			if f := r.Details.Field; f != nil {
				x.Details.Field = ptr(clientapi.RequestDetailsField(*f))
			}
			if r.Product != nil {
				x.Product, x.ProductId = &r.Product.Name, &r.Product.Id
			}
			if r.Stage != nil {
				x.Stage = ptr(clientapi.RequestStage(*r.Stage))
			}
			out.Items = append(out.Items, x)
		}
		return out, err
	})
	does(a, d, "POST /phones/requests/new", requests.Asks, nil, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, in clientapi.RequestInput) error {
		x := in.Details
		details := coreapi.ClientRequestDetails{Amount: x.Amount, Count: x.Count, Shares: x.Shares, Purpose: x.Purpose, Income: x.Income, Expenses: x.Expenses, Note: x.Note}
		if x.Field != nil {
			details.Field = ptr(coreapi.ClientRequestDetailsField(*x.Field))
		}
		return a.requests.Ask(ctx, tx, k, c, in.Id, coreapi.ClientRequestWhat(in.What), in.ProductId, details)
	})
	does(a, d, "POST /phones/requests/withdraw", requests.Withdraws, nil, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in about) error {
		return a.requests.Withdraw(ctx, tx, c, in.ID)
	})
	mine(a, d, "POST /phones/guarantees", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.Guarantees, err error) {
		out.Items = []clientapi.Guarantee{}
		list, err := loans.GuaranteesOf(ctx, i.Pool, client)
		for _, g := range list {
			out.Items = append(out.Items, clientapi.Guarantee{Id: g.ID, Borrower: g.Borrower, Product: g.Product, Currency: g.Currency, Loan: g.Loan.StringFixed(g.Places), Amount: g.Amount.StringFixed(g.Places),
				Answer: clientapi.GuaranteeAnswer(g.Answer), MayAnswer: g.MayAnswer})
		}
		return out, err
	})
	type reply struct {
		about
		Yes bool   `json:"yes"`
		PIN string `json:"pin"`
	}
	does(a, d, "POST /phones/guarantees/answer", loans.Vouches, func(in reply) *string { return &in.PIN }, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in reply) error {
		return loans.GuarantorSays(ctx, tx, c, in.ID, c.Actor.ID, in.Yes)
	})
	mine(a, d, "POST /phones/complaints", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.Complaints, err error) {
		out.Items = []clientapi.Complaint{}
		list, err := complaints.OfClient(ctx, i.Pool, client)
		for _, x := range list {
			out.Items = append(out.Items, complaint(x))
		}
		return out, err
	})
	opens(d, "POST /phones/complaints/new", func(ctx context.Context, i *program.Institution, in own[clientapi.ComplaintInput]) (out clientapi.Complaint, err error) {
		err = a.devices.Changes(ctx, i, in.Token, nil, complaints.Says, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
			x, err := a.complaints.Said(ctx, tx, k, c, in.In.Id, coreapi.ComplaintAbout(in.In.About), in.In.Said, in.In.Call != nil && *in.In.Call)
			out = complaint(x)
			return err
		})
		return out, err
	})
	type after struct {
		Cursor *string `json:"cursor"`
	}
	mine(a, d, "POST /phones/inbox", func(ctx context.Context, i *program.Institution, client uuid.UUID, in after) (out clientapi.Inbox, err error) {
		out.Items = []clientapi.Message{}
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		list, next, err := messages.Inbox(ctx, i.Pool, k, client, in.Cursor)
		if err != nil {
			return out, err
		}
		for _, l := range list {
			out.Items = append(out.Items, clientapi.Message{Id: l.ID, Kind: l.Kind, Title: l.Title, Text: l.Text, At: l.CreatedAt, Read: l.Read})
		}
		out.Next = next
		out.Unread, err = messages.Waiting(ctx, i.Pool, client)
		return out, err
	})
	mine(a, d, "POST /phones/inbox/read", func(ctx context.Context, i *program.Institution, client uuid.UUID, in clientapi.InboxRead) (clientapi.Done, error) {
		return done, messages.ReadInbox(ctx, i.Pool, client, in.Until)
	})
	mine(a, d, "POST /phones/ways", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (messages.Ways, error) {
		return messages.WaysOf(ctx, i.Pool, client)
	})
	does(a, d, "POST /phones/ways/save", messages.Chooses, nil, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in messages.Ways) error {
		return messages.SaveWays(ctx, tx, c, c.Actor.ID, in)
	})
	mine(a, d, "POST /phones/my-data", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (clientapi.MyData, error) {
		return ownData(ctx, i, client)
	})
	does(a, d, "POST /phones/my-data/permission", clients.Permits, nil, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in clientapi.PermissionInput) error {
		return clients.Permit(ctx, tx, c, c.Actor.ID, coreapi.ClientPermissionWhat(in.What), in.Given)
	})
	mine(a, d, "POST /phones/branches", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (clientapi.Branches, error) {
		return branches(ctx, i, client)
	})
}

func ptr[T any](v T) *T { return &v }

// added puts amounts together that come as texts.
func added(places int32, list ...string) string {
	var sum decimal.Decimal
	for _, t := range list {
		sum = sum.Add(decimal.RequireFromString(t))
	}
	return sum.StringFixed(places)
}

func complaint(x complaints.Own) clientapi.Complaint {
	return clientapi.Complaint{Id: x.ID, Number: x.Number(), About: clientapi.ComplaintAbout(x.About), Said: x.Said, TakenAt: x.TakenAt, DueOn: x.DueOn, State: clientapi.ComplaintState(x.State), Answer: x.Answer, AnsweredOn: x.AnsweredOn, MoneyBack: x.MoneyBack()}
}

func ofAccount(x coreapi.Account) clientapi.Account {
	return clientapi.Account{Id: x.Id, Kind: clientapi.AccountKind(x.Kind), Number: x.Number, Product: x.Product.Name, Currency: x.Currency, Balance: x.Balance, Free: x.Available, State: clientapi.AccountState(x.Status), OpenedOn: x.OpenedOn, EndsOn: x.EndsOn}
}

func ofLoan(x coreapi.Loan) clientapi.Account {
	out := clientapi.Account{Id: x.Id, Kind: clientapi.AccountKindLoan, Number: x.Number, Product: x.Product.Name, Currency: x.Currency, Balance: x.Balance, Free: "0", State: clientapi.Active, OpenedOn: x.PaidOn, NextOn: x.NextOn, NextAmount: x.NextAmount, Amount: &x.Amount}
	if x.LateDays > 0 {
		out.Late = &x.Late
	}
	return out
}

func ofShares(x coreapi.ShareAccount) clientapi.Account {
	return clientapi.Account{Id: x.Id, Kind: clientapi.AccountKindShare, Number: x.Number, Product: x.Product.Name, Currency: x.Currency, Balance: x.Value, Free: "0", State: clientapi.Active, OpenedOn: x.OpenedOn, Shares: &x.Shares}
}

// ownAccounts gives what belongs to this client alone: never an account with a
// second owner.
func ownAccounts(ctx context.Context, i *program.Institution, client uuid.UUID) (out clientapi.Accounts, err error) {
	out.Items = []clientapi.Account{}
	if out.Today, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	list, err := accounts.Own(ctx, i.Pool, client, nil)
	if err != nil {
		return out, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.Id
	}
	wallet, err := accounts.AreWallets(ctx, i.Pool, ids)
	if err != nil {
		return out, err
	}
	for _, x := range list {
		y := ofAccount(x)
		if wallet[x.Id] {
			y.Wallet = ptr(true)
		}
		out.Items = append(out.Items, y)
	}
	borrowed, err := loans.OwnLoans(ctx, i.Pool, client, nil)
	if err != nil {
		return out, err
	}
	for _, x := range borrowed {
		out.Items = append(out.Items, ofLoan(x))
	}
	limit := 100
	held, err := shares.List(ctx, i.Pool, coreapi.ListShareAccountsParams{Client: &client, Status: ptr(coreapi.ShareActive), Limit: &limit})
	for _, x := range held.Items {
		out.Items = append(out.Items, ofShares(x))
	}
	return out, err
}

const lastLines = 20

func accountPage(ctx context.Context, i *program.Institution, client uuid.UUID, in about) (out clientapi.AccountPage, err error) {
	out.Lines, out.Fees, out.Parts, out.Held = []clientapi.Line{}, []clientapi.Fee{}, []clientapi.DepositPart{}, "0"
	a, err := accounts.Opened(ctx, i.Pool, client, in.ID)
	if errors.Is(err, record.NotFound) {
		return sharePage(ctx, i, client, in.ID, out)
	}
	if err != nil {
		return out, err
	}
	out.Account = ofAccount(a)
	wallet, err := accounts.AreWallets(ctx, i.Pool, []uuid.UUID{in.ID})
	if err != nil {
		return out, err
	}
	if wallet[in.ID] {
		out.Account.Wallet = ptr(true)
	}
	full, err := accounts.Get(ctx, i.Pool, in.ID)
	if err != nil {
		return out, err
	}
	out.Held, out.Interest, out.Least, out.Rate = full.Held, &full.Interest, &full.Rules.BalanceLeast, &full.Rules.Rate
	if t := full.Term; t != nil {
		out.Rate = &t.Rate
		for _, p := range t.Parts {
			out.Parts = append(out.Parts, clientapi.DepositPart{Number: p.Number, DueOn: p.DueOn, Amount: p.Amount, Paid: p.Paid, Late: p.Late})
		}
	}
	for _, c := range full.Charges {
		if c.Status == coreapi.ChargeOpen {
			out.Fees = append(out.Fees, clientapi.Fee{Name: c.Name, Amount: c.Total, DueOn: &c.DueOn})
		}
	}
	list, err := accounts.Last(ctx, i.Pool, in.ID, lastLines)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, i.Pool, a.Currency)
	for _, l := range list {
		out.Lines = append(out.Lines, ofLine(l, int32(currency.Decimals())))
	}
	return out, err
}

func ofLine(l accounts.Line, places int32) clientapi.Line {
	out := clientapi.Line{Id: l.ID, Date: l.Date, Kind: l.Kind, Amount: l.Amount.StringFixed(places), Balance: ptr(l.Balance.StringFixed(places)), Text: l.Text}
	return marked(out, l.Undone, l.Undoes)
}

func ofLoanLine(l loans.Line, places int32) clientapi.Line {
	out := clientapi.Line{Id: l.ID, Date: l.Date, Kind: "loan_" + l.Kind, Amount: l.Amount.StringFixed(places), Whole: ptr(l.Whole.StringFixed(places)), Balance: ptr(l.Balance.StringFixed(places))}
	return marked(out, l.Undone, l.Undoes)
}

func marked(l clientapi.Line, undone, undoes bool) clientapi.Line {
	if undone {
		l.Undone = &undone
	}
	if undoes {
		l.Undoes = &undoes
	}
	return l
}

func sharePage(ctx context.Context, i *program.Institution, client, id uuid.UUID, out clientapi.AccountPage) (clientapi.AccountPage, error) {
	full, err := shares.Get(ctx, i.Pool, id)
	if err != nil {
		return out, err
	}
	if full.Account.Client.Id != client {
		return out, record.NotFound
	}
	out.Account, out.Price = ofShares(full.Account), &full.Account.Price
	list, err := shares.Last(ctx, i.Pool, id, lastLines)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, i.Pool, full.Account.Currency)
	for _, l := range list {
		out.Lines = append(out.Lines, clientapi.Line{Id: l.ID, Date: l.Date, Kind: "share_" + l.Kind, Amount: l.Amount.StringFixed(int32(currency.Decimals())), Text: ptr(strconv.FormatInt(max(l.Shares, -l.Shares), 10))})
	}
	return out, err
}

// ownLoan finds a loan of this client, also one that is over.
func ownLoan(ctx context.Context, i *program.Institution, client, id uuid.UUID) (x coreapi.Loan, err error) {
	list, err := loans.OwnLoans(ctx, i.Pool, client, &id)
	if err == nil && len(list) == 0 {
		err = record.NotFound
	}
	if err != nil {
		return x, err
	}
	return list[0], nil
}

func loanPage(ctx context.Context, i *program.Institution, client uuid.UUID, in about) (out clientapi.LoanPage, err error) {
	x, err := ownLoan(ctx, i, client, in.ID)
	if err != nil {
		return out, err
	}
	full, err := loans.Loan(ctx, i.Pool, in.ID)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, i.Pool, x.Currency)
	if err != nil {
		return out, err
	}
	places := int32(currency.Decimals())
	sum := func(a coreapi.LoanAmounts) clientapi.LoanSum {
		return clientapi.LoanSum{Principal: a.Principal, Interest: a.Interest, Fees: added(places, a.Fees, a.Penalties, a.Tax), Total: a.Total}
	}
	out = clientapi.LoanPage{Account: ofLoan(x), Rate: full.Rate, Open: full.Open.Total, Charged: sum(full.Charged), Paid: sum(full.Paid), LateDays: x.LateDays, Payments: full.Payments, PaidPayments: full.PaidPayments,
		Plan: []clientapi.LoanPayment{}, Fees: []clientapi.Fee{}, Guarantors: []clientapi.Fee{}, Lines: []clientapi.Line{}}
	for _, p := range full.Plan {
		s := sum(p.Amounts)
		out.Plan = append(out.Plan, clientapi.LoanPayment{Number: p.Number, DueOn: p.Due, Principal: s.Principal, Interest: s.Interest, Fees: s.Fees, Total: s.Total, Open: p.Open, DoneOn: p.DoneOn})
	}
	for _, f := range full.StartFees {
		out.Fees = append(out.Fees, clientapi.Fee{Name: f.Name, Amount: added(places, f.Amount, f.Tax)})
	}
	for _, g := range full.Guarantors {
		out.Guarantors = append(out.Guarantors, clientapi.Fee{Name: g.Client.Name, Amount: g.Amount})
	}
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	if out.Share, out.GiveBackUntil, err = phoneloans.Of(ctx, i.Pool, in.ID); err != nil {
		return out, err
	}
	_, _, list, err := loans.Lines(ctx, i.Pool, in.ID, x.PaidOn, today)
	for _, l := range accounts.Newest(list, lastLines) {
		out.Lines = append(out.Lines, ofLoanLine(l, places))
	}
	return out, err
}

type period struct {
	Account uuid.UUID `json:"account"`
	From    day.Date  `json:"from"`
	Until   day.Date  `json:"until"`
}

// statement gives the movements of an account or a loan between two days.
func statement(ctx context.Context, i *program.Institution, client uuid.UUID, in period) (out clientapi.Statement, err error) {
	if out.Today, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	a, err := accounts.Opened(ctx, i.Pool, client, in.Account)
	loan := errors.Is(err, record.NotFound)
	switch {
	case loan:
		x, err := ownLoan(ctx, i, client, in.Account)
		if err != nil {
			return out, err
		}
		out.Account = ofLoan(x)
	case err != nil:
		return out, err
	default:
		out.Account = ofAccount(a)
	}
	wrong := func(field, code, text string) (clientapi.Statement, error) {
		return out, httpapi.Wrong(field, code, text)
	}
	switch {
	case in.Until.Before(in.From):
		return wrong("from", "days_turned", "the first day is after the last day")
	case out.Today.Before(in.Until):
		return wrong("until", "day_to_come", "the last day is after today")
	case in.From.Before(out.Account.OpenedOn):
		return wrong("from", "day_before_opening", "the account was opened on "+out.Account.OpenedOn.String())
	case !in.Until.Before(in.From.AddMonths(12)):
		return wrong("from", "period_long", "choose 12 months at most")
	}
	names, err := clients.Names(ctx, i.Pool, []uuid.UUID{client})
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, i.Pool, out.Account.Currency)
	if err != nil {
		return out, err
	}
	places := int32(currency.Decimals())
	out.Name, out.From, out.Until, out.Lines = names[client], in.From, in.Until, []clientapi.Line{}
	plus, minus := []string{}, []string{}
	if loan {
		start, end, list, err := loans.Lines(ctx, i.Pool, in.Account, in.From, in.Until)
		if err != nil {
			return out, err
		}
		for _, l := range list {
			out.Lines = append(out.Lines, ofLoanLine(l, places))
		}
		out.Start, out.End = start.StringFixed(places), end.StringFixed(places)
	} else {
		start, end, list, err := accounts.Lines(ctx, i.Pool, in.Account, in.From, in.Until)
		if err != nil {
			return out, err
		}
		for _, l := range list {
			out.Lines = append(out.Lines, ofLine(l, places))
		}
		out.Start, out.End = start.StringFixed(places), end.StringFixed(places)
	}
	if len(out.Lines) > accounts.Most {
		return wrong("from", "period_full", "there are too many lines; choose a shorter time")
	}
	for _, l := range out.Lines {
		if less, gone := strings.CutPrefix(l.Amount, "-"); gone {
			minus = append(minus, less)
		} else {
			plus = append(plus, l.Amount)
		}
	}
	out.In, out.Out = added(places, plus...), added(places, minus...)
	return out, nil
}

// asked gives the products that a client can ask for.
func asked(ctx context.Context, i *program.Institution) (out clientapi.Products, err error) {
	out.Items = []clientapi.Product{}
	list, err := products.CalculatorProducts(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	for _, p := range list.Items {
		x := clientapi.Product{Id: p.Id, Kind: clientapi.AccountKindLoan, Name: p.Name, Currency: p.Currency, Least: p.AmountLeast, Usual: &p.AmountUsual, Most: p.AmountMost, CountLeast: p.CountLeast, CountUsual: &p.CountUsual, CountMost: p.CountMost,
			Every: &p.Every, Unit: ptr(clientapi.ProductUnit(p.Unit))}
		if p.RatePer == nil || *p.RatePer == coreapi.RatePerYear {
			x.Rate = p.RateUsual
		}
		out.Items = append(out.Items, x)
	}
	known, err := products.Descriptions(ctx, i.Pool, list.Today)
	if err != nil {
		return out, err
	}
	for n := range out.Items {
		if t := known[out.Items[n].Id]; t != "" {
			out.Items[n].Description = &t
		}
	}
	for _, kind := range []coreapi.AccountKind{coreapi.AccountSavings, coreapi.AccountFixed, coreapi.AccountRecurring} {
		terms, err := products.AccountProducts(ctx, i.Pool, string(kind), list.Today)
		if err != nil {
			return out, err
		}
		for _, t := range terms {
			if !t.Open {
				continue
			}
			places := int32(t.Currency.Decimals())
			x := clientapi.Product{Id: t.Product, Kind: clientapi.AccountKind(kind), Name: t.Name, Currency: t.Currency.Code()}
			if t.Description != "" {
				x.Description = &t.Description
			}
			if t.Deposit == nil {
				x.Rate, x.Least = ptr(t.Rule.Bands[0].Rate.String()), ptr(t.OpeningLeast.StringFixed(places))
			} else {
				d := t.Deposit
				x.Least, x.Usual = ptr(d.Least.StringFixed(places)), ptr(d.Usual.StringFixed(places))
				if d.Most.IsPositive() {
					x.Most = ptr(d.Most.StringFixed(places))
				}
				if x.CountLeast = ptr(d.TermLeast); d.TermMost > 0 {
					x.CountMost = ptr(d.TermMost)
				}
				x.Unit = ptr(clientapi.ProductUnit(d.Unit))
				if rate, there := d.Rate(d.TermLeast, d.Least, products.Saver{}); there {
					x.Rate = ptr(rate.String())
				}
				if d.Every > 0 {
					x.Every = &d.Every
				}
			}
			out.Items = append(out.Items, x)
		}
	}
	terms, err := products.ShareProducts(ctx, i.Pool, list.Today)
	for _, t := range terms {
		x := clientapi.Product{Id: t.Product, Kind: clientapi.AccountKindShare, Name: t.Name, Currency: t.Currency.Code(), Price: ptr(t.Price.StringFixed(int32(t.Currency.Decimals()))), CountLeast: ptr(max(t.Least, 1))}
		if t.Description != "" {
			x.Description = &t.Description
		}
		if t.Most > 0 {
			x.CountMost = ptr(t.Most)
		}
		if t.Usual > 0 {
			x.CountUsual = ptr(t.Usual)
		}
		out.Items = append(out.Items, x)
	}
	return out, err
}

// loanCost says everything that a loan costs, with the same calculation as an
// application.
func loanCost(ctx context.Context, i *program.Institution, client uuid.UUID, in clientapi.LoanCostInput) (out clientapi.LoanCost, err error) {
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	office, err := clients.Place(ctx, i.Pool, client)
	if err != nil {
		return out, err
	}
	all, err := products.Calculate(ctx, i.Pool, coreapi.LoanQuestionList{Loans: []coreapi.LoanQuestion{{ProductId: &in.ProductId, OfficeId: &office, Amount: &in.Amount, Count: in.Count, Date: today}}})
	var p httpapi.Problem
	if errors.As(err, &p) {
		p.Field = strings.TrimPrefix(p.Field, "loans.0.")
		return out, p
	}
	if err != nil {
		return out, err
	}
	x := all.Loans[0]
	currency, err := organisation.Currency(ctx, i.Pool, x.Currency)
	if err != nil {
		return out, err
	}
	places := int32(currency.Decimals())
	out = clientapi.LoanCost{Currency: x.Currency, Rate: x.Rate, Payout: x.Payout, Apart: x.Apart, Interest: x.Interest, Fees: added(places, x.Fees, x.Tax), Cost: x.Cost, Repaid: x.Repaid, TrueRate: x.TrueRate, Plan: []clientapi.LoanPayment{}, StartFees: []clientapi.Fee{}, Later: x.Later}
	out.Plan = planOf(x)
	for _, f := range x.StartFees {
		out.StartFees = append(out.StartFees, clientapi.Fee{Name: f.Name, Amount: added(places, f.Amount, f.Tax)})
	}
	return out, nil
}

func planOf(x coreapi.LoanAnswer) []clientapi.LoanPayment {
	out := []clientapi.LoanPayment{}
	for _, p := range x.Installments {
		_, after, _ := strings.Cut(p.Payment, ".")
		out = append(out, clientapi.LoanPayment{Number: p.Number, DueOn: p.Due, Principal: p.Principal, Interest: p.Interest, Fees: added(int32(len(after)), p.Fees, p.Tax), Total: p.Payment, Open: p.Payment})
	}
	return out
}

func ownData(ctx context.Context, i *program.Institution, client uuid.UUID) (out clientapi.MyData, err error) {
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	full, err := clients.Get(ctx, i.Pool, k, today, client)
	if err != nil {
		return out, err
	}
	out = clientapi.MyData{Name: full.Client.Name, LocalName: full.Client.LocalName, Number: full.Client.Number, BornOn: full.Client.BornOn, Email: full.Email, Branch: full.Client.Office.Name, Papers: []clientapi.MyPaper{}, Permissions: []clientapi.Permission{}}
	if full.Client.Mobile != nil {
		out.Mobile = *full.Client.Mobile
	}
	if full.Client.Staff != nil {
		out.Officer = &full.Client.Staff.Name
	}
	if list := full.Details.Addresses; list != nil {
		for _, x := range *list {
			if !x.Current || out.Address != nil && x.Type != coreapi.AddressHome {
				continue
			}
			var parts []string
			for _, t := range []*string{x.Street, x.City} {
				if t != nil && *t != "" {
					parts = append(parts, *t)
				}
			}
			if x.Areas != nil {
				areas := slices.Clone(*x.Areas)
				slices.Reverse(areas)
				parts = append(parts, areas...)
			}
			out.Address = ptr(strings.Join(parts, ", "))
		}
	}
	if w := full.Details.Work; w != nil {
		if out.Work = w.Business; out.Work == nil {
			out.Work = w.IncomeSource
		}
	}
	for _, p := range full.Papers {
		if p.Status == coreapi.PaperActive {
			name := string(p.Kind)
			if p.Type != nil && *p.Type != "" {
				name = *p.Type
			}
			out.Papers = append(out.Papers, clientapi.MyPaper{Kind: name, Number: p.Number, ValidUntil: p.ValidUntil})
		}
	}
	list, err := clients.Permissions(ctx, i.Pool, client)
	for _, p := range list {
		out.Permissions = append(out.Permissions, clientapi.Permission{What: clientapi.PermissionWhat(p.What), Given: p.Given, OnDay: p.OnDay})
	}
	return out, err
}

// branches gives the open branches with their hours, the one of the client
// first.
func branches(ctx context.Context, i *program.Institution, client uuid.UUID) (out clientapi.Branches, err error) {
	out.Items = []clientapi.Branch{}
	office, err := clients.Place(ctx, i.Pool, client)
	if err != nil {
		return out, err
	}
	limit, open := 100, coreapi.ListOfficesParamsStatusOpen
	for cursor := (*string)(nil); ; {
		list, err := organisation.Offices(ctx, i.Pool, coreapi.ListOfficesParams{Status: &open, Cursor: cursor, Limit: &limit})
		if err != nil {
			return out, err
		}
		for _, o := range list.Items {
			if !o.HoldsClients {
				continue
			}
			b := clientapi.Branch{Name: o.Name, Own: o.Id == office, Services: []clientapi.BranchService{}}
			if d := o.Details; d != nil {
				var place []string
				for _, t := range []*string{d.Street, d.City} {
					if t != nil && *t != "" {
						place = append(place, *t)
					}
				}
				if len(place) > 0 {
					b.Place = ptr(strings.Join(place, ", "))
				}
				b.Phone, b.Latitude, b.Longitude = d.Phone, d.Latitude, d.Longitude
				if d.Services != nil {
					for _, s := range *d.Services {
						b.Services = append(b.Services, clientapi.BranchService{Name: s.Name, Open: s.Open, Opens: &s.Opens, Closes: &s.Closes})
					}
				}
			}
			if b.Own {
				out.Items = slices.Insert(out.Items, 0, b)
			} else {
				out.Items = append(out.Items, b)
			}
		}
		if cursor = list.Next; cursor == nil {
			return out, nil
		}
	}
}
