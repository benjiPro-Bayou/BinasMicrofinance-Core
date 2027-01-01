package accounts

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// move is what one entry does to one account. Below zero goes out.
type move struct {
	h      *held
	kind   coreapi.MovementKind
	amount decimal.Decimal
	value  day.Date
	part   int
	charge *uuid.UUID
}

// booking is one entry on accounts of clients.
type booking struct {
	source                   string
	about                    uuid.UUID
	owed                     bool // money of the client that comes back
	office                   uuid.UUID
	way, undoes              *uuid.UUID
	receipt, reference, note string
	number                   int64 // of the entry, when it is booked
	moves                    []move
	lines                    []ledger.Line   // the sides that are no accounts of clients
	order                    *uuid.UUID      // the payment order that this pays
	uses                     []noticeUse     // the notices that this uses
	out                      *Payment        // what the client takes out
	ownFee                   bool            // another module takes the fee for it
	extra                    decimal.Decimal // that fee, with its tax
	after                    []After
	err                      error
}

// put books an amount on an account of the ledger: above zero is a credit.
func (b *booking) put(currency money.Currency, office, account uuid.UUID, amount decimal.Decimal) {
	if !amount.IsZero() {
		b.lines = append(b.lines, b.line(currency, office, account, uuid.Nil, amount))
	}
}

func (b *booking) line(currency money.Currency, office, account, customer uuid.UUID, amount decimal.Decimal) ledger.Line {
	l := ledger.Line{Office: office, Account: account, Customer: customer}
	a, err := money.FromDecimal(amount.Abs(), currency)
	if err != nil {
		b.err = errors.Join(b.err, err)
	}
	if amount.IsNegative() {
		l.Debit = a
	} else {
		l.Credit = a
	}
	return l
}

func (b *booking) move(m move) {
	if !m.amount.IsZero() {
		b.moves = append(b.moves, m)
	}
}

// taxes books the taxes of the client, and those that the institution pays.
func (b *booking) taxes(h *held, kind coreapi.MovementKind, list products.Taxes, amounts []decimal.Decimal, on decimal.Decimal, value day.Date, charge *uuid.UUID) {
	for n, t := range list.Client {
		b.move(move{h: h, kind: kind, amount: amounts[n].Neg(), value: value, part: n + 1, charge: charge})
		b.put(h.terms.Currency, h.office, t.To, amounts[n])
	}
	for _, t := range list.Own {
		tax := h.terms.Rule.Rounding.Percent(on, t.Percent)
		b.put(h.terms.Currency, h.office, t.From, tax.Neg())
		b.put(h.terms.Currency, h.office, t.To, tax)
	}
}

// charge takes a charge with its taxes. The answer is what the client pays.
func (b *booking) charge(h *held, c products.Charge, cost decimal.Decimal, taxes []decimal.Decimal, value day.Date) decimal.Decimal {
	b.move(move{h: h, kind: coreapi.MoveCharge, amount: cost.Neg(), value: value, charge: &c.ID})
	b.put(h.terms.Currency, h.office, c.Income, cost)
	b.taxes(h, coreapi.MoveChargeTax, c.Taxes, taxes, cost, value, &c.ID)
	return sum(taxes).Add(cost)
}

func sum(list []decimal.Decimal) (all decimal.Decimal) {
	for _, d := range list {
		all = all.Add(d)
	}
	return all
}

// net is what an entry does to each account, in the order of its lines.
func (b *booking) net() (order []*held, sums map[*held]decimal.Decimal) {
	sums = map[*held]decimal.Decimal{}
	for _, m := range b.moves {
		if _, there := sums[m.h]; !there {
			order = append(order, m.h)
		}
		sums[m.h] = sums[m.h].Add(m.amount)
	}
	return order, sums
}

// book writes the entry and what it does to the accounts. All rules for the
// client are checked before.
func (b *booking) book(ctx context.Context, tx pgx.Tx, c change.Record) (ledger.Booked, error) {
	lines := make([]ledger.Line, 0, len(b.moves)+len(b.lines))
	for _, m := range b.moves {
		lines = append(lines, b.line(m.h.terms.Currency, m.h.office, m.h.control, m.h.id, m.amount))
	}
	if b.err != nil {
		return ledger.Booked{}, b.err
	}
	return b.write(ctx, tx, c, func() (ledger.Booked, error) {
		return ledger.Post(ctx, tx, c, ledger.Entry{Source: b.source, SourceID: b.about, Office: b.office, Reference: b.reference, Comment: b.note, Lines: append(lines, b.lines...)})
	})
}

