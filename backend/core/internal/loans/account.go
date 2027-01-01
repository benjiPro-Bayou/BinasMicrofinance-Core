package loans

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/limits"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// AccountRecord is how the audit trail calls a loan that was paid out.
const AccountRecord = "loans.account"

// wellDays: a loan that was never later than this was paid back well, and the
// next one counts as a step further.
const wellDays = 30

// cureAfter is for products that do not say after how many payments on time in
// a row the late days from before new terms are forgotten.
const cureAfter = 3

// Module pays loans out and takes payments through the savings of clients.
type Module struct {
	Accounts *accounts.Module
	Limits   *limits.Module
}

var (
	errOver    = problem("loan_over", "this loan is not running any more")
	errNoSpace = problem("sample_impossible", "no loan can be made with these values")
)

// books are amounts on accounts of the ledger. Above zero is a credit.
type books map[uuid.UUID]decimal.Decimal

// share is a part of something for one account of the ledger.
type share struct {
	Account uuid.UUID       `json:"account"`
	Weight  decimal.Decimal `json:"weight"`
}

// kept are the books of a loan. FeeTo divides the fees of the installments when
// they go to several accounts.
type kept struct {
	products.LoanBooks
	FeeTo []share `json:"fee_to,omitempty"`
	// FeeWeights is what each of those fees brings in the whole loan.
	FeeWeights []decimal.Decimal `json:"fee_weights,omitempty"`
	Savings    *saved            `json:"savings,omitempty"`
}

// startFee is a fee that was paid when money went out.
type startFee struct {
	Name     string          `json:"name"`
	Amount   decimal.Decimal `json:"amount"`
	Tax      decimal.Decimal `json:"tax"`
	How      string          `json:"how"`
	Optional bool            `json:"optional,omitempty"`
	Income   uuid.UUID       `json:"income"`
	Taxes    []share         `json:"taxes,omitempty"` // the weight is the amount
}

func (f startFee) all() decimal.Decimal { return f.Amount.Add(f.Tax) }

// tranche is one part of a loan that is not paid out at once.
type tranche struct {
	number  int
	amount  decimal.Decimal
	planned day.Date
	status  coreapi.LoanPartStatus
	paidOn  *day.Date
	note    *string
	files   []uuid.UUID
}

type event struct {
	id, movement uuid.UUID
	calculation.Event
	undone bool
	reason *string
	files  []uuid.UUID
}

// loan is a loan that was paid out.
type loan struct {
	id, client, office, officer, product uuid.UUID
	application, group, money            *uuid.UUID
	control                              uuid.UUID
	number                               string
	currency                             money.Currency
	amount                               decimal.Decimal
	contract                             calculation.Contract
	from                                 products.LoanFrom
	books                                kept
	booked                               books
	start                                []startFee
	status                               coreapi.LoanStatus
	paidOn                               day.Date
	closedOn                             *day.Date
	reason, purpose, sector, employer    *string
	insider, counts, automatic           bool
	well                                 *bool
	through                              day.Date
	principal, toCome, owed, past        decimal.Decimal
	costs, accrued, held                 decimal.Decimal
	nextOn, lastOn                       *day.Date
	nextAmount                           *decimal.Decimal
	lateDays, groupDays, lateMost        int
	monthly, claim                       decimal.Decimal
	replacedBy                           *uuid.UUID
	chargedOff                           *day.Date
	stopped                              *day.Date // nothing is added since then, because the client died
	version                              int

	events []event
	parts  []tranche
}

func (l *loan) text(d decimal.Decimal) string { return d.StringFixed(int32(l.currency.Decimals())) }
func (l *loan) words(d decimal.Decimal) string {
	return l.currency.Code() + " " + l.text(d)
}

