package accounts

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// noted writes an audit line for something about an account that is no change
// of the account itself.
func (h *held) noted(ctx context.Context, tx pgx.Tx, c change.Record, was, is map[string]any) error {
	who, err := clients.Shorts(ctx, tx, []uuid.UUID{h.client})
	if err != nil {
		return err
	}
	line := audit.Line{Record: Record, ID: h.id, Office: h.office}
	for _, x := range []struct {
		from map[string]any
		to   *any
	}{{was, &line.Old}, {is, &line.New}} {
		if x.from != nil {
			x.from["name"], x.from["number"] = who[h.client].Name, h.number
			*x.to = x.from
		}
	}
	return audit.Changed(ctx, tx, c, line)
}

func (h *held) stopText(s stop) map[string]any {
	out := map[string]any{"stop": s.what, "source": s.source, "reason": s.reason, "from": s.from}
	if s.amount != nil {
		out["amount"] = h.money(*s.amount)
	}
	if s.until != nil {
		out["until"] = *s.until
	}
	return out
}

// Stop blocks an account or holds some of its money. The branch does it for a
// client, the compliance office for a court or an authority.
func (m *Module) Stop(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, source coreapi.StopSource, in coreapi.AccountStopInput) (int, error) {
	if err := errors.Join(record.NewID(item, 0), record.Texts(map[string]*string{"reason": &in.Reason})); err != nil {
		return 0, err
	}
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return 0, err
	}
	if h.over() {
		return 0, errOver
	}
	s := stop{id: item, account: id, source: source, what: in.What, reason: in.Reason, from: c.BusinessDate, until: in.UntilOn}
	switch {
	case in.What == coreapi.StopAmount && in.Amount == nil:
		return 0, httpapi.Wrong("amount", "field_missing", "say how much is held")
	case in.What != coreapi.StopAmount && in.Amount != nil:
		return 0, httpapi.Wrong("amount", "field_wrong", "only a hold has an amount")
	case in.UntilOn != nil && in.UntilOn.Before(c.BusinessDate):
		return 0, httpapi.Wrong("until_on", "date_passed", "this day is over")
	case in.Amount != nil:
		d, err := h.positive("amount", *in.Amount)
		if err != nil {
			return 0, err
		}
		// An order can hold more than there is, also what comes in later.
		if source != coreapi.StopOrder && h.available().LessThan(d) {
			return 0, ledger.ErrNotEnough
		}
		s.amount = &d
	}
	return 1, h.stop(ctx, tx, c, s)
}

