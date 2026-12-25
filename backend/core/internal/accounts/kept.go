package accounts

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/reach"
)

// forLoans is how a type of account says that its money waits for loans.
const forLoans = "loan"

// ForALoan says that the money of these accounts stays while a loan runs.
func ForALoan(t products.AccountTerms) bool { return t.Type.Withdraw == forLoans }

// Kept is money of a savings account that a loan needs until it ends. An
// amount of zero lets it go.
type Kept struct {
	Loan, Account uuid.UUID
	Number        string
	Amount        decimal.Decimal
}

// KeepForLoans holds what loans need, and lets go of what they do not need any
// more. Like an order it can hold more than there is, also what comes in later.
func KeepForLoans(ctx context.Context, tx pgx.Tx, c change.Record, list []Kept) error {
	if len(list) == 0 {
		return nil
	}
	ctx = reach.Without(ctx)
	loans := make([]uuid.UUID, len(list))
	for n, k := range list {
		loans[n] = k.Loan
	}
	there, err := stops(ctx, tx, `WHERE about_id = ANY($1) AND source = 'loan' AND ended_on IS NULL`, loans)
	if err != nil {
		return err
	}
	now := map[uuid.UUID]stop{}
	for _, s := range there {
		now[value(s.about)] = s
	}
	var changed []Kept
	var ids []uuid.UUID
	for _, k := range list {
		s, held := now[k.Loan]
		if held == k.Amount.IsPositive() && (!held || s.amount.Equal(k.Amount)) {
			continue
		}
		changed, ids = append(changed, k), append(ids, k.Account)
	}
	if len(changed) == 0 {
		return nil
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, slices.Compact(ids)...)
	if err != nil {
		return err
	}
	for _, k := range changed {
		h := all[k.Account]
		if s, held := now[k.Loan]; held {
			why := "The loan does not need it any more"
			if k.Amount.IsPositive() {
				why = "The loan needs another amount"
			}
			if err := h.endStop(ctx, tx, c, s.id, why); err != nil {
				return err
			}
		}
		if !k.Amount.IsPositive() || h.over() {
			continue
		}
		item, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := h.stop(ctx, tx, c, stop{id: item, account: h.id, source: coreapi.StopLoan, what: coreapi.StopAmount, amount: &k.Amount, reason: "Savings for the loan " + k.Number, about: &k.Loan, from: c.BusinessDate}); err != nil {
			return err
		}
	}
	return nil
}

// without gives what holds an account when one loan does not count.
func without(list []stop, loan uuid.UUID) []stop {
	return slices.DeleteFunc(slices.Clone(list), func(s stop) bool { return s.source == coreapi.StopLoan && value(s.about) == loan })
}

// needed refuses money that waits for the loans of the client.
func (m *Module) needed(ctx context.Context, tx pgx.Tx, h *held) error {
	if !ForALoan(h.terms) || m.Needs == nil {
		return nil
	}
	loans, err := m.Needs(ctx, tx, h.client)
	if err != nil || len(loans) == 0 {
		return err
	}
	return problem("held_for_loan", "all of this account, "+h.money(h.Balance)+", is held until the loan "+strings.Join(loans, ", ")+" ends")
}

// short says why an amount cannot be taken out: because a loan holds it, or
// because it is not there.
func (h *held) short(amount decimal.Decimal, none error) error {
	var kept decimal.Decimal
	var why []string
	for _, s := range h.stops {
		if s.source == coreapi.StopLoan && s.amount != nil {
			kept, why = kept.Add(*s.amount), append(why, h.money(*s.amount)+": "+s.reason)
		}
	}
	if kept.IsZero() || h.available().Add(kept).LessThan(amount) {
		return none
	}
	return problem("held_for_loan", "a loan holds money of this account ("+strings.Join(why, "; ")+"), and "+h.money(decimal.Max(h.available(), decimal.Zero))+" can be taken out")
}