const loanColumns = `a.id, a.client_id, a.office_id, a.officer_id, a.product_id, a.application_id, a.group_id, a.money_id, a.control_id, a.number, a.currency, a.amount, a.contract, a.terms_from, a.books, a.booked, a.start_fees,
	a.status, a.paid_on, a.closed_on, a.reason, a.purpose, a.sector, a.employer, a.insider, a.counts, a.well_paid, a.through, a.principal, a.to_come, a.owed, a.past, a.costs_owed, a.accrued, a.held, a.next_on, a.last_on,
	a.next_amount, a.late_days, a.group_days, a.late_most, a.monthly, a.version, a.automatic, a.replaced_by, a.charged_off_on, a.claim, a.stopped_on`

// readLoans gives loans without what happened to them.
func readLoans(ctx context.Context, q database.Querier, rest string, args ...any) ([]*loan, error) {
	rows, err := q.Query(ctx, `SELECT `+loanColumns+` FROM loans.account a `+rest, args...)
	if err != nil {
		return nil, err
	}
	codes := map[string]money.Currency{}
	var code []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*loan, error) {
		l := &loan{}
		var currency string
		var contract, from, books, booked, start []byte
		if err := r.Scan(&l.id, &l.client, &l.office, &l.officer, &l.product, &l.application, &l.group, &l.money, &l.control, &l.number, &currency, &l.amount, &contract, &from, &books, &booked, &start,
			&l.status, &l.paidOn, &l.closedOn, &l.reason, &l.purpose, &l.sector, &l.employer, &l.insider, &l.counts, &l.well, &l.through, &l.principal, &l.toCome, &l.owed, &l.past, &l.costs, &l.accrued, &l.held, &l.nextOn, &l.lastOn,
			&l.nextAmount, &l.lateDays, &l.groupDays, &l.lateMost, &l.monthly, &l.version, &l.automatic, &l.replacedBy, &l.chargedOff, &l.claim, &l.stopped); err != nil {
			return nil, err
		}
		code = append(code, currency)
		return l, errors.Join(json.Unmarshal(contract, &l.contract), json.Unmarshal(from, &l.from), json.Unmarshal(books, &l.books), json.Unmarshal(booked, &l.booked), json.Unmarshal(start, &l.start))
	})
	if err != nil {
		return nil, err
	}
	for n, l := range list {
		c, known := codes[code[n]]
		if !known {
			if c, err = organisation.Currency(ctx, q, code[n]); err != nil {
				return nil, err
			}
			codes[code[n]] = c
		}
		l.currency = c
	}
	return list, nil
}

