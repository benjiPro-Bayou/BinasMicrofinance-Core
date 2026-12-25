package loans

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// backDays is how far back a payment can count, and how long it can be taken
// back. It is the same as for savings.
const backDays = 31

var errLater = problem("later_first", "something that came later needs this; take that back first")

// adds puts something that happened to a loan into its list.
func (l *loan) adds(ctx context.Context, tx pgx.Tx, c change.Record, movement uuid.UUID, e calculation.Event) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	var until *day.Date
	if !e.Until.IsZero() {
		until = &e.Until
	}
	l.events = append(l.events, event{id: id, movement: movement, Event: e})
	_, err = tx.Exec(ctx, `INSERT INTO loans.event (id, loan_id, on_day, kind, amount, of, extra, until_on, terms, movement_id, change_id) VALUES ($1, $2, $3, $4, $5, nullif($6, ''), nullif($7, ''), $8, $9, $10, $11)`,
		id, l.id, e.Date, e.Kind, e.Amount, e.Of, e.Extra, until, e.New, movement, c.ID)
	return err
}

// asked reads an amount that a person wrote.
func (l *loan) asked(text, field string) (decimal.Decimal, error) {
	sum, err := money.Parse(text, l.currency)
	if err != nil {
		return decimal.Zero, httpapi.Wrong(field, "too_many_decimals", fmt.Sprintf("at most %d digits after the point", l.currency.Decimals()))
	}
	if !sum.Decimal().IsPositive() {
		return decimal.Zero, httpapi.Wrong(field, "field_wrong", "this must be more than zero")
	}
	return sum.Decimal(), nil
}

// payers are the clients whose accounts can pay a loan: the borrower, the
// group and the guarantors who said yes.
func (l *loan) payers(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	who := []uuid.UUID{l.client}
	if l.group != nil {
		who = append(who, *l.group)
	}
	if l.application != nil {
		rows, err := q.Query(ctx, `SELECT client_id FROM loans.guarantor WHERE application_id = $1 AND answer = 'yes' ORDER BY client_id`, *l.application)
		if err != nil {
			return nil, err
		}
		more, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return nil, err
		}
		who = append(who, more...)
	}
	return who, nil
}

func (l *loan) payerAccounts(ctx context.Context, q database.Querier) ([]accounts.Brief, error) {
	who, err := l.payers(ctx, q)
	if err != nil {
		return nil, err
	}
	return moneyAccounts(ctx, q, l.currency.Code(), who...)
}

func (l *loan) payer(ctx context.Context, q database.Querier, account uuid.UUID) error {
	list, err := l.payerAccounts(ctx, q)
	if err == nil && !slices.ContainsFunc(list, func(b accounts.Brief) bool { return b.ID == account }) {
		err = httpapi.Wrong("account_id", "savings_wrong", "choose an active savings account of the client, the group or a guarantor in "+l.currency.Code())
	}
	return err
}

// counts says whether a payment can count from this day.
func (l *loan) countsFrom(on, today day.Date) error {
	first := l.since()
	if early := today.Add(-backDays); first.Before(early) {
		first = early
	}
	for _, e := range l.events {
		if !e.undone && (e.Kind == calculation.Close || e.Kind == calculation.Change) && first.Before(e.Date) {
			first = e.Date
		}
	}
	if on.Before(first) || today.Before(on) {
		return httpapi.Wrong("on", "day_outside", "this day must be from "+first.String()+" to "+today.String())
	}
	return nil
}

// ending is what the last payment of a loan on a day must be.
func (l *loan) ending(on day.Date) (calculation.Settlement, error) {
	if l.toCome.IsPositive() {
		return calculation.Settlement{}, problem("parts_wait", "a part of this loan still comes; say first that it is not needed")
	}
	if slices.ContainsFunc(l.happened(), func(e calculation.Event) bool { return on.Before(e.Date) }) {
		return calculation.Settlement{}, httpapi.Wrong("on", "date_wrong", "something was paid after this day already")
	}
	c, _ := l.terms(on)
	return c.Settle(l.happened(), on)
}

// pay is one payment before it is booked.
type pay struct {
	event calculation.Event
	was   calculation.State // before and after it, today
	is    calculation.State
	early decimal.Decimal
	most  *decimal.Decimal // what the loan takes, when this was refused
}

