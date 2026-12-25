// Package remittances sends money by name: a client pays in at one branch, and
// the receiver fetches it at any branch with a reference and an ID paper. The
// receiver needs no account. Partners outside the institution come later and
// bring the same records.
package remittances

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	Record     = "remittances.remittance"
	RuleRecord = "remittances.rule"
)

func Actions() []action.Definition {
	see := []action.Name{"remittances.remittance.view"}
	pays := append(slices.Clone(see), "cash.counter.view")
	return []action.Definition{
		{Name: "remittances.remittance.view", Kind: action.View, Text: "Find money that was sent by name", Needs: []action.Name{"organisation.office.view"}},
		{Name: "remittances.sending.make", Kind: action.Money, Text: "Send money by name for a client", Needs: append(slices.Clone(pays), "counter.payment.view")},
		{Name: "remittances.payout.make", Kind: action.Money, Text: "Pay money that was sent by name", Needs: pays},
		{Name: "remittances.return.make", Kind: action.Money, Text: "Give money that was sent by name back to the sender", Needs: pays},
		{Name: "remittances.receiver.save", Kind: action.Change, Text: "Correct who gets money that was sent by name", Needs: see},
		{Name: "remittances.release.save", Kind: action.Change, Text: "Let money go that was held for a look at the names", Needs: see},
		{Name: "remittances.rule.view", Kind: action.View, Text: "See the amounts, the fee and the days for money sent by name"},
		{Name: "remittances.rule.save", Kind: action.Change, Text: "Change the amounts, the fee and the days for money sent by name", Needs: []action.Name{"remittances.rule.view"}},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errNoRules  = problem("remittances_off", "head office has not set the amounts and the fee yet")
	errMost     = httpapi.Wrong("amount", "remittance_too_much", "this is more than one remittance may have")
	errMostDay  = httpapi.Wrong("amount", "remittance_day_full", "this client cannot send so much in one day")
	errIdentity = httpapi.Wrong("seen", "identity_missing", "compare the ID paper first")
	errEnded    = problem("remittance_ended", "this money was fetched or given back already")
	errHeld     = problem("remittance_held", "head office has to look at this one first")
	errOver     = problem("remittance_over", "the last day has passed; only the sender gets the money")
	errDiffers  = problem("receiver_differs", "the reference or the ID paper does not fit")
	errNotHeld  = problem("remittance_not_held", "nobody has to look at this one")
)

// The places of sealed values.
const (
	referencePlace = "remittances.remittance.reference"
	phonePlace     = "remittances.remittance.phone"
	paperPlace     = "remittances.ending.paper"
)

// clientLock keeps other remittances of a client waiting, so that two at the
// same moment cannot pass the amount of a day.
const clientLock = 7310064

// booked is an entry with its cash.
type booked struct {
	ledger.Booked
	receipt string
	paid    cash.Paid
}

// book moves cash of the drawer. Lines are what stands on the other side.
func book(ctx context.Context, tx pgx.Tx, c change.Record, desk cash.Desk, source string, id uuid.UUID, all money.Amount, in bool, lines ...ledger.Line) (b booked, err error) {
	if b.receipt, err = numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberReceipt, Office: desk.Office}); err != nil {
		return b, err
	}
	if b.paid, err = cash.Pay(ctx, tx, c, cash.Payment{Amount: all, In: in, Source: source, SourceID: id, Reference: b.receipt}); err != nil {
		return b, err
	}
	line := ledger.Line{Office: desk.Office, Account: b.paid.Account}
	if in {
		line.Debit = all
	} else {
		line.Credit = all
	}
	if err := ledger.Moves(ctx, tx, c, all.Currency().Code(), all.Decimal()); err != nil {
		return b, err
	}
	b.Booked, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: id, Office: desk.Office, Reference: b.receipt, Lines: append(lines, line)})
	return b, err
}

func (b booked) done(id uuid.UUID) coreapi.RemittanceDone {
	left := b.paid.Left.String()
	return coreapi.RemittanceDone{Id: id, Receipt: b.receipt, Drawer: &left, DrawerFull: &b.paid.Over}
}

func desk(ctx context.Context, tx pgx.Tx, c change.Record) (cash.Desk, error) {
	d, err := cash.AtDesk(ctx, tx, c)
	if err != nil {
		return d, err
	}
	c.ServedAt(d.Office)
	return d, reach.Check(ctx, d.Office)
}

