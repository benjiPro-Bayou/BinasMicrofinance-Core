package accounts

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

// term is what was agreed for a deposit: how much, how long, at which rate,
// and what follows. A renewal is a new round.
type term struct {
	round           int
	amount          decimal.Decimal // or each part of a recurring deposit
	every           int             // zero: paid once
	everyUnit, unit calculation.Unit
	length          int
	rate, less      decimal.Decimal
	onEnd           coreapi.TermEnd
	to, interestTo  *uuid.UUID
	status          coreapi.TermStatus
	from, until     *day.Date
	pay, look       *day.Date
	late            []int // the numbers of the parts that were missed
	ended           *day.Date
	note            *string
}

// runs says that the money is not free yet.
func (t *term) runs() bool {
	return t != nil && (t.status == coreapi.TermOpen || t.status == coreapi.TermWaits)
}

// agree puts the agreed rate into the terms of the product.
func (t *term) agree(p *products.AccountTerms) {
	if t != nil {
		p.Rule.Bands = []calculation.Band{{Rate: decimal.Max(t.rate.Sub(t.less), decimal.Zero)}}
	}
}

// termsNow reads the last round of each deposit.
func termsNow(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]*term, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (account_id) account_id, round, amount, every, every_unit, length, unit, rate, less, on_end, to_id, interest_to, status, from_on, until_on, pay_on, look_on, late_parts, ended_on, note
		FROM accounts.term WHERE account_id = ANY($1) ORDER BY account_id, round DESC`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*term{}
	for rows.Next() {
		var id uuid.UUID
		var t term
		if err := rows.Scan(&id, &t.round, &t.amount, &t.every, &t.everyUnit, &t.length, &t.unit, &t.rate, &t.less, &t.onEnd, &t.to, &t.interestTo, &t.status, &t.from, &t.until, &t.pay, &t.look, &t.late, &t.ended, &t.note); err != nil {
			return nil, err
		}
		out[id] = &t
	}
	return out, rows.Err()
}

func (h *held) writeTerm(ctx context.Context, tx pgx.Tx) error {
	t := h.term
	if t.late == nil {
		t.late = []int{}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO accounts.term (account_id, round, amount, every, every_unit, length, unit, rate, less, on_end, to_id, interest_to, status, from_on, until_on, pay_on, look_on, late_parts, ended_on, note)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
		ON CONFLICT (account_id, round) DO UPDATE SET less = $9, on_end = $10, to_id = $11, interest_to = $12, status = $13, from_on = $14, until_on = $15, pay_on = $16, look_on = $17, late_parts = $18, ended_on = $19, note = $20`,
		h.id, t.round, t.amount, t.every, t.everyUnit, t.length, t.unit, t.rate, t.less, t.onEnd, t.to, t.interestTo, t.status, t.from, t.until, t.pay, t.look, t.late, t.ended, t.note)
	return err
}

func saver(h clients.Holder, today day.Date) products.Saver {
	s := products.Saver{Gender: h.Gender, Classification: h.Classification}
	if h.BornOn != nil {
		s.Age = ptr(h.BornOn.YearsTo(today))
	}
	return s
}

func saverOf(ctx context.Context, q database.Querier, client uuid.UUID, today day.Date) (products.Saver, error) {
	found, err := clients.Holders(ctx, q, []uuid.UUID{client})
	return saver(found[client], today), err
}

// agrees takes the terms that the client wants. The rate is fixed here and
// stays until the end.
func (h *held) agrees(ctx context.Context, tx pgx.Tx, in *coreapi.TermOpening, who products.Saver) error {
	d := h.terms.Deposit
	if d == nil {
		if in != nil {
			return httpapi.Wrong("deposit", "field_unknown", "this account has no term")
		}
		return nil
	}
	if in == nil {
		return httpapi.Wrong("deposit", "field_missing", "say how much and for how long")
	}
	amount, err := h.amount("deposit.amount", in.Amount)
	if err != nil {
		return err
	}
	if field, text := d.Fits(in.Term, amount); field != "" {
		return httpapi.Wrong("deposit."+field, "deposit_outside", text)
	}
	rate, found := d.Rate(in.Term, amount, who)
	if !found {
		return httpapi.Wrong("deposit.term", "chart_gap", "the product has no interest for this amount and term")
	}
	h.termsVersion = &h.terms.Version
	h.term = &term{round: 1, amount: amount, every: d.Every, everyUnit: d.EveryUnit, length: in.Term, unit: d.Unit, rate: rate, status: coreapi.TermPending}
	if d.Every == 0 {
		h.term.everyUnit = d.Unit
	}
	h.term.agree(&h.terms)
	end := coreapi.TermEnd(d.Renewal)
	if in.OnEnd != nil {
		end = *in.OnEnd
	}
	return h.follows(ctx, tx, "deposit.", end, in.ToId, in.InterestTo)
}

