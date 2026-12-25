package accounts

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// earning is the row of an account with its interest since the last posting.
type earning struct {
	calculation.Earned
	again *day.Date // days from here on are counted again
	// All that came from another system, and the rate it was earned with.
	came        decimal.Decimal
	broughtRate *decimal.Decimal
}

func earnings(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]earning, error) {
	rows, err := tx.Query(ctx, `SELECT account_id, began, through, inside, numbers, days, units, sum, lowest, overdrawn, booked, booked_overdraft, again_from, brought, waits, brought_rate FROM accounts.interest WHERE account_id = ANY($1) ORDER BY account_id FOR UPDATE`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]earning{}
	var id uuid.UUID
	var e earning
	_, err = pgx.ForEachRow(rows, []any{&id, &e.Began, &e.Through, &e.Inside, &e.Numbers, &e.Days, &e.Units, &e.Sum, &e.Lowest, &e.Overdrawn, &e.Booked, &e.BookedOverdraft, &e.again, &e.came, &e.Brought, &e.broughtRate}, func() error {
		out[id] = e
		return nil
	})
	return out, err
}

func keep(ctx context.Context, tx pgx.Tx, all map[uuid.UUID]calculation.Earned) error {
	n := len(all)
	ids, through, days, units := make([]uuid.UUID, 0, n), make([]day.Date, 0, n), make([]int, 0, n), make([]int, 0, n)
	exact := make([][]decimal.Decimal, 8)
	for id, e := range all {
		ids, through, days, units = append(ids, id), append(through, e.Through), append(days, e.Days), append(units, e.Units)
		for i, d := range []decimal.Decimal{e.Inside, e.Numbers, e.Sum, e.Lowest, e.Overdrawn, e.Booked, e.BookedOverdraft, e.Brought} {
			exact[i] = append(exact[i], d)
		}
	}
	_, err := tx.Exec(ctx, `
		UPDATE accounts.interest i SET through = n.through, days = n.days, units = n.units, inside = n.inside, numbers = n.numbers, sum = n.sum, lowest = n.lowest, overdrawn = n.overdrawn,
			booked = n.booked, booked_overdraft = n.booked_overdraft, waits = n.waits, again_from = NULL
		FROM unnest($1::uuid[], $2::date[], $3::integer[], $4::integer[], $5::numeric[], $6::numeric[], $7::numeric[], $8::numeric[], $9::numeric[], $10::numeric[], $11::numeric[], $12::numeric[])
			AS n (id, through, days, units, inside, numbers, sum, lowest, overdrawn, booked, booked_overdraft, waits) WHERE i.account_id = n.id`,
		ids, through, days, units, exact[0], exact[1], exact[2], exact[3], exact[4], exact[5], exact[6], exact[7])
	return err
}

// accruals is the interest of many accounts that nobody has yet. It is booked
// in one sum for each office and product.
type accruals map[accrual]*[2]decimal.Decimal

type accrual struct {
	office   uuid.UUID
	books    products.AccountBooks
	currency money.Currency
}

func (a accruals) add(h *held, interest, overdraft decimal.Decimal) {
	k := accrual{h.office, h.terms.Books, h.terms.Currency}
	if k.books.Payable == uuid.Nil || interest.IsZero() && overdraft.IsZero() {
		return // the product books only what is paid
	}
	if a[k] == nil {
		a[k] = &[2]decimal.Decimal{}
	}
	a[k][0], a[k][1] = a[k][0].Add(interest), a[k][1].Add(overdraft)
}

func (a accruals) book(ctx context.Context, tx pgx.Tx, c change.Record) error {
	order := make([]accrual, 0, len(a))
	for k := range a {
		order = append(order, k)
	}
	slices.SortFunc(order, func(x, y accrual) int {
		if n := slices.Compare(x.office[:], y.office[:]); n != 0 {
			return n
		}
		return slices.Compare(x.books.Expense[:], y.books.Expense[:])
	})
	for _, k := range order {
		b := booking{source: "accounts.accrual", office: k.office}
		b.put(k.currency, k.office, k.books.Expense, a[k][0].Neg())
		b.put(k.currency, k.office, k.books.Payable, a[k][0])
		b.put(k.currency, k.office, k.books.Overdraft, a[k][1].Neg())
		b.put(k.currency, k.office, k.books.OverdraftIncome, a[k][1])
		if len(b.lines) == 0 {
			continue // some earned what others lost
		}
		if _, err := b.book(ctx, tx, c); err != nil {
			return err
		}
	}
	return nil
}