func (h *held) stop(ctx context.Context, tx pgx.Tx, c change.Record, s stop) error {
	done, err := tx.Exec(ctx, `INSERT INTO accounts.stop (id, account_id, source, what, amount, reason, about_id, from_on, until_on, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
		s.id, h.id, s.source, s.what, s.amount, s.reason, s.about, s.from, s.until, c.ID)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return record.Changed
	}
	h.stops = append(h.stops, s)
	return errors.Join(h.settle(ctx, tx, h.Balance), h.noted(ctx, tx, c, nil, h.stopText(s)))
}

// EndStop lets an account go. Who set a stop also ends it: the branch cannot
// end the order of a court.
func (m *Module) EndStop(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, order bool, in coreapi.AccountStopEnd) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return 0, err
	}
	n := slices.IndexFunc(h.stops, func(s stop) bool { return s.id == item })
	if n < 0 {
		return 0, record.NotFound
	}
	switch source := h.stops[n].source; {
	case order != (source == coreapi.StopOrder):
		return 0, problem("other_source", "who blocked this account also ends the block")
	case source == coreapi.StopLoan || source == coreapi.StopPayment || source == coreapi.StopDeath:
		return 0, problem("ends_by_itself", "this ends with the loan, the payment or the death that it is for")
	}
	return 2, h.endStop(ctx, tx, c, item, in.Reason)
}

func (h *held) endStop(ctx context.Context, tx pgx.Tx, c change.Record, item uuid.UUID, reason string) error {
	n := slices.IndexFunc(h.stops, func(s stop) bool { return s.id == item })
	s := h.stops[n]
	if _, err := tx.Exec(ctx, `UPDATE accounts.stop SET ended_on = $2, end_reason = $3 WHERE id = $1`, item, c.BusinessDate, reason); err != nil {
		return err
	}
	h.stops = slices.Delete(h.stops, n, n+1)
	was, is := h.stopText(s), h.stopText(s)
	is["ended on"], is["reason of the end"] = c.BusinessDate, reason
	return errors.Join(h.settle(ctx, tx, h.Balance), h.noted(ctx, tx, c, was, is))
}

// People says who owns an account and who signs. When a child is old enough,
// the account goes to the child, who is a client then.
func (m *Module) People(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountPeopleInput) (int, error) {
	h, err := one(ctx, tx, c, id, &in.Version)
	if err != nil {
		return 0, err
	}
	if h.over() {
		return 0, errOver
	}
	was, err := peopleOf(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if in.ClientId != nil && *in.ClientId != h.client {
		if !h.grown(h.terms, c.BusinessDate) {
			return 0, httpapi.Wrong("client_id", "owner_stays", "an account goes to another client only when its child is old enough")
		}
		who, err := holder(ctx, tx, *in.ClientId)
		if err != nil {
			return 0, err
		}
		if who.Status != coreapi.ClientActive || who.BornOn == nil || *who.BornOn != h.details.Child.BornOn {
			return 0, httpapi.Wrong("client_id", "not_the_child", "this is not an active client with the birth date of the child")
		}
		h.client, h.details.Child = *in.ClientId, nil
	}
	who, err := clients.Shorts(ctx, tx, []uuid.UUID{h.client})
	if err != nil {
		return 0, err
	}
	if err := belong(ctx, tx, h.terms, c.BusinessDate, h.client, in.People, was); err != nil {
		return 0, err
	}
	people := asPeople(in.People)
	if err := h.rule(who[h.client].Kind, &in.Signing, in.AllAbove, people); err != nil {
		return 0, err
	}
	same := func(a, b person) bool { return a.client == b.client && a.role == b.role }
	fresh := []person{}
	for _, p := range people {
		if !slices.ContainsFunc(was, func(w person) bool { return same(w, p) }) {
			fresh = append(fresh, p)
		}
	}
	return h.save(ctx, tx, c, func() error {
		for _, w := range was {
			if slices.ContainsFunc(people, func(p person) bool { return same(w, p) }) {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts.person SET until_on = $3 WHERE account_id = $1 AND client_id = $2 AND until_on IS NULL`, id, w.client, c.BusinessDate); err != nil {
				return err
			}
		}
		return h.join(ctx, tx, c, c.BusinessDate, fresh)
	})
}

// Overdraft says how far an account may go below zero.
func (m *Module) Overdraft(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountOverdraftInput) (int, error) {
	h, err := one(ctx, tx, c, id, &in.Version)
	if err != nil {
		return 0, err
	}
	if h.over() {
		return 0, errOver
	}
	before := h.overdraft
	if h.overdraft, err = h.lend(in.Amount); err != nil {
		return 0, err
	}
	if h.overdraft.Equal(before) {
		return 0, httpapi.Wrong("amount", "same", "nothing would change")
	}
	if in.Reason != nil {
		if err := record.Texts(map[string]*string{"reason": in.Reason}); err != nil {
			return 0, err
		}
	}
	h.reason = in.Reason
	if err := ledger.Moves(ctx, tx, c, h.currency, h.overdraft); err != nil {
		return 0, err
	}
	version, err := h.save(ctx, tx, c, func() error { return h.settle(ctx, tx, h.Balance) })
	if err != nil || !h.overdraft.GreaterThan(before) || h.status == coreapi.AccountPending {
		return version, err
	}
	for _, ch := range h.terms.Charges {
		if ch.When == "overdraft" {
			if err := h.owe(ctx, tx, c, ch, h.overdraft, false); err != nil {
				return 0, err
			}
		}
	}
	return version, h.payDues(ctx, tx, c)
}

// Assign says who looks after an account.
func (m *Module) Assign(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountStaffInput) (int, error) {
	h, err := one(ctx, tx, c, id, &in.Version)
	if err != nil {
		return 0, err
	}
	if h.over() {
		return 0, errOver
	}
	if value(h.staff) == value(in.StaffId) {
		return 0, httpapi.Wrong("staff_id", "same", "nothing would change")
	}
	if in.StaffId != nil {
		if err := organisation.OfficerFor(ctx, tx, "staff_id", *in.StaffId, h.office); err != nil {
			return 0, err
		}
	}
	h.staff = in.StaffId
	return h.save(ctx, tx, c, nil)
}