// tries works out what a payment does. Money that the loan does not need is
// not taken.
func (l *loan) tries(what coreapi.LoanPaymentWhat, on, today day.Date, amount decimal.Decimal, extra coreapi.LoanExtra) (p pay, err error) {
	if err := l.countsFrom(on, today); err != nil {
		return p, err
	}
	p.event = calculation.Event{Date: on, Kind: calculation.Pay, Amount: amount, Extra: calculation.Extra(extra)}
	if what == coreapi.LoanCloses {
		p.event.Kind, p.event.Extra = calculation.Close, ""
		s, err := l.ending(on)
		if err != nil {
			return p, err
		}
		if !s.Total.Equal(amount) {
			p.most = &s.Total
			return p, httpapi.Wrong("amount", "ending_changed", "on "+on.String()+" the loan ends with "+l.words(s.Total))
		}
	}
	err = l.after(&p, today)
	return p, err
}

// after compares the loan with and without something that happens now.
func (l *loan) after(p *pay, today day.Date) (err error) {
	c, _ := l.terms(today)
	happened := l.happened()
	if p.was, err = c.State(happened, today); err != nil {
		return err
	}
	if p.is, err = c.State(append(happened, p.event), today); err != nil {
		return err
	}
	if more := p.is.Back.Sub(p.was.Back); more.IsPositive() && p.event.Kind != calculation.Return {
		most := decimal.Max(p.event.Amount.Sub(more), decimal.Zero)
		p.most = &most
		return httpapi.Wrong("amount", "too_much", "this payment can be at most "+l.words(most))
	}
	for _, x := range p.is.Payments {
		if x.Event == len(happened) {
			p.early = x.Early
		}
	}
	return nil
}

// books what a payment did, writes it down and closes the loan when it was the
// last one.
func (m *Module) settles(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, id uuid.UUID, is calculation.State, was calculation.Amounts, v movement, post func(diff books) (uuid.UUID, error)) error {
	now, err := l.target(is)
	if err != nil {
		return err
	}
	v.id, v.books = id, now.without(l.booked)
	if v.entry, err = post(v.books); err != nil {
		return err
	}
	l.booked = now
	v.Amounts = paidIn(is).Sub(was)
	v.Principal = l.principal.Sub(is.Left)
	l.stands(is)
	if err := l.ends(ctx, tx, c, is); err != nil {
		return err
	}
	l.version++
	if err := write(ctx, tx, c, l); err != nil {
		return err
	}
	return l.moved(ctx, tx, c, v)
}

// takes books a payment from a savings account.
func (m *Module) takes(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, p pay, account uuid.UUID, kind coreapi.LoanMovementKind, note string, signed *[]uuid.UUID, agreed bool) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := l.adds(ctx, tx, c, id, p.event); err != nil {
		return err
	}
	return m.settles(ctx, tx, c, l, id, p.is, paidIn(p.was), movement{account: &account, kind: kind, amount: p.event.Amount, value: p.event.Date, note: note}, func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if err != nil {
			return uuid.Nil, err
		}
		done, err := m.Accounts.BookLoan(ctx, tx, c, accounts.ForLoan{Account: account, Money: p.event.Amount.Neg(), Source: "loan.payment", SourceID: l.id, Lines: lines, Signed: signed, Agreed: agreed, Estate: agreed && l.stopped != nil, Ends: !p.is.Ended.IsZero() && p.is.Left.IsZero(), What: "loan payment", Note: note})
		return done.ID, err
	})
}

// Pay pays a loan from a savings account.
func (m *Module) Pay(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanPaymentInput) (int, error) {
	in.Note = text(in.Note)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	amount, err := l.asked(in.Amount, "amount")
	if err != nil {
		return 0, err
	}
	if err := l.payer(ctx, tx, in.AccountId); err != nil {
		return 0, err
	}
	var extra coreapi.LoanExtra
	if in.Extra != nil {
		extra = *in.Extra
	}
	p, err := l.tries(in.What, in.On, c.BusinessDate, amount, extra)
	if err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return 0, err
	}
	kind, what := coreapi.LoanPayment, "Payment"
	if in.What == coreapi.LoanCloses {
		kind, what = coreapi.LoanClosing, "Last payment, before the end"
	}
	if err := m.takes(ctx, tx, c, l, p, in.AccountId, kind, value2(in.Note), in.SignedBy, false); err != nil {
		return 0, onAccount(err, "account_id")
	}
	return l.version, l.told(ctx, tx, c, what, map[string]any{"amount": l.words(amount), "account": in.AccountId, "counts from": in.On})
}

