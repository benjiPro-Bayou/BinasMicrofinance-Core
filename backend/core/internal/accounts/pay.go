package accounts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// lateDays: a payment can count for interest from a day so long ago.
const lateDays = 31

func small(field, text string) error { return httpapi.Wrong(field, "field_wrong", text) }

// texts brings the free texts of a payment in order.
func texts(reference, note *string) (string, string, error) {
	for _, t := range []*string{reference, note} {
		if t != nil && *t == "" {
			*t = " "
		}
	}
	if err := record.Texts(map[string]*string{"reference": reference, "note": note}); err != nil {
		return "", "", err
	}
	return value(reference), value(note), nil
}

// way finds where money comes from or goes to.
func (m *Module) way(ctx context.Context, tx pgx.Tx, c change.Record, h *held, p *Payment) (uuid.UUID, error) {
	types, err := organisation.PaymentTypes(ctx, tx)
	if err != nil {
		return uuid.Nil, err
	}
	n := slices.IndexFunc(types, func(t coreapi.PaymentType) bool {
		return t.Id == p.Way && t.Status == coreapi.PaymentTypeStatusActive
	})
	switch {
	case n < 0:
		return uuid.Nil, httpapi.Wrong("payment_type_id", "not_active", "this payment type does not exist or is switched off")
	case !types[n].IsCash:
		return h.terms.Books.Reference, nil
	case m.Cash == nil:
		return uuid.Nil, errAtCounter
	}
	p.Cash = true
	return m.Cash(ctx, tx, c, p)
}

var errAtCounter = httpapi.Wrong("payment_type_id", "cash_at_counter", "cash is taken and given at the counter, with a drawer")

// checks asks the other modules whether a payment is possible.
func (m *Module) checks(ctx context.Context, tx pgx.Tx, c change.Record, b *booking, p Payment) error {
	if p.Amount.IsNegative() {
		b.out = &p
	}
	for _, check := range m.Checks {
		after, err := check(ctx, tx, c, p)
		if err != nil {
			return err
		}
		if after != nil {
			b.after = append(b.after, after)
		}
	}
	return nil
}

func (h *held) payment(kind coreapi.MovementKind, amount decimal.Decimal, way uuid.UUID) Payment {
	return Payment{Account: h.id, Client: h.client, Office: h.office, Kind: kind, Currency: h.currency, Amount: amount, Way: way, Channel: coreapi.ChannelTeller, Home: h.office, Product: h.product}
}

// sends is a transfer to another account.
func (h *held) sends(to *held, amount decimal.Decimal) Payment {
	p := h.payment(coreapi.MoveTransfer, amount.Neg(), uuid.Nil)
	p.To = to.client
	return p
}

// takes checks that money can come in.
func (h *held) takes(ctx context.Context, tx pgx.Tx, today day.Date, amount decimal.Decimal) error {
	if err := h.open(ctx, tx, today, amount); err != nil {
		return err
	}
	return h.fits(ctx, tx, amount)
}

// open checks the state of the account.
func (h *held) open(ctx context.Context, tx pgx.Tx, today day.Date, amount decimal.Decimal) error {
	switch {
	case h.over():
		return errOver
	case h.status == coreapi.AccountUnclaimed:
		return errUnclaimed
	case h.blocks(false):
		return errBlocked
	case h.status == coreapi.AccountPending && amount.LessThan(h.terms.OpeningLeast):
		return httpapi.Wrong("amount", "too_little", "the first deposit is at least "+h.money(h.terms.OpeningLeast))
	}
	if h.term != nil {
		return h.takesPart(ctx, tx, today, amount)
	}
	return nil
}

// fits checks how much the account may hold.
func (h *held) fits(ctx context.Context, tx pgx.Tx, amount decimal.Decimal) error {
	after := h.Balance.Add(amount)
	if most := h.terms.Type.BalanceMost; most.IsPositive() && after.GreaterThan(most) {
		return problem("balance_too_high", "this account holds at most "+h.money(most))
	}
	most, err := mostOf(ctx, tx, h.client, h.currency)
	if err != nil {
		return err
	}
	if most != nil && after.GreaterThan(*most) {
		return problem("level_too_low", "with the level of the client an account holds at most "+h.money(*most)+"; bring more papers first")
	}
	return nil
}

