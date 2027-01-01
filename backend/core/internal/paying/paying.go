// Package paying is how clients pay by themselves. A question says what a
// payment costs and who gets it. The yes names that question and its total, so
// nothing changes in between, and the same yes twice pays once.
package paying

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// Makes is how the audit trail calls a payment of a client.
const (
	Makes   action.Name = "paying.own.make"
	Repeats action.Name = "paying.own.repeat"
)

func Actions() []action.Definition {
	return []action.Definition{
		{Name: Makes, Kind: action.Guest, Text: "A client pays without staff"},
		{Name: Repeats, Kind: action.Guest, Text: "A client sets up or stops a payment that repeats itself"},
		{Name: "paying.rule.view", Kind: action.View, Text: "See the rules for payments in online banking"},
		{Name: "paying.rule.save", Kind: action.Change, Text: "Change the rules for payments in online banking"},
	}
}

const (
	questionPlace = "paying.question"
	paymentPlace  = "paying.payment"
	// openFor is how long a question waits for the yes.
	openFor = 10 * time.Minute
)

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errOver    = problem("question_old", "this was asked too long ago; ask again")
	errAccount = httpapi.Wrong("account_id", "account_not_usable", "no payment can go from this account; choose another one")
	errTotal   = httpapi.Wrong("total", "cost_changed", "this costs something else now; ask again")
)

// The messages about a budget. They name neither the budget nor an amount:
// both are known to the client program only, and nobody on the staff side may
// read them out of a message.
const (
	BudgetNear = "paying.budget_near"
	BudgetFull = "paying.budget_full"
)

func Messages() []messages.Kind {
	kind := func(name, text, title, body string) messages.Kind {
		return messages.Kind{Kind: name, Name: text, Group: "Client app", Class: inside.PaymentClass, First: []string{inside.SMS}, Title: title, Body: body, Optional: true}
	}
	return []messages.Kind{
		kind(BudgetNear, "A budget is nearly used", "A budget is nearly used", "You have used most of one of your budgets for this month. Open the app to see it."),
		kind(BudgetFull, "A budget is used up", "A budget is used up", "One of your budgets for this month is used up. You can still pay. Open the app to see it."),
	}
}

type Module struct {
	Accounts *accounts.Module
	Loans    *loans.Module
	Payments *payments.Module
	Later    *phoneloans.Module
}

// Join takes the payments of clients along who are joined.
func (m *Module) Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE paying.payment SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}