// Relieve pays a loan as goodwill of the institution, or lets go of what is
// due. Principal is never let go here; that is a write off.
func (m *Module) Relieve(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanReliefInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	before, err := l.state(c.BusinessDate)
	if err != nil {
		return 0, err
	}
	move, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	v := movement{kind: coreapi.LoanWaiver, note: in.Reason}
	what := "Not asked any more"
	if in.What == coreapi.Goodwill {
		if in.Amount == nil {
			return 0, httpapi.Wrong("amount", "field_missing", "this is needed")
		}
		if v.amount, err = l.asked(*in.Amount, "amount"); err != nil {
			return 0, err
		}
		p, err := l.tries(coreapi.LoanPays, c.BusinessDate, c.BusinessDate, v.amount, "")
		if err != nil {
			return 0, err
		}
		if err := l.adds(ctx, tx, c, move, p.event); err != nil {
			return 0, err
		}
		v.kind, what = coreapi.LoanGoodwill, "Paid as goodwill"
	} else {
		owed := before.Owed()
		for _, x := range []struct {
			field string
			text  *string
			of    calculation.Kind
			most  decimal.Decimal
		}{{"interest", in.Interest, calculation.OfInterest, owed.Interest}, {"fees", in.Fees, calculation.OfFee, owed.Fee}, {"penalties", in.Penalties, calculation.OfPenalty, owed.Penalty}, {"tax", in.Tax, calculation.OfTax, owed.Tax}} {
			if text(x.text) == nil {
				continue
			}
			sum, err := l.asked(*x.text, x.field)
			if err != nil {
				return 0, err
			}
			if x.most.LessThan(sum) {
				return 0, httpapi.Wrong(x.field, "too_much", "only "+l.words(x.most)+" of this is due")
			}
			if err := l.adds(ctx, tx, c, move, calculation.Event{Date: c.BusinessDate, Kind: calculation.Waive, Amount: sum, Of: x.of}); err != nil {
				return 0, err
			}
			v.amount = v.amount.Add(sum)
		}
		if v.amount.IsZero() {
			return 0, httpapi.Wrong("interest", "field_missing", "say how much is not asked any more")
		}
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, v.amount); err != nil {
		return 0, err
	}
	err = m.settles(ctx, tx, c, l, move, s, paidIn(before), v, func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if err != nil {
			return uuid.Nil, err
		}
		if v.kind == coreapi.LoanGoodwill {
			cost, err := l.line(l.books.Goodwill, v.amount.Neg())
			if err != nil {
				return uuid.Nil, err
			}
			lines = append(lines, cost)
		}
		if len(lines) == 0 {
			return uuid.Nil, nil
		}
		b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.relief", SourceID: l.id, Office: l.office, Comment: in.Reason, Lines: lines})
		return b.ID, err
	})
	if err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, what, map[string]any{"amount": l.words(v.amount), "reason": in.Reason})
}

// Refund gives money back that the loan did not need.
func (m *Module) Refund(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanRefundInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, err := holdLoan(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	amount, err := l.asked(in.Amount, "amount")
	if err != nil {
		return 0, err
	}
	if l.held.LessThan(amount) {
		return 0, httpapi.Wrong("amount", "too_much", l.words(l.held)+" of the client is here")
	}
	if err := l.payer(ctx, tx, in.AccountId); err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return 0, err
	}
	if err := m.gives(ctx, tx, c, l, amount, in.AccountId, in.Reason); err != nil {
		return 0, onAccount(err, "account_id")
	}
	return l.version, l.told(ctx, tx, c, "Given back what was too much", map[string]any{"amount": l.words(amount), "account": in.AccountId, "reason": in.Reason})
}

func (m *Module) gives(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, amount decimal.Decimal, account uuid.UUID, reason string) error {
	p := pay{event: calculation.Event{Date: c.BusinessDate, Kind: calculation.Return, Amount: amount}}
	if err := l.after(&p, c.BusinessDate); err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := l.adds(ctx, tx, c, id, p.event); err != nil {
		return err
	}
	return m.settles(ctx, tx, c, l, id, p.is, paidIn(p.was), movement{account: &account, kind: coreapi.LoanRefund, amount: amount, note: reason}, func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if err != nil {
			return uuid.Nil, err
		}
		done, err := m.Accounts.BookLoan(ctx, tx, c, accounts.ForLoan{Account: account, Money: amount, Source: "loan.refund", SourceID: l.id, Lines: lines, What: "loan money given back", Note: reason})
		return done.ID, err
	})
}