// mostOf is the highest balance that the level of a client allows. The rules
// give it in the base currency.
func mostOf(ctx context.Context, tx database.Querier, client uuid.UUID, currency string) (*decimal.Decimal, error) {
	who, err := clients.Holders(ctx, tx, []uuid.UUID{client})
	if err != nil || who[client].Level == 0 {
		return nil, err
	}
	i, err := organisation.Institution(ctx, tx)
	if err != nil || i.GroupCurrency != currency {
		return nil, err
	}
	rules, err := clients.Rules(ctx, tx)
	if err != nil || who[client].Level > len(rules.Levels) || rules.Levels[who[client].Level-1].Most == nil {
		return nil, err
	}
	d, err := decimal.NewFromString(*rules.Levels[who[client].Level-1].Most)
	return &d, err
}

// begins starts an account with its first deposit.
func (h *held) begins(ctx context.Context, tx pgx.Tx, c change.Record, on day.Date) error {
	h.status, h.activeOn, h.version = coreapi.AccountActive, &on, h.version+1
	if _, err := tx.Exec(ctx, `UPDATE accounts.account SET status = 'active', active_on = $2, change_id = $3, version = version + 1 WHERE id = $1`, h.id, on, c.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts.interest (account_id, began, through) VALUES ($1, $2, $2)`, h.id, on); err != nil || h.term == nil {
		return err
	}
	return h.starts(ctx, tx, on)
}

// arrives books money that comes in, and with the first of it what the
// opening costs.
func (h *held) arrives(ctx context.Context, tx pgx.Tx, c change.Record, b *booking, m move) error {
	if m.value.IsZero() {
		m.value = c.BusinessDate
	}
	first := h.status == coreapi.AccountPending
	b.move(m)
	if !first {
		return nil
	}
	if err := h.begins(ctx, tx, c, m.value); err != nil {
		return err
	}
	left := m.amount
	for _, ch := range h.terms.Charges {
		if ch.When == "opening" {
			cost, taxes, _ := ch.Cost(h.terms.Rule.Rounding, m.amount)
			left = left.Sub(b.charge(h, ch, cost, taxes, m.value))
		}
	}
	if left.LessThan(h.floor(h.terms)) {
		return httpapi.Wrong("amount", "too_little", "after the charges less than the smallest balance would be left")
	}
	return nil
}

// leaves checks that the client can take money out. The amount holds no
// charges; they are added here. signed names who signed.
func (mod *Module) leaves(ctx context.Context, tx pgx.Tx, c change.Record, h *held, b *booking, m move, signed *[]uuid.UUID) error {
	if err := h.usable(c.BusinessDate); err != nil {
		return err
	}
	if m.value.IsZero() {
		m.value = c.BusinessDate
	}
	amount := m.amount.Neg()
	if err := h.free(c.BusinessDate); err != nil {
		return err
	}
	if err := mod.needed(ctx, tx, h); err != nil {
		return err
	}
	uses, err := h.noticed(ctx, tx, c.BusinessDate, amount)
	if err != nil {
		return err
	}
	b.uses = uses
	if most := h.terms.Type.WithdrawalsMonth; most > 0 {
		first := monthOf(c.BusinessDate)
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM accounts.movement m WHERE account_id = $1 AND id >= $2 AND business_date >= $3 AND amount < 0 AND kind IN ('withdrawal', 'transfer') AND undoes IS NULL
			AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)`, h.id, since(first), first).Scan(&n); err != nil {
			return err
		}
		if n >= most {
			return problem("too_often", fmt.Sprintf("this account allows %d withdrawals in a month", most))
		}
	}
	if err := h.signed(ctx, tx, amount, signed); err != nil {
		return err
	}
	sum := amount.Add(b.extra)
	b.move(m)
	for _, ch := range h.terms.Charges {
		if !b.ownFee && ch.When == "withdrawal" && (m.kind == coreapi.MoveWithdrawal || m.kind == coreapi.MoveTransfer && h.terms.TransferFee) {
			cost, taxes, _ := ch.Cost(h.terms.Rule.Rounding, amount)
			sum = sum.Add(b.charge(h, ch, cost, taxes, m.value))
		}
	}
	if h.available().LessThan(sum) {
		return h.short(sum, ledger.ErrNotEnough)
	}
	return nil
}