// Status closes an account, withdraws one that never began, wakes one up, or
// gives back money that nobody claimed for years.
func (m *Module) Status(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountStatusInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	if in.What != coreapi.CloseAccount && (in.ToId != nil || in.PaymentTypeId != nil) {
		return 0, httpapi.Wrong("to_id", "field_wrong", "only an account that closes pays out")
	}
	if in.What == coreapi.CloseAccount {
		return m.close(ctx, tx, c, id, in)
	}
	h, err := one(ctx, tx, c, id, &in.Version)
	if err != nil {
		return 0, err
	}
	need := map[coreapi.AccountStatusInputWhat]coreapi.AccountStatus{coreapi.WithdrawAccount: coreapi.AccountPending, coreapi.WakeAccount: coreapi.AccountDormant, coreapi.ClaimAccount: coreapi.AccountUnclaimed}[in.What]
	if h.status != need {
		return 0, httpapi.Wrong("what", "status_wrong", "this does not fit the state of the account")
	}
	h.reason = &in.Reason
	if in.What != coreapi.WithdrawAccount {
		paper, err := h.shown(ctx, tx, c.BusinessDate, in)
		if err != nil {
			return 0, err
		}
		text := in.Reason + " (" + paper + ")"
		h.reason = &text
	}
	if in.What == coreapi.WithdrawAccount {
		h.status, h.closedOn = coreapi.AccountWithdrawn, &c.BusinessDate
		return h.save(ctx, tx, c, func() error {
			if h.term != nil {
				h.term.status, h.term.ended = coreapi.TermWithdrawn, &c.BusinessDate
				if err := h.writeTerm(ctx, tx); err != nil {
					return err
				}
			}
			return h.ends(ctx, tx, c)
		})
	}
	if in.What == coreapi.ClaimAccount {
		err := h.claimed(ctx, tx, c, in.Reason)
		return h.version, err
	}
	h.status, h.usedOn = coreapi.AccountActive, c.BusinessDate
	return h.save(ctx, tx, c, nil)
}

// claimed brings the money back that nobody wanted for years.
func (h *held) claimed(ctx context.Context, tx pgx.Tx, c change.Record, note string) error {
	h.status, h.usedOn = coreapi.AccountActive, c.BusinessDate
	back := h.unclaimed
	h.unclaimed = decimal.Zero
	if err := ledger.Moves(ctx, tx, c, h.currency, back); err != nil {
		return err
	}
	if h.terms.Books.Unclaimed == uuid.Nil {
		return problem("no_unclaimed", "the product has no account for unclaimed money any more")
	}
	_, err := h.save(ctx, tx, c, func() error {
		if _, err := tx.Exec(ctx, `INSERT INTO accounts.interest (account_id, began, through) VALUES ($1, $2, $2)`, h.id, c.BusinessDate); err != nil {
			return err
		}
		b := booking{source: "accounts.claimed", about: h.id, office: h.office, note: note}
		b.move(move{h: h, kind: coreapi.MoveUnclaimed, amount: back})
		b.put(h.terms.Currency, h.office, h.terms.Books.Unclaimed, back.Neg())
		_, err := b.book(ctx, tx, c)
		return err
	})
	return err
}