// Send takes cash from a client and gives the reference for the receiver.
func Send(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, in coreapi.RemittanceSending) (out coreapi.RemittanceDone, err error) {
	d, err := desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if !in.Seen {
		return out, errIdentity
	}
	r, currency, err := rules(ctx, tx)
	if err != nil {
		return out, err
	}
	if r.version == 0 {
		return out, errNoRules
	}
	to, err := readReceiver(ctx, tx, k, in.Receiver)
	if err != nil {
		return out, err
	}
	if in.Note != nil && *in.Note == "" {
		in.Note = nil
	}
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return out, err
	}
	ctx = reach.Without(ctx) // every branch serves every client
	found, err := accounts.Briefs(ctx, tx, []uuid.UUID{in.AccountId})
	if err != nil {
		return out, err
	}
	account, there := found[in.AccountId]
	if !there {
		return out, record.NotFound
	}
	sender, err := clients.Open(ctx, tx, account.Client)
	if err != nil {
		return out, err
	}
	amount, err := money.Parse(in.Amount, currency)
	if err != nil {
		return out, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	if amount.Decimal().GreaterThan(r.most) {
		return out, errMost
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::integer, hashtext($2::text))`, clientLock, account.Client.String()); err != nil {
		return out, err
	}
	var sent decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount), 0)::numeric FROM remittances.remittance WHERE client_id = $1 AND business_date = $2 AND state <> 'returned'`, account.Client, c.BusinessDate).Scan(&sent); err != nil {
		return out, err
	}
	if sent.Add(amount.Decimal()).GreaterThan(r.mostDay) {
		return out, errMostDay
	}
	fee, err := r.feeOf(amount)
	if err != nil {
		return out, err
	}
	held, err := looks(ctx, tx, account.Client, to.name)
	if err != nil {
		return out, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	reference, err := newReference()
	if err != nil {
		return out, err
	}
	owed, err := ledger.AccountFor(ctx, tx, ledger.RemittancesToPay)
	if err != nil {
		return out, err
	}
	lines := []ledger.Line{{Office: d.Office, Account: owed, Credit: amount}}
	all := amount
	if fee.IsPositive() {
		income, err := ledger.AccountFor(ctx, tx, ledger.RemittanceFees)
		if err != nil {
			return out, err
		}
		lines = append(lines, ledger.Line{Office: d.Office, Account: income, Credit: fee})
		if all, err = all.Add(fee); err != nil {
			return out, err
		}
	}
	b, err := book(ctx, tx, c, d, "remittances.sending", id, all, true, lines...)
	if err != nil {
		return out, err
	}
	sealed, err := k.Seal(referencePlace, id.String(), personal.New(reference))
	if err != nil {
		return out, err
	}
	phone, err := to.sealPhone(k, id)
	if err != nil {
		return out, err
	}
	last := c.BusinessDate.Add(r.days)
	if _, err := tx.Exec(ctx, `
		INSERT INTO remittances.remittance (id, office_id, user_id, account_id, client_id, currency, amount, fee, receipt, reference, reference_found, reference_end, receiver, phone, paper_found, note, business_date, last_day, held, change_id, request_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, (SELECT approval_id FROM platform.change WHERE id = $20))`,
		id, d.Office, c.Actor.ID, account.ID, account.Client, currency.Code(), amount.Decimal(), fee.Decimal(), b.receipt, sealed, k.SearchValue(referencePlace, reference), reference[len(reference)-4:],
		to.name, phone, to.paper, in.Note, c.BusinessDate, last, held, c.ID); err != nil {
		return out, err
	}
	// Nobody at the branch learns here that a name is like one on a list.
	told := map[string]any{"name": sender.Name, "amount": currency.Code() + " " + amount.String(), "fee": currency.Code() + " " + fee.String(), "receiver": to.name, "last day": last, "drawer": d.Drawer, "receipt": b.receipt,
		"identity": "The teller compared the ID of the sender"}
	if !to.phone.IsEmpty() {
		told["phone"] = to.phone.String()
	}
	if to.paper != nil {
		told["only with this ID paper"] = true
	}
	if in.Note != nil {
		told["note"] = *in.Note
	}
	return b.done(id), tell(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: d.Office, New: told}, 1)
}

// looks says whether head office has to look at the names first.
func looks(ctx context.Context, q database.Querier, sender uuid.UUID, receiver string) (bool, error) {
	known, err := watch.StateOf(ctx, q, sender)
	if err != nil {
		return false, err
	}
	alike, err := watch.Preview(ctx, q, []watch.Subject{{Name: receiver}})
	return alike || known.Open || known.Stopped, err
}

func tell(ctx context.Context, tx pgx.Tx, c change.Record, l audit.Line, version int) error {
	if err := audit.Changed(ctx, tx, c, l); err != nil {
		return err
	}
	return events.Append(ctx, tx, c, l.Record+".saved", 1, record.Event{ID: &l.ID, Version: version})
}