func monthOf(d day.Date) day.Date {
	_, _, n := d.Parts()
	return d.Add(1 - n)
}

// since is a key that is older than everything booked on a business date, so
// that only a few parts of the table are read. The date can be off the clock.
func since(d day.Date) uuid.UUID {
	at := time.Now()
	if y, m, n := d.Parts(); time.Date(y, time.Month(m), n, 0, 0, 0, 0, time.UTC).Before(at) {
		at = time.Date(y, time.Month(m), n, 0, 0, 0, 0, time.UTC)
	}
	ms := max(at.Add(-40*24*time.Hour).UnixMilli(), 0)
	var id uuid.UUID
	for n := range 6 {
		id[n] = byte(ms >> (40 - 8*n))
	}
	return id
}

// usable says whether the client can use the account at all.
func (h *held) usable(today day.Date) error {
	switch {
	case h.over():
		return errOver
	case h.status == coreapi.AccountPending:
		return errPending
	case h.status == coreapi.AccountDormant:
		return errDormant
	case h.status == coreapi.AccountUnclaimed:
		return errUnclaimed
	case h.blocks(true):
		return errBlocked
	case h.grown(h.terms, today):
		return problem("child_grown", "the child is old enough now; the account waits for the papers of the new owner")
	}
	return nil
}

// freeFrom is the first day on which money can be taken out.
func (a account) freeFrom(t products.AccountTerms) *day.Date {
	if a.activeOn == nil || t.Lock == 0 { // a renewed deposit is free, because the client could have taken it out
		return nil
	}
	return ptr(calculation.After(*a.activeOn, t.Lock, t.LockUnit))
}

// free says whether the rules of the product let money go out today.
func (h *held) free(today day.Date) error {
	if h.term.runs() {
		return h.leavesTerm(today)
	} else if h.term != nil {
		return nil // the term is over, and the money waits
	}
	if err := h.locked(today); err != nil {
		return err
	}
	switch h.terms.Type.Withdraw {
	case "goal":
		g := h.details.Goal
		if g == nil || g.Until != nil && !today.Before(*g.Until) {
			return nil
		}
		if goal, err := decimal.NewFromString(g.Amount); err != nil || h.Balance.LessThan(goal) {
			return problem("goal_not_reached", "the goal of "+h.money(goal)+" is not reached yet")
		}
	}
	return nil
}

// signed checks the signing rule. When one signature is enough, nobody has to
// be named.
func (h *held) signed(ctx context.Context, tx pgx.Tx, amount decimal.Decimal, signed *[]uuid.UUID) error {
	can, err := h.able(ctx, tx)
	if err != nil {
		return err
	}
	given := []uuid.UUID{}
	for n, id := range value(signed) {
		if !slices.Contains(can, id) {
			return httpapi.Wrong(fmt.Sprintf("signed_by.%d", n), "not_a_signer", "this client cannot sign for this account")
		}
		if !slices.Contains(given, id) {
			given = append(given, id)
		}
	}
	need := h.needs(len(can), amount)
	if need > 1 && len(given) < need {
		return problem("signatures_missing", fmt.Sprintf("%d of %d signatures are there", len(given), need))
	}
	return nil
}

