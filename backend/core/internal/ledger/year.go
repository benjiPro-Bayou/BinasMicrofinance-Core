package ledger

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// Years gives the years that ended, the newest first, and what the next one
// still needs.
func Years(ctx context.Context, q database.Querier, more ...YearStep) (coreapi.LedgerYearList, error) {
	out := coreapi.LedgerYearList{Items: []coreapi.LedgerYear{}, Steps: []coreapi.LedgerYearStep{}}
	rows, err := q.Query(ctx, `
		SELECT y.starts_on, y.ends_on, y.comment, a.id, a.code, a.name, a.kind, c.actor_kind, c.actor_id, c.recorded_at
		FROM ledger.year y JOIN ledger.account a ON a.id = y.account_id JOIN platform.change c ON c.id = y.change_id ORDER BY y.ends_on DESC`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		y := coreapi.LedgerYear{Account: &coreapi.LedgerAccountShort{}, Results: []coreapi.LedgerSum{}}
		var by string
		var actor uuid.UUID
		if err := rows.Scan(&y.StartsOn, &y.EndsOn, &y.Comment, &y.Account.Id, &y.Account.Code, &y.Account.Name, &y.Account.Kind, &by, &actor, &y.At); err != nil {
			return out, err
		}
		if by == "user" {
			by = actor.String()
		} else {
			by = BySystem
		}
		y.By = &by
		out.Items = append(out.Items, y)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	write := writer(ctx, q)
	for n := range out.Items {
		y := &out.Items[n]
		// What the year end put on the account of the own capital.
		rows, err := q.Query(ctx, `
			SELECT sum(credit - debit)::text, currency FROM ledger.year_moved WHERE business_date = $1 AND account_id = $2 GROUP BY 2 ORDER BY 2`, y.EndsOn, y.Account.Id)
		if err != nil {
			return out, err
		}
		if y.Results, err = pgx.AppendRows(y.Results, rows, pgx.RowToStructByPos[coreapi.LedgerSum]); err != nil {
			return out, err
		}
		for i := range y.Results {
			if err := write(y.Results[i].Currency, &y.Results[i].Amount); err != nil {
				return out, err
			}
		}
	}
	next, err := nextYear(ctx, q)
	if err != nil || next == nil {
		return out, err
	}
	out.Next = &coreapi.LedgerYear{StartsOn: next.starts, EndsOn: next.ends, Results: []coreapi.LedgerSum{}}
	for _, code := range next.currencies() {
		text := next.result(code).String()
		if err := write(code, &text); err != nil {
			return out, err
		}
		out.Next.Results = append(out.Next.Results, coreapi.LedgerSum{Currency: code, Amount: text})
	}
	out.Steps, err = next.steps(ctx, q, more)
	return out, err
}

type yearSum struct {
	office, account uuid.UUID
	currency        string
	amount          decimal.Decimal // debit less credit
	earns           bool
}

// year is the next one that can end, with what lies on every account on its
// last day.
type year struct {
	starts, ends day.Date
	sums         []yearSum
}

func (y year) currencies() (list []string) {
	for _, s := range y.sums {
		if s.earns && !slices.Contains(list, s.currency) {
			list = append(list, s.currency)
		}
	}
	slices.Sort(list)
	return list
}

func (y year) result(currency string) (sum decimal.Decimal) {
	for _, s := range y.sums {
		if s.earns && s.currency == currency {
			sum = sum.Sub(s.amount)
		}
	}
	return sum
}

// nextYear is the one after the last that ended, or the one of the first
// entry. The country of the head office says on which day a year begins.
func nextYear(ctx context.Context, q database.Querier) (*year, error) {
	var from *day.Date
	if err := q.QueryRow(ctx, `
		SELECT coalesce((SELECT max(ends_on) + 1 FROM ledger.year), least((SELECT min(business_date) FROM ledger.day_total), (SELECT min(business_date) FROM ledger.uncounted)))`).Scan(&from); err != nil || from == nil {
		return nil, err
	}
	top, err := organisation.TopOffice(ctx, q)
	if err != nil {
		return nil, err
	}
	codes, err := organisation.CountryCodes(ctx, q, []uuid.UUID{top})
	if err != nil {
		return nil, err
	}
	country, err := organisation.CountryOf(ctx, q, codes[top])
	if err != nil {
		return nil, err
	}
	first := func(year int) (day.Date, error) {
		return day.Parse(fmt.Sprintf("%04d-%s", year, country.Rules.YearStart))
	}
	starts, err := first(from.Year())
	if err != nil {
		return nil, err
	}
	next, err := first(from.Year() + 1)
	if err != nil {
		return nil, err
	}
	if from.Before(starts) {
		next = starts
		if starts, err = first(from.Year() - 1); err != nil {
			return nil, err
		}
	}
	y := &year{starts: starts, ends: next.Add(-1)}
	// After a change of the first day a year can be shorter, but never leaves a gap.
	var ended bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ledger.year)`).Scan(&ended); err != nil {
		return nil, err
	}
	if ended {
		y.starts = *from
	}
	rows, err := q.Query(ctx, `
		SELECT s.office_id, s.account_id, s.currency, s.debit - s.credit, a.kind IN ('income', 'expense')
		FROM ledger.sums(NULL, NULL, $1) s JOIN ledger.account a ON a.id = s.account_id ORDER BY s.office_id, s.currency, a.code COLLATE "C"`, y.ends)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s yearSum
		if err := rows.Scan(&s.office, &s.account, &s.currency, &s.amount, &s.earns); err != nil {
			return nil, err
		}
		y.sums = append(y.sums, s)
	}
	return y, rows.Err()
}

// YearStep is something that another module must have done before a year ends.
type YearStep func(ctx context.Context, q database.Querier, ends day.Date) (coreapi.LedgerYearStep, error)

// steps says what must be done before the year can end, in this order.
func (y year) steps(ctx context.Context, q database.Querier, more []YearStep) ([]coreapi.LedgerYearStep, error) {
	var list []coreapi.LedgerYearStep
	add := func(name coreapi.LedgerYearStepStep, count int, names []string) {
		if names == nil {
			names = []string{}
		}
		list = append(list, coreapi.LedgerYearStep{Step: name, Done: count == 0, Count: count, Names: names})
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	add(coreapi.YearOver, max(0, today.DaysTo(y.ends)+1), nil)
	account, err := Chosen(ctx, q, RetainedEarnings)
	if err != nil {
		return nil, err
	}
	missing := 0
	if account == uuid.Nil {
		missing = 1
	}
	add(coreapi.YearAccount, missing, nil)
	open, err := stillOpen(ctx, q, nil, y.ends)
	if err != nil {
		return nil, err
	}
	add(coreapi.YearOffices, open.Count, open.Names)

	between, err := Chosen(ctx, q, BetweenOffices)
	if err != nil {
		return nil, err
	}
	total, owed := map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	for _, s := range y.sums {
		total[s.currency] = total[s.currency].Add(s.amount)
		if s.account == between {
			owed[s.currency] = owed[s.currency].Add(s.amount)
		}
	}
	wrong := func(of map[string]decimal.Decimal) (names []string) {
		for code, d := range of {
			if !d.IsZero() {
				names = append(names, d.String()+" "+code)
			}
		}
		slices.Sort(names)
		return names
	}
	add(coreapi.YearBalanced, len(wrong(total)), wrong(total))
	add(coreapi.YearBetween, len(wrong(owed)), wrong(owed))

	rows, err := q.Query(ctx, `
		SELECT office_id, currency, amount::text, count(*) OVER () FROM ledger.suspense WHERE solved_on IS NULL AND received_on <= $1 ORDER BY due_on, id LIMIT $2`, y.ends, mostNamed)
	if err != nil {
		return nil, err
	}
	type item struct {
		Office           uuid.UUID
		Currency, Amount string
		Count            int
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if err != nil {
		return nil, err
	}
	count := 0
	var offices []uuid.UUID
	for _, i := range items {
		offices, count = append(offices, i.Office), i.Count
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	var texts []string
	write := writer(ctx, q)
	for _, i := range items {
		if err := write(i.Currency, &i.Amount); err != nil {
			return nil, err
		}
		texts = append(texts, names[i.Office]+", "+i.Amount+" "+i.Currency)
	}
	add(coreapi.YearSuspense, count, texts)
	for _, other := range more {
		s, err := other(ctx, q, y.ends)
		if err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, nil
}

// EndYear moves the result of a year to the own capital, for each office and
// currency on its own, dated on the last day of the year. From then on no
// office can open a day of it again.
func EndYear(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.LedgerYearInput, more ...YearStep) error {
	if err := record.Texts(map[string]*string{"comment": &in.Comment}); err != nil {
		return err
	}
	if err := lock(ctx, tx); err != nil {
		return err
	}
	y, err := nextYear(ctx, tx)
	if err != nil {
		return err
	}
	if y == nil || y.ends != in.EndsOn {
		return httpapi.Wrong("ends_on", "year_wrong", "one year follows the other, and this is not the next one")
	}
	steps, err := y.steps(ctx, tx, more)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(steps, func(s coreapi.LedgerYearStep) bool { return !s.Done }) {
		return errYearNotReady
	}
	account, err := AccountFor(ctx, tx, RetainedEarnings)
	if err != nil {
		return err
	}
	if fits, err := Usable(ctx, tx, account, []coreapi.LedgerKind{coreapi.Equity}); err != nil {
		return err
	} else if !fits {
		return problem(errYearNotReady.Status, "account_disabled", "the account for the result of a year is switched off")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ledger.year (ends_on, starts_on, account_id, comment, change_id) VALUES ($1, $2, $3, $4, $5)`, y.ends, y.starts, account, in.Comment, c.ID); err != nil {
		return inWords(err)
	}
	currencies := map[string]money.Currency{}
	results := map[string]string{}
	most := decimal.Zero
	for _, code := range y.currencies() {
		if currencies[code], err = organisation.Currency(ctx, tx, code); err != nil {
			return err
		}
		results[code] = y.result(code).StringFixed(int32(currencies[code].Decimals()))
		if err := moves(ctx, tx, c, code, y.result(code).Abs()); err != nil {
			return err
		}
		most = decimal.Max(most, c.Amount())
	}
	c.Moves(most)
	for start := 0; start < len(y.sums); {
		end := start
		for end < len(y.sums) && y.sums[end].office == y.sums[start].office {
			end++
		}
		if err := y.move(ctx, tx, c, y.sums[start:end], account, currencies); err != nil {
			return err
		}
		start = end
	}
	if _, err := tx.Exec(ctx, `SELECT ledger.freeze_year($1)`, y.ends); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "ledger.year", New: map[string]any{"name": "Year until " + y.ends.String(), "starts_on": y.starts, "ends_on": y.ends,
		"account_id": account, "result": results, "comment": in.Comment}})
}