// ends is what goes with an account that is over.
func (h *held) ends(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if _, err := tx.Exec(ctx, `DELETE FROM accounts.interest WHERE account_id = $1`, h.id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts.stop SET ended_on = $2, end_reason = 'The account is over' WHERE account_id = $1 AND ended_on IS NULL`, h.id, c.BusinessDate); err != nil {
		return err
	}
	for _, sql := range []string{
		`UPDATE accounts.standing SET status = 'ended', reason = 'The account is over' WHERE (account_id = $1 OR to_id = $1) AND status = 'active' AND $2::date IS NOT NULL`,
		`UPDATE accounts.payment_order SET ended_on = $2, reason = 'The account is over' WHERE account_id = $1 AND ended_on IS NULL`,
		`UPDATE accounts.notice SET ended_on = $2, reason = 'The account is over' WHERE account_id = $1 AND ended_on IS NULL`,
	} {
		if _, err := tx.Exec(ctx, sql, h.id, c.BusinessDate); err != nil {
			return err
		}
	}
	return ledger.CloseCustomer(ctx, tx, h.id)
}

// close pays the interest until today, takes what the client owes, and pays
// out the rest.
func (m *Module) close(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountStatusInput) (int, error) {
	ids := []uuid.UUID{id}
	if in.ToId != nil {
		if *in.ToId == id {
			return 0, small("to_id", "choose another account")
		}
		ids = append(ids, *in.ToId)
	}
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return 0, err
	}
	h := all[id]
	if err := reach.Check(ctx, h.office); err != nil {
		return 0, err
	}
	if h.version != in.Version {
		return 0, record.Changed
	}
	if err := m.windUp(ctx, tx, c, h); err != nil {
		return 0, err
	}
	var owes bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM accounts.due WHERE account_id = $1 AND status = 'open')`, id).Scan(&owes); err != nil {
		return 0, err
	}
	if owes || h.Balance.IsNegative() {
		return 0, problem("account_owes", "the client still owes something here: pay it in first, or let the client off the charges")
	}
	if err := h.signed(ctx, tx, h.Balance, in.SignedBy); err != nil {
		return 0, err
	}
	left := h.Balance
	if left.IsPositive() {
		b := booking{source: "accounts.closing", about: id, office: h.office, note: in.Reason, uses: h.uses}
		var p Payment
		switch {
		case (in.ToId != nil) == (in.PaymentTypeId != nil):
			return 0, httpapi.Wrong("to_id", "field_missing", "say where the rest of "+h.money(left)+" goes: to another account, or how it is paid out")
		case in.ToId != nil:
			to := all[*in.ToId]
			if to.currency != h.currency {
				return 0, small("to_id", "this account has another currency")
			}
			p = h.sends(to, left)
			b.move(move{h: h, kind: coreapi.MoveTransfer, amount: left.Neg()})
			if err := m.enters(ctx, tx, c, &b, to, left); err != nil {
				return 0, err
			}
		default:
			p = h.payment(coreapi.MoveWithdrawal, left.Neg(), *in.PaymentTypeId)
			place, err := m.way(ctx, tx, c, h, &p)
			if err != nil {
				return 0, err
			}
			b.way = in.PaymentTypeId
			b.put(h.terms.Currency, h.office, place, left)
			b.move(move{h: h, kind: coreapi.MoveWithdrawal, amount: left.Neg()})
		}
		if _, err := m.pay(reach.Without(ctx), tx, c, &b, h, p, "paid out at the end"); err != nil {
			return 0, err
		}
	}
	h.status, h.closedOn, h.usedOn, h.reason = coreapi.AccountClosed, &c.BusinessDate, c.BusinessDate, &in.Reason
	return h.save(ctx, tx, c, func() error {
		if h.term != nil {
			if err := h.writeTerm(ctx, tx); err != nil {
				return err
			}
		}
		return h.ends(ctx, tx, c)
	})
}

// windUp does what comes before an account can end: the interest until today,
// and what closing costs.
func (m *Module) windUp(ctx context.Context, tx pgx.Tx, c change.Record, h *held) error {
	if err := h.usable(c.BusinessDate); err != nil {
		return err
	}
	if n := slices.IndexFunc(h.stops, func(s stop) bool { return s.source == coreapi.StopLoan }); n >= 0 {
		return problem("held_for_loan", h.stops[n].reason+" holds "+h.money(value(h.stops[n].amount))+" of this account until it ends")
	}
	if err := m.needed(ctx, tx, h); err != nil {
		return err
	}
	if len(h.stops) > 0 {
		return problem("account_held", "something still holds this account; end that first")
	}
	switch {
	case h.term.runs():
		if err := h.endsEarly(ctx, tx, c); err != nil {
			return err
		}
	case h.term == nil:
		if h.terms.Type.Withdraw != "goal" { // who gives up a goal gets the money
			if err := h.free(c.BusinessDate); err != nil {
				return err
			}
		}
		uses, err := h.noticed(ctx, tx, c.BusinessDate, h.Balance)
		if err != nil {
			return err
		}
		h.uses = uses
		if err := h.settleInterest(ctx, tx, c, false); err != nil {
			return err
		}
	}
	return h.closingCharges(ctx, tx, c)
}

