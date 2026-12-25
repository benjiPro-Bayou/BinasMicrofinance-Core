package accounts

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// notice is money that the client wants after the days of notice.
type notice struct {
	id           uuid.UUID
	amount, used decimal.Decimal
	given, free  day.Date
	ended        *day.Date
	reason       *string
}

func notices(ctx context.Context, q database.Querier, rest string, args ...any) ([]notice, error) {
	rows, err := q.Query(ctx, `SELECT n.id, n.amount, coalesce((SELECT sum(u.amount) FROM accounts.notice_use u WHERE u.notice_id = n.id AND NOT EXISTS (SELECT FROM accounts.undone x WHERE x.entry_id = u.entry_id)), 0),
		n.given_on, n.free_on, n.ended_on, n.reason FROM accounts.notice n `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n notice, err error) {
		return n, r.Scan(&n.id, &n.amount, &n.used, &n.given, &n.free, &n.ended, &n.reason)
	})
}

// noticeUse is the part of a notice that a payment uses.
type noticeUse struct {
	notice uuid.UUID
	amount decimal.Decimal
}

// noticed finds the notices for an amount, the oldest first.
func (h *held) noticed(ctx context.Context, tx pgx.Tx, today day.Date, amount decimal.Decimal) (out []noticeUse, err error) {
	if h.term != nil || h.terms.Type.Withdraw != "notice" {
		return nil, nil
	}
	list, err := notices(ctx, tx, `WHERE n.account_id = $1 AND n.ended_on IS NULL AND n.free_on <= $2 ORDER BY n.free_on, n.id`, h.id, today)
	if err != nil {
		return nil, err
	}
	free, left := decimal.Zero, amount
	for _, n := range list {
		open := n.amount.Sub(n.used)
		free = free.Add(open)
		if part := decimal.Min(open, left); part.IsPositive() {
			out, left = append(out, noticeUse{n.id, part}), left.Sub(part)
		}
	}
	if left.IsPositive() {
		return nil, problem("notice_needed", fmt.Sprintf("this account needs a notice of %d days; now %s is free", h.terms.Type.NoticeDays, h.money(free)))
	}
	return out, nil
}

// GiveNotice writes down that the client wants money later.
func (m *Module) GiveNotice(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountNoticeInput) (int, error) {
	h, amount, err := m.item(ctx, tx, c, id, item, in.Amount)
	if err != nil {
		return 0, err
	}
	if h.term != nil || h.terms.Type.Withdraw != "notice" {
		return 0, problem("no_notice", "this account needs no notice")
	}
	if amount.GreaterThan(h.Balance) {
		return 0, httpapi.Wrong("amount", "too_much", "the balance is "+h.money(h.Balance))
	}
	free := c.BusinessDate.Add(h.terms.Type.NoticeDays)
	if _, err := tx.Exec(ctx, `INSERT INTO accounts.notice (id, account_id, amount, given_on, free_on, change_id) VALUES ($1, $2, $3, $4, $5, $6)`, item, id, amount, c.BusinessDate, free, c.ID); err != nil {
		return 0, err
	}
	return h.version, h.noted(ctx, tx, c, nil, map[string]any{"notice": h.money(amount), "free on": free})
}

// item begins something new that belongs to an account in use.
func (m *Module) item(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, amount string) (*held, decimal.Decimal, error) {
	if err := record.NewID(item, 0); err != nil {
		return nil, decimal.Zero, err
	}
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return nil, decimal.Zero, err
	}
	d, err := h.positive("amount", amount)
	if err != nil {
		return nil, d, err
	}
	return h, d, h.usable(c.BusinessDate)
}

// EndNotice takes back a notice.
func (m *Module) EndNotice(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountStopEnd) (int, error) {
	return m.endItem(ctx, tx, c, id, item, in, "notice", `UPDATE accounts.notice SET ended_on = $3, reason = $4 WHERE id = $1 AND account_id = $2 AND ended_on IS NULL`)
}