// follows says what comes at the end, and where the interest goes.
func (h *held) follows(ctx context.Context, tx pgx.Tx, path string, end coreapi.TermEnd, to, interest *uuid.UUID) error {
	if h.term.every > 0 && end != coreapi.EndPayOut {
		return httpapi.Wrong(path+"on_end", "field_wrong", "a deposit that is paid in parts is paid out at the end")
	}
	if end == coreapi.EndRenewAmount && to == nil {
		return httpapi.Wrong(path+"to_id", "field_missing", "say which account gets the interest at the end")
	}
	if interest != nil && h.terms.Rule.Posted == calculation.AtTheEnd {
		return httpapi.Wrong(path+"interest_to", "field_wrong", "the interest of this deposit comes only at the end")
	}
	for field, id := range map[string]*uuid.UUID{"to_id": to, "interest_to": interest} {
		if id == nil {
			continue
		}
		list, err := read(ctx, tx, `WHERE a.id = $1`, *id)
		if err != nil {
			return err
		}
		if len(list) == 0 || list[0].client != h.client || list[0].kind != coreapi.AccountSavings || list[0].currency != h.currency || list[0].over() {
			return httpapi.Wrong(path+field, "not_own_savings", "choose an open savings account of the same client in the same currency")
		}
	}
	h.term.onEnd, h.term.to, h.term.interestTo = end, to, interest
	return nil
}

// Term changes what comes at the end of a deposit.
func (m *Module) Term(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountTermInput) (int, error) {
	h, err := one(ctx, tx, c, id, &in.Version)
	if err != nil {
		return 0, err
	}
	if h.term == nil || h.term.status != coreapi.TermPending && !h.term.runs() {
		return 0, problem("term_over", "this account has no term that still runs")
	}
	if err := h.follows(ctx, tx, "", in.OnEnd, in.ToId, in.InterestTo); err != nil {
		return 0, err
	}
	return h.save(ctx, tx, c, func() error { return h.writeTerm(ctx, tx) })
}

// starts begins the term with the first money.
func (h *held) starts(ctx context.Context, tx pgx.Tx, on day.Date) error {
	t := h.term
	t.status, t.from, t.until = coreapi.TermOpen, &on, ptr(calculation.After(on, t.length, t.unit))
	t.look = h.lookNext(on)
	return h.writeTerm(ctx, tx)
}

func (t *term) due(n int) day.Date { return calculation.After(*t.from, n*t.every, t.everyUnit) }

// recurring gives a deposit in parts as the calculation wants it.
func (h *held) recurring() calculation.Recurring { return h.term.recurring(h.terms) }

func (t *term) recurring(terms products.AccountTerms) calculation.Recurring {
	r := calculation.Recurring{Each: t.amount, Every: t.every, Unit: t.everyUnit, First: *t.from, Until: calculation.After(*t.from, t.length, t.unit), Rule: terms.Rule}
	for t.due(r.Count).Before(r.Until) {
		r.Count++
	}
	return r
}

// lookNext gives the next day on which a part can be found missing.
func (h *held) lookNext(after day.Date) *day.Date {
	missed := h.terms.Deposit.Missed
	if h.term.every == 0 || missed == nil {
		return nil
	}
	for n := range h.recurring().Count {
		if on := h.term.due(n).Add(missed.Days + 1); after.Before(on) {
			return &on
		}
	}
	return nil
}

// paidIn gives what the client paid into a deposit, without what was taken
// back.
func paidIn(ctx context.Context, q database.Querier, id uuid.UUID, from day.Date) ([]calculation.Movement, error) {
	rows, err := q.Query(ctx, `SELECT value_on, amount FROM accounts.movement m WHERE account_id = $1 AND id >= $2 AND value_on >= $3 AND kind IN ('deposit', 'transfer', 'opening') AND part = 0 AND amount > 0 AND undoes IS NULL
		AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id) ORDER BY id`, id, since(from), from)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m calculation.Movement, err error) { return m, r.Scan(&m.Date, &m.Amount) })
}