func (b *booking) write(ctx context.Context, tx pgx.Tx, c change.Record, post func() (ledger.Booked, error)) (done ledger.Booked, err error) {
	order, sums := b.net()
	after := func(up bool) error {
		for _, h := range order {
			if sums[h].IsPositive() == up {
				if err := h.settle(ctx, tx, h.Balance.Add(sums[h])); err != nil {
					return err
				}
			}
		}
		return nil
	}
	// The ledger refuses a balance below its limit, so the limit goes down
	// before the money and up after it.
	if err := after(false); err != nil {
		return done, err
	}
	if done, err = post(); err != nil {
		return done, err
	}
	b.number = done.Number
	if err := after(true); err != nil {
		return done, err
	}
	n := len(b.moves)
	ids, kinds, sizes, balances := make([]uuid.UUID, n), make([]string, n), make([]decimal.Decimal, n), make([]decimal.Decimal, n)
	values, parts, others, charges, out := make([]day.Date, n), make([]int, n), make([]*uuid.UUID, n), make([]*uuid.UUID, n), make([]bool, n)
	p := value(b.out)
	for i, m := range b.moves {
		m.h.Balance, m.h.moved[m.kind] = m.h.Balance.Add(m.amount), m.h.moved[m.kind].Add(m.amount)
		ids[i], kinds[i], sizes[i], balances[i], values[i], parts[i], charges[i] = m.h.id, string(m.kind), m.amount, m.h.Balance, m.value, m.part, m.charge
		if values[i].IsZero() {
			values[i] = c.BusinessDate
		}
		out[i] = m.amount.IsNegative() && m.h.id == p.Account && p.goesOut(m.kind)
		for _, h := range order {
			if h != m.h && m.kind == coreapi.MoveTransfer {
				others[i] = &h.id
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO accounts.movement (account_id, entry_id, kind, amount, balance, business_date, value_on, part, other_id, charge_id, payment_type, receipt, reference, note, undoes, channel, cash, home_id, office_id, owed)
		SELECT m.account, $1, m.kind, m.amount, m.balance, $2, m.value_on, m.part, m.other, m.charge, $3, nullif($4, ''), nullif($5, ''), nullif($6, ''), $7,
			CASE WHEN m.out THEN $17 END, CASE WHEN m.out THEN $18::boolean END, CASE WHEN m.out THEN $19::uuid END, CASE WHEN m.out THEN $20::uuid END, $21::boolean AND m.amount > 0
		FROM unnest($8::uuid[], $9::text[], $10::numeric[], $11::numeric[], $12::date[], $13::smallint[], $14::uuid[], $15::uuid[], $16::boolean[])
			WITH ORDINALITY AS m (account, kind, amount, balance, value_on, part, other, charge, out, n) ORDER BY m.n`,
		done.ID, c.BusinessDate, b.way, b.receipt, b.reference, b.note, b.undoes, ids, kinds, sizes, balances, values, parts, others, charges, out, p.Channel, p.Cash, p.Home, p.Office, b.owed); err != nil {
		return done, err
	}
	for _, u := range b.uses {
		if _, err := tx.Exec(ctx, `INSERT INTO accounts.notice_use (notice_id, entry_id, amount) VALUES ($1, $2, $3)`, u.notice, done.ID, u.amount); err != nil {
			return done, err
		}
	}
	if b.order != nil {
		if _, err := tx.Exec(ctx, `UPDATE accounts.payment_order SET entry_id = $2, ended_on = $3 WHERE id = $1`, *b.order, done.ID, c.BusinessDate); err != nil {
			return done, err
		}
	}
	for _, do := range b.after {
		if err := do(ctx, tx, done.ID); err != nil {
			return done, err
		}
	}
	// Days that are counted already are counted again tonight.
	for i, m := range b.moves {
		if own(m.kind) {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts.interest SET again_from = least(again_from, $2) WHERE account_id = $1 AND through > $2`, m.h.id, values[i]); err != nil {
			return done, err
		}
	}
	return done, nil
}

// own says that the interest calculation itself makes these movements.
func own(k coreapi.MovementKind) bool {
	return slices.Contains([]coreapi.MovementKind{coreapi.MoveInterest, coreapi.MoveTax, coreapi.MoveOverdraft}, k)
}
