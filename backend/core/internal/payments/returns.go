package payments

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// tooMuch: a return never pays back more than the first payment.
func tooMuch(left string) error {
	return httpapi.Wrong("amount", "return_too_much", "only "+left+" of this payment is left to give back")
}

// referenceOf is how the partner calls money that it brought.
func referenceOf(ctx context.Context, q database.Querier, arrival uuid.UUID) (reference string, err error) {
	return reference, q.QueryRow(ctx, `SELECT partner_reference FROM payments.arrival WHERE id = $1`, arrival).Scan(&reference)
}

func givenBack(ctx context.Context, q database.Querier, payment uuid.UUID, code string) ([]coreapi.PartnerGivenBack, error) {
	currency, err := organisation.Currency(ctx, q, code)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT id, business_date, reference, amount::numeric, reason, user_id, settled FROM payments.given_back WHERE payment_id = $1 ORDER BY id`, payment)
	if err != nil {
		return nil, err
	}
	var users []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.PartnerGivenBack, err error) {
		var amount decimal.Decimal
		var user *uuid.UUID
		err = r.Scan(&x.Id, &x.Day, &x.Reference, &amount, &x.Reason, &user, &x.Settled)
		x.At, x.Amount = made(x.Id), amount.StringFixed(int32(currency.Decimals()))
		users = append(users, value(user))
		return x, err
	})
	if err != nil || len(list) == 0 {
		return []coreapi.PartnerGivenBack{}, err
	}
	names, err := access.Names(ctx, q, users)
	for n, user := range users {
		list[n].By = orNone(names[user])
	}
	return list, err
}

// back is money that a partner gives back.
type back struct {
	amount            decimal.Decimal
	reference, reason string
	user              *uuid.UUID // who wrote it down
}

// takeBack puts it into the account from which the payment went. The fee was
// for the work and stays.
func (m *Module) takeBack(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, p row, b back) (id uuid.UUID, err error) {
	w, err := partners.Of(ctx, tx, p.Partner, p.Settings)
	if err != nil {
		return id, err
	}
	x, err := p.cost(ctx, tx)
	if err != nil {
		return id, err
	}
	if p.State != coreapi.PayPaid || p.Arrival != nil {
		return id, problem("payment_not_paid", "only a payment that was paid can come back")
	}
	if left := p.Arrives.Sub(p.Returned); b.amount.GreaterThan(left) {
		return id, tooMuch(p.Currency + " " + x.text(left))
	}
	if id, err = uuid.NewV7(); err != nil {
		return id, err
	}
	pot := p.pot(w)
	use := map[coreapi.PartnerPotKind]coreapi.PartnerAccountName{coreapi.PotWithPartner: coreapi.AccountWithPartner, coreapi.PotWithUs: coreapi.AccountPartnerDeposit, coreapi.PotOpen: coreapi.AccountClearingOut}[pot.kind]
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return id, err
	}
	side, err := line(top, w.Account(use), x.currency, b.amount.Neg())
	if err != nil {
		return id, err
	}
	var booked ledger.Booked
	if p.Visitor != nil {
		booked, err = p.keeps(ctx, tx, c, "payments.given_back", id, side, x.currency, b.amount)
	} else {
		booked, err = m.Accounts.Book(reach.Without(ctx), tx, c, accounts.Other{Account: p.Account, Kind: coreapi.MoveTransfer, Amount: b.amount, Source: "payments.given_back", SourceID: id, Lines: side, Owed: true,
			What: "a payment to " + p.to() + " was given back", Note: b.reason, Reference: p.Reference, Channel: coreapi.ChannelPartner, Office: p.Home})
	}
	if err != nil {
		return id, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO payments.given_back (id, payment_id, partner_id, reference, amount, reason, entry_id, user_id, settled, business_date, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		id, p.ID, p.Partner, b.reference, b.amount, b.reason, booked.ID, b.user, pot.kind != coreapi.PotOpen, c.BusinessDate, c.ID)
	if database.Constraint(err) == "given_back_once" {
		return id, httpapi.Problem{Status: http.StatusConflict, Code: "return_twice", Message: "this return was written down already"}
	}
	if err != nil {
		return id, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.payment SET returned = returned + $2, version = version + 1 WHERE id = $1`, p.ID, b.amount); err != nil {
		return id, err
	}
	moves := b.amount.Neg()
	if pot.kind == coreapi.PotWithPartner {
		moves = b.amount
	}
	if err := m.changePot(ctx, tx, keys, w, pot, moves, decimal.Zero); err != nil {
		return id, err
	}
	if p.Visitor == nil && p.Returned.Add(b.amount).Equal(p.Arrives) {
		if err := m.CameBack(ctx, tx, c, p.ID); err != nil {
			return id, err
		}
	}
	// An order that came back is over; the company sends another one.
	if !strings.HasPrefix(value(p.BillKey), orderKey) {
		if err := billBack(ctx, tx, p, b.amount); err != nil {
			return id, err
		}
	}
	if err := note(ctx, tx, p.ID, p.Partner, coreapi.StepReturned, b.reason); err != nil {
		return id, err
	}
	bank, err := p.bank(ctx, tx)
	if err != nil {
		return id, err
	}
	text := p.Currency + " " + x.text(b.amount)
	kind := tellReturned
	if p.Visitor != nil {
		kind = tellFetch
	}
	if err := m.tells(ctx, tx, keys, p, kind, func(string) map[string]string {
		return map[string]string{"amount": text, "bank": bank.Name, "reference": p.Reference}
	}); err != nil {
		return id, err
	}
	return id, tell(ctx, tx, c, audit.Line{Record: Record, ID: p.ID, Office: p.Office, New: map[string]any{"name": p.Reference, "given back": text, "reference of the partner": b.reference, "reason": b.reason}}, p.Version+1)
}