// standing compares what was paid with what was agreed.
func (t *term) standing(ctx context.Context, q database.Querier, id uuid.UUID, terms products.AccountTerms, on day.Date) (calculation.Standing, []calculation.Movement, error) {
	paid, err := paidIn(ctx, q, id, *t.from)
	if err != nil {
		return calculation.Standing{}, nil, err
	}
	s, err := t.recurring(terms).Look(paid, on, value(terms.Deposit.Missed))
	return s, paid, err
}

// takesPart checks what comes into a deposit.
func (h *held) takesPart(ctx context.Context, tx pgx.Tx, today day.Date, amount decimal.Decimal) error {
	t := h.term
	switch {
	case t.status == coreapi.TermPending && t.every == 0:
		if !amount.Equal(t.amount) {
			return httpapi.Wrong("amount", "deposit_amount", "this deposit was agreed with "+h.money(t.amount))
		}
		return nil
	case t.status == coreapi.TermPending:
		if amount.LessThan(t.amount) {
			return httpapi.Wrong("amount", "too_little", "the first deposit is at least "+h.money(t.amount))
		}
		if amount.GreaterThan(t.amount) && !h.terms.Deposit.Forward {
			return httpapi.Wrong("amount", "too_much", "now at most "+h.money(t.amount)+" can be paid in")
		}
		return nil
	case t.every == 0 || t.status != coreapi.TermOpen:
		return problem("term_full", "nothing more comes into this deposit")
	}
	s, _, err := t.standing(ctx, tx, h.id, h.terms, today)
	if err != nil {
		return err
	}
	now, next, all := decimal.Zero, decimal.Zero, decimal.Zero
	for _, p := range s.Parts {
		open := t.amount.Sub(p.Paid)
		all = all.Add(open)
		if !today.Before(p.Due) {
			now = now.Add(open)
		} else if next.IsZero() {
			next = open
		}
	}
	most := all
	if !h.terms.Deposit.Forward {
		if most = now; now.IsZero() {
			most = next
		}
	}
	if most.IsZero() {
		return problem("term_full", "nothing more comes into this deposit")
	}
	if amount.GreaterThan(most) {
		return httpapi.Wrong("amount", "too_much", "now at most "+h.money(most)+" can be paid in")
	}
	return nil
}

// leavesTerm says whether money can go out of a deposit while its term runs.
func (h *held) leavesTerm(today day.Date) error {
	if !h.terms.Deposit.Withdrawals || h.term.status != coreapi.TermOpen {
		return problem("term_runs", "this deposit ends on "+h.term.until.String()+"; the client can close it early")
	}
	return h.locked(today)
}

func (h *held) locked(today day.Date) error {
	if from := h.freeFrom(h.terms); from != nil && today.Before(*from) {
		return problem("locked_in", "money can be taken out from "+from.String()+" on")
	}
	return nil
}

// endsEarly works out the interest again with the rate of an early end, and
// pays it in. What was posted with the agreed rate is corrected.
func (h *held) endsEarly(ctx context.Context, tx pgx.Tx, c change.Record) error {
	t := h.term
	if err := h.locked(c.BusinessDate); err != nil {
		return err
	}
	if t.status == coreapi.TermOpen && c.BusinessDate.Before(*t.until) {
		who, err := saverOf(ctx, tx, h.client, c.BusinessDate)
		if err != nil {
			return err
		}
		agreed := h.terms.Rule.Bands[0].Rate
		early := h.terms.Deposit.Early(agreed, t.amount, *t.from, c.BusinessDate, who)
		h.terms.Rule.Bands = []calculation.Band{{Rate: early}}
		if err := h.settleInterest(ctx, tx, c, !early.Equal(agreed)); err != nil {
			return err
		}
	} else if t.status == coreapi.TermOpen {
		if err := h.settleInterest(ctx, tx, c, false); err != nil {
			return err
		}
	}
	t.status, t.ended, t.look = coreapi.TermEarly, &c.BusinessDate, nil
	return nil
}