// signers are the people who can sign: the owners, and who was named. A
// company or a group cannot hold a pen, so only the people named count there.
func (a account) signers(kind coreapi.ClientKind, people []person) (out []uuid.UUID) {
	if kind == coreapi.ClientPersonKind || len(people) == 0 {
		out = append(out, a.client)
	}
	for _, p := range people {
		out = append(out, p.client)
	}
	return out
}

func (a account) needs(can int, amount decimal.Decimal) int {
	switch {
	case a.signing == coreapi.SignAll || a.allAbove != nil && amount.GreaterThan(*a.allAbove):
		return can
	case a.signing == coreapi.SignTwo:
		return min(2, can)
	}
	return 1
}

// receipt gives a number to what the client gets in hand.
func receipt(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID) (string, error) {
	if c.Trial() {
		return "", nil
	}
	return numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberReceipt, Office: office})
}

// told writes the audit line of a payment for each account, and leaves the
// receipt for the phone of the client.
func (b *booking) told(ctx context.Context, tx pgx.Tx, c change.Record, what string) error {
	who := []uuid.UUID{}
	order, sums := b.net()
	for _, h := range order {
		who = append(who, h.client)
	}
	names, err := clients.Shorts(ctx, tx, who)
	if err != nil {
		return err
	}
	for _, h := range order {
		charges := decimal.Zero
		for _, m := range b.moves {
			if m.h == h && (m.kind == coreapi.MoveCharge || m.kind == coreapi.MoveChargeTax) {
				charges = charges.Sub(m.amount)
			}
		}
		out := map[string]any{"name": names[h.client].Name, "number": h.number, "what": what, "amount": h.money(sums[h].Add(charges)), "balance": h.money(h.Balance)}
		if !charges.IsZero() {
			out["charges"] = h.money(charges)
		}
		for name, text := range map[string]string{"reference": b.reference, "note": b.note, "receipt": b.receipt} {
			if text != "" {
				out[name] = text
			}
		}
		if len(order) == 2 {
			other := order[0]
			if other == h {
				other = order[1]
			}
			out["other account"] = other.number + ", " + names[other.client].Name
		}
		if err := audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: h.id, Office: h.office, New: out}); err != nil {
			return err
		}
		between := len(order) == 2 && order[0].client == order[1].client
		if c.Trial() || sums[h].IsZero() || between && sums[h].IsPositive() {
			continue // one message is enough for a transfer between own accounts
		}
		if err := h.tells(ctx, tx, b.news(sums[h]), map[string]string{"amount": h.money(sums[h].Abs()), "balance": h.money(h.Balance), "number": cmp.Or(b.receipt, strconv.FormatInt(b.number, 10))}); err != nil {
			return err
		}
	}
	return nil
}

// The receipts of payments that a client gets as a message.
const (
	PaidIn    = "accounts.paid_in"
	PaidOut   = "accounts.paid_out"
	LoanIn    = "accounts.loan_in"
	LoanOut   = "accounts.loan_out"
	TakenBack = "accounts.taken_back"
)

// news says which message tells the client of a payment.
func (b *booking) news(sum decimal.Decimal) string {
	switch {
	case b.undoes != nil:
		return TakenBack
	case b.source == "loan.payout" && sum.IsPositive():
		return LoanIn
	case b.source == "loan.payment" && sum.IsNegative():
		return LoanOut
	case sum.IsPositive():
		return PaidIn
	}
	return PaidOut
}