// GiveBack writes down by hand that a partner gave money back.
func (m *Module) GiveBack(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PartnerGivenBackInput) (int, error) {
	if err := record.Texts(map[string]*string{"reference": &in.Reference, "reason": &in.Reason}); err != nil {
		return 0, err
	}
	p, err := held(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if err := p.near(ctx); err != nil {
		return 0, err
	}
	_, amount, err := currencyOf(ctx, tx, p.Currency, in.Amount)
	if err != nil {
		return 0, err
	}
	c.AskedOf(p.Office)
	c.Moves(amount)
	_, err = m.takeBack(ctx, tx, keys, c, p, back{amount: amount, reference: in.Reference, reason: in.Reason, user: &c.Actor.ID})
	return p.Version + 1, err
}

// Returned is the same when the partner itself says so.
func (m *Module) Returned(ctx context.Context, i *program.Institution, keys *personal.Keys, code string, in inside.PartnerReturn) (out inside.PartnerArrived, err error) {
	if err := record.Texts(map[string]*string{"reference": &in.Reference, "first_reference": &in.FirstReference, "reason": &in.Reason}); err != nil || len([]rune(in.Reference)) > 60 || len([]rune(in.Reason)) > 300 {
		return out, no(http.StatusUnprocessableEntity, "not_complete", "the reference, the first reference or the reason is missing or too long")
	}
	w, err := partners.Coded(ctx, i.Pool, code)
	if err != nil {
		return out, unknownPartner(err)
	}
	if out.Status = "paid"; in.Test {
		out.Reference = "000000000000"
		return out, nil
	}
	// A return also works when the partner may not bring money, and after the
	// contract ended. Only a partner that was stopped does nothing at all.
	if w.Partner.State != coreapi.PartnerOn {
		return out, noService
	}
	if err := i.Vault.MoneyAllowed(); err != nil {
		return out, no(http.StatusServiceUnavailable, "later", "send it again in a few minutes")
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		date, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		list, err := rows(ctx, tx, `WHERE p.partner_id = $1 AND p.reference = $2 FOR UPDATE OF p`, w.Partner.Id, in.FirstReference)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return no(http.StatusNotFound, "payment_unknown", "no payment of ours has this reference")
		}
		p := list[0]
		out.Reference = p.Reference
		_, amount, err := currencyOf(ctx, tx, p.Currency, in.Amount)
		if err != nil {
			if isProblem(err) {
				return no(http.StatusUnprocessableEntity, "amount_wrong", "this is no amount in the currency of the payment")
			}
			return err
		}
		var of uuid.UUID
		var was decimal.Decimal
		err = tx.QueryRow(ctx, `SELECT payment_id, amount::numeric FROM payments.given_back WHERE partner_id = $1 AND reference = $2`, w.Partner.Id, in.Reference).Scan(&of, &was)
		if err == nil {
			if of != p.ID || !was.Equal(amount) {
				return no(http.StatusConflict, "reference_used", "another return had this reference")
			}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		c, err := change.OnServer(ctx, tx, "payments.return.take", date, change.ServerWork)
		if err != nil {
			return err
		}
		_, err = m.takeBack(ctx, tx, keys, c, p, back{amount: amount, reference: in.Reference, reason: in.Reason})
		var said httpapi.Problem
		if errors.As(err, &said) {
			switch said.Code {
			case "return_too_much", "payment_not_paid":
				return no(http.StatusUnprocessableEntity, said.Code, said.Message)
			case "return_twice": // the same one for another payment, at the same moment
				return no(http.StatusConflict, "reference_used", "another return had this reference")
			}
			return no(http.StatusUnprocessableEntity, "account_refused", "this account cannot take the payment")
		}
		return err
	})
	return out, err
}

