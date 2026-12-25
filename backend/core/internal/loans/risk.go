package loans

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

const (
	// mostRows: so many offices or loan officers at most stand below each other.
	mostRows = 200
	// monthsBack is how many months before this one the page shows.
	monthsBack = 11
)

// lateFrom are the first late days of each group of late loans.
var lateFrom = []int{1, 31, 61, 91}

// Stand is how running loans stand together.
type Stand struct {
	Loans, Late                int64
	Balance, LateBalance, Past decimal.Decimal
}

// With adds the loans of somebody else.
func (s Stand) With(o Stand) Stand {
	return Stand{s.Loans + o.Loans, s.Late + o.Late, s.Balance.Add(o.Balance), s.LateBalance.Add(o.LateBalance), s.Past.Add(o.Past)}
}

// Sums gives it as the agreement has it.
func (s Stand) Sums(c money.Currency) coreapi.LoanSums {
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(c.Decimals())) }
	out := coreapi.LoanSums{Loans: s.Loans, LateLoans: s.Late, Balance: text(s.Balance), LateBalance: text(s.LateBalance), Past: text(s.Past), Share: "0.0"}
	if s.Balance.IsPositive() {
		out.Share = s.LateBalance.Mul(hundred).DivRound(s.Balance, 1).StringFixed(1)
	}
	return out
}

// standing adds up running loans of one office, one loan officer and one group
// of late days, with the same condition as the list of late loans has.
const standing = `
	SELECT office_id, officer_id, CASE WHEN past = 0 THEN 0 WHEN late_days <= 30 THEN 1 WHEN late_days <= 60 THEN 2 WHEN late_days <= 90 THEN 3 ELSE 4 END, count(*), sum(principal), sum(past)
	FROM loans.account WHERE status = 'active' AND currency = $1`

type standRow struct {
	office, officer uuid.UUID
	late            int
	Stand
}

func stands(ctx context.Context, q database.Querier, currency string, offices []uuid.UUID, officer *uuid.UUID) ([]standRow, error) {
	where, args := "", []any{currency}
	if offices != nil {
		args = append(args, offices)
		where += " AND office_id = ANY(" + place(len(args)) + ")"
	}
	if officer != nil {
		args = append(args, *officer)
		where += " AND officer_id = " + place(len(args))
	}
	rows, err := q.Query(ctx, standing+where+" GROUP BY 1, 2, 3", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x standRow, err error) {
		if err = r.Scan(&x.office, &x.officer, &x.late, &x.Loans, &x.Balance, &x.Past); err == nil && x.late > 0 {
			x.Late, x.LateBalance = x.Loans, x.Balance
		}
		return x, err
	})
}

// StandAt gives how the loans of each office stand.
func StandAt(ctx context.Context, q database.Querier, offices []uuid.UUID, currency string) (map[uuid.UUID]Stand, error) {
	return standBy(ctx, q, offices, currency, func(x standRow) uuid.UUID { return x.office })
}

// StandWith gives how the loans of each loan officer of an office stand.
func StandWith(ctx context.Context, q database.Querier, office uuid.UUID, currency string) (map[uuid.UUID]Stand, error) {
	return standBy(ctx, q, []uuid.UUID{office}, currency, func(x standRow) uuid.UUID { return x.officer })
}

func standBy(ctx context.Context, q database.Querier, offices []uuid.UUID, currency string, by func(standRow) uuid.UUID) (map[uuid.UUID]Stand, error) {
	rows, err := stands(ctx, q, currency, offices, nil)
	out := map[uuid.UUID]Stand{}
	for _, x := range rows {
		out[by(x)] = out[by(x)].With(x.Stand)
	}
	return out, err
}