// move books the opposite of what lies on the income and expense accounts of
// one office, and the rest on the account of the own capital.
func (y year) move(ctx context.Context, tx pgx.Tx, c change.Record, sums []yearSum, account uuid.UUID, currencies map[string]money.Currency) error {
	e := Entry{Source: "ledger.year_end", Office: sums[0].office, Date: y.ends, Comment: "Result of the year until " + y.ends.String(), kind: yearEnd}
	add := func(account uuid.UUID, code string, amount decimal.Decimal) error {
		if amount.IsZero() {
			return nil
		}
		a, err := money.FromDecimal(amount.Abs(), currencies[code])
		if err != nil {
			return err
		}
		l := Line{Office: e.Office, Account: account, Debit: a}
		if amount.IsNegative() {
			l = Line{Office: e.Office, Account: account, Credit: a}
		}
		e.Lines = append(e.Lines, l)
		return nil
	}
	left := map[string]decimal.Decimal{}
	for _, s := range sums {
		if !s.earns {
			continue
		}
		left[s.currency] = left[s.currency].Add(s.amount)
		if err := add(s.account, s.currency, s.amount.Neg()); err != nil {
			return err
		}
	}
	told := map[string]string{}
	for _, code := range y.currencies() {
		if err := add(account, code, left[code]); err != nil {
			return err
		}
		told[code] = left[code].Neg().StringFixed(int32(currencies[code].Decimals()))
	}
	if len(e.Lines) == 0 {
		return nil
	}
	b, err := Post(ctx, tx, c, e)
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "ledger.entry", ID: b.ID, Office: e.Office,
		New: map[string]any{"name": "Year end, entry " + strconv.FormatInt(b.Number, 10), "date": y.ends, "result": told}})
}
