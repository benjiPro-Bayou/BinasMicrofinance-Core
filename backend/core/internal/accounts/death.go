package accounts

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
)

const ownerDied = "An owner of the account died"

var errNoDeath = problem("account_not_of_death", "this account does not wait because of this death")

// died gives the stop of a death. Without it nothing is done for a family.
func (h *held) died(about uuid.UUID) (uuid.UUID, bool) {
	n := slices.IndexFunc(h.stops, func(s stop) bool {
		return s.source == coreapi.StopDeath && (about == uuid.Nil || value(s.about) == about)
	})
	if n < 0 {
		return uuid.Nil, false
	}
	return h.stops[n].id, true
}

// owned gives the accounts that a client owns, alone or with others, and are
// not over.
const owned = `a.status NOT IN ('closed', 'withdrawn') AND (a.client_id = $1 OR a.id IN (SELECT account_id FROM accounts.person WHERE client_id = $1 AND role = 'owner' AND until_on IS NULL))`

// Died stops the accounts of a client who died. Money can come in and none
// goes out, and charges since the day of the death are given back. Who only
// signed for somebody does not sign any more. about is the case of the death.
func (m *Module) Died(ctx context.Context, tx pgx.Tx, c change.Record, client, about uuid.UUID, on day.Date) error {
	ctx = reach.Without(ctx)
	mine, err := ids(ctx, tx, `SELECT a.id FROM accounts.account a WHERE `+owned+` ORDER BY a.id`, client)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts.person SET until_on = greatest(from_on, $2) WHERE client_id = $1 AND role = 'signer' AND until_on IS NULL`, client, c.BusinessDate); err != nil || len(mine) == 0 {
		return err
	}
	if err := m.uncharge(ctx, tx, c, mine, on); err != nil {
		return err
	}
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, mine...)
	if err != nil {
		return err
	}
	for _, id := range mine {
		h := all[id]
		item, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := h.stop(ctx, tx, c, stop{id: item, account: id, source: coreapi.StopDeath, what: coreapi.StopDebit, reason: ownerDied, about: &about, from: c.BusinessDate}); err != nil {
			return err
		}
		for _, sql := range []string{
			`UPDATE accounts.standing SET status = 'ended', reason = $2 WHERE account_id = $1 AND status = 'active' AND $3::date IS NOT NULL`,
			`UPDATE accounts.payment_order SET ended_on = $3, reason = $2 WHERE account_id = $1 AND ended_on IS NULL`,
			`UPDATE accounts.notice SET ended_on = $3, reason = $2 WHERE account_id = $1 AND ended_on IS NULL`,
		} {
			if _, err := tx.Exec(ctx, sql, id, ownerDied, c.BusinessDate); err != nil {
				return err
			}
		}
		// A deposit goes on until its end, and not once more.
		if h.term != nil && (h.term.runs() || h.term.status == coreapi.TermPending) && h.term.onEnd != coreapi.EndPayOut {
			h.term.onEnd, h.term.to = coreapi.EndPayOut, nil
			if err := h.writeTerm(ctx, tx); err != nil {
				return err
			}
		}
	}
	return nil
}

// uncharge gives back the charges since the day of the death, and nobody asks
// for those that wait.
func (m *Module) uncharge(ctx context.Context, tx pgx.Tx, c change.Record, mine []uuid.UUID, on day.Date) error {
	paid, err := ids(ctx, tx, `SELECT DISTINCT d.entry_id FROM accounts.due d JOIN accounts.account a ON a.id = d.account_id WHERE d.account_id = ANY($1) AND d.due_on >= $2 AND d.status = 'paid' AND a.status <> 'unclaimed' ORDER BY 1`, mine, on)
	if err != nil {
		return err
	}
	for _, entry := range paid {
		if _, err := m.undoSince(ctx, tx, c, entry, ownerDied, on, coreapi.MoveCharge, coreapi.MoveChargeTax); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE accounts.due SET status = 'waived', ended_on = $3, note = $4 WHERE account_id = ANY($1) AND due_on >= $2 AND status = 'open'`, mine, on, c.BusinessDate, ownerDied)
	return err
}