// Pay gives the money to the receiver, once. The reference, the name and, if the
// sender gave it, the number of the ID paper have to fit. The answer does not
// say which of them did not.
func Pay(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.RemittancePayout) (out coreapi.RemittanceDone, err error) {
	d, err := desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if !in.Seen {
		return out, errIdentity
	}
	if in.Note != nil && *in.Note == "" {
		in.Note = nil
	}
	if err := record.Texts(map[string]*string{"name": &in.Name, "id_type": &in.IdType, "id_number": &in.IdNumber, "note": in.Note}); err != nil {
		return out, err
	}
	x, err := held(ctx, tx, id)
	if err != nil {
		return out, err
	}
	switch {
	case !slices.Equal(x.found, k.SearchValue(referencePlace, plain(in.Reference))),
		!sameName(x.Receiver, in.Name),
		x.paper != nil && !slices.Equal(x.paper, k.SearchValue(paperPlace, plain(in.IdNumber))):
		return out, errDiffers
	case x.State != coreapi.RemittanceReady:
		return out, errEnded
	case x.Held:
		return out, errHeld
	case x.LastDay.Before(c.BusinessDate):
		return out, errOver
	}
	if !x.released {
		// The lists may have grown since the money was sent.
		alike, err := watch.Preview(ctx, tx, []watch.Subject{{Name: x.Receiver}, {Name: in.Name}})
		if err != nil {
			return out, err
		}
		if alike {
			return out, errHeld
		}
	}
	number := personal.New(in.IdNumber)
	sealed, err := k.Seal(paperPlace, id.String(), number)
	if err != nil {
		return out, err
	}
	told := map[string]any{"paid to": in.Name, "identity": in.IdType + ", " + number.String()}
	if in.Note != nil {
		told["note"] = *in.Note
	}
	return end(ctx, tx, c, d, x, ending{state: coreapi.RemittancePaid, name: &in.Name, paperType: &in.IdType, paper: sealed, told: told})
}

// Return gives the money back to the sender. On the day it was sent the fee
// comes back too.
func Return(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.RemittanceReturn) (out coreapi.RemittanceDone, err error) {
	d, err := desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if !in.Seen {
		return out, errIdentity
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return out, err
	}
	x, err := held(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if x.State != coreapi.RemittanceReady {
		return out, errEnded
	}
	e := ending{state: coreapi.RemittanceReturned, reason: &in.Reason, told: map[string]any{"reason": in.Reason, "identity": "The teller compared the ID of the sender"}}
	if x.Date == c.BusinessDate {
		e.feeBack = x.Fee
	}
	return end(ctx, tx, c, d, x, e)
}

type ending struct {
	state           coreapi.RemittanceState
	name, paperType *string
	paper           []byte
	reason          *string
	feeBack         decimal.Decimal
	told            map[string]any
}

func end(ctx context.Context, tx pgx.Tx, c change.Record, d cash.Desk, x row, e ending) (out coreapi.RemittanceDone, err error) {
	currency, err := organisation.Currency(ctx, tx, x.Currency)
	if err != nil {
		return out, err
	}
	amount, err := money.FromDecimal(x.Amount, currency)
	if err != nil {
		return out, err
	}
	fee, err := money.FromDecimal(e.feeBack, currency)
	if err != nil {
		return out, err
	}
	owed, err := ledger.AccountFor(ctx, tx, ledger.RemittancesToPay)
	if err != nil {
		return out, err
	}
	// The branch that took the money owes it, wherever it is paid.
	lines, all := []ledger.Line{{Office: x.Office, Account: owed, Debit: amount}}, amount
	if fee.IsPositive() {
		income, err := ledger.AccountFor(ctx, tx, ledger.RemittanceFees)
		if err != nil {
			return out, err
		}
		lines = append(lines, ledger.Line{Office: x.Office, Account: income, Debit: fee})
		if all, err = all.Add(fee); err != nil {
			return out, err
		}
	}
	source := "remittances.payout"
	if e.state == coreapi.RemittanceReturned {
		source = "remittances.return"
	}
	b, err := book(ctx, tx, c, d, source, x.ID, all, false, lines...)
	if err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO remittances.ending (remittance_id, entry_id, state, office_id, user_id, receipt, name, paper_type, paper, reason, fee_back, business_date, change_id, request_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, (SELECT approval_id FROM platform.change WHERE id = $13))`,
		x.ID, b.ID, e.state, d.Office, c.Actor.ID, b.receipt, e.name, e.paperType, e.paper, e.reason, e.feeBack, c.BusinessDate, c.ID); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `UPDATE remittances.remittance SET state = $2, held = false, version = version + 1 WHERE id = $1`, x.ID, e.state); err != nil {
		return out, err
	}
	names, err := clients.Names(ctx, tx, []uuid.UUID{x.Client})
	if err != nil {
		return out, err
	}
	old := map[string]any{"name": names[x.Client], "receiver": x.Receiver, "reference": "•••• " + x.ReferenceEnd, "amount": x.Currency + " " + all.String(), "state": coreapi.RemittanceReady}
	now := map[string]any{"state": e.state, "receipt": b.receipt, "drawer": d.Drawer}
	for _, from := range []map[string]any{old, e.told} {
		for name, v := range from {
			if now[name] == nil {
				now[name] = v
			}
		}
	}
	return b.done(x.ID), tell(ctx, tx, c, audit.Line{Record: Record, ID: x.ID, Office: d.Office, Old: old, New: now}, x.Version+1)
}