// Undo takes back a payment, goodwill, a waiver, a charge or a refund. The entry gets its
// opposite, and what the days since then made of it is booked beside it.
func (m *Module) Undo(ctx context.Context, tx pgx.Tx, c change.Record, id, which uuid.UUID, in coreapi.LoanUndoing) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, err := holdLoan(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	if _, err := m.takeBack(ctx, tx, c, l, which, in.Reason, nil, false); err != nil {
		return 0, err
	}
	return l.version, nil
}

// takeBack gives the movement that takes the other one back. Cash needs the
// number of a receipt, which only the counter has. What an insurer paid is
// taken back where its answer was written down.
func (m *Module) takeBack(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, which uuid.UUID, reason string, receipt *string, insurer bool) (now movement, err error) {
	var v movement
	var entry *uuid.UUID
	var office uuid.UUID
	var on day.Date
	var undone bool
	err = tx.QueryRow(ctx, `SELECT kind, amount, entry_id, account_id, receipt, coalesce(books, '{}'), coalesce(office_id, $3), business_date, value_on, EXISTS (SELECT FROM loans.movement u WHERE u.loan_id = $1 AND u.undoes = $2)
		FROM loans.movement WHERE loan_id = $1 AND id = $2`, l.id, which, l.office).Scan(&v.kind, &v.amount, &entry, &v.account, &v.receipt, &v.books, &office, &on, &v.value, &undone)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return now, record.NotFound
	case err != nil:
		return now, err
	case !slices.Contains([]coreapi.LoanMovementKind{coreapi.LoanPayment, coreapi.LoanClosing, coreapi.LoanGoodwill, coreapi.LoanWaiver, coreapi.LoanCharge, coreapi.LoanRefund, coreapi.LoanNewTerms, coreapi.LoanRecovery}, v.kind):
		return now, problem("not_undoable", "only payments, waivers, charges by hand, refunds and new terms are taken back here")
	case undone:
		return now, problem("already_undone", "this was taken back already")
	case (v.receipt == nil) != (receipt == nil):
		return now, errAtCounter
	case insurer != (v.account == nil && v.receipt == nil && (v.kind == coreapi.LoanPayment || v.kind == coreapi.LoanClosing)):
		return now, problem("insurer_paid", "an insurer paid this; change its answer in the case of the death")
	case on.Before(c.BusinessDate.Add(-backDays)):
		return now, problem("too_old", fmt.Sprintf("this is more than %d days ago; book a new payment", backDays))
	case l.replacedBy != nil:
		return now, problem("loan_replaced", "a new loan paid this one back")
	case v.kind == coreapi.LoanRecovery && l.status == coreapi.LoanWrittenOff:
		return m.unrecover(ctx, tx, c, l, which, v, *entry, reason, receipt)
	case l.status != coreapi.LoanRuns && l.status != coreapi.LoanPaidBack:
		return now, errOver
	case office != l.office:
		return now, problem("office_changed", "this was booked in the office where the loan was before; book a new payment")
	}
	for n := range l.events {
		e := &l.events[n]
		if e.undone || e.movement == which || !(which.String() < e.id.String()) {
			continue
		}
		// New terms were made from what was there. What came after them was
		// worked out with them, only a night with a pause was not.
		if e.Kind == calculation.Change || v.kind == coreapi.LoanNewTerms && e.Kind != calculation.Excuse {
			return now, errLater
		}
	}
	rows, err := tx.Query(ctx, `UPDATE loans.event SET undone = true WHERE loan_id = $1 AND movement_id = $2 RETURNING id`, l.id, which)
	if err != nil {
		return now, err
	}
	gone, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return now, err
	}
	was, err := l.state(c.BusinessDate)
	if err != nil {
		return now, err
	}
	for n := range l.events {
		if slices.Contains(gone, l.events[n].id) {
			l.events[n].undone = true
		}
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return now, errLater
	}
	if l.status == coreapi.LoanPaidBack && (s.Ended.IsZero() || s.Left.IsPositive()) {
		who, err := clients.Shorts(ctx, tx, []uuid.UUID{l.client})
		if err != nil {
			return now, err
		}
		if who[l.client].Status != coreapi.ClientActive && who[l.client].Status != coreapi.ClientDeceased {
			return now, problem("client_over", "this client is not active any more, so the loan cannot run again")
		}
		if err := ledger.ReopenCustomer(ctx, tx, l.id); err != nil {
			return now, err
		}
		l.status, l.closedOn, l.well = coreapi.LoanRuns, nil, nil
	}
	back := uuid.Nil
	switch {
	case v.account != nil:
		if back, err = m.Accounts.TakeBackLoan(ctx, tx, c, *entry, reason); err != nil {
			return now, err
		}
	case entry != nil:
		b, err := ledger.Undo(ctx, tx, c, *entry, reason)
		if err != nil {
			return now, err
		}
		back = b.ID
	}
	l.booked = l.booked.without(v.books)
	if err := l.adjust(ctx, tx, c, s, "loan.undoing"); err != nil {
		return now, err
	}
	if err := worth(ctx, tx, c, l.currency, v.amount); err != nil {
		return now, err
	}
	now = movement{entry: back, account: v.account, kind: coreapi.LoanUndone, amount: v.amount, note: reason, receipt: receipt, undoes: &which, Amounts: paidIn(s).Sub(paidIn(was))}
	now.Principal = l.principal.Sub(s.Left)
	l.stands(s)
	if err := l.ends(ctx, tx, c, s); err != nil {
		return now, err
	}
	l.version++
	if err := write(ctx, tx, c, l); err != nil {
		return now, err
	}
	if err := l.moved(ctx, tx, c, now); err != nil {
		return now, err
	}
	return now, l.told(ctx, tx, c, "Taken back", map[string]any{"amount": l.words(v.amount), "from": v.value, "reason": reason})
}