// SendBack sends money that came in back to where it came from. It is a payment
// like the others: the partner answers, and without an answer it waits.
func (m *Module) SendBack(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PartnerSendBackInput) (out coreapi.PartnerPaymentMade, err error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return out, err
	}
	var partner, home, account, client uuid.UUID
	var code, name string
	var came, returned decimal.Decimal
	var bank, end *string
	var sealed []byte
	err = tx.QueryRow(ctx, `SELECT partner_id, home_id, account_id, client_id, currency, amount::numeric, returned::numeric, from_name, from_bank, from_number, from_end FROM payments.arrival WHERE id = $1 FOR UPDATE`, id).
		Scan(&partner, &home, &account, &client, &code, &came, &returned, &name, &bank, &sealed, &end)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, record.NotFound
	}
	if err != nil {
		return out, err
	}
	if err := reach.Check(ctx, home); err != nil {
		return out, err
	}
	currency, amount, err := currencyOf(ctx, tx, code, in.Amount)
	if err != nil {
		return out, err
	}
	x := cost{currency: currency, amount: amount, arrives: amount}
	if left := came.Sub(returned); amount.GreaterThan(left) {
		return out, tooMuch(code + " " + x.text(left))
	}
	w, err := partners.Of(ctx, tx, partner, 0)
	if err != nil {
		return out, err
	}
	if w.Partner.State != coreapi.PartnerOn {
		return out, problem("partner_off", w.Partner.Name+" takes no payments at the moment")
	}
	if partners.Service(w.Settings, coreapi.ServiceReverse) == nil {
		return out, problem("partner_no_return", w.Partner.Name+" has no service with which money goes back")
	}
	clearing := w.Account(coreapi.AccountClearingIn)
	if clearing == uuid.Nil {
		return out, problem("partner_not_ready", "an account is missing in the settings of "+w.Partner.Name)
	}
	p := potFor(w, w.Settings.Money.In)
	if err := p.hold(ctx, tx); err != nil {
		return out, err
	}
	if p.kind == coreapi.PotWithPartner && p.free().LessThan(amount) {
		return out, problem("partner_money_low", "not enough money lies with "+w.Partner.Name+" for this payment")
	}
	if out.Id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	if out.Reference, err = newReference(ctx, tx, c.BusinessDate); err != nil {
		return out, err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return out, err
	}
	side, err := line(top, clearing, currency, amount)
	if err != nil {
		return out, err
	}
	c.AskedOf(home)
	c.Moves(amount)
	b, err := m.Accounts.Book(reach.Without(ctx), tx, c, accounts.Other{Account: account, Kind: coreapi.MoveTransfer, Amount: amount.Neg(), Source: accounts.OutsidePayment, SourceID: out.Id, Lines: side, Signed: in.SignedBy,
		What: "money from another bank goes back", Note: in.Reason, OwnFee: true, Reference: out.Reference, Channel: coreapi.ChannelPartner, Office: home})
	if err != nil {
		return out, err
	}
	number := []byte{}
	if sealed != nil {
		open, err := keys.Open(ctx, fromPlace, id.String(), sealed)
		if err != nil {
			return out, err
		}
		if number, err = keys.Seal(numberPlace, out.Id.String(), open); err != nil {
			return out, err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO payments.payment (id, reference, state, partner_id, settings_number, service, channel, office_id, home_id, user_id, account_id, client_id, currency, amount, arrives, fee, tax, partner_fee, number, number_end, name, note, next_at, entry_id, business_date, change_id, request_id, arrival_id, other_bank)
		VALUES ($1, $2, 'approved', $3, $4, 'reverse', $5, $6, $6, $7, $8, $9, $10, $11, $11, 0, 0, 0, $12, $13, $14, $15, now(), $16, $17, $18, (SELECT approval_id FROM platform.change WHERE id = $18), $19, $20)`,
		out.Id, out.Reference, partner, w.Number, coreapi.ChannelPartner, home, c.Actor.ID, account, client, code, amount, number, value(end), name, in.Reason, b.ID, c.BusinessDate, c.ID, id, bank); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.arrival SET returned = returned + $2 WHERE id = $1`, id, amount); err != nil {
		return out, err
	}
	if err := note(ctx, tx, out.Id, partner, coreapi.StepBooked, ""); err != nil {
		return out, err
	}
	if err := m.reserve(ctx, tx, keys, option{way: w, cost: x, back: true}, amount, c.BusinessDate); err != nil {
		return out, err
	}
	return out, tell(ctx, tx, c, audit.Line{Record: Record, ID: out.Id, Office: home, New: map[string]any{"name": out.Reference, "amount": code + " " + x.text(amount), "goes back to": name, "partner": w.Partner.Name, "reason": in.Reason}}, 1)
}
