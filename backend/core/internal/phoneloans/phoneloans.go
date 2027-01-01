// Package phoneloans gives small loans to clients who ask for them on the
// phone: money into an account, a bill that is paid later, or an advance that
// a share of the sales pays back. No staff decides one loan. Two persons agree
// to the rules of an offer, and every loan is checked like all others.
package phoneloans

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls an offer.
const Record = "phoneloans.offer"

// How the audit trail calls what clients do.
const (
	Takes action.Name = "phoneloans.own.take"
	Gives action.Name = "phoneloans.own.give_back"
)

func Actions() []action.Definition {
	needs := []action.Name{"phoneloans.offer.view", "products.product.view", "organisation.employee.view"}
	return []action.Definition{
		{Name: "phoneloans.offer.view", Kind: action.View, Text: "See the loans that clients take on the phone"},
		{Name: "phoneloans.offer.save", Kind: action.Change, Text: "Add or change a loan that clients take on the phone", Needs: needs},
		{Name: "phoneloans.offer.stop", Kind: action.Change, Check: action.Afterwards, Text: "Stop a loan on the phone at once", Needs: []action.Name{"phoneloans.offer.view"}},
		{Name: Takes, Kind: action.Guest, Text: "A client takes a loan on the phone"},
		{Name: Gives, Kind: action.Guest, Text: "A client gives a new loan back"},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var errClosed = problem("phone_loan_closed", "this loan is not given any more")

type Module struct {
	Loans *loans.Module
}

// offer is what two persons agreed to.
type offer struct {
	ID         uuid.UUID
	Currency   string
	In         coreapi.PhoneLoanOfferInput
	StoppedWhy *string
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]offer, error) {
	rows, err := q.Query(ctx, `SELECT id, currency, content, active, stopped_why, version FROM phoneloans.offer `+rest+` ORDER BY (content->>'position')::int, id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o offer, err error) {
		var content []byte
		var active bool
		var version int
		if err = r.Scan(&o.ID, &o.Currency, &content, &active, &o.StoppedWhy, &version); err != nil {
			return o, err
		}
		err = json.Unmarshal(content, &o.In)
		o.In.Active, o.In.Version = active, version
		return o, err
	})
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (*offer, error) {
	list, err := read(ctx, q, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func number(text string) decimal.Decimal {
	d, err := money.ParseDecimal(text)
	if err != nil {
		return decimal.Zero // it was checked when it was saved
	}
	return d
}

// List gives all offers with how their loans stand.
func List(ctx context.Context, q database.Querier) ([]coreapi.PhoneLoanOffer, error) {
	out := []coreapi.PhoneLoanOffer{}
	list, err := read(ctx, q, "")
	if err != nil {
		return nil, err
	}
	for _, o := range list {
		named, err := products.Names(ctx, q, []uuid.UUID{o.In.ProductId})
		if err != nil {
			return nil, err
		}
		staff, err := organisation.RecordNames(ctx, q, []uuid.UUID{o.In.OfficerId})
		if err != nil {
			return nil, err
		}
		in := o.In
		x := coreapi.PhoneLoanOffer{Id: o.ID, Version: in.Version, Names: in.Names, Texts: in.Texts, Kind: in.Kind, ProductId: in.ProductId, OfficerId: in.OfficerId, Least: in.Least, First: in.First, Step: in.Step, Most: in.Most, Counts: in.Counts,
			IncomePercent: in.IncomePercent, Months: in.Months, DaysLeast: in.DaysLeast, LevelLeast: in.LevelLeast, Share: in.Share, Position: in.Position, Active: in.Active, StoppedWhy: o.StoppedWhy,
			Product: named[in.ProductId], Officer: staff[in.OfficerId], Currency: o.Currency}
		given, err := loansOf(ctx, q, `offer_id = $1`, o.ID)
		if err != nil {
			return nil, err
		}
		owed := decimal.Zero
		for _, l := range given {
			x.Given++
			if l.Running {
				x.Running++
				owed = owed.Add(l.Owed)
			}
			if l.Late {
				x.Late++
			}
		}
		currency, err := organisation.Currency(ctx, q, o.Currency)
		if err != nil {
			return nil, err
		}
		x.Owed = owed.StringFixed(int32(currency.Decimals()))
		out = append(out, x)
	}
	return out, nil
}

func loansOf(ctx context.Context, q database.Querier, which string, args ...any) ([]loans.OneStand, error) {
	rows, err := q.Query(ctx, `SELECT loan_id FROM phoneloans.taken WHERE `+which, args...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	return loans.HowStand(ctx, q, ids)
}

func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := read(ctx, q, `WHERE id = ANY($1)`, ids)
	out := map[uuid.UUID]string{}
	for _, o := range list {
		out[o.ID] = o.In.Names[main]
	}
	return out, err
}

// Save adds an offer or changes it. Loans that are paid out keep their terms.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PhoneLoanOfferInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	languages, main, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := errors.Join(forms.CheckTexts(&in.Names, "names", languages, main, true), forms.CheckTexts(&in.Texts, "texts", languages, main, false)); err != nil {
		return 0, err
	}
	p, err := products.PolicyOf(ctx, tx, in.ProductId, c.BusinessDate)
	if err != nil {
		var why httpapi.Problem
		if errors.As(err, &why) {
			return 0, httpapi.Wrong("product_id", why.Code, why.Message)
		}
		return 0, err
	}
	if why := loans.CheckPhone(p); why != "" {
		return 0, httpapi.Wrong("product_id", "phone_loan_product", "nobody can take this loan alone on the phone, because "+why)
	}
	currency, err := organisation.Currency(ctx, tx, p.Currency)
	if err != nil {
		return 0, err
	}
	sums := map[string]decimal.Decimal{}
	for name, text := range map[string]*string{"least": &in.Least, "first": &in.First, "most": &in.Most} {
		a, err := money.Parse(*text, currency)
		if err != nil {
			return 0, httpapi.Wrong(name, "too_many_decimals", "this is no amount in "+p.Currency)
		}
		if !a.IsPositive() {
			return 0, httpapi.Wrong(name, "field_wrong", "this must be more than zero")
		}
		sums[name], *text = a.Decimal(), a.Decimal().StringFixed(int32(currency.Decimals()))
	}
	if sums["first"].LessThan(sums["least"]) {
		return 0, httpapi.Wrong("first", "order_wrong", "the first loan cannot be less than the smallest one")
	}
	if sums["most"].LessThan(sums["first"]) {
		return 0, httpapi.Wrong("most", "order_wrong", "this is less than the first loan")
	}
	if p.CommitteeAbove != nil && sums["most"].GreaterThan(*p.CommitteeAbove) {
		return 0, httpapi.Wrong("most", "phone_loan_committee", "the credit committee decides above "+p.CommitteeAbove.String())
	}
	if (in.Kind == coreapi.PhoneLoanAdvance) != (in.Share != nil) {
		return 0, httpapi.Wrong("share", "field_missing", "an advance needs the percent of what comes in, and other loans have none")
	}
	slices.Sort(in.Counts)
	in.Counts = slices.Compact(in.Counts)
	if !p.Changeable && slices.ContainsFunc(in.Counts, func(n int) bool { return n != p.CountUsual }) {
		return 0, httpapi.Wrong("counts", "terms_stay", "the product does not allow another number of payments")
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := organisation.OfficerFor(ctx, tx, "officer_id", in.OfficerId, top); err != nil {
		return 0, err
	}
	content, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, in.Version, map[string]error{"offer_pkey": record.Changed},
		func() (*offer, error) { return one(ctx, tx, id) }, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO phoneloans.offer (id, content, kind, active, change_id, version, currency) VALUES ($1, $2, $3, $4, $5, $7 + 1, $6)`,
				`UPDATE phoneloans.offer SET content = $2, kind = $3, active = $4, stopped_why = CASE WHEN $4 THEN NULL ELSE stopped_why END, change_id = $5, currency = $6, version = version + 1 WHERE id = $1 AND version = $7`,
				id, content, in.Kind, in.Active, c.ID, p.Currency)
		})
}