// post books interest, its taxes and the interest of an overdraft on an
// account. They count from the day on which the period ended, also when a
// correction comes later. No stop keeps the institution from it.
func (h *held) post(ctx context.Context, tx pgx.Tx, c change.Record, p calculation.Posting) error {
	b := booking{source: "accounts.interest", about: h.id, office: h.office}
	owed, claim := h.terms.Books.Payable, h.terms.Books.Overdraft
	if owed == uuid.Nil {
		owed, claim = h.terms.Books.Expense, h.terms.Books.OverdraftIncome
	}
	b.move(move{h: h, kind: coreapi.MoveInterest, amount: p.Interest, value: p.Date})
	b.put(h.terms.Currency, h.office, owed, p.Interest.Neg())
	b.taxes(h, coreapi.MoveTax, h.terms.Taxes, p.Taxes, p.Interest, p.Date, nil)
	b.move(move{h: h, kind: coreapi.MoveOverdraft, amount: p.Overdraft.Neg(), value: p.Date})
	b.put(h.terms.Currency, h.office, claim, p.Overdraft)
	if len(b.moves) == 0 {
		return nil
	}
	_, err := b.book(ctx, tx, c)
	return err
}

// Interest counts one more day for some accounts, posts what is due, and
// corrects what came with an earlier date.
func Interest(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return err
	}
	rows, err := earnings(ctx, tx, ids)
	if err != nil {
		return err
	}
	books, after := accruals{}, map[uuid.UUID]calculation.Earned{}
	for _, id := range ids {
		row, there := rows[id]
		if !there || !row.Through.Before(c.BusinessDate.Add(1)) && row.again == nil {
			continue
		}
		h := all[id]
		e, err := h.recount(ctx, tx, c, row, books)
		if err != nil {
			return err
		}
		if !c.BusinessDate.Before(e.Through) && (h.term == nil || e.Through.Before(*h.term.until)) {
			next, counted, err := h.terms.Rule.Day(e, h.Balance)
			if err != nil {
				return err
			}
			books.add(h, counted.Interest, counted.Overdraft)
			if counted.Posting != nil {
				if err := h.post(ctx, tx, c, *counted.Posting); err != nil {
					return err
				}
			}
			e = next
		}
		after[id] = e
	}
	if err := books.book(ctx, tx, c); err != nil {
		return err
	}
	return keep(ctx, tx, after)
}

// recount brings an account to the business date. Usually there is nothing to
// do. When a payment came with an earlier date, or a night was missed, it goes
// through the days again from the last posting before, and books the
// difference today.
func (h *held) recount(ctx context.Context, tx pgx.Tx, c change.Record, row earning, books accruals) (calculation.Earned, error) {
	until := row.Through
	if until.Before(c.BusinessDate) {
		until = c.BusinessDate
	}
	if h.term != nil && h.term.until.Before(until) {
		until = *h.term.until // a deposit earns nothing after its end
	}
	if row.again == nil && until == row.Through {
		return row.Earned, nil
	}
	from := row.Through
	if row.again != nil && row.again.Before(from) {
		from = *row.again
	}
	start := h.start(row.Began)
	versions, err := h.versions(ctx, tx, start, from, until)
	if err != nil {
		return row.Earned, err
	}
	first, brought := calculation.LastPosting(versions, row.Began, from), decimal.Zero
	if !start.Before(first) {
		first, brought = start, h.brought(row)
	}
	rows, err := tx.Query(ctx, `SELECT kind, amount, value_on, part FROM accounts.movement WHERE account_id = $1 AND id >= $2 AND value_on >= $3`, h.id, since(first), first)
	if err != nil {
		return row.Earned, err
	}
	opening := h.Balance
	var ordinary []calculation.Movement
	posted := map[day.Date]*calculation.Posting{}
	var kind coreapi.MovementKind
	var amount decimal.Decimal
	var on day.Date
	var part int
	if _, err := pgx.ForEachRow(rows, []any{&kind, &amount, &on, &part}, func() error {
		if !own(kind) {
			opening = opening.Sub(amount)
			ordinary = append(ordinary, calculation.Movement{Date: on, Amount: amount})
			return nil
		}
		if on == first {
			return nil // it is in the opening balance
		}
		opening = opening.Sub(amount)
		p := posted[on]
		if p == nil {
			p = &calculation.Posting{Date: on}
			posted[on] = p
		}
		switch kind {
		case coreapi.MoveInterest:
			p.Interest = p.Interest.Add(amount)
		case coreapi.MoveOverdraft:
			p.Overdraft = p.Overdraft.Sub(amount)
		default:
			for len(p.Taxes) < part {
				p.Taxes = append(p.Taxes, decimal.Zero)
			}
			p.Taxes[part-1], p.Tax = p.Taxes[part-1].Sub(amount), p.Tax.Sub(amount)
		}
		return nil
	}); err != nil {
		return row.Earned, err
	}
	right, e, _, err := calculation.Resume(versions, row.Began, first, until, opening, brought, ordinary)
	if err != nil {
		return e, err
	}
	interest, overdraft := e.Booked.Sub(row.Booked), e.BookedOverdraft.Sub(row.BookedOverdraft)
	fix := func(was, is []calculation.Posting, on day.Date) error {
		p := calculation.Correction(was, is)
		p.Date = on
		for len(p.Taxes) < len(h.terms.Taxes.Client) {
			p.Taxes = append(p.Taxes, decimal.Zero)
		}
		if len(p.Taxes) > len(h.terms.Taxes.Client) {
			return errors.New("accounts: the product has fewer taxes than were taken")
		}
		interest, overdraft = interest.Add(p.Interest), overdraft.Add(p.Overdraft)
		return h.post(ctx, tx, c, p)
	}
	for _, p := range right {
		was := []calculation.Posting{}
		if o := posted[p.Date]; o != nil {
			was = append(was, *o)
			delete(posted, p.Date)
		}
		if err := fix(was, []calculation.Posting{p}, p.Date); err != nil {
			return e, err
		}
	}
	gone := make([]day.Date, 0, len(posted))
	for on := range posted {
		gone = append(gone, on)
	}
	slices.SortFunc(gone, func(a, b day.Date) int { return b.DaysTo(a) })
	for _, on := range gone {
		if err := fix([]calculation.Posting{*posted[on]}, nil, on); err != nil {
			return e, err
		}
	}
	books.add(h, interest, overdraft)
	return e, nil
}

