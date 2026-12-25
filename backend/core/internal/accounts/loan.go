package accounts

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/reach"
)

// ForLoan is one entry of a loan on the savings account that belongs to it.
type ForLoan struct {
	Account uuid.UUID
	// Money above zero comes in: the loan, or money that goes back. Below zero
	// it pays the loan. Fees are what the client pays at the start.
	Money, Fees, Tax decimal.Decimal
	Source           string
	SourceID         uuid.UUID
	Lines            []ledger.Line
	Signed           *[]uuid.UUID // who signed, when money goes out
	// Agreed says that the client allowed it before, with the loan itself.
	Agreed bool
	// Estate says that it is a debt of the owner who died. The block of the
	// death does not keep the money back from it.
	Estate bool
	// Ends says that it is the last money of the loan. What the loan itself
	// holds can pay it.
	Ends       bool
	What, Note string
}

// BookLoan books what a loan brings or takes. The rules of the savings product
// about notices and locked time do not keep a client from paying a debt here;
// blocks, holds and signatures do.
func (m *Module) BookLoan(ctx context.Context, tx pgx.Tx, c change.Record, o ForLoan) (done ledger.Booked, err error) {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, o.Account)
	if err != nil {
		return done, err
	}
	h := all[o.Account]
	if o.Estate {
		h.stops = slices.DeleteFunc(h.stops, func(s stop) bool { return s.source == coreapi.StopDeath })
		if h.status == coreapi.AccountDormant {
			h.status = coreapi.AccountActive
		}
	}
	if o.Ends || o.Estate {
		h.stops = without(h.stops, o.SourceID)
	}
	b := booking{source: o.Source, about: o.SourceID, office: h.office, note: o.Note, lines: o.Lines}
	kind := coreapi.MoveLoan
	if o.Money.IsNegative() {
		kind = coreapi.MoveLoanPayment
	}
	net := o.Money.Sub(o.Fees).Sub(o.Tax)
	if net.IsNegative() {
		if err := h.usable(c.BusinessDate); err != nil {
			return done, err
		}
		if !o.Agreed {
			if err := h.signed(ctx, tx, net.Neg(), o.Signed); err != nil {
				return done, err
			}
		}
		if h.available().LessThan(net.Neg()) {
			return done, h.short(net.Neg(), ledger.ErrNotEnough)
		}
		b.move(move{h: h, kind: kind, amount: o.Money, value: c.BusinessDate})
	} else {
		if err := h.takes(ctx, tx, c.BusinessDate, net); err != nil {
			return done, err
		}
		if err := h.arrives(ctx, tx, c, &b, move{h: h, kind: kind, amount: o.Money}); err != nil {
			return done, err
		}
	}
	b.move(move{h: h, kind: coreapi.MoveCharge, amount: o.Fees.Neg(), value: c.BusinessDate})
	b.move(move{h: h, kind: coreapi.MoveChargeTax, amount: o.Tax.Neg(), value: c.BusinessDate})
	if err := m.checks(ctx, tx, c, &b, h.payment(kind, net, uuid.Nil)); err != nil {
		return done, err
	}
	if done, err = b.book(ctx, tx, c); err != nil {
		return done, err
	}
	return done, b.told(reach.Without(ctx), tx, c, o.What)
}

// TakeBackLoan undoes an entry that BookLoan made. The loan takes back what
// belongs to it.
func (m *Module) TakeBackLoan(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, reason string) (uuid.UUID, error) {
	done, err := m.undo(ctx, tx, c, entry, reason, coreapi.MoveLoan, coreapi.MoveLoanPayment)
	return done.EntryId, err
}

// AgreesToPay checks who signed that an account pays a loan by itself.
func (m *Module) AgreesToPay(ctx context.Context, tx pgx.Tx, c change.Record, account uuid.UUID, amount decimal.Decimal, signed *[]uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, account)
	if err != nil {
		return err
	}
	if err := all[account].usable(c.BusinessDate); err != nil {
		return err
	}
	return all[account].signed(ctx, tx, amount, signed)
}

// ForLoans holds accounts and says what each can pay for a loan now. An
// account that is blocked, resting or closed pays nothing. ends is what a loan
// can get for its last payment, with the savings that it holds itself.
func (m *Module) ForLoans(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) (out, ends map[uuid.UUID]decimal.Decimal, err error) {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return nil, nil, err
	}
	out, ends = map[uuid.UUID]decimal.Decimal{}, map[uuid.UUID]decimal.Decimal{}
	for id, h := range all {
		if h.usable(c.BusinessDate) == nil {
			out[id] = decimal.Max(h.available(), decimal.Zero)
			for _, s := range h.stops {
				if s.source == coreapi.StopLoan && s.about != nil {
					ends[*s.about] = available(h.Balance, h.floor(h.terms), without(h.stops, *s.about))
				}
			}
		}
	}
	return out, ends, nil
}
