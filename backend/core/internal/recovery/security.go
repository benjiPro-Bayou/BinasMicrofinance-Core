package recovery

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/collateral"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

var (
	errNotDecided = problem("security_not_decided", "decide first to take the security or to go to court")
	errElsewhere  = problem("security_elsewhere", "this security was taken for another loan")
	errState      = problem("security_state", "this security is in another state now; read the page again")
)

func court(ctx context.Context, q database.Querier, loan uuid.UUID) (*coreapi.CourtCase, error) {
	x := coreapi.CourtCase{}
	var costs decimal.Decimal
	err := q.QueryRow(ctx, `SELECT court, number, state, next_on, costs, version FROM recovery.court WHERE loan_id = $1`, loan).Scan(&x.Court, &x.Number, &x.State, &x.NextOn, &costs, &x.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	x.Costs = costs.String()
	return &x, err
}

// about reads a loan that is late, or was, and that somebody works on.
func about(ctx context.Context, tx pgx.Tx, loan uuid.UUID) (*late, loans.Owing, error) {
	list, err := read(ctx, tx, `WHERE loan_id = $1 ORDER BY id DESC LIMIT 1 FOR UPDATE`, loan)
	if err != nil {
		return nil, loans.Owing{}, err
	}
	if len(list) == 0 {
		return nil, loans.Owing{}, errNotLate
	}
	if err := reach.Check(ctx, list[0].office); err != nil {
		return nil, loans.Owing{}, err
	}
	all, err := loans.Owed(ctx, tx, []uuid.UUID{loan})
	if err != nil {
		return nil, loans.Owing{}, err
	}
	o, still := all[loan]
	if !still { // it was paid meanwhile
		numbers, err := loans.Numbers(ctx, tx, []uuid.UUID{loan})
		if err != nil {
			return nil, o, err
		}
		if o.Currency, err = organisation.Currency(ctx, tx, list[0].currency); err != nil {
			return nil, o, err
		}
		o.ID, o.Client, o.Number = loan, list[0].client, numbers[loan]
	}
	return list[0], o, nil
}

// SaveCourt writes down a case in court, or what happened in it.
func SaveCourt(ctx context.Context, tx pgx.Tx, c change.Record, loan uuid.UUID, in coreapi.CourtCaseInput) (int, error) {
	if !in.State.Valid() {
		return 0, httpapi.Wrong("state", "not_in_list", "this is not one of the choices")
	}
	in.Note = filled(in.Note)
	if err := record.Texts(map[string]*string{"court": &in.Court, "number": &in.Number, "note": in.Note}); err != nil {
		return 0, err
	}
	l, o, err := about(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	switch {
	case in.State != coreapi.CourtOpen:
		in.NextOn = nil
	case in.NextOn != nil && in.NextOn.Before(c.BusinessDate):
		return 0, httpapi.Wrong("next_on", "date_wrong", "this day is over")
	}
	costs, err := money.Parse(in.Costs, o.Currency)
	if err != nil || costs.IsNegative() {
		return 0, httpapi.Wrong("costs", "amount_wrong", "write an amount with the decimals of the currency")
	}
	if err := files.Attach(ctx, tx, c, "files", Record, loan, in.Files); err != nil {
		return 0, err
	}
	err = record.Write(ctx, tx, in.Version, `
		INSERT INTO recovery.court (loan_id, office_id, court, number, state, next_on, costs, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9 + 1) ON CONFLICT DO NOTHING`, `
		UPDATE recovery.court SET office_id = $2, court = $3, number = $4, state = $5, next_on = $6, costs = $7, change_id = $8, version = version + 1 WHERE loan_id = $1 AND version = $9`,
		loan, l.office, in.Court, in.Number, in.State, in.NextOn, costs.Decimal(), c.ID)
	if errors.Is(err, record.ErrVersion) {
		return 0, record.Changed
	}
	if err != nil {
		return 0, err
	}
	states := map[coreapi.CourtState]string{coreapi.CourtOpen: "open", coreapi.CourtWon: "won", coreapi.CourtLost: "lost", coreapi.CourtSettled: "settled"}
	words := in.Court + ", " + in.Number + ", " + states[in.State]
	line := map[string]any{"court": in.Court, "number": in.Number, "state": in.State, "costs": o.Words(costs.Decimal()), "files": in.Files}
	if in.NextOn != nil {
		line["next day in court"] = in.NextOn.String()
		words += ", next day " + in.NextOn.Words()
	}
	if in.Note != nil {
		line["note"] = *in.Note
		words += ". " + *in.Note
	}
	if _, err := l.notes(ctx, tx, c, event{what: coreapi.LateCourt, user: &c.Actor.ID, words: &words, files: in.Files}); err != nil {
		return 0, err
	}
	return in.Version + 1, l.told(ctx, tx, c, o, "Court case", line)
}

// thing is a security of a loan with what became of it.
type thing struct {
	loans.Pledged
	coreapi.LateSecurity
	price, costs, toLoan, back *decimal.Decimal
}

func things(ctx context.Context, q database.Querier, loan uuid.UUID, lock string) ([]thing, error) {
	pledged, err := loans.Securities(ctx, q, loan)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT item_id, client_id, name, state, taken_on, ended_on, buyer, price, costs, to_loan, back, version FROM recovery.security WHERE loan_id = $1 ORDER BY item_id `+lock, loan)
	if err != nil {
		return nil, err
	}
	kept, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x thing, err error) {
		return x, r.Scan(&x.Pledged.Item, &x.Pledged.Owner, &x.Pledged.Name, &x.State, &x.TakenOn, &x.EndedOn, &x.Buyer, &x.price, &x.costs, &x.toLoan, &x.back, &x.Version)
	})
	if err != nil {
		return nil, err
	}
	out := []thing{}
	for _, p := range pledged {
		x := thing{Pledged: p}
		x.State = coreapi.SecurityHere
		if at := slices.IndexFunc(kept, func(k thing) bool { return k.Pledged.Item == p.Item }); at >= 0 {
			x = kept[at]
			x.Pledged.Amount = p.Amount
		}
		out = append(out, x)
	}
	return out, nil
}

func securities(ctx context.Context, q database.Querier, loan uuid.UUID, code string) ([]coreapi.LateSecurity, error) {
	list, err := things(ctx, q, loan, "")
	if err != nil {
		return nil, err
	}
	currency, err := organisation.Currency(ctx, q, code)
	if err != nil {
		return nil, err
	}
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	var who []uuid.UUID
	for _, x := range list {
		who = append(who, x.Pledged.Owner)
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	out := []coreapi.LateSecurity{}
	for _, x := range list {
		y := x.LateSecurity
		amount := text(x.Pledged.Amount)
		y.Item, y.Name, y.Owner, y.Amount, y.Accounts = x.Pledged.Item, x.Pledged.Name, coreapi.Named{Id: x.Pledged.Owner, Name: names[x.Pledged.Owner]}, &amount, []coreapi.LoanMoneyAccount{}
		if x.price != nil {
			y.Sale = &coreapi.SecuritySale{Price: text(*x.price), Costs: text(*x.costs), ToLoan: text(*x.toLoan), Back: text(*x.back)}
		}
		if y.State == coreapi.SecurityTaken {
			found, err := loans.PayAccounts(ctx, q, code, x.Pledged.Owner)
			if err != nil {
				return nil, err
			}
			for _, b := range found {
				y.Accounts = append(y.Accounts, coreapi.LoanMoneyAccount{Id: b.ID, Number: b.Number, Product: b.Product, Owner: y.Owner.Name})
			}
		}
		out = append(out, y)
	}
	return out, nil
}

// mayTake says whether somebody decided to take the security since the loan
// is late.
func (l *late) mayTake(ctx context.Context, q database.Querier) (may bool, err error) {
	return may, q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM recovery.event WHERE late_id = $1 AND decision IN ('security', 'court'))`, l.id).Scan(&may)
}

func one(ctx context.Context, tx pgx.Tx, loan, item uuid.UUID, version int, states ...coreapi.LateSecurityState) (thing, error) {
	list, err := things(ctx, tx, loan, "FOR UPDATE")
	if err != nil {
		return thing{}, err
	}
	at := slices.IndexFunc(list, func(x thing) bool { return x.Pledged.Item == item })
	switch {
	case at < 0:
		return thing{}, record.NotFound
	case list[at].Version != version:
		return thing{}, record.Changed
	case !slices.Contains(states, list[at].State):
		return thing{}, errState
	}
	return list[at], nil
}

// Take writes down that a security was taken.
func Take(ctx context.Context, tx pgx.Tx, c change.Record, loan, item uuid.UUID, in coreapi.TakeSecurityInput) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	l, o, err := about(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	if o.Due.IsZero() {
		return 0, errNotLate
	}
	if may, err := l.mayTake(ctx, tx); err != nil {
		return 0, err
	} else if !may {
		return 0, errNotDecided
	}
	x, err := one(ctx, tx, loan, item, in.Version, coreapi.SecurityHere, coreapi.SecurityReturned)
	if err != nil {
		return 0, err
	}
	if err := files.Attach(ctx, tx, c, "files", Record, loan, in.Files); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO recovery.security (loan_id, item_id, client_id, office_id, name, currency, state, taken_on, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, 'taken', $7, $8, 1)
		ON CONFLICT (loan_id, item_id) DO UPDATE SET state = 'taken', taken_on = $7, ended_on = NULL, change_id = $8, version = recovery.security.version + 1`,
		loan, item, x.Pledged.Owner, l.office, x.Pledged.Name, l.currency, c.BusinessDate, c.ID); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "security_item" {
			return 0, errElsewhere
		}
		return 0, err
	}
	words := x.Pledged.Name + ". " + in.Note
	if _, err := l.notes(ctx, tx, c, event{what: coreapi.LateTaken, user: &c.Actor.ID, words: &words, files: in.Files}); err != nil {
		return 0, err
	}
	return in.Version + 1, l.told(ctx, tx, c, o, "Security taken", map[string]any{"security": x.Pledged.Name, "note": in.Note, "files": in.Files})
}

// Return gives a security back.
func Return(ctx context.Context, tx pgx.Tx, c change.Record, loan, item uuid.UUID, in coreapi.ReturnSecurityInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, o, err := about(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	x, err := one(ctx, tx, loan, item, in.Version, coreapi.SecurityTaken)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE recovery.security SET state = 'returned', ended_on = $3, change_id = $4, version = version + 1 WHERE loan_id = $1 AND item_id = $2`, loan, item, c.BusinessDate, c.ID); err != nil {
		return 0, err
	}
	words := x.Pledged.Name + ". " + in.Reason
	if _, err := l.notes(ctx, tx, c, event{what: coreapi.LateReturned, user: &c.Actor.ID, words: &words}); err != nil {
		return 0, err
	}
	return in.Version + 1, l.told(ctx, tx, c, o, "Security given back", map[string]any{"security": x.Pledged.Name, "reason": in.Reason})
}