// Missing gives the deposits that must be looked at tonight, because a part
// was due.
func Missing(ctx context.Context, tx pgx.Tx, date day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT account_id FROM accounts.term WHERE status = 'open' AND look_on <= $1 AND account_id > $2 ORDER BY account_id LIMIT $3`, date, after, limit)
}

// Missed says what follows for parts that did not come.
func Missed(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		h := all[id]
		t, rule := h.term, h.terms.Deposit.Missed
		if rule == nil {
			t.look = nil
			if err := h.writeTerm(ctx, tx); err != nil {
				return err
			}
			continue
		}
		s, _, err := t.standing(ctx, tx, id, h.terms, c.BusinessDate)
		if err != nil {
			return err
		}
		news := map[string]any{}
		for _, p := range s.Parts {
			if !p.Late || slices.Contains(t.late, p.Number) {
				continue
			}
			t.late = append(t.late, p.Number)
			news["missed deposit"] = fmt.Sprintf("%d of %s", p.Number, p.Due)
			for _, ch := range h.terms.Charges {
				if ch.When == "missed" {
					if err := h.owe(ctx, tx, c, ch, p.Fee, false); err != nil {
						return err
					}
				}
			}
		}
		if rule.Longer && len(t.late) > 0 {
			if until := calculation.After(h.recurring().Until, len(t.late)*t.every, t.everyUnit); t.until.Before(until) {
				t.until, news["ends on"] = &until, until
			}
		}
		if rule.LessFrom > 0 && len(t.late) >= rule.LessFrom && t.less.IsZero() && rule.Less.IsPositive() {
			t.less, news["taken off the interest rate"] = rule.Less, rule.Less.String()+" %"
			if _, err := tx.Exec(ctx, `UPDATE accounts.interest SET again_from = began WHERE account_id = $1`, id); err != nil {
				return err
			}
		}
		t.look = h.lookNext(c.BusinessDate)
		if err := h.writeTerm(ctx, tx); err != nil {
			return err
		}
		if len(news) > 0 {
			if err := h.noted(ctx, tx, c, nil, news); err != nil {
				return err
			}
		}
	}
	return nil
}

// Mature gives the deposits whose term ends with this night.
func Mature(ctx context.Context, tx pgx.Tx, date day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT account_id FROM accounts.term WHERE (status = 'open' AND until_on <= $1 OR status = 'waits' AND pay_on <= $1) AND account_id > $2 ORDER BY account_id LIMIT $3`, date.Add(1), after, limit)
}