// Paying says from which account a loan is paid, and whether by itself.
func (m *Module) Paying(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanPayingInput) (int, error) {
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if err := l.payer(ctx, tx, in.AccountId); err != nil {
		return 0, err
	}
	if in.Automatic {
		if err := m.agrees(ctx, tx, c, l, in.AccountId, in.SignedBy); err != nil {
			return 0, onAccount(err, "account_id")
		}
	}
	l.money, l.automatic = &in.AccountId, in.Automatic
	l.version++
	if err := write(ctx, tx, c, l); err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, "How it is paid", map[string]any{"account": in.AccountId, "by itself": in.Automatic})
}

// agrees checks the signatures for payments that come by themselves. The
// largest one until the end counts.
func (m *Module) agrees(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, account uuid.UUID, signed *[]uuid.UUID) error {
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return err
	}
	largest := s.Owed().Total()
	for _, d := range s.Future {
		largest = decimal.Max(largest, d.Open().Total())
	}
	return m.Accounts.AgreesToPay(ctx, tx, c, account, largest, signed)
}

// Taking gives the loans of an office that are due and are paid by themselves,
// and those that are over and still have money of the client.
func Taking(ctx context.Context, tx pgx.Tx, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM loans.account WHERE office_id = $1 AND id > $2 AND (status = 'active' AND automatic AND stopped_on IS NULL AND owed > 0 OR status = 'closed' AND held > 0) ORDER BY id LIMIT $3`, office, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// TakeDue takes what is due from the savings of the clients, as much as there
// is, before the late days are counted. It is tried again every night.
func (m *Module) TakeDue(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	list, err := readLoans(ctx, tx, `WHERE a.id = ANY($1) AND a.money_id IS NOT NULL ORDER BY a.id FOR UPDATE`, ids)
	if err != nil || len(list) == 0 {
		return err
	}
	if err := whole(ctx, tx, list); err != nil {
		return err
	}
	var from []uuid.UUID
	for _, l := range list {
		from = append(from, *l.money)
	}
	slices.SortFunc(from, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	there, last, err := m.Accounts.ForLoans(ctx, tx, c, slices.Compact(from))
	if err != nil {
		return err
	}
	for _, l := range list {
		if err := m.takeOne(ctx, tx, c, l, there, last); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) takeOne(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, there, last map[uuid.UUID]decimal.Decimal) error {
	money, can := there[*l.money]
	if !can {
		return nil
	}
	// What the client cannot do now, such as too much money on an account of
	// this level, must not stop the others.
	err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		if l.status != coreapi.LoanRuns {
			if err := m.gives(ctx, tx, c, l, l.held, *l.money, "More than the loan needed"); err != nil {
				return err
			}
			return l.told(ctx, tx, c, "Given back what was too much", map[string]any{"account": *l.money})
		}
		if l.stopped != nil {
			return nil // who pays is decided in the case of the death
		}
		s, err := l.state(c.BusinessDate)
		if err != nil {
			return err
		}
		if len(s.Future) == 0 && last[l.id].GreaterThanOrEqual(s.Owed().Total()) {
			money = decimal.Max(money, last[l.id]) // the savings that the loan holds pay the end of it
		}
		amount := decimal.Min(money, s.Owed().Total())
		if !amount.IsPositive() {
			return nil
		}
		p := pay{event: calculation.Event{Date: c.BusinessDate, Kind: calculation.Pay, Amount: amount}}
		if err := l.after(&p, c.BusinessDate); err != nil {
			return err
		}
		if err := m.takes(ctx, tx, c, l, p, *l.money, coreapi.LoanPayment, "Taken on its day", nil, true); err != nil {
			return err
		}
		there[*l.money] = money.Sub(amount)
		return l.told(ctx, tx, c, "Payment", map[string]any{"amount": l.words(amount), "account": *l.money, "by itself": true})
	})
	var why httpapi.Problem
	if errors.As(err, &why) {
		return nil
	}
	return err
}

// Payment says what a loan needs on a day, and what a payment would do. In cash
// it goes in steps.
func Payment(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.PreviewLoanPaymentParams, step *decimal.Decimal) (out coreapi.LoanPaymentPreview, err error) {
	l, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if err := whole(ctx, q, []*loan{l}); err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	out = coreapi.LoanPaymentPreview{On: today, Held: l.text(l.held), Extra: coreapi.LoanExtra(l.contract.Extra), Accounts: []coreapi.LoanPayerAccount{}}
	if p.On != nil {
		out.On = *p.On
	}
	if l.status == coreapi.LoanCancelled || l.status == coreapi.LoanSold {
		out.Due = l.amounts(calculation.Amounts{})
		return out, nil
	}
	list, err := l.payerAccounts(ctx, q)
	if err != nil {
		return out, err
	}
	var who []uuid.UUID
	for _, b := range list {
		who = append(who, b.Client)
	}
	names, err := clients.Shorts(ctx, q, who)
	if err != nil {
		return out, err
	}
	for _, b := range list {
		out.Accounts = append(out.Accounts, coreapi.LoanPayerAccount{Id: b.ID, Number: b.Number, Product: b.Product, Owner: names[b.Client].Name, Available: b.Available.StringFixed(b.Places)})
	}
	says := func(err error) error {
		var why httpapi.Problem
		if errors.As(err, &why) {
			out.Problem = &why.Message
			return nil
		}
		return err
	}
	if l.status == coreapi.LoanWrittenOff {
		out.Due = l.amounts(calculation.Amounts{Principal: l.claim})
		return out, nil
	}
	if err := l.countsFrom(out.On, today); err != nil {
		out.Due = l.amounts(calculation.Amounts{})
		return out, says(err)
	}
	s, err := l.state(out.On)
	if err != nil {
		return out, err
	}
	out.Due = l.amounts(s.Owed())
	if l.status != coreapi.LoanRuns {
		return out, nil
	}
	if end, err := l.ending(out.On); err == nil {
		out.Close, out.CloseFee, out.CloseSaves = ptr(l.text(end.Total)), ptr(l.text(end.Early.Fee)), ptr(l.text(end.Saved))
	} else if err := says(err); err != nil {
		return out, err
	}
	closes := p.What != nil && *p.What == coreapi.LoanCloses
	if out.Problem != nil && closes {
		return out, nil
	}
	out.Problem = nil
	if p.Amount == nil && !closes {
		return out, nil
	}
	sum, what, extra := decimal.Zero, coreapi.LoanPays, coreapi.LoanExtra("")
	if closes {
		what = coreapi.LoanCloses
		sum, err = l.asked(*out.Close, "amount")
		sum = nextStep(sum, step)
	} else {
		sum, err = l.asked(*p.Amount, "amount")
	}
	if err != nil {
		return out, err
	}
	if p.Extra != nil {
		extra = *p.Extra
	}
	x, rounded, err := l.triesCash(what, out.On, today, sum, extra, step)
	if err != nil {
		return out, says(err)
	}
	o := x.is.Outlook()
	out.Result = &coreapi.LoanPaymentResult{Amount: l.text(x.event.Amount), Amounts: l.amounts(paidIn(x.is).Sub(paidIn(x.was))), Early: l.text(x.early), Held: l.text(x.is.Held.Add(x.is.Back)), Closes: !x.is.Ended.IsZero(), Payments: o.Count, Interest: l.text(o.Interest)}
	if rounded.IsPositive() {
		out.Result.Rounded = ptr(l.text(rounded))
	}
	if o.Count > 0 {
		out.Result.NextOn, out.Result.NextAmount, out.Result.LastOn = &o.Next, ptr(l.text(o.NextPay)), &o.Last
	}
	return out, nil
}
