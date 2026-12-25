package authority

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

type ratio struct {
	id uuid.UUID
	coreapi.RatioInput
	limit, warning decimal.Decimal
}

func ratios(ctx context.Context, q database.Querier, rest string, args ...any) ([]ratio, error) {
	rows, err := q.Query(ctx, `SELECT id, name, active, at_least, limit_at, warn_at, top, bottom, basis, version FROM authority.ratio `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x ratio, err error) {
		err = r.Scan(&x.id, &x.Name, &x.Active, &x.AtLeast, &x.limit, &x.warning, &x.Top, &x.Bottom, &x.Basis, &x.Version)
		x.Limit, x.Warning = x.limit.StringFixed(2), x.warning.StringFixed(2)
		return x, err
	})
}

// figure is one ratio on one day, or now.
type figure struct {
	top, bottom decimal.Decimal
	percent     *decimal.Decimal
	state       coreapi.RatioState
}

func (r ratio) judge(top, bottom decimal.Decimal) figure {
	f := figure{top: top, bottom: bottom, state: coreapi.RatioUnknown}
	if !bottom.IsPositive() {
		return f
	}
	// The limit is asked with the exact numbers, so that 19.999% is below 20%.
	hundred := decimal.NewFromInt(100)
	past := func(limit decimal.Decimal) bool {
		a, b := top.Mul(hundred), limit.Mul(bottom)
		return r.AtLeast && a.LessThan(b) || !r.AtLeast && a.GreaterThan(b)
	}
	percent := top.Mul(hundred).DivRound(bottom, 2)
	f.percent = &percent
	switch {
	case past(r.limit):
		f.state = coreapi.RatioBroken
	case past(r.warning):
		f.state = coreapi.RatioWarning
	default:
		f.state = coreapi.RatioFine
	}
	return f
}

// books answers what a part is worth.
type books struct {
	held     ledger.Books
	loans    loans.Standing
	ratios   map[uuid.UUID]decimal.Decimal
	currency money.Currency
}

func (b books) sum(parts []coreapi.AuthorityPart) decimal.Decimal {
	var sum decimal.Decimal
	for _, p := range parts {
		var v decimal.Decimal
		switch p.Source {
		case coreapi.FromAccount:
			v = b.held.Of(*p.AccountId)
		case coreapi.FromEquity:
			v = b.held.Equity()
		case coreapi.FromLoans:
			v = b.loans.All
		case coreapi.FromLateLoans:
			v = b.loans.Late[*p.Days]
		case coreapi.FromLargestClient:
			v = b.loans.Largest
		case coreapi.FromRatio:
			v = b.ratios[*p.RatioId]
		}
		if p.Percent != nil {
			v = v.Mul(decimal.NewFromInt(int64(*p.Percent))).Shift(-2)
		}
		if value(p.Minus) {
			v = v.Neg()
		}
		sum = sum.Add(v)
	}
	return sum
}

// now works out all active ratios from the books as they are.
func now(ctx context.Context, q database.Querier) (today day.Date, currency money.Currency, list []ratio, figures []figure, err error) {
	if list, err = ratios(ctx, q, `WHERE active ORDER BY lower(name)`); err != nil {
		return
	}
	if currency, err = ledger.Base(ctx, q); err != nil {
		return
	}
	if today, err = organisation.BusinessDate(ctx, q); err != nil || len(list) == 0 {
		return
	}
	year, err := yearOf(ctx, q, today)
	if err != nil {
		return
	}
	b := books{currency: currency}
	if b.held, err = ledger.BooksAt(ctx, q, currency.Code(), year, today); err != nil {
		return
	}
	var days []int
	needsLoans := false
	for _, r := range list {
		for _, p := range append(append([]coreapi.AuthorityPart{}, r.Top...), r.Bottom...) {
			if p.Days != nil {
				days = append(days, *p.Days)
			}
			needsLoans = needsLoans || p.Source == coreapi.FromLoans || p.Source == coreapi.FromLateLoans || p.Source == coreapi.FromLargestClient
		}
	}
	if needsLoans {
		if b.loans, err = loans.StandingNow(ctx, q, currency.Code(), days); err != nil {
			return
		}
	}
	for _, r := range list {
		figures = append(figures, r.judge(b.sum(r.Top), b.sum(r.Bottom)))
	}
	return
}

