package loans

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// CashIn is cash that somebody brings to a counter for a loan. It counts from
// today. The counter moves the cash of its drawer in the same transaction.
type CashIn struct {
	Office uuid.UUID // where the drawer is
	Amount string
	Closes bool
	Extra  coreapi.LoanExtra
	Note   *string
}

// CashDone is what the counter writes on the receipt.
type CashDone struct {
	Entry, Office, Client     uuid.UUID
	Number, Receipt, Currency string
	Amount                    decimal.Decimal
	Left                      string // of the principal, or of what was written off
}

var errAtCounter = problem("cash_at_counter", "cash is taken back at the counter where it was paid")

// withCash gives the lines of a payment with the one of the drawer.
func (l *loan) withCash(ctx context.Context, q database.Querier, office uuid.UUID, amount decimal.Decimal, lines []ledger.Line) ([]ledger.Line, error) {
	tellers, err := ledger.AccountFor(ctx, q, ledger.CashWithTellers)
	if err != nil {
		return nil, err
	}
	drawer, err := l.line(tellers, amount.Neg())
	drawer.Office = office
	return append(slices.Clone(lines), drawer), err
}

func (l *loan) receipt(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID) (string, error) {
	if c.Trial() {
		return "", nil
	}
	return numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberReceipt, Office: office})
}

func (l *loan) done(entry uuid.UUID, receipt string, amount decimal.Decimal) CashDone {
	out := CashDone{Entry: entry, Office: l.office, Client: l.client, Number: l.number, Receipt: receipt, Currency: l.currency.Code(), Amount: amount, Left: l.text(l.principal)}
	if l.status == coreapi.LoanWrittenOff {
		out.Left = l.text(l.claim)
	}
	return out
}

// TakeCash pays a loan with cash. A loan that was written off gets what the
// client still brings.
func (m *Module) TakeCash(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in CashIn) (out CashDone, err error) {
	l, err := holdLoan(ctx, tx, id, nil)
	if err != nil {
		return out, err
	}
	amount, err := l.asked(in.Amount, "amount")
	if err != nil {
		return out, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return out, err
	}
	receipt, err := l.receipt(ctx, tx, c, in.Office)
	if err != nil {
		return out, err
	}
	note := value2(in.Note)
	post := func(source string, lines []ledger.Line) (uuid.UUID, error) {
		lines, err := l.withCash(ctx, tx, in.Office, amount, lines)
		if err != nil {
			return uuid.Nil, err
		}
		b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: l.id, Office: in.Office, Reference: receipt, Comment: note, Lines: lines})
		out.Entry = b.ID
		return b.ID, err
	}
	v := movement{amount: amount, value: c.BusinessDate, note: note, receipt: &receipt}
	switch {
	case l.status == coreapi.LoanWrittenOff && !in.Closes:
		income, err := l.owedStill(amount)
		if err != nil {
			return out, err
		}
		if v.entry, err = post("loan.recovery", []ledger.Line{income}); err != nil {
			return out, err
		}
		v.kind = coreapi.LoanRecovery
		if err := l.claims(ctx, tx, c, l.claim.Sub(amount), "Paid in cash after it was written off", v); err != nil {
			return out, err
		}
		return l.done(v.entry, receipt, amount), nil
	case l.status != coreapi.LoanRuns:
		return out, errOver
	}
	what, told := coreapi.LoanPays, "Payment in cash"
	v.kind = coreapi.LoanPayment
	if in.Closes {
		what, told = coreapi.LoanCloses, "Last payment in cash, before the end"
		v.kind = coreapi.LoanClosing
	}
	p, err := l.tries(what, c.BusinessDate, c.BusinessDate, amount, in.Extra)
	if err != nil {
		return out, err
	}
	move, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	if err := l.adds(ctx, tx, c, move, p.event); err != nil {
		return out, err
	}
	if err := m.settles(ctx, tx, c, l, move, p.is, paidIn(p.was), v, func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if err != nil {
			return uuid.Nil, err
		}
		return post("loan.payment", lines)
	}); err != nil {
		return out, err
	}
	return l.done(out.Entry, receipt, amount), l.told(ctx, tx, c, told, map[string]any{"amount": l.words(amount), "receipt": receipt, "note": note})
}

// GiveCashBack takes a payment in cash back, by its entry in the ledger. The
// counter gives the cash out of its drawer in the same transaction.
func (m *Module) GiveCashBack(ctx context.Context, tx pgx.Tx, c change.Record, id, entry, office uuid.UUID, reason string) (out CashDone, err error) {
	l, err := holdLoan(ctx, tx, id, nil)
	if err != nil {
		return out, err
	}
	var which uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM loans.movement WHERE loan_id = $1 AND entry_id = $2`, id, entry).Scan(&which); errors.Is(err, pgx.ErrNoRows) {
		return out, record.NotFound
	} else if err != nil {
		return out, err
	}
	receipt, err := l.receipt(ctx, tx, c, office)
	if err != nil {
		return out, err
	}
	v, err := m.takeBack(ctx, tx, c, l, which, reason, &receipt)
	if err != nil {
		return out, err
	}
	return l.done(v.entry, receipt, v.amount), nil
}

// ToServe finds loans that somebody pays at a counter. A loan of an office out
// of reach is found only by a whole number.
func ToServe(ctx context.Context, q database.Querier, text string) ([]coreapi.Loan, error) {
	found, who, err := accounts.Search(ctx, q, text, coreapi.NumberLoan)
	if err != nil {
		return nil, err
	}
	list, err := readLoans(ctx, q, `WHERE (a.id = ANY($1) OR a.client_id = ANY($2) OR a.group_id = ANY($2)) AND a.status IN ('active', 'written_off') ORDER BY a.client_id, a.id LIMIT 50`, found, who)
	if err != nil {
		return nil, err
	}
	if !strings.ContainsFunc(text, unicode.IsDigit) {
		list = slices.DeleteFunc(list, func(l *loan) bool { return reach.Check(ctx, l.office) != nil })
	}
	return shown(ctx, q, list)
}

// Brief gives one loan as a list has it.
func Brief(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.Loan, err error) {
	l, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	list, err := shown(ctx, q, []*loan{l})
	if err != nil {
		return out, err
	}
	return list[0], nil
}

// Parties names loans with their clients, as accounts.Parties does.
func Parties(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.CounterParty, error) {
	out := map[uuid.UUID]coreapi.CounterParty{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, number, client_id FROM loans.account WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p coreapi.CounterParty, err error) {
		return p, r.Scan(&p.Id, &p.Number, &p.Client)
	})
	if err != nil {
		return nil, err
	}
	who := make([]uuid.UUID, len(list))
	for n, p := range list {
		who[n] = p.Client
	}
	names, err := clients.Shorts(ctx, q, who)
	for _, p := range list {
		p.Name = names[p.Client].Name
		out[p.Id] = p
	}
	return out, err
}