// start is the first day that is counted here. An account from another system
// began before it.
func (a account) start(began day.Date) day.Date {
	if a.broughtOn != nil && began.Before(*a.broughtOn) {
		return *a.broughtOn
	}
	return began
}

// brought is what an account had earned in another system. When the rate of a
// deposit goes down, it goes down for those days too.
func (h *held) brought(row earning) decimal.Decimal {
	if row.broughtRate == nil || !row.broughtRate.IsPositive() {
		return row.came
	}
	return row.came.Mul(h.terms.Rule.Bands[0].Rate).DivRound(*row.broughtRate, 20)
}

// versions gives the rules that counted for an account: every change of its
// product reaches it on the day it begins.
func (h *held) versions(ctx context.Context, q database.Querier, began, from, until day.Date) ([]calculation.Version, error) {
	first := from.Add(-367) // no posting is further away
	if first.Before(began) {
		first = began
	}
	days, err := products.RuleChanges(ctx, q, h.product, first, until)
	if err != nil {
		return nil, err
	}
	var out []calculation.Version
	for _, on := range append([]day.Date{first}, days...) {
		t, err := h.termsOn(ctx, q, on)
		if err != nil {
			return nil, err
		}
		if h.term != nil {
			t.Rule.Bands = h.terms.Rule.Bands // the agreed rate counts for all days
		}
		out = append(out, calculation.Version{From: on, Rule: t.Rule})
	}
	return out, nil
}

// settleInterest pays the interest until today, before an account ends. With
// again it goes through all days once more, because the rate is another one.
func (h *held) settleInterest(ctx context.Context, tx pgx.Tx, c change.Record, again bool) error {
	rows, err := earnings(ctx, tx, []uuid.UUID{h.id})
	if err != nil {
		return err
	}
	row, there := rows[h.id]
	if !there {
		return errors.New("accounts: the interest of this account is missing")
	}
	if again {
		row.again = &row.Began
	}
	books := accruals{}
	e, err := h.recount(ctx, tx, c, row, books)
	if err != nil {
		return err
	}
	_, p, err := h.terms.Rule.Close(e, h.Balance)
	if err != nil {
		return err
	}
	books.add(h, p.Interest.Sub(e.Booked), p.Overdraft.Sub(e.BookedOverdraft))
	if err := books.book(ctx, tx, c); err != nil {
		return err
	}
	return h.post(ctx, tx, c, p)
}

