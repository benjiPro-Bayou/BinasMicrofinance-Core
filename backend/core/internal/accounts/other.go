package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/reach"
)

// Other is money that another module, such as the one for shares, brings to an
// account or takes from it.
type Other struct {
	Account uuid.UUID
	Kind    coreapi.MovementKind
	Amount  decimal.Decimal // above zero comes in
	// Source and SourceID go into the entry, Lines are its other sides.
	Source   string
	SourceID uuid.UUID
	Lines    []ledger.Line
	Signed   *[]uuid.UUID // who signed, when money goes out
	Owed     bool         // the institution must hand it over, so the account may hold more than its rules allow
	What     string       // for the audit trail
	Note     string
	// Fee and Tax are what the client pays for it to another module. The
	// charges of the product are not taken beside them.
	Fee, Tax  decimal.Decimal
	OwnFee    bool
	Reference string
	// Channel and Office say where the client asked, when it is not at the
	// counter of the own branch.
	Channel coreapi.PayChannel
	Office  uuid.UUID
}

// Book checks what every payment of the client is checked for, and books it.
// The other module holds its own record before.
func (m *Module) Book(ctx context.Context, tx pgx.Tx, c change.Record, o Other) (done ledger.Booked, err error) {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, o.Account)
	if err != nil {
		return done, err
	}
	h := all[o.Account]
	b := booking{source: o.Source, about: o.SourceID, office: h.office, note: o.Note, lines: o.Lines, reference: o.Reference, ownFee: o.OwnFee, owed: o.Owed, extra: o.Fee.Add(o.Tax)}
	v := move{h: h, kind: o.Kind, amount: o.Amount}
	if o.Amount.IsNegative() {
		err = m.leaves(ctx, tx, c, h, &b, v, o.Signed)
	} else {
		if err = h.open(ctx, tx, c.BusinessDate, o.Amount); err == nil && !o.Owed {
			err = h.fits(ctx, tx, o.Amount)
		}
		if err == nil {
			err = h.arrives(ctx, tx, c, &b, v)
		}
	}
	if err != nil {
		return done, err
	}
	b.move(move{h: h, kind: coreapi.MoveCharge, amount: o.Fee.Neg()})
	b.move(move{h: h, kind: coreapi.MoveChargeTax, amount: o.Tax.Neg()})
	p := h.payment(o.Kind, o.Amount, uuid.Nil)
	if o.Channel != "" {
		p.Channel = o.Channel
	}
	if o.Office != uuid.Nil {
		p.Office = o.Office
	}
	if err := m.checks(ctx, tx, c, &b, p); err != nil {
		return done, err
	}
	if done, err = b.book(ctx, tx, c); err != nil {
		return done, err
	}
	return done, b.told(reach.Without(ctx), tx, c, o.What)
}

// TakeBack undoes an entry that Book made. The other module takes back what
// belongs to it.
func (m *Module) TakeBack(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, reason string) (coreapi.AccountBooked, error) {
	return m.undo(ctx, tx, c, entry, reason, coreapi.MoveShares)
}

// GiveBack undoes a payment that Book sent out of the institution and that did
// not arrive, also long after. It counts as if it had never been sent.
func (m *Module) GiveBack(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, reason string, since day.Date) (coreapi.AccountBooked, error) {
	return m.undoSince(ctx, tx, c, entry, reason, since, coreapi.MoveTransfer, coreapi.MoveCharge, coreapi.MoveChargeTax)
}

// Brief is what other modules know of an account.
type Brief struct {
	ID, ProductID             uuid.UUID
	Number, Currency, Product string
	Client, Office            uuid.UUID
	Kind                      coreapi.AccountKind
	Status                    coreapi.AccountStatus
	Available                 decimal.Decimal
	ForLoans                  bool // the money stays while a loan runs
	Places                    int32
}

// Briefs gives accounts by their keys.
func Briefs(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]Brief, error) {
	list, err := read(ctx, q, `WHERE a.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	all, err := briefs(ctx, q, list)
	out := map[uuid.UUID]Brief{}
	for _, b := range all {
		out[b.ID] = b
	}
	return out, err
}

// Savings gives the savings accounts of a client that are in use.
func Savings(ctx context.Context, q database.Querier, client uuid.UUID) ([]Brief, error) {
	list, err := read(ctx, q, `WHERE a.client_id = $1 AND a.kind = 'savings' AND a.status = 'active' ORDER BY a.id LIMIT 100`, client)
	if err != nil {
		return nil, err
	}
	return briefs(ctx, q, list)
}

// Alone gives the savings accounts that only this client owns. What belongs to
// somebody else as well stays out, from the moment the other owner is there.
func Alone(ctx context.Context, q database.Querier, client uuid.UUID) ([]Brief, error) {
	list, err := read(ctx, q, `WHERE a.client_id = $1 AND a.kind = 'savings' AND a.status = 'active'
		AND NOT EXISTS (SELECT FROM accounts.person p WHERE p.account_id = a.id AND p.role = 'owner' AND p.until_on IS NULL) ORDER BY a.id LIMIT 100`, client)
	if err != nil {
		return nil, err
	}
	return briefs(ctx, q, list)
}

// KindsOf gives the kinds of accounts in use that only this client owns.
func KindsOf(ctx context.Context, q database.Querier, client uuid.UUID) ([]coreapi.AccountKind, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT a.kind FROM accounts.account a WHERE a.client_id = $1 AND a.status = 'active'
		AND NOT EXISTS (SELECT FROM accounts.person p WHERE p.account_id = a.id AND p.role = 'owner' AND p.until_on IS NULL)`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[coreapi.AccountKind])
}

// SavingsOf gives the savings accounts of some clients that are in use.
func SavingsOf(ctx context.Context, q database.Querier, who []uuid.UUID, currency string) ([]Brief, error) {
	list, err := read(ctx, q, `WHERE a.client_id = ANY($1) AND a.kind = 'savings' AND a.status = 'active' AND a.currency = $2 ORDER BY a.id LIMIT 5000`, who, currency)
	if err != nil {
		return nil, err
	}
	return briefs(ctx, q, list)
}

func briefs(ctx context.Context, q database.Querier, list []account) ([]Brief, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	all, err := look(ctx, q, list, today)
	if err != nil {
		return nil, err
	}
	out := make([]Brief, len(all))
	for n, s := range all {
		out[n] = Brief{ID: s.id, ProductID: s.product, Number: s.number, Currency: s.currency, Product: s.terms.Name, Client: s.client, Office: s.office, Kind: s.kind, Status: s.status, Available: s.usable(), ForLoans: ForALoan(s.terms), Places: int32(s.terms.Currency.Decimals())}
	}
	return out, nil
}
