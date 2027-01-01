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
	"binascore.local/backend/platform/day"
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
	Step   *decimal.Decimal // the smallest amount that notes and coins can pay
}

// CashDone is what the counter writes on the receipt.
type CashDone struct {
	Entry, Office, Client     uuid.UUID
	Number, Receipt, Currency string
	Amount, Rounded           decimal.Decimal // the cash, and how much of it only rounds up
	Left                      string          // of the principal, or of what was written off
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

// nextStep is the next amount that notes and coins can pay.
func nextStep(amount decimal.Decimal, step *decimal.Decimal) decimal.Decimal {
	if step == nil || !step.IsPositive() {
		return amount
	}
	if over := amount.Mod(*step); over.IsPositive() {
		return amount.Add(*step).Sub(over)
	}
	return amount
}

// roundsUp says how much of the cash is only there because no coin pays the
// rest of a loan. It is nothing unless the cash is the next step after it.
func roundsUp(cash, most decimal.Decimal, step *decimal.Decimal) decimal.Decimal {
	if most.IsPositive() && nextStep(most, step).Equal(cash) {
		return cash.Sub(most)
	}
	return decimal.Zero
}

// triesCash works out a payment in cash. The last one may be a little more than
// the loan needs, up to the next step of the coins.
func (l *loan) triesCash(what coreapi.LoanPaymentWhat, on, today day.Date, cash decimal.Decimal, extra coreapi.LoanExtra, step *decimal.Decimal) (p pay, rounded decimal.Decimal, err error) {
	p, err = l.tries(what, on, today, cash, extra)
	if err == nil || p.most == nil {
		return p, rounded, err
	}
	if rounded = roundsUp(cash, *p.most, step); rounded.IsPositive() {
		p, err = l.tries(what, on, today, *p.most, extra)
	}
	return p, rounded, err
}

func (l *loan) receipt(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID) (string, error) {
	if c.Trial() {
		return "", nil
	}
	return numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberReceipt, Office: office})
}

func (l *loan) done(entry uuid.UUID, receipt string, amount, rounded decimal.Decimal) CashDone {
	out := CashDone{Entry: entry, Office: l.office, Client: l.client, Number: l.number, Receipt: receipt, Currency: l.currency.Code(), Amount: amount, Rounded: rounded, Left: l.text(l.principal)}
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
		if out.Rounded.IsPositive() {
			income, err := ledger.AccountFor(ctx, tx, ledger.CashRounding)
			if err != nil {
				return uuid.Nil, err
			}
			line, err := l.line(income, out.Rounded)
			if err != nil {
				return uuid.Nil, err
			}
			lines = append(lines, line)
		}
		b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: l.id, Office: in.Office, Reference: receipt, Comment: note, Lines: lines})
		out.Entry = b.ID
		return b.ID, err
	}
	v := movement{amount: amount, value: c.BusinessDate, note: note, receipt: &receipt}
	switch {
	case l.status == coreapi.LoanWrittenOff && !in.Closes:
		out.Rounded = roundsUp(amount, l.claim, in.Step)
		v.amount = amount.Sub(out.Rounded)
		income, err := l.owedStill(v.amount)
		if err != nil {
			return out, err
		}
		if v.entry, err = post("loan.recovery", []ledger.Line{income}); err != nil {
			return out, err
		}
		v.kind = coreapi.LoanRecovery
		if err := l.claims(ctx, tx, c, l.claim.Sub(v.amount), "Paid in cash after it was written off", v); err != nil {
			return out, err
		}
		return l.done(v.entry, receipt, amount, out.Rounded), l.receives(ctx, tx, c, Paid, v.amount, l.claim, receipt)
	case l.status != coreapi.LoanRuns:
		return out, errOver
	}
	what, told := coreapi.LoanPays, "Payment in cash"
	v.kind = coreapi.LoanPayment
	if in.Closes {
		what, told = coreapi.LoanCloses, "Last payment in cash, before the end"
		v.kind = coreapi.LoanClosing
	}
	p, rounded, err := l.triesCash(what, c.BusinessDate, c.BusinessDate, amount, in.Extra, in.Step)
	if err != nil {
		return out, err
	}
	out.Rounded, v.amount = rounded, p.event.Amount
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
	news := map[string]any{"amount": l.words(v.amount), "receipt": receipt, "note": note}
	if rounded.IsPositive() {
		news["cash"] = l.words(amount)
	}
	if err := l.receives(ctx, tx, c, Paid, v.amount, l.principal, receipt); err != nil {
		return out, err
	}
	return l.done(out.Entry, receipt, amount, rounded), l.told(ctx, tx, c, told, news)
}

// The receipts for cash that a client gets as a message. What an account paid
// is told with the account.
const (
	Paid      = "loans.paid"
	TakenBack = "loans.taken_back"
)

// receives leaves the receipt of a payment in cash for the phone.
func (l *loan) receives(ctx context.Context, tx pgx.Tx, c change.Record, kind string, amount, left decimal.Decimal, receipt string) error {
	if c.Trial() {
		return nil
	}
	return l.tell(ctx, tx, kind, map[string]string{"amount": l.words(amount), "left": l.words(left), "number": receipt})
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
	v, err := m.takeBack(ctx, tx, c, l, which, reason, &receipt, false)
	if err != nil {
		return out, err
	}
	left := l.principal
	if l.status == coreapi.LoanWrittenOff {
		left = l.claim
	}
	return l.done(v.entry, receipt, v.amount, decimal.Zero), l.receives(ctx, tx, c, TakenBack, v.amount.Abs(), left, receipt)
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