// split divides the price: first the costs, then the loan, and what is left
// goes back to the owner.
type split struct{ price, costs, loan, back decimal.Decimal }

func splits(ctx context.Context, q database.Querier, today day.Date, o loans.Owing, price, costs string) (s split, err error) {
	p, err := money.Parse(price, o.Currency)
	if err != nil || !p.IsPositive() {
		return s, httpapi.Wrong("price", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	k, err := money.Parse(costs, o.Currency)
	if err != nil || k.IsNegative() {
		return s, httpapi.Wrong("costs", "amount_wrong", "write an amount with the decimals of the currency")
	}
	s.price, s.costs = p.Decimal(), k.Decimal()
	rest := s.price.Sub(s.costs)
	if !rest.IsPositive() {
		return s, httpapi.Wrong("costs", "costs_too_high", "the costs must be less than the price")
	}
	if s.loan, err = loans.Takes(ctx, q, o.ID, rest, today); err != nil {
		return s, err
	}
	s.back = rest.Sub(s.loan)
	return s, nil
}

// PreviewSale says what the money would pay.
func PreviewSale(ctx context.Context, q database.Querier, loan uuid.UUID, p coreapi.PreviewSecuritySaleParams) (out coreapi.SecuritySale, err error) {
	all, err := loans.Owed(ctx, q, []uuid.UUID{loan})
	if err != nil {
		return out, err
	}
	o, still := all[loan]
	if !still {
		return out, errNotLate
	}
	if reach.Check(ctx, o.Office) != nil {
		return out, record.NotFound
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	s, err := splits(ctx, q, today, o, p.Price, p.Costs)
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(o.Currency.Decimals())) }
	return coreapi.SecuritySale{Price: text(s.price), Costs: text(s.costs), ToLoan: text(s.loan), Back: text(s.back)}, err
}

// Sell writes down the sale of a security and books its money: it comes to an
// account of the owner, the loan is paid from there, and the rest stays.
func (m *Module) Sell(ctx context.Context, tx pgx.Tx, c change.Record, loan, item uuid.UUID, in coreapi.SellSecurityInput) (int, error) {
	if err := record.Texts(map[string]*string{"buyer": &in.Buyer}); err != nil {
		return 0, err
	}
	l, o, err := about(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	if o.Due.IsZero() {
		return 0, errNotLate
	}
	x, err := one(ctx, tx, loan, item, in.Version, coreapi.SecurityTaken)
	if err != nil {
		return 0, err
	}
	found, err := loans.PayAccounts(ctx, tx, l.currency, x.Pledged.Owner)
	if err != nil {
		return 0, err
	}
	number := ""
	for _, b := range found {
		if b.ID == in.AccountId {
			number = b.Number
		}
	}
	if number == "" {
		return 0, httpapi.Wrong("account_id", "account_of_other", "this is no savings account of the owner in the currency of the loan")
	}
	s, err := splits(ctx, tx, c.BusinessDate, o, in.Price, in.Costs)
	if err != nil {
		return 0, err
	}
	if err := files.Attach(ctx, tx, c, "files", Record, loan, in.Files); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE recovery.security SET state = 'sold', ended_on = $3, buyer = $4, price = $5, costs = $6, to_loan = $7, back = $8, account_id = $9, change_id = $10, version = version + 1 WHERE loan_id = $1 AND item_id = $2`,
		loan, item, c.BusinessDate, in.Buyer, s.price, s.costs, s.loan, s.back, in.AccountId, c.ID); err != nil {
		return 0, err
	}
	words := x.Pledged.Name + " to " + in.Buyer + " for " + o.Words(s.price) + ". Costs " + o.Words(s.costs) + ", to the loan " + o.Words(s.loan) + ", back to the owner " + o.Words(s.back)
	if _, err := l.notes(ctx, tx, c, event{what: coreapi.LateSold, user: &c.Actor.ID, words: &words, files: in.Files}); err != nil {
		return 0, err
	}
	if err := l.told(ctx, tx, c, o, "Security sold", map[string]any{"security": x.Pledged.Name, "buyer": in.Buyer, "price": o.Words(s.price), "costs": o.Words(s.costs), "to the loan": o.Words(s.loan), "back to the owner": o.Words(s.back), "account": number, "files": in.Files}); err != nil {
		return 0, err
	}
	if err := collateral.Sold(ctx, tx, c, x.Pledged.Owner, item, "Sold for the loan "+o.Number); err != nil {
		return 0, err
	}
	return in.Version + 1, m.Loans.Sold(ctx, tx, c, loan, in.AccountId, s.price, s.price.Sub(s.costs), x.Pledged.Name)
}