// Risk gives how the running loans of the own offices stand: by late days, by
// office, by loan officer and from month to month. The whole balance of a loan
// is at risk as soon as one payment of it is late.
func Risk(ctx context.Context, q database.Querier, today day.Date, p coreapi.GetLoanRiskParams) (out coreapi.LoanRisk, err error) {
	offices, err := within(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, p.Currency)
	if err != nil {
		return out, err
	}
	rows, err := stands(ctx, q, currency.Code(), offices, p.Officer)
	if err != nil {
		return out, err
	}
	var all Stand
	groups := make([]Stand, len(lateFrom))
	places, people := map[uuid.UUID]Stand{}, map[uuid.UUID]Stand{}
	for _, x := range rows {
		all, places[x.office], people[x.officer] = all.With(x.Stand), places[x.office].With(x.Stand), people[x.officer].With(x.Stand)
		if x.late > 0 {
			groups[x.late-1] = groups[x.late-1].With(x.Stand)
		}
	}
	out = coreapi.LoanRisk{Currency: currency.Code(), Day: today, Total: all.Sums(currency), ByDays: make([]coreapi.LoanRiskDays, len(groups)), OfficeCount: len(places), OfficerCount: len(people)}
	for n, g := range groups {
		out.ByDays[n] = coreapi.LoanRiskDays{From: lateFrom[n], Sums: g.Sums(currency)}
		if n+1 < len(lateFrom) {
			out.ByDays[n].To = ptr(lateFrom[n+1] - 1)
		}
		if all.Balance.IsPositive() {
			out.ByDays[n].Sums.Share = g.LateBalance.Mul(hundred).DivRound(all.Balance, 1).StringFixed(1)
		}
	}
	if out.Offices, err = named(ctx, q, currency, places); err != nil {
		return out, err
	}
	if out.Officers, err = named(ctx, q, currency, people); err != nil {
		return out, err
	}
	out.Months, err = months(ctx, q, currency, today, offices, p.Officer)
	out.Months = append(out.Months, coreapi.LoanRiskMonth{Until: today, Sums: out.Total})
	return out, err
}

// named gives the worst ones first.
func named(ctx context.Context, q database.Querier, currency money.Currency, of map[uuid.UUID]Stand) ([]coreapi.LoanRiskOf, error) {
	ids := make([]uuid.UUID, 0, len(of))
	for id := range of {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int {
		return cmp.Or(of[b].LateBalance.Cmp(of[a].LateBalance), of[b].Balance.Cmp(of[a].Balance), byKey(a, b))
	})
	ids = ids[:min(len(ids), mostRows)]
	names, err := organisation.RecordNames(ctx, q, ids)
	out := make([]coreapi.LoanRiskOf, len(ids))
	for n, id := range ids {
		out[n] = coreapi.LoanRiskOf{Of: coreapi.Named{Id: id, Name: names[id]}, Sums: of[id].Sums(currency)}
	}
	return out, err
}

func months(ctx context.Context, q database.Querier, currency money.Currency, today day.Date, offices []uuid.UUID, officer *uuid.UUID) ([]coreapi.LoanRiskMonth, error) {
	first := monthOf(today)
	where, args := "", []any{currency.Code(), first.AddMonths(-monthsBack), first}
	if offices != nil {
		args = append(args, offices)
		where += " AND office_id = ANY(" + place(len(args)) + ")"
	}
	if officer != nil {
		args = append(args, *officer)
		where += " AND officer_id = " + place(len(args))
	}
	rows, err := q.Query(ctx, `SELECT max(until_on), sum(loans), sum(late_loans), sum(balance), sum(late_balance), sum(past) FROM loans.month WHERE currency = $1 AND month >= $2 AND month < $3`+where+` GROUP BY month ORDER BY month`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m coreapi.LoanRiskMonth, err error) {
		var s Stand
		err = r.Scan(&m.Until, &s.Loans, &s.Late, &s.Balance, &s.LateBalance, &s.Past)
		m.Sums = s.Sums(currency)
		return m, err
	})
}

// monthOf gives the first day of a month.
func monthOf(d day.Date) day.Date {
	_, _, n := d.Parts()
	return d.Add(1 - n)
}

// KeepMonth writes how the loans stand at the end of a day into the row of its
// month.
func KeepMonth(ctx context.Context, tx pgx.Tx, c change.Record) error {
	month := monthOf(c.BusinessDate)
	if _, err := tx.Exec(ctx, `DELETE FROM loans.month WHERE month = $1`, month); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO loans.month (month, office_id, officer_id, currency, until_on, loans, late_loans, balance, late_balance, past)
		SELECT $1, office_id, officer_id, currency, $2, count(*), count(*) FILTER (WHERE past > 0), sum(principal), coalesce(sum(principal) FILTER (WHERE past > 0), 0), sum(past)
		FROM loans.account WHERE status = 'active' GROUP BY office_id, officer_id, currency`, month, c.BusinessDate)
	return err
}