func used(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE accounts.account SET used_on = $2 WHERE id = $1 AND used_on < $2 AND status = 'active'`, id, c.BusinessDate)
	return err
}

func (b *booking) answer(h *held, done ledger.Booked) coreapi.AccountBooked {
	out := coreapi.AccountBooked{EntryId: done.ID, Number: done.Number, Balance: h.Balance.StringFixed(int32(h.terms.Currency.Decimals()))}
	if b.receipt != "" {
		out.Receipt = &b.receipt
	}
	return out
}

func (m *Module) officeOf(ctx context.Context, tx pgx.Tx, h *held, wanted *uuid.UUID) (uuid.UUID, error) {
	if wanted == nil || *wanted == h.office {
		return m.place(h), nil
	}
	if err := reach.Check(ctx, *wanted); err != nil {
		return uuid.Nil, err
	}
	return *wanted, organisation.OpenOffice(ctx, tx, "office_id", *wanted)
}

// positive reads an amount above zero.
func (h *held) positive(field, text string) (decimal.Decimal, error) {
	d, err := h.amount(field, text)
	if err == nil && !d.IsPositive() {
		err = small(field, "this must be more than zero")
	}
	return d, err
}

// Deposit pays money into an account.
func (m *Module) Deposit(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.DepositInput) (out coreapi.AccountBooked, err error) {
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return out, err
	}
	amount, err := h.positive("amount", in.Amount)
	if err != nil {
		return out, err
	}
	on := c.BusinessDate
	if in.ValueOn != nil {
		on = *in.ValueOn
	}
	if first := h.start(value(h.activeOn)); c.BusinessDate.Before(on) || on.Before(c.BusinessDate.Add(-lateDays)) || on.Before(h.openedOn) || h.activeOn != nil && on.Before(first) {
		return out, httpapi.Wrong("value_on", "date_wrong", fmt.Sprintf("this is today or at most %d days ago, and not before the account began", lateDays))
	}
	if err := h.takes(ctx, tx, c.BusinessDate, amount); err != nil {
		return out, err
	}
	b := booking{source: "accounts.deposit", about: id, way: &in.PaymentTypeId}
	if b.reference, b.note, err = texts(in.Reference, in.Note); err != nil {
		return out, err
	}
	if b.office, err = m.officeOf(ctx, tx, h, in.OfficeId); err != nil {
		return out, err
	}
	p := h.payment(coreapi.MoveDeposit, amount, in.PaymentTypeId)
	p.Office = b.office
	place, err := m.way(ctx, tx, c, h, &p)
	if err != nil {
		return out, err
	}
	b.put(h.terms.Currency, b.office, place, amount.Neg())
	if err := h.arrives(ctx, tx, c, &b, move{h: h, kind: coreapi.MoveDeposit, amount: amount, value: on}); err != nil {
		return out, err
	}
	return m.pay(ctx, tx, c, &b, h, p, "deposit")
}

// pay does what every payment at an office needs.
func (m *Module) pay(ctx context.Context, tx pgx.Tx, c change.Record, b *booking, h *held, p Payment, what string) (out coreapi.AccountBooked, err error) {
	if err := m.checks(ctx, tx, c, b, p); err != nil {
		return out, err
	}
	if err := ledger.Moves(ctx, tx, c, h.currency, p.Amount.Abs()); err != nil {
		return out, err
	}
	if b.receipt, err = receipt(ctx, tx, c, b.office); err != nil {
		return out, err
	}
	done, err := b.book(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if err := used(ctx, tx, c, h.id); err != nil {
		return out, err
	}
	return b.answer(h, done), b.told(ctx, tx, c, what)
}

// Withdraw takes money out of an account.
func (m *Module) Withdraw(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.WithdrawalInput) (out coreapi.AccountBooked, err error) {
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return out, err
	}
	amount, err := h.positive("amount", in.Amount)
	if err != nil {
		return out, err
	}
	b := booking{source: "accounts.withdrawal", about: id, way: &in.PaymentTypeId}
	if b.reference, b.note, err = texts(in.Reference, in.Note); err != nil {
		return out, err
	}
	if b.office, err = m.officeOf(ctx, tx, h, in.OfficeId); err != nil {
		return out, err
	}
	p := h.payment(coreapi.MoveWithdrawal, amount.Neg(), in.PaymentTypeId)
	p.Office = b.office
	place, err := m.way(ctx, tx, c, h, &p)
	if err != nil {
		return out, err
	}
	b.put(h.terms.Currency, b.office, place, amount)
	signed, err := h.ordered(ctx, tx, c.BusinessDate, &b, in.OrderId, coreapi.OrderWithdrawal, amount, nil, in.SignedBy)
	if err != nil {
		return out, err
	}
	if err := m.leaves(ctx, tx, c, h, &b, move{h: h, kind: coreapi.MoveWithdrawal, amount: amount.Neg()}, signed); err != nil {
		return out, err
	}
	return m.pay(ctx, tx, c, &b, h, p, "withdrawal")
}

// Transfer moves money from one account to another one.
func (m *Module) Transfer(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.TransferInput) (out coreapi.AccountBooked, err error) {
	if in.ToId == id {
		return out, small("to_id", "choose another account")
	}
	both, err := hold(ctx, tx, c.BusinessDate, terms{}, id, in.ToId)
	if err != nil {
		return out, err
	}
	from, to := both[id], both[in.ToId]
	if err := reach.Check(ctx, from.office); err != nil {
		return out, err
	}
	if from.currency != to.currency {
		return out, small("to_id", "this account has another currency")
	}
	amount, err := from.positive("amount", in.Amount)
	if err != nil {
		return out, err
	}
	b := booking{source: "accounts.transfer", about: id, office: m.place(from)}
	if b.reference, b.note, err = texts(in.Reference, in.Note); err != nil {
		return out, err
	}
	signed, err := from.ordered(ctx, tx, c.BusinessDate, &b, in.OrderId, coreapi.OrderTransfer, amount, &in.ToId, in.SignedBy)
	if err != nil {
		return out, err
	}
	if err := m.leaves(ctx, tx, c, from, &b, move{h: from, kind: coreapi.MoveTransfer, amount: amount.Neg()}, signed); err != nil {
		return out, err
	}
	if err := m.enters(ctx, tx, c, &b, to, amount); err != nil {
		return out, err
	}
	// Who works in one office can send money to every other one.
	p := from.sends(to, amount)
	p.Office = b.office
	if m.Channel != "" {
		p.Channel = m.Channel
	}
	return m.pay(reach.Without(ctx), tx, c, &b, from, p, "transfer")
}

// enters lets a transfer come in.
func (m *Module) enters(ctx context.Context, tx pgx.Tx, c change.Record, b *booking, to *held, amount decimal.Decimal) error {
	if err := to.takes(ctx, tx, c.BusinessDate, amount); err != nil {
		return err
	}
	p := to.payment(coreapi.MoveTransfer, amount, uuid.Nil)
	if m.Channel != "" {
		p.Channel = m.Channel
	}
	if err := m.checks(ctx, tx, c, b, p); err != nil {
		return err
	}
	return to.arrives(ctx, tx, c, b, move{h: to, kind: coreapi.MoveTransfer, amount: amount})
}

// cashBack refuses to take back cash away from the counter, because then the
// books would say that it lies in a drawer where it does not.
func (m *Module) cashBack(ctx context.Context, q database.Querier, way *uuid.UUID) error {
	if way == nil || m.Cash != nil {
		return nil
	}
	types, err := organisation.PaymentTypes(ctx, q)
	if err == nil && slices.ContainsFunc(types, func(t coreapi.PaymentType) bool { return t.Id == *way && t.IsCash }) {
		err = errAtCounter
	}
	return err
}

var errUndone = problem("already_undone", "this was taken back already")

// Undo takes back a payment. It counts for interest from the same day as the
// payment, so the interest is as if the payment had never been there.
func (m *Module) Undo(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, in coreapi.AccountUndoing) (out coreapi.AccountBooked, err error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return out, err
	}
	if outside, err := ledger.From(ctx, tx, entry, OutsidePayment); err != nil {
		return out, err
	} else if outside {
		return out, problem("partner_payment", "this went to another bank; only the answer of the partner brings it back")
	}
	return m.undo(ctx, tx, c, entry, in.Reason, coreapi.MoveDeposit, coreapi.MoveWithdrawal, coreapi.MoveTransfer, coreapi.MoveCharge, coreapi.MoveChargeTax)
}

func (m *Module) undo(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, reason string, kinds ...coreapi.MovementKind) (coreapi.AccountBooked, error) {
	return m.undoSince(ctx, tx, c, entry, reason, c.BusinessDate.Add(-lateDays), kinds...)
}

// undoSince takes back what was booked on a day or after it.
func (m *Module) undoSince(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, reason string, first day.Date, kinds ...coreapi.MovementKind) (out coreapi.AccountBooked, err error) {
	rows, err := tx.Query(ctx, `SELECT account_id, kind, amount, value_on, part, charge_id, business_date, payment_type, undoes IS NOT NULL FROM accounts.movement WHERE entry_id = $1 ORDER BY id`, entry)
	if err != nil {
		return out, err
	}
	type old struct {
		account   uuid.UUID
		move      move
		booked    day.Date
		way       *uuid.UUID
		isUndoing bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (o old, err error) {
		return o, r.Scan(&o.account, &o.move.kind, &o.move.amount, &o.move.value, &o.move.part, &o.move.charge, &o.booked, &o.way, &o.isUndoing)
	})
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	ids := []uuid.UUID{}
	for _, o := range list {
		if o.isUndoing || !slices.Contains(kinds, o.move.kind) {
			return out, problem("not_undoable", "only payments and charges are taken back here")
		}
		if o.booked.Before(first) {
			return out, problem("too_old", fmt.Sprintf("this is more than %d days ago; book a new payment", lateDays))
		}
		if !slices.Contains(ids, o.account) {
			ids = append(ids, o.account)
		}
	}
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return out, err
	}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM accounts.undone WHERE entry_id = $1)`, entry).Scan(&there); err != nil {
		return out, err
	}
	if there {
		return out, errUndone
	}
	one := all[ids[0]]
	if err := reach.Check(ctx, one.office); err != nil {
		return out, err
	}
	if err := m.cashBack(ctx, tx, list[0].way); err != nil {
		return out, err
	}
	b := booking{source: "accounts.undoing", about: entry, undoes: &entry, note: reason, way: list[0].way}
	largest := decimal.Zero
	for _, o := range list {
		o.move.h, o.move.amount = all[o.account], o.move.amount.Neg()
		b.move(o.move)
		largest = decimal.Max(largest, o.move.amount.Abs())
	}
	order, sums := b.net()
	for _, h := range order {
		switch {
		case h.term != nil && h.term.every == 0 && !h.over():
			return out, problem("not_undoable", "a fixed deposit is not taken back; close it early")
		case h.over():
			return out, errOver
		case h.status == coreapi.AccountUnclaimed:
			return out, errUnclaimed
		case sums[h].IsNegative() && h.blocks(true):
			return out, errBlocked
		case sums[h].IsNegative() && h.Balance.Sub(amounts(h.stops)).Sub(decimal.Min(h.floor(h.terms), decimal.Zero)).LessThan(sums[h].Neg()):
			return out, h.short(sums[h].Neg(), ledger.ErrNotEnough) // the smallest balance does not protect a mistake
		}
	}
	if err := ledger.Moves(ctx, tx, c, one.currency, largest); err != nil {
		return out, err
	}
	if m.Counter != uuid.Nil {
		if b.receipt, err = receipt(ctx, tx, c, m.Counter); err != nil {
			return out, err
		}
	}
	done, err := b.write(ctx, tx, c, func() (ledger.Booked, error) { return ledger.Undo(ctx, tx, c, entry, reason) })
	if err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts.undone (entry_id, by_entry, change_id) VALUES ($1, $2, $3)`, entry, done.ID, c.ID); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts.due SET status = 'open', ended_on = NULL, entry_id = NULL, note = $2 WHERE entry_id = $1`, entry, reason); err != nil {
		return out, err
	}
	for _, hear := range m.Undone {
		if err := hear(ctx, tx, c, entry, done.ID); err != nil {
			return out, err
		}
	}
	return b.answer(one, done), b.told(reach.Without(ctx), tx, c, "taken back")
}