// Forget deletes old questions, each night.
func Forget(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE FROM paying.question WHERE ends_at < now() - interval '1 day'`)
	return err
}

// asked is a question with its answer. It is kept closed.
type asked struct {
	In        clientapi.PayAsked `json:"in"` // with everything that was found
	Check     *uuid.UUID         `json:"check,omitempty"`
	Name      string             `json:"name"`
	To        string             `json:"to"`
	Place     *uuid.UUID         `json:"place,omitempty"`
	Reference *string            `json:"reference,omitempty"`
	Period    *string            `json:"period,omitempty"`
	Currency  string             `json:"currency"`
}

func seal(k *personal.Keys, place string, id uuid.UUID, a asked) ([]byte, error) {
	text, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	return k.Seal(place, id.String(), personal.New(string(text)))
}

func unseal(ctx context.Context, k *personal.Keys, place string, id uuid.UUID, sealed []byte) (a asked, err error) {
	text, err := k.Open(ctx, place, id.String(), sealed)
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal([]byte(text.Reveal()), &a)
}

// from finds the account that pays. Only an account that the client owns alone
// can be used without staff.
func from(ctx context.Context, q database.Querier, client, id uuid.UUID) (b accounts.Brief, own map[uuid.UUID]accounts.Brief, err error) {
	list, err := accounts.Alone(ctx, q, client)
	if err != nil {
		return b, nil, err
	}
	own = map[uuid.UUID]accounts.Brief{}
	for _, x := range list {
		own[x.ID] = x
	}
	b, there := own[id]
	if !there {
		err = errAccount
	}
	return b, own, err
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

func orNone(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func ptr[T any](v T) *T { return &v }

var errAmount = httpapi.Wrong("amount", "field_missing", "how much is it?")

func amountOf(ctx context.Context, q database.Querier, currency string, text *string) (money.Amount, error) {
	if value(text) == "" {
		return money.Amount{}, errAmount
	}
	c, err := organisation.Currency(ctx, q, currency)
	if err != nil {
		return money.Amount{}, err
	}
	a, err := money.Parse(*text, c)
	if err != nil {
		return a, httpapi.Wrong("amount", "too_many_decimals", "this is no amount in "+currency)
	}
	if !a.IsPositive() {
		err = httpapi.Wrong("amount", "field_wrong", "this must be more than zero")
	}
	return a, err
}

// Ask says what a payment costs and who gets it. No money moves.
func (m *Module) Ask(ctx context.Context, i *program.Institution, k *personal.Keys, client uuid.UUID, channel coreapi.PayChannel, in clientapi.PayAsked) (out clientapi.PayQuestion, err error) {
	q := i.Pool
	a := asked{In: in}
	if in.Again != nil {
		if a, err = before(ctx, q, k, client, *in.Again); err != nil {
			return out, err
		}
		a.In.AccountId = in.AccountId
		if in.Amount != nil {
			a.In.Amount = in.Amount
		}
		if in.Note != nil {
			a.In.Note = in.Note
		}
		if in.Name != nil {
			a.In.Name = in.Name
		}
	}
	a.In.Again, a.In.Note, a.In.Name = nil, orNone(value(a.In.Note)), orNone(value(a.In.Name))
	if err := record.Texts(map[string]*string{"note": a.In.Note, "name": a.In.Name}); err != nil {
		return out, err
	}
	payer, own, err := from(ctx, q, client, a.In.AccountId)
	if err != nil {
		return out, err
	}
	out = clientapi.PayQuestion{AccountId: payer.ID, Currency: payer.Currency, SameDay: true}
	a.Currency = payer.Currency
	text := func(d decimal.Decimal) *string { return ptr(d.StringFixed(payer.Places)) }
	var total *decimal.Decimal
	costs := func(amount, fee decimal.Decimal) {
		out.Amount, out.Fee, total = text(amount), text(fee), ptr(amount.Add(fee))
		a.In.Amount = out.Amount
	}
	shown := func(c coreapi.PartnerCost) error {
		d := map[string]decimal.Decimal{}
		for name, text := range map[string]string{"amount": c.Amount, "arrives": c.Arrives, "total": c.Total} {
			if d[name], err = money.ParseDecimal(text); err != nil {
				return err
			}
		}
		if !d["arrives"].Equal(d["amount"]) {
			out.Arrives = &c.Arrives
		}
		out.Amount, out.Fee, total = &c.Amount, text(d["total"].Sub(d["arrives"])), ptr(d["total"])
		return nil
	}

	var found *aliases.Found
	if a.In.Kind == clientapi.PayPerson {
		if a.In.FoundId == nil {
			return out, httpapi.Wrong("found_id", "field_missing", "look for the receiver first")
		}
		f, err := aliases.Use(ctx, q, k, client, *a.In.FoundId)
		if err != nil {
			return out, err
		}
		found = &f
		if _, mine := own[f.Account]; mine {
			a.In.Kind, a.In.ToAccountId = clientapi.PayOwn, &f.Account
		}
	}
	switch a.In.Kind {
	case clientapi.PayOwn:
		to, there := own[value(a.In.ToAccountId)]
		switch {
		case !there:
			return out, httpapi.Wrong("to_account_id", "account_not_usable", "choose one of your own accounts")
		case to.ID == payer.ID:
			return out, httpapi.Wrong("to_account_id", "same_account", "choose another account")
		case to.Currency != payer.Currency:
			return out, httpapi.Wrong("to_account_id", "other_currency", "this account has another currency")
		}
		amount, err := amountOf(ctx, q, payer.Currency, a.In.Amount)
		if err != nil {
			return out, err
		}
		fee, err := accounts.TransferCost(ctx, q, payer.ID, amount.Decimal())
		if err != nil {
			return out, err
		}
		a.Name, a.To = to.Product, to.Number
		costs(amount.Decimal(), fee)
	case clientapi.PayPerson:
		a.Name, a.To = found.Name, found.Shown
		if found.Bank != uuid.Nil {
			quote, err := m.Payments.Quote(ctx, i, k, client, channel, coreapi.PartnerQuoteInput{AccountId: payer.ID, AliasId: a.In.FoundId, Amount: value(a.In.Amount)})
			if err != nil {
				return out, err
			}
			out.SameDay, a.Place = quote.SameDay, &found.Bank
			if err := shown(quote.Cost); err != nil {
				return out, err
			}
			break
		}
		amount, err := amountOf(ctx, q, payer.Currency, a.In.Amount)
		if err != nil {
			return out, err
		}
		fee, err := accounts.TransferCost(ctx, q, payer.ID, amount.Decimal())
		if err != nil {
			return out, err
		}
		costs(amount.Decimal(), fee)
	case clientapi.PayToBank:
		if a.In.BankId == nil || value(a.In.Number) == "" {
			return out, httpapi.Wrong("number", "field_missing", "choose the bank and write the account number")
		}
		quote, err := m.Payments.Quote(ctx, i, k, client, channel, coreapi.PartnerQuoteInput{AccountId: payer.ID, BankId: a.In.BankId, Number: a.In.Number, Amount: value(a.In.Amount)})
		if err != nil {
			return out, err
		}
		if err := shown(quote.Cost); err != nil {
			return out, err
		}
		bank, err := bankName(ctx, q, *a.In.BankId)
		if err != nil {
			return out, err
		}
		end := []rune(*a.In.Number)
		a.To, a.Place, a.Check, out.SameDay = bank+", ••"+string(end[max(0, len(end)-4):]), a.In.BankId, quote.CheckId, quote.SameDay
		switch {
		case quote.Problem != nil:
			out.Problem, out.Why, total = ptr(clientapi.PayQuestionProblem(*quote.Problem)), quote.Why, nil
		case quote.Name != nil:
			a.Name = *quote.Name
		case a.In.Name == nil: // this way tells no names, so the client says who it is
			out.Problem, total = ptr(clientapi.NameMissing), nil
		default:
			a.Name = *a.In.Name
		}
	case clientapi.PayToBiller:
		if a.In.AppId != nil {
			app, err := miniapps.Open(ctx, q, *a.In.AppId)
			if err != nil {
				return out, err
			}
			a.In.BillerId, out.Category = &app.Partner.Id, ptr(clientapi.PayCategory(app.Category))
		}
		if a.In.BillerId == nil {
			return out, httpapi.Wrong("biller_id", "field_missing", "choose who sent the bill")
		}
		if err := order(ctx, q, client, a.In); err != nil {
			return out, err
		}
		if total, err = m.bill(ctx, i, k, channel, &a, &out, shown); err != nil {
			return out, err
		}
	case clientapi.PayToLoan:
		fee := decimal.Zero
		amount, err := loan(ctx, q, client, payer.ID, &a, &out)
		if err != nil {
			return out, err
		}
		if out.Problem == nil {
			costs(amount, fee)
		}
	default:
		return out, httpapi.Wrong("kind", "field_wrong", "there is no such payment")
	}
	out.Kind, out.Name, out.To, out.Reference, out.Period = a.In.Kind, a.Name, a.To, a.Reference, a.Period
	if out.Id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	if total != nil && channel == coreapi.ChannelWeb {
		who, err := receiver(ctx, q, k, client, a.In)
		if err != nil {
			return out, err
		}
		today, err := organisation.BusinessDate(ctx, q)
		if err != nil {
			return out, err
		}
		left, _, err := weigh(ctx, q, client, who, payer.Currency, today)
		if err != nil {
			return out, err
		}
		if left != nil {
			out.NewMost = text(*left)
			if amount, err := money.ParseDecimal(*a.In.Amount); err != nil {
				return out, err
			} else if amount.GreaterThan(*left) {
				out.Problem, total = ptr(clientapi.NewReceiver), nil
			}
		}
	}
	if total != nil {
		out.Total, out.Enough = text(*total), !payer.Available.LessThan(*total)
	}
	sealed, err := seal(k, questionPlace, out.Id, a)
	if err != nil {
		return out, err
	}
	return out, q.QueryRow(ctx, `INSERT INTO paying.question (id, client_id, account_id, kind, total, sealed, ends_at) VALUES ($1, $2, $3, $4, $5, $6, now() + $7::interval) RETURNING ends_at`,
		out.Id, client, payer.ID, out.Kind, total, sealed, openFor).Scan(&out.EndsAt)
}

// before reads an earlier question of the client, also one that is too old for
// a yes.
func before(ctx context.Context, q database.Querier, k *personal.Keys, client, id uuid.UUID) (a asked, err error) {
	var sealed []byte
	err = q.QueryRow(ctx, `SELECT sealed FROM paying.question WHERE id = $1 AND client_id = $2`, id, client).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errOver
	}
	if err != nil {
		return a, err
	}
	return unseal(ctx, k, questionPlace, id, sealed)
}

func (m *Module) bill(ctx context.Context, i *program.Institution, k *personal.Keys, channel coreapi.PayChannel, a *asked, out *clientapi.PayQuestion, shown func(coreapi.PartnerCost) error) (total *decimal.Decimal, err error) {
	ask := coreapi.BillQuestion{AccountId: &a.In.AccountId, PartnerId: *a.In.BillerId, Number: value(a.In.Number), FormId: a.In.FormId, CheckId: a.Check, Amount: a.In.Amount}
	if a.In.Values != nil {
		ask.Values = ptr(coreapi.FormValues(*a.In.Values))
	}
	b, err := m.Payments.FindBill(ctx, i, k, channel, ask)
	if err != nil {
		return nil, err
	}
	biller, err := billerName(ctx, i.Pool, *a.In.BillerId)
	if err != nil {
		return nil, err
	}
	a.Check, a.Place, a.Reference, a.Period = b.CheckId, a.In.BillerId, b.Reference, b.Period
	a.Name, a.To = biller, biller
	if b.Name != nil {
		a.Name = *b.Name
	}
	if a.Reference == nil {
		a.Reference = a.In.Number
	}
	out.DueOn, out.Late, out.LateCharge, out.Left, out.PaidBefore = b.DueOn, b.Late, b.LateCharge, b.Left, b.PaidBefore
	if b.Others > 0 {
		out.Others = &b.Others
	}
	if b.Problem != nil {
		out.Problem, out.Why = ptr(clientapi.PayQuestionProblem(*b.Problem)), b.Why
		return nil, nil
	}
	if err := shown(*b.Cost); err != nil {
		return nil, err
	}
	a.In.Amount = out.Amount
	d, err := money.ParseDecimal(b.Cost.Total)
	return &d, err
}

// order looks at a bill that is an order of a mini app. Such a company is paid
// only through its app, so that turning the app off stops every payment.
func order(ctx context.Context, q database.Querier, client uuid.UUID, in clientapi.PayAsked) error {
	takes, err := payments.TakesOrders(ctx, q, *in.BillerId)
	if err != nil {
		return err
	}
	if in.AppId == nil {
		if takes {
			return httpapi.Wrong("biller_id", "field_wrong", "this company is paid only in its mini app")
		}
		return nil
	}
	if !takes {
		return miniapps.ErrClosed
	}
	// Turned off since it was asked?
	if _, err := miniapps.Open(ctx, q, *in.AppId); err != nil {
		return err
	}
	only, err := payments.OrderFor(ctx, q, *in.BillerId, value(in.Number))
	if err != nil || only == nil {
		return err
	}
	me, err := miniapps.PersonOf(ctx, q, *in.AppId, client)
	if err == nil && me != *only {
		err = httpapi.Wrong("number", "order_other", "this order is for somebody else")
	}
	return err
}

func loan(ctx context.Context, q database.Querier, client, account uuid.UUID, a *asked, out *clientapi.PayQuestion) (amount decimal.Decimal, err error) {
	if a.In.LoanId == nil {
		return amount, httpapi.Wrong("loan_id", "field_missing", "choose the loan")
	}
	list, err := loans.OwnLoans(ctx, q, client, a.In.LoanId)
	if err != nil {
		return amount, err
	}
	if len(list) == 0 {
		return amount, record.NotFound
	}
	a.Name, a.To = list[0].Product.Name, list[0].Number
	pay := coreapi.LoanPays
	p, err := loans.Payment(ctx, q, *a.In.LoanId, coreapi.PreviewLoanPaymentParams{What: &pay, Amount: a.In.Amount}, nil)
	if err != nil {
		return amount, err
	}
	if p.Problem != nil {
		return amount, httpapi.Wrong("amount", "loan_payment", *p.Problem)
	}
	usable := false
	for _, x := range p.Accounts {
		usable = usable || x.Id == account
	}
	if !usable {
		return amount, errAccount
	}
	text := p.Due.Total
	if a.In.Amount != nil {
		text = *a.In.Amount
	}
	if amount, err = money.ParseDecimal(text); err == nil && !amount.IsPositive() {
		out.Problem = ptr(clientapi.Nothing)
	}
	return amount, err
}

// Pay does what the client said yes to. Who it is was proved before. A second
// yes to the same question changes nothing.
// It gives what was paid.
func (m *Module) Pay(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, channel coreapi.PayChannel, in clientapi.PayYes, phone string, newPhone bool) (total decimal.Decimal, currency string, err error) {
	client := c.Actor.ID
	var account uuid.UUID
	var sealed []byte
	var late bool
	// Whoever comes second waits here and finds nothing.
	err = tx.QueryRow(ctx, `DELETE FROM paying.question WHERE id = $1 AND client_id = $2 AND total IS NOT NULL RETURNING account_id, total::numeric, sealed, ends_at < now()`, in.Id, client).Scan(&account, &total, &sealed, &late)
	if errors.Is(err, pgx.ErrNoRows) {
		var paid bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM paying.payment WHERE id = $1 AND client_id = $2)`, in.Id, client).Scan(&paid); err != nil {
			return total, currency, err
		}
		if paid {
			return total, currency, record.Same
		}
		return total, currency, errOver
	}
	if err != nil {
		return total, currency, err
	}
	if late {
		return total, currency, errOver
	}
	if yes, err := money.ParseDecimal(in.Total); err != nil || !yes.Equal(total) {
		return total, currency, errTotal
	}
	a, err := unseal(ctx, k, questionPlace, in.Id, sealed)
	if err != nil {
		return total, currency, err
	}
	payer, _, err := from(ctx, tx, client, account)
	if err != nil {
		return total, currency, err
	}
	amount, err := money.ParseDecimal(*a.In.Amount)
	if err != nil {
		return total, currency, err
	}
	who, err := receiver(ctx, tx, k, client, a.In)
	if err != nil {
		return total, currency, err
	}
	if channel == coreapi.ChannelWeb {
		// Two payments to somebody new at the same moment wait for each other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310031, hashtext($1::text))`, client.String()); err != nil {
			return total, currency, err
		}
		left, r, err := weigh(ctx, tx, client, who, payer.Currency, c.BusinessDate)
		if err != nil {
			return total, currency, err
		}
		if left != nil && amount.GreaterThan(*left) {
			return total, currency, errFresh(left.StringFixed(payer.Places), payer.Currency, r.NewDays)
		}
	}
	nonce, signature := "", []byte{} // in online banking a code took their place
	if in.Proof != nil {
		nonce, signature = in.Proof.Nonce, in.Proof.Signature
	}
	if in.Later != nil { // a loan brings the money first
		if a.In.Kind != clientapi.PayToBiller {
			return total, currency, httpapi.Wrong("later", "later_what", "only a bill or an order can be paid later")
		}
		if _, _, err := m.Later.Take(ctx, tx, k, c, phoneloans.Ask{Offer: in.Later.OfferId, Loan: in.Later.LoanId, Account: payer.ID, Amount: in.Total, Language: in.Later.Language, Count: in.Later.Count, NewPhone: newPhone},
			phoneloans.Yes{Terms: in.Later.Terms, Phone: phone, Nonce: nonce, Signature: signature, Payment: &in.Id}); err != nil {
			return total, currency, err
		}
		if payer, _, err = from(ctx, tx, client, account); err != nil {
			return total, currency, err
		}
	}
	done, err := m.does(ctx, tx, k, c, channel, payer, a, in.Total)
	if err != nil {
		return total, currency, err
	}
	if done.entry != nil { // what the books took must be what the client agreed to
		took, err := accounts.Took(ctx, tx, *done.entry, payer.ID)
		if err != nil {
			return total, currency, err
		}
		if !took.Equal(total) {
			return total, currency, errTotal
		}
	}
	if sealed, err = seal(k, paymentPlace, in.Id, a); err != nil {
		return total, currency, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO paying.payment (id, client_id, account_id, kind, channel, number, partner_payment_id, entry_id, currency, amount, total, sealed, phone, nonce, signature, business_date, change_id, receiver)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
		in.Id, client, payer.ID, a.In.Kind, channel, done.number, done.partner, done.entry, payer.Currency, amount, total, sealed, phone, nonce, signature, c.BusinessDate, c.ID, who)
	return total, payer.Currency, err
}