// both holds accounts together with those that get their money, all at once
// and in one order.
func both(ctx context.Context, tx pgx.Tx, on day.Date, list []uuid.UUID, others string) (map[uuid.UUID]*held, error) {
	more, err := ids(ctx, tx, others, list)
	if err != nil {
		return nil, err
	}
	all := append(slices.Clone(list), more...)
	slices.SortFunc(all, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return hold(ctx, tx, on, terms{}, slices.Compact(all)...)
}

// End pays out or renews the deposits whose term is over.
func (m *Module) End(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := both(ctx, tx, c.BusinessDate, ids, `SELECT DISTINCT to_id FROM accounts.term WHERE account_id = ANY($1) AND status IN ('open', 'waits') AND to_id IS NOT NULL`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		h := all[id]
		var to *held
		if h.term.to != nil {
			to = all[*h.term.to]
		}
		if err := m.end(ctx, tx, c, h, to); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) end(ctx context.Context, tx pgx.Tx, c change.Record, h, to *held) error {
	t, tomorrow := h.term, c.BusinessDate.Add(1)
	if t.status == coreapi.TermOpen {
		if off := h.terms.Deposit.DayOff; off == "next" || off == "next_earning" {
			pay, err := workingDay(ctx, tx, h.office, *t.until)
			if err != nil {
				return err
			}
			switch {
			case pay == *t.until:
			case off == "next":
				t.status, t.pay = coreapi.TermWaits, &pay
			default:
				if t.until = &pay; tomorrow.Before(pay) {
					return h.writeTerm(ctx, tx)
				}
			}
		}
		if err := h.settleInterest(ctx, tx, c, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM accounts.interest WHERE account_id = $1`, h.id); err != nil {
			return err
		}
		if t.status == coreapi.TermWaits && tomorrow.Before(*t.pay) {
			return h.writeTerm(ctx, tx)
		}
	}
	why := ""
	if t.onEnd != coreapi.EndPayOut {
		again, reason, err := m.renew(ctx, tx, c, h, to, tomorrow)
		if err != nil || again {
			return err
		}
		why = reason + ". "
	}
	t.status, t.ended, t.look = coreapi.TermEnded, &tomorrow, nil
	if to == nil {
		why += "The money waits for the client"
	} else {
		if err := h.closingCharges(ctx, tx, c); err != nil {
			return err
		}
		reason, err := m.passes(ctx, tx, c, h, to, h.Balance, tomorrow, "accounts.term_end")
		if err != nil {
			return err
		}
		if reason != "" {
			why += reason + ". The money waits for the client"
		}
	}
	if err := h.tells(ctx, tx, "accounts.deposit_ended", map[string]string{"amount": h.money(t.amount)}); err != nil {
		return err
	}
	if t.note = nil; why != "" {
		t.note = &why
	}
	over := h.Balance.IsZero() && len(h.stops) == 0
	if over {
		if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM accounts.due WHERE account_id = $1 AND status = 'open')`, h.id).Scan(&over); err != nil {
			return err
		}
	}
	if over {
		h.status, h.closedOn, h.reason = coreapi.AccountClosed, &c.BusinessDate, ptr("The term is over")
	}
	_, err := h.save(ctx, tx, c, func() error {
		if err := h.writeTerm(ctx, tx); err != nil || !over {
			return err
		}
		return h.ends(ctx, tx, c)
	})
	return err
}

// workingDay gives the first day from one on that the office is open.
func workingDay(ctx context.Context, tx pgx.Tx, office uuid.UUID, on day.Date) (day.Date, error) {
	k, err := organisation.ReadCalendar(ctx, tx, office, on)
	if err != nil {
		return on, err
	}
	for range 100 {
		if k.Open(on) {
			return on, nil
		}
		on = on.Add(1)
	}
	return on, errors.New("accounts: the office has no working day")
}

// renew begins the next round with the terms of today. The answer says why
// that is not possible.
func (m *Module) renew(ctx context.Context, tx pgx.Tx, c change.Record, h, to *held, on day.Date) (bool, string, error) {
	next, open, err := products.TermsOf(ctx, tx, h.product, on)
	if err != nil {
		return false, "", err
	}
	was := h.term
	amount := h.Balance
	if was.onEnd == coreapi.EndRenewAmount {
		amount = decimal.Min(was.amount, h.Balance)
	}
	who, err := saverOf(ctx, tx, h.client, on)
	if err != nil {
		return false, "", err
	}
	switch {
	case !open:
		return false, "Not renewed: the product takes no new deposits", nil
	case !amount.IsPositive():
		return false, "Not renewed: no money is left", nil
	}
	if field, text := next.Deposit.Fits(was.length, amount); field != "" {
		return false, "Not renewed: the " + field + " must be " + text, nil
	}
	rate, found := next.Deposit.Rate(was.length, amount, who)
	if !found {
		return false, "Not renewed: the product has no interest for this amount and term", nil
	}
	if more := h.Balance.Sub(amount); more.IsPositive() {
		if to == nil {
			return false, "Not renewed: no account gets the interest", nil
		}
		if why, err := m.passes(ctx, tx, c, h, to, more, on, "accounts.term_end"); err != nil || why != "" {
			return false, "Not renewed: " + why, err
		}
	}
	was.status, was.ended = coreapi.TermRenewed, &on
	if _, err := h.save(ctx, tx, c, func() error {
		if err := h.writeTerm(ctx, tx); err != nil {
			return err
		}
		h.term = &term{round: was.round + 1, amount: amount, everyUnit: was.everyUnit, length: was.length, unit: next.Deposit.Unit, rate: rate, onEnd: was.onEnd, to: was.to, interestTo: was.interestTo}
		h.terms, h.termsVersion = next, &next.Version
		h.term.agree(&h.terms)
		if _, err := tx.Exec(ctx, `UPDATE accounts.account SET terms_version = $2 WHERE id = $1`, h.id, next.Version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO accounts.interest (account_id, began, through) VALUES ($1, $2, $2)`, h.id, on); err != nil {
			return err
		}
		return h.starts(ctx, tx, on)
	}); err != nil {
		return false, "", err
	}
	return true, "", h.tells(ctx, tx, "accounts.deposit_renewed", map[string]string{"amount": h.money(amount), "until": h.term.until.String()})
}

// passes moves money from a deposit to another account of the client. The
// answer says why that is not possible, and then nothing was done.
func (m *Module) passes(ctx context.Context, tx pgx.Tx, c change.Record, h, to *held, amount decimal.Decimal, on day.Date, source string) (string, error) {
	switch {
	case !amount.IsPositive():
		return "", nil
	case h.blocks(true) || h.available().LessThan(amount):
		return "The account is blocked, or some of its money is held", nil
	case to.status == coreapi.AccountPending:
		return "The other account waits for its first deposit", nil
	}
	b := booking{source: source, about: h.id, office: h.office}
	err := to.takes(ctx, tx, c.BusinessDate, amount)
	if err == nil {
		err = m.checks(ctx, tx, c, &b, to.payment(coreapi.MoveTransfer, amount, uuid.Nil))
	}
	if why := refused(err); why != "" {
		return "The other account " + to.number + " takes nothing: " + why, nil
	} else if err != nil {
		return "", err
	}
	b.move(move{h: h, kind: coreapi.MoveTransfer, amount: amount.Neg(), value: on})
	b.move(move{h: to, kind: coreapi.MoveTransfer, amount: amount, value: on})
	if _, err := b.book(ctx, tx, c); err != nil {
		return "", err
	}
	return "", b.told(ctx, tx, c, "transfer")
}

// refused gives the words of a refusal; other errors are none.
func refused(err error) string {
	var p httpapi.Problem
	if errors.As(err, &p) {
		return p.Message
	}
	return ""
}

// Given gives the deposits whose interest was posted tonight and goes to
// another account.
func Given(ctx context.Context, tx pgx.Tx, date day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT t.account_id FROM accounts.term t WHERE t.status = 'open' AND t.interest_to IS NOT NULL AND t.account_id > $2
		AND EXISTS (SELECT FROM accounts.movement m WHERE m.account_id = t.account_id AND m.id >= $3 AND m.kind = 'interest' AND m.business_date = $1) ORDER BY t.account_id LIMIT $4`, date, after, since(date), limit)
}

// Give sends that interest to the other account. When that is not possible
// it stays in the deposit.
func (m *Module) Give(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := both(ctx, tx, c.BusinessDate, ids, `SELECT DISTINCT interest_to FROM accounts.term WHERE account_id = ANY($1) AND status = 'open' AND interest_to IS NOT NULL`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		h := all[id]
		var net decimal.Decimal
		var on day.Date
		if err := tx.QueryRow(ctx, `SELECT sum(amount), max(value_on) FROM accounts.movement WHERE account_id = $1 AND id >= $2 AND kind IN ('interest', 'tax') AND business_date = $3`, id, since(c.BusinessDate), c.BusinessDate).Scan(&net, &on); err != nil {
			return err
		}
		if _, err := m.passes(ctx, tx, c, h, all[*h.term.interestTo], net, on, "accounts.interest_out"); err != nil {
			return err
		}
	}
	return nil
}

// tells leaves a message for the client. It is sent after the night.
func (h *held) tells(ctx context.Context, tx pgx.Tx, kind string, fields map[string]string) error {
	// A message can be read by others, so it does not show the whole number.
	fields["account"] = h.number[max(len(h.number)-4, 0):]
	_, err := tx.Exec(ctx, `INSERT INTO accounts.tell (client_id, kind, fields) VALUES ($1, $2, $3)`, h.client, kind, fields)
	return err
}

// Tell hands over the next messages for clients. Each is sent once.
func Tell(ctx context.Context, tx pgx.Tx, limit int, send func(client uuid.UUID, kind string, fields map[string]string) error) (int, error) {
	rows, err := tx.Query(ctx, `DELETE FROM accounts.tell WHERE id IN (SELECT id FROM accounts.tell ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING client_id, kind, fields`, limit)
	if err != nil {
		return 0, err
	}
	type message struct {
		client uuid.UUID
		kind   string
		fields map[string]string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m message, err error) { return m, r.Scan(&m.client, &m.kind, &m.fields) })
	if err != nil {
		return 0, err
	}
	for _, m := range list {
		if err := send(m.client, m.kind, m.fields); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// Figures says what the client gets when the account ends today, and what at
// the end of the term. It books that and must be rolled back.
func (m *Module) Figures(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) (out coreapi.AccountEnding, err error) {
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return out, err
	}
	places := int32(h.terms.Currency.Decimals())
	write := func(on day.Date, balance, interest, tax, charges, all decimal.Decimal) coreapi.EndingFigures {
		return coreapi.EndingFigures{On: on, Balance: balance.StringFixed(places), Rate: h.terms.Rule.Bands[0].Rate.String(), Interest: interest.StringFixed(places), Tax: tax.StringFixed(places),
			Charges: charges.StringFixed(places), PaidOut: all.StringFixed(places)}
	}
	balance := h.Balance
	if h.term.runs() && h.term.status == coreapi.TermOpen {
		x, err := h.atEnd(ctx, tx, c.BusinessDate)
		if err != nil {
			return out, err
		}
		out.AtEnd = ptr(write(*h.term.until, balance, x.Interest, x.Tax, decimal.Zero, x.Balance))
	}
	out.Today = write(c.BusinessDate, balance, decimal.Zero, decimal.Zero, decimal.Zero, balance)
	err = m.windUp(ctx, tx, c, h)
	if why := refused(err); why != "" {
		out.WhyNot = &why
		return out, nil
	} else if err != nil {
		return out, err
	}
	out.Today = write(c.BusinessDate, balance, h.moved[coreapi.MoveInterest].Add(h.moved[coreapi.MoveOverdraft]), h.moved[coreapi.MoveTax].Neg(), h.moved[coreapi.MoveCharge].Add(h.moved[coreapi.MoveChargeTax]).Neg(), h.Balance)
	return out, nil
}

// atEnd counts a deposit until its end, as if every part came on its day. The
// interest is what is still to come.
func (h *held) atEnd(ctx context.Context, tx pgx.Tx, today day.Date) (p calculation.Posting, err error) {
	t := h.term
	paid := []calculation.Movement{{Date: *t.from, Amount: t.amount}}
	rule := h.terms.Rule
	rule.PaidOut = t.interestTo != nil
	if t.every > 0 {
		s, came, err := t.standing(ctx, tx, h.id, h.terms, today)
		if err != nil {
			return p, err
		}
		paid = came
		for _, x := range s.Parts {
			if open := t.amount.Sub(x.Paid); open.IsPositive() {
				paid = append(paid, calculation.Movement{Date: later(x.Due, today), Amount: open})
			}
		}
		out, err := tookOut(ctx, tx, h.id, *t.from)
		if err != nil {
			return p, err
		}
		paid = append(paid, out...)
	}
	list, err := []calculation.Posting(nil), error(nil)
	if start := h.start(*t.from); start == *t.from {
		list, err = calculation.Standing{Until: *t.until, Rule: rule}.Grow(start, paid, *t.until)
	} else {
		rows, wrong := earnings(ctx, tx, []uuid.UUID{h.id})
		if wrong != nil {
			return p, wrong
		}
		var opening decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM accounts.movement WHERE account_id = $1 AND id >= $2 AND kind = 'opening'`, h.id, since(start)).Scan(&opening); err != nil {
			return p, err
		}
		paid = slices.DeleteFunc(paid, func(m calculation.Movement) bool { return m.Date.Before(start) }) // the opening balance has it
		list, err = calculation.GoOn(rule, *t.from, start, *t.until, opening, h.brought(rows[h.id]), paid)
	}
	if err != nil {
		return p, err
	}
	p = calculation.Correction(nil, list)
	p.Balance = list[len(list)-1].Balance
	if rule.PaidOut {
		last := list[len(list)-1]
		p.Balance = p.Balance.Add(last.Interest).Sub(last.Tax)
	}
	var interest, tax decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount) FILTER (WHERE kind = 'interest'), 0), coalesce(-sum(amount) FILTER (WHERE kind = 'tax'), 0) FROM accounts.movement
		WHERE account_id = $1 AND id >= $2 AND value_on > $3`, h.id, since(*t.from), *t.from).Scan(&interest, &tax); err != nil {
		return p, err
	}
	p.Interest, p.Tax = p.Interest.Sub(interest), p.Tax.Sub(tax)
	return p, nil
}

func later(a, b day.Date) day.Date {
	if a.Before(b) {
		return b
	}
	return a
}

func tookOut(ctx context.Context, q database.Querier, id uuid.UUID, from day.Date) ([]calculation.Movement, error) {
	rows, err := q.Query(ctx, `SELECT value_on, amount FROM accounts.movement m WHERE account_id = $1 AND id >= $2 AND value_on >= $3 AND kind IN ('withdrawal', 'charge', 'charge_tax') AND undoes IS NULL
		AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)`, id, since(from), from)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m calculation.Movement, err error) { return m, r.Scan(&m.Date, &m.Amount) })
}