func (m *Module) endItem(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountStopEnd, what, sql string) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return 0, err
	}
	args := []any{item, id, c.BusinessDate, in.Reason}
	done, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	if done.RowsAffected() == 0 {
		return 0, record.NotFound
	}
	return h.version, h.noted(ctx, tx, c, nil, map[string]any{"ended": what, "reason of the end": in.Reason})
}

// order is a payment that waits until everybody signed who must.
type order struct {
	id      uuid.UUID
	kind    coreapi.PaymentOrderKind
	amount  decimal.Decimal
	to      *uuid.UUID
	note    *string
	written day.Date
	until   *day.Date
	entry   *uuid.UUID
	ended   *day.Date
	reason  *string
}

func orders(ctx context.Context, q database.Querier, rest string, args ...any) ([]order, error) {
	rows, err := q.Query(ctx, `SELECT id, kind, amount, to_id, note, written_on, until_on, entry_id, ended_on, reason FROM accounts.payment_order `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o order, err error) {
		return o, r.Scan(&o.id, &o.kind, &o.amount, &o.to, &o.note, &o.written, &o.until, &o.entry, &o.ended, &o.reason)
	})
}

type signature struct {
	order, client uuid.UUID
	on            day.Date
}

func signatures(ctx context.Context, q database.Querier, orders []uuid.UUID) ([]signature, error) {
	rows, err := q.Query(ctx, `SELECT order_id, client_id, signed_on FROM accounts.signature WHERE order_id = ANY($1) ORDER BY signed_on, client_id`, orders)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s signature, err error) { return s, r.Scan(&s.order, &s.client, &s.on) })
}

// WriteOrder prepares a payment.
func (m *Module) WriteOrder(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.PaymentOrderInput) (int, error) {
	h, amount, err := m.item(ctx, tx, c, id, item, in.Amount)
	if err != nil {
		return 0, err
	}
	if in.UntilOn != nil && in.UntilOn.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("until_on", "date_wrong", "this day has passed")
	}
	if (in.Kind == coreapi.OrderTransfer) != (in.ToId != nil) {
		return 0, httpapi.Wrong("to_id", "field_missing", "a transfer needs the other account, and only a transfer")
	}
	note, _, err := texts(in.Note, nil)
	if err != nil {
		return 0, err
	}
	news := map[string]any{"payment order": h.money(amount), "kind": in.Kind}
	if in.ToId != nil {
		to, err := h.other(ctx, tx, *in.ToId)
		if err != nil {
			return 0, err
		}
		news["to"] = to.number
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts.payment_order (id, account_id, kind, amount, to_id, note, written_on, until_on, change_id) VALUES ($1, $2, $3, $4, $5, nullif($6, ''), $7, $8, $9)`,
		item, id, in.Kind, amount, in.ToId, note, c.BusinessDate, in.UntilOn, c.ID); err != nil {
		return 0, err
	}
	names, err := h.sign(ctx, tx, c, item, in.SignedBy)
	if err != nil {
		return 0, err
	}
	news["signed by"] = names
	return h.version, h.noted(ctx, tx, c, nil, news)
}

// other checks the account that gets money later.
func (h *held) other(ctx context.Context, q database.Querier, id uuid.UUID) (account, error) {
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	switch {
	case err != nil:
		return account{}, err
	case len(list) == 0 || list[0].over():
		return account{}, httpapi.Wrong("to_id", "not_found", "this account does not exist or is closed")
	case id == h.id:
		return account{}, small("to_id", "choose another account")
	case list[0].currency != h.currency:
		return account{}, small("to_id", "this account has another currency")
	}
	return list[0], nil
}

// sign adds signatures to a payment order. The answer names who signed.
func (h *held) sign(ctx context.Context, tx pgx.Tx, c change.Record, item uuid.UUID, who []uuid.UUID) ([]string, error) {
	can, err := h.able(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	names, err := clients.Shorts(ctx, tx, who)
	if err != nil {
		return nil, err
	}
	for n, id := range who {
		if !slices.Contains(can, id) {
			return nil, httpapi.Wrong(fmt.Sprintf("signed_by.%d", n), "not_a_signer", "this client cannot sign for this account")
		}
		done, err := tx.Exec(ctx, `INSERT INTO accounts.signature (order_id, client_id, signed_on, change_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, item, id, c.BusinessDate, c.ID)
		if err != nil {
			return nil, err
		}
		if done.RowsAffected() == 0 {
			return nil, httpapi.Wrong(fmt.Sprintf("signed_by.%d", n), "signed_already", "this client signed already")
		}
		out = append(out, names[id].Name)
	}
	return out, nil
}