// CameBack hears that a payment to a partner came back whole.
func (m *Module) CameBack(ctx context.Context, tx pgx.Tx, c change.Record, partnerPayment uuid.UUID) error {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM paying.payment WHERE partner_payment_id = $1`, partnerPayment).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return m.Later.CameBack(ctx, tx, c, id)
}

// made is what came of a payment: an entry here or a payment to a partner.
type made struct {
	number         string
	partner, entry *uuid.UUID
}

// Month gives the payments of a client in one month, the newest first.
func (m *Module) Month(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, month string) (out clientapi.Payments, err error) {
	out.Items = []clientapi.Receipt{}
	if out.Today, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	first, err := day.Parse(month + "-01")
	if err != nil {
		return out, httpapi.Wrong("month", "field_wrong", "a month looks like 2027-01")
	}
	out.Items, err = receipts(ctx, q, k, `WHERE client_id = $1 AND business_date >= $2::date AND business_date < ($2::date + interval '1 month') ORDER BY id DESC LIMIT 2000`, client, first)
	return out, err
}

// One gives the receipt of a payment.
func (m *Module) One(ctx context.Context, q database.Querier, k *personal.Keys, client, id uuid.UUID) (out clientapi.Receipt, err error) {
	list, err := receipts(ctx, q, k, `WHERE client_id = $1 AND id = $2`, client, id)
	if err == nil && len(list) == 0 {
		err = record.NotFound
	}
	if err != nil {
		return out, err
	}
	return list[0], nil
}