func ids(ctx context.Context, tx database.Querier, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Earning gives the accounts of an office that earn interest.
func Earning(ctx context.Context, tx pgx.Tx, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT a.id FROM accounts.account a WHERE a.office_id = $1 AND a.id > $2 AND a.status IN ('active', 'dormant') ORDER BY a.id LIMIT $3`, office, after, limit)
}

func endsMonth(d day.Date) bool { return monthOf(d) != monthOf(d.Add(1)) }

// Charged gives the accounts of an office that owe something, or, on the last
// day of a month, all that can have a monthly charge.
func Charged(ctx context.Context, tx pgx.Tx, date day.Date, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	if endsMonth(date) {
		return Earning(ctx, tx, office, after, limit)
	}
	return ids(ctx, tx, `SELECT a.id FROM accounts.account a WHERE a.office_id = $1 AND a.id > $2 AND a.status IN ('active', 'dormant') AND EXISTS (SELECT FROM accounts.due d WHERE d.account_id = a.id AND d.status = 'open')
		ORDER BY a.id LIMIT $3`, office, after, limit)
}

// Charges asks the charges of a month and a year, and takes what is owed.
func Charges(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return err
	}
	year, month, _ := c.BusinessDate.Parts()
	last := endsMonth(c.BusinessDate)
	for _, id := range ids {
		h := all[id]
		if last && h.activeOn != nil {
			y, m, _ := h.activeOn.Parts()
			months := 12*(year-y) + month - m
			for _, ch := range h.terms.Charges {
				if ch.When == "monthly" && months > 0 && months%ch.Months == 0 || ch.When == "yearly" && month == 12 && year > y {
					if err := h.owe(ctx, tx, c, ch, h.Balance, true); err != nil {
						return err
					}
				}
			}
		}
		if err := h.payDues(ctx, tx, c); err != nil {
			return err
		}
	}
	return nil
}

// Watched gives the products that watch for accounts nobody uses.
func Watched(ctx context.Context, tx pgx.Tx, date day.Date) (out []products.AccountTerms, err error) {
	list, err := products.AccountProducts(ctx, tx, products.Savings, date)
	for _, t := range list {
		if t.Dormant > 0 {
			out = append(out, t)
		}
	}
	return out, err
}

// Unused gives the accounts of a product that nobody used for too long.
func Unused(ctx context.Context, tx pgx.Tx, date day.Date, product, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	t, _, err := products.TermsOf(ctx, tx, product, date)
	if err != nil {
		return nil, err
	}
	return ids(ctx, tx, `SELECT id FROM accounts.account WHERE product_id = $1 AND id > $2 AND (status = 'active' AND used_on <= $3 OR status = 'dormant' AND used_on <= $4) ORDER BY id LIMIT $5`,
		product, after, date.Add(-t.Dormant), date.Add(-t.Unclaimed), limit)
}

// Rest marks accounts that nobody uses, and in the end moves their money to
// the unclaimed money.
func Rest(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		h := all[id]
		if h.status == coreapi.AccountActive {
			h.status = coreapi.AccountDormant
			if _, err := h.save(ctx, tx, c, nil); err != nil {
				return err
			}
			continue
		}
		if len(h.stops) > 0 || !h.Balance.IsPositive() || h.terms.Books.Unclaimed == uuid.Nil {
			continue
		}
		if err := h.settleInterest(ctx, tx, c, false); err != nil {
			return err
		}
		all := h.Balance
		h.terms.BalanceLeast = decimal.Zero
		b := booking{source: "accounts.unclaimed", about: id, office: h.office}
		b.move(move{h: h, kind: coreapi.MoveUnclaimed, amount: all.Neg()})
		b.put(h.terms.Currency, h.office, h.terms.Books.Unclaimed, all)
		if _, err := b.book(ctx, tx, c); err != nil {
			return err
		}
		h.status, h.unclaimed = coreapi.AccountUnclaimed, all
		if _, err := h.save(ctx, tx, c, func() error {
			_, err := tx.Exec(ctx, `DELETE FROM accounts.interest WHERE account_id = $1`, id)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// Ending gives the stops whose last day is over tonight.
func Ending(ctx context.Context, tx pgx.Tx, date day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT id FROM accounts.stop WHERE until_on <= $1 AND ended_on IS NULL AND until_on IS NOT NULL AND id > $2 ORDER BY id LIMIT $3`, date, after, limit)
}

// EndStops ends them.
func EndStops(ctx context.Context, tx pgx.Tx, c change.Record, items []uuid.UUID) error {
	accounts, err := ids(ctx, tx, `SELECT DISTINCT account_id FROM accounts.stop WHERE id = ANY($1)`, items)
	if err != nil {
		return err
	}
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, accounts...)
	if err != nil {
		return err
	}
	for _, id := range accounts {
		for _, s := range slices.Clone(all[id].stops) {
			if slices.Contains(items, s.id) {
				if err := all[id].endStop(ctx, tx, c, s.id, "The time is over"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Lock stops an account on which the night could not work, until somebody
// looked at it.
func Lock(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, _ string) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, id)
	if err != nil {
		return err
	}
	h := all[id]
	if slices.ContainsFunc(h.stops, func(s stop) bool { return s.source == coreapi.StopSystem }) {
		return nil
	}
	item, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return h.stop(ctx, tx, c, stop{id: item, account: id, source: coreapi.StopSystem, what: coreapi.StopDebit, reason: "The day end could not work on this account; see the jobs", from: c.BusinessDate})
}