// Stop ends an offer at once. Only two persons can begin it again.
func Stop(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &reason}); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM phoneloans.offer WHERE id = $1 FOR UPDATE`, id); err != nil {
		return 0, err
	}
	o, err := one(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if o == nil {
		return 0, record.NotFound
	}
	if !o.In.Active {
		return 0, errClosed
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, o.In.Version, nil, func() (*offer, error) { return one(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `UPDATE phoneloans.offer SET active = false, stopped_why = $2, change_id = $3, version = version + 1 WHERE id = $1`, id, reason, c.ID)
		return err
	})
}

// can is what an offer means for one client today.
type can struct {
	offer
	policy products.LoanPolicy
	places int32
	most   decimal.Decimal
	income decimal.Decimal // in a month
	no     *clientapi.PhoneLoanWhyNot
}

var hundred = decimal.NewFromInt(100)

// weigh says how much a client can have of an offer. The first loan is small;
// each one that was paid back in time makes the next one larger, until the
// most. And never more than a part of what comes in each month.
func weigh(ctx context.Context, q database.Querier, client uuid.UUID, today day.Date, o offer, newPhone bool) (x can, err error) {
	x.offer = o
	if x.policy, err = products.PolicyOf(ctx, q, o.In.ProductId, today); err != nil {
		return x, err
	}
	currency, err := organisation.Currency(ctx, q, x.policy.Currency)
	if err != nil {
		return x, err
	}
	x.places = int32(currency.Decimals())
	no := func(why clientapi.PhoneLoanWhyNot) (can, error) { x.no = &why; return x, nil }
	who, err := clients.Holders(ctx, q, []uuid.UUID{client})
	if err != nil {
		return x, err
	}
	since, err := clients.Since(ctx, q, client)
	if err != nil {
		return x, err
	}
	late, err := loans.LateOf(ctx, q, client)
	if err != nil {
		return x, err
	}
	mine, err := loansOf(ctx, q, `client_id = $1 AND offer_id = $2`, client, o.ID)
	if err != nil {
		return x, err
	}
	good, running := 0, decimal.Zero
	for _, l := range mine {
		if l.WellPaid {
			good++
		}
		running = running.Add(l.Owed)
	}
	most, top := number(o.In.First), number(o.In.Most)
	grows := hundred.Add(decimal.NewFromInt(int64(o.In.Step)))
	for range good {
		if most = most.Mul(grows).DivRound(hundred, x.places); !most.LessThan(top) {
			break
		}
	}
	x.most = decimal.Min(most, top)
	came, err := accounts.CameIn(ctx, q, client, x.policy.Currency, today.AddMonths(-o.In.Months), today, o.In.Kind != coreapi.PhoneLoanAdvance)
	if err != nil {
		return x, err
	}
	x.income = came.DivRound(decimal.NewFromInt(int64(o.In.Months)), x.places)
	x.most = decimal.Min(x.most, x.income.Mul(decimal.NewFromInt(int64(o.In.IncomePercent))).DivRound(hundred, 0))
	if o.In.Kind == coreapi.PhoneLoanLater { // several things can be paid later at the same time
		x.most = x.most.Sub(running)
	}
	nth, err := loans.NumberOf(ctx, q, client)
	if err != nil {
		return x, err
	}
	if limit := x.policy.Cycle(nth); limit != nil && limit.AmountMost != nil {
		x.most = decimal.Min(x.most, *limit.AmountMost)
	}
	switch {
	case who[client].Level < o.In.LevelLeast:
		return no(clientapi.NoLevel)
	case since == nil || since.DaysTo(today) < o.In.DaysLeast:
		return no(clientapi.NoNewClient)
	case newPhone: // whoever steals an account would take a loan first
		return no(clientapi.NoNewPhone)
	case late:
		return no(clientapi.NoLate)
	case running.IsPositive() && (o.In.Kind != coreapi.PhoneLoanLater || x.most.LessThan(number(o.In.Least))):
		return no(clientapi.NoRunning)
	case x.most.LessThan(number(o.In.Least)):
		return no(clientapi.NoIncome)
	}
	return x, nil
}

func (x can) shown(language, main string) clientapi.PhoneLoan {
	words := func(t coreapi.MenuTexts) string {
		if t[language] != "" {
			return t[language]
		}
		return t[main]
	}
	out := clientapi.PhoneLoan{Id: x.ID, Kind: clientapi.PhoneLoanKind(x.In.Kind), Name: words(x.In.Names), Currency: x.policy.Currency, Least: x.In.Least, Most: decimal.Max(x.most, decimal.Zero).StringFixed(x.places),
		Counts: append([]int{}, x.In.Counts...), Count: x.policy.CountUsual, Share: x.In.Share, WhyNot: x.no}
	if len(out.Counts) > 0 && !slices.Contains(out.Counts, out.Count) {
		out.Count = out.Counts[0]
	}
	if text := words(x.In.Texts); text != "" {
		out.Text = &text
	}
	return out
}

// Shown gives a client the offers in its language, also those that it cannot
// have yet, with the reason.
func Shown(ctx context.Context, q database.Querier, client uuid.UUID, language string, newPhone bool) (out clientapi.PhoneLoans, err error) {
	out.Items = []clientapi.PhoneLoan{}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := read(ctx, q, `WHERE active`)
	if err != nil {
		return out, err
	}
	for _, o := range list {
		x, err := weigh(ctx, q, client, today, o, newPhone)
		var gone httpapi.Problem
		if errors.As(err, &gone) { // such as a product that is closed
			continue
		}
		if err != nil {
			return out, err
		}
		y := x.shown(language, main)
		if y.Every, y.Unit, err = every(ctx, q, x.In.ProductId); err != nil {
			return out, err
		}
		out.Items = append(out.Items, y)
	}
	return out, nil
}

func every(ctx context.Context, q database.Querier, product uuid.UUID) (*int, *clientapi.PhoneLoanUnit, error) {
	list, err := products.CalculatorProducts(ctx, q)
	for _, p := range list.Items {
		if p.Id == product {
			unit := clientapi.PhoneLoanUnit(p.Unit)
			return &p.Every, &unit, nil
		}
	}
	return nil, nil, err
}

// Ask is what a client wants.
type Ask struct {
	Offer, Loan, Account uuid.UUID
	Amount, Language     string
	Count                *int
	NewPhone             bool
}

// wish looks whether a client can have it, and makes the loan of it.
func wish(ctx context.Context, q database.Querier, client uuid.UUID, today day.Date, a Ask) (x can, w loans.Wish, err error) {
	o, err := one(ctx, q, a.Offer)
	if err != nil {
		return x, w, err
	}
	if o == nil || !o.In.Active {
		return x, w, errClosed
	}
	if x, err = weigh(ctx, q, client, today, *o, a.NewPhone); err != nil {
		return x, w, err
	}
	if x.no != nil {
		return x, w, problem("phone_loan_no_"+string(*x.no), "this client cannot have this loan now: "+string(*x.no))
	}
	sum, err := money.ParseDecimal(a.Amount)
	switch {
	case err != nil:
		return x, w, httpapi.Wrong("amount", "field_wrong", "this is no amount")
	case sum.LessThan(number(o.In.Least)):
		return x, w, httpapi.Wrong("amount", "phone_loan_little", "at least "+o.In.Least)
	case sum.GreaterThan(x.most):
		return x, w, httpapi.Wrong("amount", "phone_loan_much", "at most "+x.most.StringFixed(x.places))
	case a.Count != nil && *a.Count != x.policy.CountUsual && !slices.Contains(o.In.Counts, *a.Count):
		return x, w, httpapi.Wrong("count", "field_wrong", "choose one of the numbers of payments")
	}
	own, err := accounts.Alone(ctx, q, client)
	if err != nil {
		return x, w, err
	}
	if !slices.ContainsFunc(own, func(b accounts.Brief) bool {
		return b.ID == a.Account && b.Currency == x.policy.Currency && !b.ForLoans
	}) {
		return x, w, httpapi.Wrong("account_id", "account_not_usable", "choose one of your own accounts in "+x.policy.Currency)
	}
	return x, loans.Wish{Loan: a.Loan, Client: client, Product: o.In.ProductId, Officer: o.In.OfficerId, Account: a.Account, Amount: a.Amount, Language: a.Language, Count: a.Count, Income: x.income, Note: "Taken on the phone"}, nil
}

// Facts says what a loan costs before the client takes it.
func Facts(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, a Ask) (out coreapi.LoanFacts, terms string, share *int, err error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, "", nil, err
	}
	x, w, err := wish(ctx, q, client, today, a)
	if err != nil {
		return out, "", nil, err
	}
	out, terms, err = loans.PhoneFacts(ctx, q, k, today, w)
	return out, terms, x.In.Share, err
}

// Yes is what the client signed with the phone.
type Yes struct {
	Terms, Phone, Nonce string
	Signature           []byte
	Payment             *uuid.UUID // that this loan pays
}

// Take gives the loan at once.
func (m *Module) Take(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, a Ask, yes Yes) (sum decimal.Decimal, currency string, err error) {
	client := c.Actor.ID
	// Two yeses come one after the other, and the second one counts the first.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310122, hashtext($1::text))`, client.String()); err != nil {
		return sum, "", err
	}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM phoneloans.taken WHERE loan_id = $1 AND client_id = $2)`, a.Loan, client).Scan(&there); err != nil {
		return sum, "", err
	}
	if there {
		return sum, "", record.Same
	}
	if err := record.NewID(a.Loan, 0); err != nil {
		return sum, "", err
	}
	x, w, err := wish(ctx, tx, client, c.BusinessDate, a)
	if err != nil {
		return sum, "", err
	}
	if yes.Payment != nil && x.In.Kind != coreapi.PhoneLoanLater || yes.Payment == nil && x.In.Kind == coreapi.PhoneLoanLater {
		return sum, "", errClosed
	}
	if err := m.Loans.PayOutPhone(ctx, tx, k, c, w, yes.Terms); err != nil {
		return sum, "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO phoneloans.taken (loan_id, offer_id, offer_version, client_id, account_id, terms, share, payment_id, phone, nonce, signature, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		a.Loan, x.ID, x.In.Version, client, a.Account, yes.Terms, x.In.Share, yes.Payment, yes.Phone, yes.Nonce, yes.Signature, c.ID)
	return number(a.Amount), x.policy.Currency, err
}

// GiveBack ends a new loan as its client asks.
func (m *Module) GiveBack(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM phoneloans.taken WHERE loan_id = $1 AND client_id = $2)`, id, c.Actor.ID).Scan(&there); err != nil {
		return err
	}
	if !there {
		return record.NotFound
	}
	return m.Loans.GiveBack(ctx, tx, c, c.Actor.ID, id, "The client gave it back on the phone")
}