// able gives everybody who can sign for an account.
func (h *held) able(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	people, err := peopleOf(ctx, q, h.id)
	if err != nil {
		return nil, err
	}
	who, err := clients.Shorts(ctx, q, []uuid.UUID{h.client})
	return h.signers(who[h.client].Kind, people), err
}

var errOrderOver = problem("order_over", "this payment was made already, or nobody wants it any more")

// openOrder reads a payment order that can still be used.
func (h *held) openOrder(ctx context.Context, tx pgx.Tx, today day.Date, item uuid.UUID) (order, error) {
	list, err := orders(ctx, tx, `WHERE id = $1 AND account_id = $2 FOR UPDATE`, item, h.id)
	if err != nil {
		return order{}, err
	}
	if len(list) == 0 {
		return order{}, record.NotFound
	}
	if o := list[0]; o.ended != nil || o.until != nil && o.until.Before(today) {
		return o, errOrderOver
	}
	return list[0], nil
}

// Sign adds signatures to a payment order.
func (m *Module) Sign(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.PaymentSignatures) (int, error) {
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return 0, err
	}
	o, err := h.openOrder(ctx, tx, c.BusinessDate, item)
	if err != nil {
		return 0, err
	}
	names, err := h.sign(ctx, tx, c, item, in.SignedBy)
	if err != nil {
		return 0, err
	}
	return h.version, h.noted(ctx, tx, c, nil, map[string]any{"payment order": h.money(o.amount), "signed by": names})
}

// EndOrder says that a prepared payment is not wanted any more.
func (m *Module) EndOrder(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountStopEnd) (int, error) {
	return m.endItem(ctx, tx, c, id, item, in, "payment order", `UPDATE accounts.payment_order SET ended_on = $3, reason = $4 WHERE id = $1 AND account_id = $2 AND ended_on IS NULL`)
}

// ordered takes the signatures of a payment order, when the payment has one.
func (h *held) ordered(ctx context.Context, tx pgx.Tx, today day.Date, b *booking, item *uuid.UUID, kind coreapi.PaymentOrderKind, amount decimal.Decimal, to *uuid.UUID, signed *[]uuid.UUID) (*[]uuid.UUID, error) {
	if item == nil {
		return signed, nil
	}
	o, err := h.openOrder(ctx, tx, today, *item)
	if err != nil {
		return nil, err
	}
	if o.kind != kind || !o.amount.Equal(amount) || value(o.to) != value(to) {
		return nil, httpapi.Wrong("order_id", "other_order", "the signatures are for "+h.money(o.amount)+" and another payment")
	}
	list, err := signatures(ctx, tx, []uuid.UUID{o.id})
	who := []uuid.UUID{}
	for _, s := range list {
		who = append(who, s.client)
	}
	b.order = &o.id
	return &who, err
}