// KeepRatios writes down the ratios of the day that ends. It is a step of
// the day end, after the books were checked.
func KeepRatios(ctx context.Context, tx pgx.Tx, _ change.Record) error {
	today, _, list, figures, err := now(ctx, tx)
	if err != nil {
		return err
	}
	for n, r := range list {
		f := figures[n]
		var before *coreapi.RatioState
		err := tx.QueryRow(ctx, `SELECT state FROM authority.ratio_day WHERE ratio_id = $1 AND on_day < $2 ORDER BY on_day DESC LIMIT 1`, r.id, today).Scan(&before)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// People hear about it on the day on which it gets worse.
		bad := map[coreapi.RatioState]int{coreapi.RatioWarning: 1, coreapi.RatioBroken: 2}
		quiet := bad[f.state] <= bad[value(before)]
		if _, err := tx.Exec(ctx, `
			INSERT INTO authority.ratio_day (ratio_id, on_day, top, bottom, percent, limit_at, warn_at, state, told) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT DO NOTHING`, r.id, today, f.top, f.bottom, f.percent, r.limit, r.warning, f.state, quiet); err != nil {
			return err
		}
	}
	return nil
}

// tellRatios sends what the last day ends found.
func (m Module) tellRatios(ctx context.Context, tx pgx.Tx, k *personal.Keys) error {
	rows, err := tx.Query(ctx, `
		UPDATE authority.ratio_day d SET told = true FROM authority.ratio r WHERE r.id = d.ratio_id AND NOT d.told
		RETURNING r.name, d.percent, d.limit_at, d.state`)
	if err != nil {
		return err
	}
	type news struct {
		Name           string
		Percent, Limit decimal.Decimal
		State          coreapi.RatioState
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[news])
	if err != nil {
		return err
	}
	for _, n := range list {
		kind := ratioNear
		if n.State == coreapi.RatioBroken {
			kind = ratioPast
		}
		if err := m.tell(ctx, tx, k, savesRatios, kind, map[string]string{"ratio": n.Name, "percent": n.Percent.StringFixed(2), "limit": n.Limit.StringFixed(2)}); err != nil {
			return err
		}
	}
	return nil
}

func shown(id uuid.UUID, d day.Date, f figure, limit, warning decimal.Decimal, c money.Currency) coreapi.RatioFigure {
	out := coreapi.RatioFigure{RatioId: id, Day: d, Top: f.top.StringFixed(int32(c.Decimals())), Bottom: f.bottom.StringFixed(int32(c.Decimals())), Limit: limit.StringFixed(2), Warning: warning.StringFixed(2), State: f.state}
	if f.percent != nil {
		text := f.percent.StringFixed(2)
		out.Percent = &text
	}
	return out
}

// kept reads figures of days that are over.
func kept(ctx context.Context, q database.Querier, c money.Currency, sql string, args ...any) ([]coreapi.RatioFigure, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (coreapi.RatioFigure, error) {
		var id uuid.UUID
		var d day.Date
		var f figure
		var limit, warning decimal.Decimal
		err := r.Scan(&id, &d, &f.top, &f.bottom, &f.percent, &f.state, &limit, &warning)
		return shown(id, d, f, limit, warning, c), err
	})
	if list == nil {
		list = []coreapi.RatioFigure{}
	}
	return list, err
}

const ofDay = `ratio_id, on_day, top, bottom, percent, state, limit_at, warn_at FROM authority.ratio_day `