// whole adds what happened to the loans.
func whole(ctx context.Context, q database.Querier, list []*loan) error {
	byID, ids := map[uuid.UUID]*loan{}, make([]uuid.UUID, len(list))
	for n, l := range list {
		byID[l.id], ids[n] = l, l.id
	}
	rows, err := q.Query(ctx, `SELECT loan_id, id, on_day, kind, amount, coalesce(of, ''), coalesce(extra, ''), until_on, terms, undone, coalesce(movement_id, id), reason, files FROM loans.event WHERE loan_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return err
	}
	var id uuid.UUID
	var e event
	var until *day.Date
	var terms []byte
	if _, err := pgx.ForEachRow(rows, []any{&id, &e.id, &e.Date, &e.Kind, &e.Amount, &e.Of, &e.Extra, &until, &terms, &e.undone, &e.movement, &e.reason, &e.files}, func() error {
		x := e
		if until != nil {
			x.Until = *until
		}
		if terms != nil {
			if err := json.Unmarshal(terms, &x.New); err != nil {
				return err
			}
		}
		byID[id].events = append(byID[id].events, x)
		return nil
	}); err != nil {
		return err
	}
	if rows, err = q.Query(ctx, `SELECT loan_id, number, amount, planned_on, status, paid_on, note, files FROM loans.tranche WHERE loan_id = ANY($1) ORDER BY loan_id, number`, ids); err != nil {
		return err
	}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (bool, error) {
		var t tranche
		if err := r.Scan(&id, &t.number, &t.amount, &t.planned, &t.status, &t.paidOn, &t.note, &t.files); err != nil {
			return false, err
		}
		byID[id].parts = append(byID[id].parts, t)
		return true, nil
	})
	return err
}

// holdLoan reads a loan for a change. Nobody else changes it until then.
func holdLoan(ctx context.Context, tx pgx.Tx, id uuid.UUID, version *int) (*loan, error) {
	list, err := readLoans(ctx, tx, `WHERE a.id = $1 FOR UPDATE`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, record.NotFound
	}
	l := list[0]
	if err := reach.Check(ctx, l.office); err != nil {
		return nil, err
	}
	if version != nil && l.version != *version {
		return nil, record.Changed
	}
	return l, whole(ctx, tx, list)
}

// plan is what the client pays now: as it was agreed, or as it was changed.
func (l *loan) plan() calculation.Loan {
	for n := len(l.events) - 1; n >= 0; n-- {
		if e := l.events[n]; e.Kind == calculation.Change && !e.undone {
			return e.New.Loan
		}
	}
	return l.contract.Terms.Loan
}

// end is the day of the last payment as it was agreed.
func (l *loan) end() day.Date {
	x := l.plan()
	if n := len(x.Dates); n > 0 {
		return x.Dates[n-1].Due
	}
	return calculation.After(x.Paid, x.Count*x.Every, x.Unit)
}

// terms is the contract as it is on a day: with the parts that were really
// paid out, on their real days, and those that can still come.
func (l *loan) terms(on day.Date) (c calculation.Contract, toCome decimal.Decimal) {
	c = l.contract
	x := &c.Terms.Loan
	x.Later = nil
	for _, t := range l.parts {
		if t.number == 1 {
			continue // it is the loan itself
		}
		switch t.status {
		case coreapi.PartPaid:
			x.Later = append(x.Later, calculation.Movement{Date: *t.paidOn, Amount: t.amount})
			continue
		case coreapi.PartWaits:
			at := t.planned
			if !on.Before(at) {
				at = on.Add(1)
			}
			if at.Before(l.end()) {
				x.Later = append(x.Later, calculation.Movement{Date: at, Amount: t.amount})
				toCome = toCome.Add(t.amount)
				continue
			}
		}
		x.Principal = x.Principal.Sub(t.amount)
	}
	return c, toCome
}

// happened are the events that count.
func (l *loan) happened() []calculation.Event {
	out := make([]calculation.Event, 0, len(l.events))
	for _, e := range l.events {
		if !e.undone {
			out = append(out, e.Event)
		}
	}
	return out
}

func (l *loan) state(on day.Date) (calculation.State, error) {
	c, _ := l.terms(on)
	return c.State(l.happened(), on)
}

// lateIncome says that the loan is so late that only what is paid is income.
func (l *loan) lateIncome(s calculation.State) bool {
	return l.chargedOff != nil || l.from.IncomeStops > 0 && s.GroupDays() >= l.from.IncomeStops
}

// target is what must be booked of a loan in this state. The difference to
// what is booked already is the next entry, whatever happened in between.
func (l *loan) target(s calculation.State) (books, error) {
	out := books{}
	put := func(account uuid.UUID, d decimal.Decimal) {
		if !d.IsZero() {
			out[account] = out[account].Add(d)
		}
	}
	put(l.control, s.Left.Neg())
	put(l.books.Overpayment, s.Held.Add(s.Back))
	// What is paid, or went into new principal, is not receivable any more.
	gone := paidIn(s)
	for _, d := range s.Dues {
		gone = gone.Add(d.Moved)
	}
	earned := s.Earned
	if l.books.Method == "upfront" {
		earned.Interest = earned.Interest.Sub(s.Accrued)
		for _, d := range s.Future {
			earned.Interest = earned.Interest.Add(d.Interest).Sub(d.Waived.Interest)
			earned.Fee = earned.Fee.Add(d.Fee).Sub(d.Waived.Fee)
		}
	}
	only := l.books.Method == "cash" || l.lateIncome(s)
	income := func(earned, gone decimal.Decimal, receivable uuid.UUID) decimal.Decimal {
		if only || earned.LessThan(gone) {
			earned = gone
		}
		put(receivable, gone.Sub(earned))
		return earned
	}
	put(l.books.InterestIncome, income(earned.Interest, gone.Interest, l.books.Interest))
	put(l.books.PenaltyIncome, income(earned.Penalty, gone.Penalty, l.books.Penalties))
	if err := l.divide(put, income(earned.Fee, gone.Fee, l.books.Fees), l.books.FeeTo, l.books.FeeIncome); err != nil {
		return nil, err
	}
	return out, l.divide(put, gone.Tax, l.taxTo(s), uuid.Nil)
}

// paidIn is all that was paid until now, by what it paid.
func paidIn(s calculation.State) (a calculation.Amounts) {
	for _, p := range s.Payments {
		a = a.Add(p.Paid)
	}
	return a
}

// divide puts an amount on several accounts by their weights.
func (l *loan) divide(put func(uuid.UUID, decimal.Decimal), amount decimal.Decimal, to []share, otherwise uuid.UUID) error {
	if amount.IsZero() {
		return nil
	}
	if len(to) < 2 {
		if len(to) == 1 {
			otherwise = to[0].Account
		}
		if otherwise == uuid.Nil {
			return errors.New("loans: there is tax, and the books of the loan name no account for it")
		}
		put(otherwise, amount)
		return nil
	}
	weights := make([]decimal.Decimal, len(to))
	for n, s := range to {
		weights[n] = s.Weight
	}
	parts, err := l.rounding().Share(amount, weights)
	for n := range parts {
		put(to[n].Account, parts[n])
	}
	return err
}

func (l *loan) rounding() calculation.Rounding {
	x := l.contract.Terms.Loan
	return calculation.Rounding{Decimals: x.Decimals, HalfEven: x.HalfEven}
}

// taxTo says which tax offices get the tax of a loan. A payment names only the
// whole tax, so it is divided as all taxes of the loan are.
func (l *loan) taxTo(s calculation.State) (out []share) {
	add := func(on decimal.Decimal, list []products.TaxTo) {
		for _, t := range list {
			n := slices.IndexFunc(out, func(x share) bool { return x.Account == t.To })
			if n < 0 {
				n, out = len(out), append(out, share{Account: t.To})
			}
			out[n].Weight = out[n].Weight.Add(on.Mul(t.Percent))
		}
	}
	var all calculation.Amounts
	for _, list := range [][]calculation.Due{s.Dues, s.Future} {
		for _, d := range list {
			all = all.Add(d.Amounts)
		}
	}
	add(all.Interest, l.books.InterestTaxes)
	add(all.Penalty, l.books.PenaltyTaxes)
	each := 0
	for n, f := range l.contract.Terms.Fees {
		if f.When == calculation.EachInstallment {
			add(l.books.FeeWeights[each], l.books.Charges[n].Taxes)
			each++
		}
	}
	if len(out) > 1 {
		used := slices.DeleteFunc(slices.Clone(out), func(x share) bool { return x.Weight.IsZero() })
		if len(used) > 0 {
			return used
		}
	}
	return out
}

func (l *loan) line(account uuid.UUID, d decimal.Decimal) (ledger.Line, error) {
	x := ledger.Line{Office: l.office, Account: account}
	if account == l.control {
		x.Customer = l.id
	}
	a, err := money.FromDecimal(d.Abs(), l.currency)
	if d.IsNegative() {
		x.Debit = a
	} else {
		x.Credit = a
	}
	return x, err
}

func byKey(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }

// without gives the difference between two books, by account.
func (b books) without(was books) books {
	out := books{}
	for id, d := range b {
		out[id] = d
	}
	for id, d := range was {
		out[id] = out[id].Sub(d)
	}
	for id, d := range out {
		if d.IsZero() {
			delete(out, id)
		}
	}
	return out
}

func (b books) order() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(b))
	for id := range b {
		out = append(out, id)
	}
	slices.SortFunc(out, byKey)
	return out
}

// lines are the sides of an entry that belong to the loan itself.
func (l *loan) lines(d books) (out []ledger.Line, err error) {
	for _, id := range d.order() {
		x, err := l.line(id, d[id])
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// feeLines are the sides for fees that go out of the money at once. Below zero
// they come back.
func (l *loan) feeLines(list []startFee, back bool) (out []ledger.Line, err error) {
	d := books{}
	for _, f := range list {
		d[f.Income] = d[f.Income].Add(f.Amount)
		for _, t := range f.Taxes {
			d[t.Account] = d[t.Account].Add(t.Weight)
		}
	}
	if back {
		d = books{}.without(d)
	}
	return l.lines(d.without(nil))
}

// stands writes down how the loan stands in a state.
func (l *loan) stands(s calculation.State) {
	owed := s.Owed()
	l.through, l.principal, l.owed, l.costs = s.On, s.Left, owed.Total(), owed.Total().Sub(owed.Principal)
	l.past, l.accrued, l.held = past(s).Total(), s.Accrued, s.Held.Add(s.Back)
	_, l.toCome = l.terms(s.On)
	o := s.Outlook()
	l.nextOn, l.nextAmount = nil, nil
	if !o.Next.IsZero() {
		l.nextOn, l.nextAmount, l.lastOn = &o.Next, &o.NextPay, &o.Last
	}
	l.stopped = l.halted()
	l.lateDays, l.groupDays, l.lateMost = s.Late, s.GroupDays(), max(l.lateMost, s.Late)
}

// halted is the day since which nothing is added, unless somebody agreed to new
// terms later.
func (l *loan) halted() (on *day.Date) {
	for _, e := range l.events {
		switch {
		case e.undone:
		case e.Kind == calculation.Stop:
			on = &e.Date
		case e.Kind == calculation.Change:
			on = nil
		}
	}
	return on
}

// past is what was due on an earlier day and is still open.
func past(s calculation.State) (a calculation.Amounts) {
	for _, d := range s.Dues {
		if d.On.Before(s.On) {
			a = a.Add(d.Open())
		}
	}
	return a
}

// insert writes a new loan.
func (l *loan) insert(ctx context.Context, tx pgx.Tx, c change.Record) error {
	l.version = 1
	if _, err := tx.Exec(ctx, `
		INSERT INTO loans.account (id, client_id, office_id, officer_id, product_id, application_id, group_id, money_id, control_id, number, currency, amount, contract, terms_from, books, booked, start_fees, status, paid_on, purpose, sector, employer,
			insider, counts, through, principal, to_come, owed, past, costs_owed, accrued, held, next_on, last_on, next_amount, late_days, group_days, late_most, monthly, automatic, version, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, $34, $35, $36, $37, $38, $39, $40, 1, $41)`,
		l.id, l.client, l.office, l.officer, l.product, l.application, l.group, l.money, l.control, l.number, l.currency.Code(), l.amount, l.contract, l.from, l.books, l.booked, l.fees(), l.status, l.paidOn, l.purpose, l.sector, l.employer,
		l.insider, l.counts, l.through, l.principal, l.toCome, l.owed, l.past, l.costs, l.accrued, l.held, l.nextOn, l.lastOn, l.nextAmount, l.lateDays, l.groupDays, l.lateMost, l.monthly, l.automatic, c.ID); err != nil {
		return err
	}
	for _, t := range l.parts {
		if _, err := tx.Exec(ctx, `INSERT INTO loans.tranche (loan_id, number, amount, planned_on, status, paid_on, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`, l.id, t.number, t.amount, t.planned, t.status, t.paidOn, c.ID); err != nil {
			return err
		}
	}
	return nil
}

func (l *loan) fees() []startFee {
	if l.start == nil {
		return []startFee{}
	}
	return l.start
}

// write saves how some loans stand. A change by people makes a new version;
// the day end does not, so nobody who fills in a form is disturbed.
func write(ctx context.Context, tx pgx.Tx, c change.Record, list ...*loan) error {
	b := &pgx.Batch{}
	for _, l := range list {
		b.Queue(`UPDATE loans.account SET client_id = $2, group_id = $3, office_id = $4, officer_id = $5, money_id = $6, booked = $7, start_fees = $8, status = $9, closed_on = $10, reason = $11, well_paid = $12, through = $13, principal = $14,
			to_come = $15, owed = $16, past = $17, costs_owed = $18, accrued = $19, held = $20, next_on = $21, last_on = $22, next_amount = $23, late_days = $24, group_days = $25, late_most = $26, monthly = $27, version = $28, automatic = $29,
			replaced_by = $30, charged_off_on = $31, claim = $32, change_id = $33, stopped_on = $34 WHERE id = $1`,
			l.id, l.client, l.group, l.office, l.officer, l.money, l.booked, l.fees(), l.status, l.closedOn, l.reason, l.well, l.through, l.principal,
			l.toCome, l.owed, l.past, l.costs, l.accrued, l.held, l.nextOn, l.lastOn, l.nextAmount, l.lateDays, l.groupDays, l.lateMost, l.monthly, l.version, l.automatic, l.replacedBy, l.chargedOff, l.claim, c.ID, l.stopped)
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return err
	}
	return keeps(ctx, tx, c, list...)
}

// movement is what one entry did to a loan.
type movement struct {
	id, entry      uuid.UUID
	event, account *uuid.UUID
	kind           coreapi.LoanMovementKind
	amount         decimal.Decimal
	calculation.Amounts
	value day.Date
	note  string
	// receipt is there when it was cash at a counter.
	receipt *string
	undoes  *uuid.UUID
	books   books // what it booked on the accounts of the loan
}

func (l *loan) moved(ctx context.Context, tx pgx.Tx, c change.Record, m movement) error {
	if m.value.IsZero() {
		m.value = c.BusinessDate
	}
	if m.id == uuid.Nil {
		var err error
		if m.id, err = uuid.NewV7(); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO loans.movement (id, loan_id, entry_id, event_id, kind, amount, principal, interest, fees, penalties, tax, balance, business_date, value_on, account_id, note, undoes, books, office_id, receipt)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, nullif($16, ''), $17, $18, $19, $20)`,
		m.id, l.id, orNull(m.entry), m.event, m.kind, m.amount, m.Principal, m.Interest, m.Fee, m.Penalty, m.Tax, l.principal, c.BusinessDate, m.value, m.account, m.note, m.undoes, m.books, l.office, m.receipt)
	return err
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// told writes the line of the audit trail, and tells other programs.
func (l *loan) told(ctx context.Context, tx pgx.Tx, c change.Record, what string, more map[string]any) error {
	names, err := clients.Shorts(ctx, tx, []uuid.UUID{l.client})
	if err != nil {
		return err
	}
	line := map[string]any{"name": names[l.client].Name, "what": what, "principal": l.words(l.principal), "status": statusNames[l.status]}
	if !c.Trial() {
		line["number"] = l.number
	}
	for name, v := range more {
		line[name] = v
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: AccountRecord, ID: l.id, Office: l.office, New: line}); err != nil {
		return err
	}
	return events.Append(ctx, tx, c, AccountRecord+".saved", 1, record.Event{ID: &l.id, Version: l.version})
}

var statusNames = map[coreapi.LoanStatus]string{coreapi.LoanRuns: "Running", coreapi.LoanPaidBack: "Paid back", coreapi.LoanCancelled: "Given back in the first days", coreapi.LoanWrittenOff: "Written off", coreapi.LoanSold: "Sold"}

// ends closes a loan that is paid back.
func (l *loan) ends(ctx context.Context, tx pgx.Tx, c change.Record, s calculation.State) error {
	if s.Ended.IsZero() || l.toCome.IsPositive() || !s.Left.IsZero() || l.status != coreapi.LoanRuns {
		return nil
	}
	l.status, l.closedOn, l.well = coreapi.LoanPaidBack, &c.BusinessDate, ptr(l.lateMost <= wellDays && l.replacedBy == nil)
	if l.replacedBy == nil && !c.Trial() {
		if err := l.tell(ctx, tx, "loans.paid_back", map[string]string{}); err != nil {
			return err
		}
	}
	return ledger.CloseCustomer(ctx, tx, l.id)
}
