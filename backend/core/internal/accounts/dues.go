package accounts

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// due is a charge that an account owes.
type due struct {
	id, charge uuid.UUID
	on         day.Date
	amount     decimal.Decimal
	taxes      []decimal.Decimal
	total      decimal.Decimal
	status     string
	note       *string
	ended      *day.Date
}

func dues(ctx context.Context, q database.Querier, rest string, args ...any) ([]due, error) {
	rows, err := q.Query(ctx, `SELECT id, charge_id, due_on, amount, taxes, total, status, note, ended_on FROM accounts.due `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (d due, err error) {
		return d, r.Scan(&d.id, &d.charge, &d.on, &d.amount, &d.taxes, &d.total, &d.status, &d.note, &d.ended)
	})
}

// owe adds a charge to what an account owes. Percentages count on an amount.
// A regular charge is there once for its day.
func (h *held) owe(ctx context.Context, tx pgx.Tx, c change.Record, ch products.Charge, on decimal.Decimal, regular bool) error {
	cost, taxes, total := ch.Cost(h.terms.Rule.Rounding, decimal.Max(on, decimal.Zero))
	if !cost.IsPositive() {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO accounts.due (account_id, charge_id, regular, due_on, amount, taxes, total, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`,
		h.id, ch.ID, regular, c.BusinessDate, cost, taxes, total, c.ID)
	return err
}

// payDues takes what the client owes, the oldest first, as long as there is
// enough money. The rest waits.
func (h *held) payDues(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if h.blocks(true) || h.status != coreapi.AccountActive && h.status != coreapi.AccountDormant {
		return nil
	}
	list, err := dues(ctx, tx, `WHERE account_id = $1 AND status = 'open' ORDER BY due_on, id`, h.id)
	if err != nil {
		return err
	}
	for _, d := range list {
		if h.available().LessThan(d.total) {
			return nil
		}
		if err := h.payDue(ctx, tx, c, d); err != nil {
			return err
		}
	}
	return nil
}

func (h *held) payDue(ctx context.Context, tx pgx.Tx, c change.Record, d due) error {
	// The taxes of the day on which it was due, because its amounts are.
	ch, err := products.AccountCharge(ctx, tx, d.charge, d.on, h.terms)
	if err != nil {
		return err
	}
	if ch == nil || len(ch.Taxes.Client) != len(d.taxes) {
		return errors.New("accounts: the charge does not fit its taxes")
	}
	b := booking{source: "accounts.charge", about: d.id, office: h.office, note: ch.Name}
	b.charge(h, *ch, d.amount, d.taxes, c.BusinessDate)
	done, err := b.book(ctx, tx, c)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts.due SET status = 'paid', ended_on = $2, entry_id = $3 WHERE id = $1`, d.id, c.BusinessDate, done.ID); err != nil {
		return err
	}
	return nil
}

// AddCharge asks a charge from an account. It is taken now when there is
// enough money, otherwise it waits.
func (m *Module) AddCharge(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountChargeInput) (int, error) {
	if err := record.NewID(item, 0); err != nil {
		return 0, err
	}
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return 0, err
	}
	switch h.status {
	case coreapi.AccountActive, coreapi.AccountDormant:
	case coreapi.AccountPending:
		return 0, errPending
	case coreapi.AccountUnclaimed:
		return 0, errUnclaimed
	default:
		return 0, errOver
	}
	ch, err := products.AccountCharge(ctx, tx, in.ChargeId, c.BusinessDate, h.terms)
	if err != nil {
		return 0, err
	}
	if ch == nil {
		return 0, httpapi.Wrong("charge_id", "item_not_active", "this charge does not fit this account")
	}
	on := decimal.Zero
	switch {
	case ch.Percent && in.Amount == nil:
		return 0, httpapi.Wrong("amount", "field_missing", "this charge is a percentage; say of which amount")
	case !ch.Percent && in.Amount != nil:
		return 0, httpapi.Wrong("amount", "field_wrong", "this charge has its own amount")
	case in.Amount != nil:
		if on, err = h.positive("amount", *in.Amount); err != nil {
			return 0, err
		}
	}
	if in.Note != nil {
		if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
			return 0, err
		}
	}
	cost, taxes, total := ch.Cost(h.terms.Rule.Rounding, on)
	if !cost.IsPositive() {
		return 0, httpapi.Wrong("amount", "too_little", "the charge would be zero")
	}
	if err := ledger.Moves(ctx, tx, c, h.currency, total); err != nil {
		return 0, err
	}
	done, err := tx.Exec(ctx, `INSERT INTO accounts.due (id, account_id, charge_id, regular, due_on, amount, taxes, total, change_id) VALUES ($1, $2, $3, false, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`,
		item, id, ch.ID, c.BusinessDate, cost, taxes, total, c.ID)
	if err != nil {
		return 0, err
	}
	if done.RowsAffected() == 0 {
		return 0, record.Changed
	}
	d := due{id: item, charge: ch.ID, on: c.BusinessDate, amount: cost, taxes: taxes, total: total}
	is := map[string]any{"charge": ch.Name, "amount": h.money(total), "status": "waits"}
	if !h.blocks(true) && !h.available().LessThan(total) {
		if err := h.payDue(ctx, tx, c, d); err != nil {
			return 0, err
		}
		is["status"] = "paid"
	}
	if in.Note != nil {
		is["note"] = *in.Note
		if _, err := tx.Exec(ctx, `UPDATE accounts.due SET note = $2 WHERE id = $1`, item, *in.Note); err != nil {
			return 0, err
		}
	}
	return 1, h.noted(ctx, tx, c, nil, is)
}

// EndCharge takes a charge that waits, or lets the client off it.
func (m *Module) EndCharge(ctx context.Context, tx pgx.Tx, c change.Record, id, item uuid.UUID, in coreapi.AccountChargeEnd) (int, error) {
	h, err := one(ctx, tx, c, id, nil)
	if err != nil {
		return 0, err
	}
	list, err := dues(ctx, tx, `WHERE id = $1 AND account_id = $2`, item, id)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, record.NotFound
	}
	d := list[0]
	if d.status != "open" {
		return 0, problem("charge_over", "this charge is paid or waived already")
	}
	ch, err := products.AccountCharge(ctx, tx, d.charge, d.on, h.terms)
	if err != nil {
		return 0, err
	}
	if err := ledger.Moves(ctx, tx, c, h.currency, d.total); err != nil {
		return 0, err
	}
	was := map[string]any{"charge": ch.Name, "amount": h.money(d.total), "status": "waits"}
	is := map[string]any{"charge": ch.Name, "amount": h.money(d.total), "status": "paid"}
	if in.What == coreapi.PayCharge {
		switch {
		case h.blocks(true):
			return 0, errBlocked
		case h.available().LessThan(d.total):
			return 0, ledger.ErrNotEnough
		}
		return 2, errors.Join(h.payDue(ctx, tx, c, d), h.noted(ctx, tx, c, was, is))
	}
	if in.Reason == nil {
		return 0, httpapi.Wrong("reason", "field_missing", "say why the client is let off")
	}
	if err := record.Texts(map[string]*string{"reason": in.Reason}); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts.due SET status = 'waived', ended_on = $2, note = $3 WHERE id = $1`, item, c.BusinessDate, *in.Reason); err != nil {
		return 0, err
	}
	is["status"], is["reason"] = "waived", *in.Reason
	return 2, h.noted(ctx, tx, c, was, is)
}
