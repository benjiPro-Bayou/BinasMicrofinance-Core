package cash

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

// Payment is cash that a client brings or gets.
type Payment struct {
	Amount money.Amount // above zero
	// In: the client brings it. Otherwise the client gets it.
	In bool
	// Source says what happened, such as "savings.deposit", and SourceID which
	// one. Use the same as in the entry of the ledger.
	Source   string
	SourceID uuid.UUID
	// Reference is for people, such as the number of the receipt.
	Reference string
}

// Paid says where the cash is.
type Paid struct {
	// Account takes the debit for cash that came in, and the credit for cash
	// that went out. Office is the one of the drawer: it belongs into the line.
	Account, Office uuid.UUID
	// Turn is the open drawer, and Line its line for this payment.
	Turn, Line uuid.UUID
	Left       money.Amount // in the drawer now
	// Over: there is more in the drawer than allowed. The payment is good, but
	// the teller should bring cash to the vault.
	Over bool
}

// Pay takes or gives cash in the open drawer of whoever makes the change. It
// belongs into the transaction that books the payment, before ledger.Post. It
// refuses without an open drawer (ErrNoDrawer), or when less is in it than the
// client should get (ErrDrawerLess). Payments of one drawer wait for each other,
// so no two of them give the same money.
//
// Whoever calls it writes the entry in the ledger and the line in the audit
// trail. To take a payment back, pay the other way round with an own source.
func Pay(ctx context.Context, tx pgx.Tx, c change.Record, p Payment) (Paid, error) {
	var out Paid
	if !p.Amount.IsPositive() {
		return out, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	if err := payable(ctx, tx, "amount", p.Amount); err != nil {
		return out, err
	}
	t, err := mine(ctx, tx, c)
	if err != nil {
		return out, err
	}
	l := line{kind: coreapi.CashLinePayment, source: p.Source, sourceID: p.SourceID, reference: empty(&p.Reference), amount: p.Amount}
	if !p.In {
		l.amount = p.Amount.Neg()
	}
	if out.Line, out.Left, err = t.place().book(ctx, tx, c, l); err != nil {
		return out, err
	}
	most, err := t.limit(p.Amount.Currency())
	if err != nil {
		return out, err
	}
	out.Turn, out.Office, out.Over = t.ID, t.Office, most != nil && out.Left.Decimal().GreaterThan(most.Decimal())
	out.Account, err = ledger.AccountFor(ctx, tx, ledger.CashWithTellers)
	return out, err
}