// Lives takes the stops of a death away, because the client lives. Orders that
// ended with them are written again by the client.
func (m *Module) Lives(ctx context.Context, tx pgx.Tx, c change.Record, client, about uuid.UUID, written day.Date) error {
	ctx = reach.Without(ctx)
	mine, err := ids(ctx, tx, `SELECT DISTINCT account_id FROM accounts.stop WHERE source = 'death' AND about_id = $1 AND ended_on IS NULL ORDER BY 1`, about)
	if err != nil {
		return err
	}
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, mine...)
	if err != nil {
		return err
	}
	for _, id := range mine {
		item, _ := all[id].died(about)
		if err := all[id].endStop(ctx, tx, c, item, "The client lives"); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE accounts.person p SET until_on = NULL FROM accounts.account a WHERE a.id = p.account_id AND a.status NOT IN ('closed', 'withdrawn') AND p.client_id = $1 AND p.role = 'signer' AND p.until_on = $2 AND a.client_id <> $1
		AND NOT EXISTS (SELECT FROM accounts.person o WHERE o.account_id = p.account_id AND o.client_id = $1 AND o.until_on IS NULL)`, client, written)
	return err
}

// living gives the owners of an account beside one.
func (h *held) living(ctx context.Context, q database.Querier, gone uuid.UUID) ([]uuid.UUID, error) {
	people, err := peopleOf(ctx, q, h.id)
	if err != nil {
		return nil, err
	}
	all := []uuid.UUID{h.client}
	for _, p := range people {
		if p.role == coreapi.RoleOwner {
			all = append(all, p.client)
		}
	}
	who, err := clients.Shorts(ctx, q, all)
	return slices.DeleteFunc(all, func(id uuid.UUID) bool { return id == gone || who[id].Status != coreapi.ClientActive }), err
}

// Inherit closes an account of a client who died and gives everything on it to
// an account of the family. Rules that are agreements with the client, such as
// a notice, a locked time or a cost for the early end, count for nobody now.
func (m *Module) Inherit(ctx context.Context, tx pgx.Tx, c change.Record, client, about, id, to uuid.UUID, note string) error {
	if to == id {
		return small("to_id", "choose another account")
	}
	ctx = reach.Without(ctx)
	list := []uuid.UUID{id, to}
	slices.SortFunc(list, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, list...)
	if err != nil {
		return err
	}
	h, heir := all[id], all[to]
	item, there := h.died(about)
	if !there {
		return errNoDeath
	}
	others, err := h.living(ctx, tx, client)
	if err != nil {
		return err
	}
	switch {
	case len(others) > 0:
		return problem("other_owner", "somebody else owns this account too, who goes on with it")
	case len(h.stops) > 1:
		return problem("account_held", "something still holds this account; end that first")
	case h.status == coreapi.AccountPending:
		return errPending
	case heir.client == client || heir.kind != coreapi.AccountSavings || heir.status != coreapi.AccountActive && heir.status != coreapi.AccountPending: // a new one begins with this money
		return small("to_id", "choose a savings account of somebody who inherits that is in use")
	case heir.currency != h.currency:
		return small("to_id", "this account has another currency")
	}
	if err := h.endStop(ctx, tx, c, item, "The family gets the money"); err != nil {
		return err
	}
	switch h.status {
	case coreapi.AccountDormant:
		h.status = coreapi.AccountActive // the family came
		if _, err := h.save(ctx, tx, c, nil); err != nil {
			return err
		}
	case coreapi.AccountUnclaimed:
		if err := h.claimed(ctx, tx, c, note); err != nil {
			return err
		}
	}
	if h.term == nil || h.term.status == coreapi.TermOpen {
		if err := h.settleInterest(ctx, tx, c, false); err != nil {
			return err
		}
	}
	if h.term.runs() {
		h.term.status, h.term.ended, h.term.look = coreapi.TermEarly, &c.BusinessDate, nil
	}
	h.overdraft, h.terms.BalanceLeast = decimal.Zero, decimal.Zero
	if err := h.payDues(ctx, tx, c); err != nil {
		return err
	}
	var owes bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM accounts.due WHERE account_id = $1 AND status = 'open')`, id).Scan(&owes); err != nil {
		return err
	}
	if owes || h.Balance.IsNegative() {
		return problem("account_owes", "the client still owes something here: pay it in first, or let the client off the charges")
	}
	left := h.Balance
	if left.IsPositive() {
		b := booking{source: "accounts.inheritance", about: id, office: h.office, note: note}
		b.move(move{h: h, kind: coreapi.MoveTransfer, amount: left.Neg()})
		// The institution must hand it over, so the other account can hold more
		// than its rules allow.
		if err := heir.open(ctx, tx, c.BusinessDate, left); err != nil {
			return err
		}
		if err := heir.arrives(ctx, tx, c, &b, move{h: heir, kind: coreapi.MoveTransfer, amount: left}); err != nil {
			return err
		}
		if err := ledger.Moves(ctx, tx, c, h.currency, left); err != nil {
			return err
		}
		if b.receipt, err = receipt(ctx, tx, c, h.office); err != nil {
			return err
		}
		if _, err := b.book(ctx, tx, c); err != nil {
			return err
		}
		if err := b.told(ctx, tx, c, "paid out to the family"); err != nil {
			return err
		}
	}
	h.status, h.closedOn, h.usedOn, h.reason = coreapi.AccountClosed, &c.BusinessDate, c.BusinessDate, ptr("The owner died and the family got the money")
	_, err = h.save(ctx, tx, c, func() error {
		if h.term != nil {
			if err := h.writeTerm(ctx, tx); err != nil {
				return err
			}
		}
		return h.ends(ctx, tx, c)
	})
	return err
}