func (h *held) closingCharges(ctx context.Context, tx pgx.Tx, c change.Record) error {
	for _, ch := range h.terms.Charges {
		if ch.When == "closing" {
			if err := h.owe(ctx, tx, c, ch, h.Balance, false); err != nil {
				return err
			}
		}
	}
	h.overdraft = decimal.Zero // from here on only what is there counts
	h.terms.BalanceLeast = decimal.Zero
	return h.payDues(ctx, tx, c)
}

// Join makes the accounts go along with their clients.
func (m *Module) Join(c *clients.Module) {
	c.Holds = append(c.Holds, func(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error) {
		list, err := read(ctx, q, `WHERE a.client_id = $1 AND a.status NOT IN ('closed', 'withdrawn') ORDER BY a.id LIMIT 5`, client)
		var out []string
		for _, a := range list {
			out = append(out, "account "+a.number+" is open")
		}
		if err != nil {
			return nil, err
		}
		with, err := read(ctx, q, `WHERE a.status NOT IN ('closed', 'withdrawn') AND a.id IN (SELECT account_id FROM accounts.person WHERE client_id = $1 AND until_on IS NULL) ORDER BY a.id LIMIT 5`, client)
		for _, a := range with {
			out = append(out, "the client owns account "+a.number+" together with others or signs for it")
		}
		return out, err
	})
	each := func(ctx context.Context, tx pgx.Tx, r change.Record, client uuid.UUID, do func(h *held) (bool, error)) error {
		rows, err := tx.Query(ctx, `SELECT id FROM accounts.account WHERE client_id = $1 AND status NOT IN ('closed', 'withdrawn')`, client)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil || len(ids) == 0 {
			return err
		}
		all, err := hold(ctx, tx, r.BusinessDate, terms{}, ids...)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if goes, err := do(all[id]); err != nil || !goes {
				if err != nil {
					return err
				}
				continue
			}
			if _, err := all[id].save(ctx, tx, r, nil); err != nil {
				return err
			}
		}
		return nil
	}
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, w clients.Way) error {
		return each(ctx, tx, r, client, func(h *held) (bool, error) {
			if h.office == w.To {
				return false, nil
			}
			h.office, h.staff = w.To, w.Staff
			return true, ledger.MoveCustomer(ctx, tx, r, h.id, w.To)
		})
	})
	c.Assigned = append(c.Assigned, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, from, to *uuid.UUID) error {
		return each(ctx, tx, r, client, func(h *held) (bool, error) {
			// Somebody else who looks after one account of the client stays.
			if value(h.staff) != value(from) || value(from) == value(to) {
				return false, nil
			}
			h.staff = to
			return true, nil
		})
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, r change.Record, from, to uuid.UUID) error {
		if _, err := tx.Exec(ctx, `UPDATE accounts.account SET client_id = $2 WHERE client_id = $1`, from, to); err != nil {
			return err
		}
		// Who already belongs to an account is not named there twice.
		if _, err := tx.Exec(ctx, `UPDATE accounts.person p SET until_on = greatest(from_on, $3) WHERE client_id = $1 AND until_on IS NULL
			AND (EXISTS (SELECT FROM accounts.person o WHERE o.account_id = p.account_id AND o.client_id = $2 AND o.until_on IS NULL)
				OR EXISTS (SELECT FROM accounts.account a WHERE a.id = p.account_id AND a.client_id = $2))`, from, to, r.BusinessDate); err != nil {
			return err
		}
		for _, sql := range []string{
			`UPDATE accounts.person SET client_id = $2 WHERE client_id = $1`,
			`DELETE FROM accounts.signature s WHERE client_id = $1 AND EXISTS (SELECT FROM accounts.signature o WHERE o.order_id = s.order_id AND o.client_id = $2)`,
			`UPDATE accounts.signature SET client_id = $2 WHERE client_id = $1`,
			`UPDATE accounts.standing SET signed_by = array_replace(signed_by, $1, $2) WHERE $1 = ANY(signed_by) AND status = 'active'`,
		} {
			if _, err := tx.Exec(ctx, sql, from, to); err != nil {
				return err
			}
		}
		return nil
	})
}