// more adds what only some accounts have: the term of a deposit, notices,
// prepared payments and standing instructions.
func (s seen) more(ctx context.Context, q database.Querier, today day.Date, out *coreapi.AccountFull) error {
	out.Notices, out.PaymentOrders = []coreapi.AccountNotice{}, []coreapi.PaymentOrder{}
	if t := s.term; t != nil {
		x := coreapi.AccountTerm{Round: t.round, Amount: s.text(t.amount), Term: t.length, Unit: coreapi.AccountUnit(t.unit), Rate: t.rate.String(), OnEnd: t.onEnd, Status: t.status, FromOn: t.from, UntilOn: t.until, PayOn: t.pay,
			EndedOn: t.ended, Note: t.note, Count: 1, Late: len(t.late), Parts: []coreapi.TermPart{}}
		if t.less.IsPositive() {
			x.Less = ptr(t.less.String())
		}
		others := []uuid.UUID{}
		for _, id := range []*uuid.UUID{t.to, t.interestTo} {
			if id != nil {
				others = append(others, *id)
			}
		}
		names, err := numbersOf(ctx, q, others)
		if err != nil {
			return err
		}
		if t.to != nil {
			x.To = ptr(names[*t.to])
		}
		if t.interestTo != nil {
			x.InterestTo = ptr(names[*t.interestTo])
		}
		if t.every > 0 {
			x.Every, x.EveryUnit = &t.every, ptr(coreapi.AccountUnit(t.everyUnit))
			if t.from != nil {
				look, _, err := t.standing(ctx, q, s.id, s.terms, today)
				if err != nil {
					return err
				}
				x.Count = len(look.Parts)
				for _, p := range look.Parts {
					y := coreapi.TermPart{Number: p.Number, DueOn: p.Due, Amount: s.text(t.amount), Paid: s.text(p.Paid), Late: slices.Contains(t.late, p.Number)}
					if !p.On.IsZero() {
						y.PaidOn = &p.On
					}
					x.Parts = append(x.Parts, y)
				}
			}
		}
		out.Term = &x
	}
	given, err := notices(ctx, q, `WHERE n.account_id = $1 ORDER BY n.id DESC LIMIT 50`, s.id)
	if err != nil {
		return err
	}
	for _, n := range given {
		x := coreapi.AccountNotice{Id: n.id, Amount: s.text(n.amount), Used: s.text(n.used), GivenOn: n.given, FreeOn: n.free, Status: coreapi.NoticeOpen, Reason: n.reason}
		if n.ended != nil {
			x.Status = coreapi.NoticeEnded
		} else if n.used.Equal(n.amount) {
			x.Status = coreapi.NoticeUsed
		}
		out.Notices = append(out.Notices, x)
	}
	if err := s.orders(ctx, q, today, out); err != nil {
		return err
	}
	list, err := standings(ctx, q, `WHERE s.account_id = $1 ORDER BY s.status = 'active' DESC, s.id DESC LIMIT 50`, s.id)
	if err != nil {
		return err
	}
	out.Standing, err = showStandings(ctx, q, list, 12)
	return err
}

func (s seen) orders(ctx context.Context, q database.Querier, today day.Date, out *coreapi.AccountFull) error {
	list, err := orders(ctx, q, `WHERE account_id = $1 ORDER BY ended_on IS NOT NULL, id DESC LIMIT 50`, s.id)
	if err != nil || len(list) == 0 {
		return err
	}
	var ids, who, to []uuid.UUID
	for _, o := range list {
		if ids = append(ids, o.id); o.to != nil {
			to = append(to, *o.to)
		}
	}
	signed, err := signatures(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, x := range signed {
		who = append(who, x.client)
	}
	names, err := clients.Shorts(ctx, q, who)
	if err != nil {
		return err
	}
	others, err := numbersOf(ctx, q, to)
	if err != nil {
		return err
	}
	can, err := (&held{account: s.account}).able(ctx, q)
	if err != nil {
		return err
	}
	for _, o := range list {
		x := coreapi.PaymentOrder{Id: o.id, Kind: o.kind, Amount: s.text(o.amount), Note: o.note, WrittenOn: o.written, UntilOn: o.until, EntryId: o.entry, Reason: o.reason, Needed: s.needs(len(can), o.amount), Signed: []coreapi.PaymentSignature{}}
		if o.to != nil {
			x.To = ptr(others[*o.to])
		}
		for _, y := range signed {
			if y.order == o.id {
				x.Signed = append(x.Signed, coreapi.PaymentSignature{Client: short(y.client, names[y.client]), On: y.on})
			}
		}
		switch {
		case o.entry != nil:
			x.Status = coreapi.OrderPaid
		case o.ended != nil || o.until != nil && o.until.Before(today):
			x.Status = coreapi.OrderEnded
		case len(x.Signed) >= x.Needed:
			x.Status = coreapi.OrderReady
		default:
			x.Status = coreapi.OrderWaiting
		}
		out.PaymentOrders = append(out.PaymentOrders, x)
	}
	return nil
}