// Ratios gives all ratios with their last figure.
func Ratios(ctx context.Context, q database.Querier) (out coreapi.RatioList, err error) {
	out.Items = []coreapi.Ratio{}
	if err := whole(ctx); err != nil {
		return out, err
	}
	currency, err := ledger.Base(ctx, q)
	if err != nil {
		return out, err
	}
	out.Currency = currency.Code()
	list, err := ratios(ctx, q, `ORDER BY active DESC, lower(name)`)
	if err != nil {
		return out, err
	}
	last, err := kept(ctx, q, currency, `SELECT DISTINCT ON (ratio_id) `+ofDay+`ORDER BY ratio_id, on_day DESC`)
	if err != nil {
		return out, err
	}
	of := map[uuid.UUID]*coreapi.RatioFigure{}
	for n := range last {
		of[last[n].RatioId] = &last[n]
	}
	for _, r := range list {
		out.Items = append(out.Items, coreapi.Ratio{Id: r.id, Content: r.RatioInput, Last: of[r.id]})
	}
	return out, nil
}

// RatiosNow works the active ratios out of the books as they are.
func RatiosNow(ctx context.Context, q database.Querier) (out coreapi.RatioFigureList, err error) {
	out.Items = []coreapi.RatioFigure{}
	if err := whole(ctx); err != nil {
		return out, err
	}
	today, currency, list, figures, err := now(ctx, q)
	out.Currency = currency.Code()
	for n := range figures {
		out.Items = append(out.Items, shown(list[n].id, today, figures[n], list[n].limit, list[n].warning, currency))
	}
	return out, err
}

func RatioDays(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.RatioFigureList, err error) {
	if err := whole(ctx); err != nil {
		return out, err
	}
	currency, err := ledger.Base(ctx, q)
	if err != nil {
		return out, err
	}
	found, err := ratios(ctx, q, `WHERE id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(found) == 0 {
		return out, record.NotFound
	}
	out.Currency = currency.Code()
	out.Items, err = kept(ctx, q, currency, `SELECT `+ofDay+`WHERE ratio_id = $1 ORDER BY on_day DESC LIMIT 400`, id)
	return out, err
}

func SaveRatio(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.RatioInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"name": &in.Name, "basis": &in.Basis}); err != nil {
		return 0, err
	}
	limit, err := decimal.NewFromString(in.Limit)
	if err != nil {
		return 0, httpapi.Wrong("limit", "field_wrong", "write a percentage")
	}
	warning, err := decimal.NewFromString(in.Warning)
	if err != nil {
		return 0, httpapi.Wrong("warning", "field_wrong", "write a percentage")
	}
	if in.AtLeast && warning.LessThan(limit) || !in.AtLeast && warning.GreaterThan(limit) {
		return 0, httpapi.Wrong("warning", "warning_side", "the warning must come before the limit")
	}
	for field, parts := range map[string][]coreapi.AuthorityPart{"top": in.Top, "bottom": in.Bottom} {
		if err := checkParts(ctx, tx, field, parts, true); err != nil {
			return 0, err
		}
	}
	taken := httpapi.Wrong("name", "name_used", "there is a ratio with this name already")
	return record.Save(ctx, tx, c, audit.Line{Record: RatioRecord, ID: id}, in.Version, map[string]error{"ratio_pkey": record.Changed, "ratio_name": taken}, func() (*map[string]any, error) {
		list, err := ratios(ctx, tx, `WHERE id = $1`, id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		r := list[0]
		return &map[string]any{"name": r.Name, "active": r.Active, "at_least": r.AtLeast, "limit": r.Limit, "warning": r.Warning, "top": r.Top, "bottom": r.Bottom, "basis": r.Basis}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO authority.ratio (id, name, active, at_least, limit_at, warn_at, top, bottom, basis, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 + 1)`,
			`UPDATE authority.ratio SET name = $2, active = $3, at_least = $4, limit_at = $5, warn_at = $6, top = $7, bottom = $8, basis = $9, change_id = $10, version = version + 1 WHERE id = $1 AND version = $11`,
			id, in.Name, in.Active, in.AtLeast, limit, warning, in.Top, in.Bottom, in.Basis, c.ID)
	})
}