// GoesOn gives an account that several people own to one who lives. The others
// stay as they are.
func (m *Module) GoesOn(ctx context.Context, tx pgx.Tx, c change.Record, client, about, id, owner uuid.UUID) error {
	ctx = reach.Without(ctx)
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, id)
	if err != nil {
		return err
	}
	h := all[id]
	item, there := h.died(about)
	if !there {
		return errNoDeath
	}
	others, err := h.living(ctx, tx, client)
	if err != nil {
		return err
	}
	if !slices.Contains(others, owner) || h.client != client && owner != h.client {
		return httpapi.Wrong("client_id", "owner_wrong", "choose somebody who owns this account already and is an active client")
	}
	if err := h.endStop(ctx, tx, c, item, "Another owner goes on with the account"); err != nil {
		return err
	}
	who, err := clients.Shorts(ctx, tx, []uuid.UUID{owner})
	if err != nil {
		return err
	}
	h.client = owner
	if home := who[owner].Office; home != h.office {
		h.office, h.staff = home, nil
		if err := ledger.MoveCustomer(ctx, tx, c, h.id, home); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts.person SET until_on = greatest(from_on, $3) WHERE account_id = $1 AND client_id = ANY($2) AND until_on IS NULL`, id, []uuid.UUID{client, owner}, c.BusinessDate); err != nil {
		return err
	}
	able, err := h.able(ctx, tx)
	if err != nil {
		return err
	}
	if h.signing == coreapi.SignTwo && len(able) < 2 {
		h.signing = coreapi.SignAny
	}
	_, err = h.save(ctx, tx, c, nil)
	return err
}

// OnlyOf says whether an account is for savings and only one client owns it,
// and gives its number.
func OnlyOf(ctx context.Context, q database.Querier, id, client uuid.UUID) (bool, string, error) {
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil || len(list) == 0 {
		return false, "", err
	}
	people, err := peopleOf(ctx, q, id)
	a := list[0]
	return a.client == client && a.kind == coreapi.AccountSavings && !a.over() && !slices.ContainsFunc(people, func(p person) bool { return p.role == coreapi.RoleOwner }), a.number, err
}

// OfDeath is an account of a client who died.
type OfDeath struct {
	Account coreapi.Account
	Owners  []uuid.UUID // the others
	Out     string      // taken out between the death and the day somebody told us
}

// OfClient gives the accounts that a client owns, with what was taken out from
// a day on until something was written down.
func OfClient(ctx context.Context, q database.Querier, client, written uuid.UUID, on day.Date) ([]OfDeath, error) {
	list, err := read(ctx, q, `WHERE `+owned+` ORDER BY a.id LIMIT 200`, client)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	full, err := look(ctx, q, list, today)
	if err != nil {
		return nil, err
	}
	items, err := show(ctx, q, full)
	if err != nil {
		return nil, err
	}
	var out []OfDeath
	for n, a := range list {
		x := OfDeath{Account: items[n]}
		people, err := peopleOf(ctx, q, a.id)
		if err != nil {
			return nil, err
		}
		if a.client != client {
			x.Owners = append(x.Owners, a.client)
		}
		for _, p := range people {
			if p.role == coreapi.RoleOwner && p.client != client {
				x.Owners = append(x.Owners, p.client)
			}
		}
		var sum decimal.Decimal
		if err := q.QueryRow(ctx, `SELECT coalesce(-sum(m.amount), 0) FROM accounts.movement m WHERE m.account_id = $1 AND m.id < $2 AND m.id >= $4 AND m.business_date >= $3 AND m.amount < 0 AND m.kind IN ('withdrawal', 'transfer') AND m.undoes IS NULL
			AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)`, a.id, written, on, since(on)).Scan(&sum); err != nil {
			return nil, err
		}
		x.Out = full[n].text(sum)
		out = append(out, x)
	}
	return out, nil
}