// CameBack ends the loan of a payment that came back whole. When that cannot
// be done any more the client keeps the money and pays the loan as agreed.
func (m *Module) CameBack(ctx context.Context, tx pgx.Tx, c change.Record, payment uuid.UUID) error {
	var id, client uuid.UUID
	err := tx.QueryRow(ctx, `SELECT loan_id, client_id FROM phoneloans.taken WHERE payment_id = $1`, payment).Scan(&id, &client)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		return m.Loans.GiveBack(ctx, tx, c, client, id, "What it paid came back")
	})
	var no httpapi.Problem
	if errors.As(err, &no) {
		return nil
	}
	return err
}

// Of says what is special about a loan: the share of an advance, and until
// when the client can give it back.
func Of(ctx context.Context, q database.Querier, id uuid.UUID) (share *int, until *day.Date, err error) {
	err = q.QueryRow(ctx, `SELECT share FROM phoneloans.taken WHERE loan_id = $1`, id).Scan(&share)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	until, err = loans.GiveBackUntil(ctx, q, id)
	return share, until, err
}

// Sharing gives the advances of an office whose share of the day is not taken.
func Sharing(ctx context.Context, tx pgx.Tx, date day.Date, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT loan_id FROM phoneloans.taken WHERE share IS NOT NULL AND loan_id > $1 AND (shared_on IS NULL OR shared_on < $2)`, after, date)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	return loans.RunningOf(ctx, tx, office, ids, limit)
}

// TakeShares pays the advances with their share of what came in on this day.
func (m *Module) TakeShares(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	for _, id := range ids {
		var account uuid.UUID
		var share int
		if err := tx.QueryRow(ctx, `UPDATE phoneloans.taken SET shared_on = $2 WHERE loan_id = $1 RETURNING account_id, share`, id, c.BusinessDate).Scan(&account, &share); err != nil {
			return err
		}
		b, err := accounts.Briefs(ctx, tx, []uuid.UUID{account})
		if err != nil {
			return err
		}
		came, err := accounts.CameInto(ctx, tx, account, b[account].Currency, c.BusinessDate, c.BusinessDate)
		if err != nil {
			return err
		}
		if err := m.Loans.Shares(ctx, tx, c, id, account, came.Mul(decimal.NewFromInt(int64(share))).Div(hundred)); err != nil {
			return err
		}
	}
	return nil
}

// Join takes the loans along of clients who are joined.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE phoneloans.taken SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}
