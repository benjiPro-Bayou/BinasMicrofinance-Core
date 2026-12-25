package loans

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// firstRules count until somebody changes them. They are samples: the
// compliance office must compare them with the rules of the central bank.
var firstRules = coreapi.LoanRules{DebtMost: ptr("40"), DebtAbove: coreapi.DebtCommittee, OneClient: ptr("5"), Connected: ptr("10"), Staff: ptr("3"), Sector: ptr("40"), SectorFrom: ptr("100000000"), OfferDays: 14, CoolingOffDays: 3}

func Rules(ctx context.Context, q database.Querier) (r coreapi.LoanRules, err error) {
	var version int
	var text []byte
	err = q.QueryRow(ctx, `SELECT version, content FROM loans.rule ORDER BY version DESC LIMIT 1`).Scan(&version, &text)
	if errors.Is(err, pgx.ErrNoRows) {
		return firstRules, nil
	}
	if err == nil {
		err = json.Unmarshal(text, &r)
	}
	r.Version = version
	return r, err
}

// keptRules is how the second person reads the rules.
func keptRules(r coreapi.LoanRules) map[string]any {
	out := map[string]any{"name": "Lending limits", "above the share of debt": map[coreapi.LoanRulesDebtAbove]string{coreapi.DebtRefuse: "the loan is refused", coreapi.DebtCommittee: "the credit committee decides"}[r.DebtAbove],
		"days to accept": r.OfferDays, "days to give the money back": r.CoolingOffDays}
	for name, v := range map[string]*string{"all loans, percent of the income": r.DebtMost, "one client, percent of the own capital": r.OneClient, "connected clients, percent of the own capital": r.Connected,
		"staff and directors, percent of the own capital": r.Staff, "one sector, percent of all loans": r.Sector, "the limit of a sector counts above": r.SectorFrom} {
		if v != nil {
			out[name] = *v
		}
	}
	return out
}

func SaveRules(ctx context.Context, tx pgx.Tx, r change.Record, in coreapi.LoanRules) (int, error) {
	shares := map[string]*string{"debt_most": in.DebtMost, "one_client": in.OneClient, "connected": in.Connected, "staff": in.Staff, "sector": in.Sector}
	for field, t := range shares {
		if v := figure(t); v != nil && (!v.IsPositive() || v.GreaterThan(hundred)) {
			return 0, httpapi.Wrong(field, "percent_wrong", "this is a share, more than 0 and at most 100")
		}
	}
	if one, joint := figure(in.OneClient), figure(in.Connected); one != nil && joint != nil && joint.LessThan(*one) {
		return 0, httpapi.Wrong("connected", "order_wrong", "connected clients together cannot have less than one client alone")
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	version := in.Version
	now, err := Rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	if now.Version != version {
		return 0, record.Changed
	}
	return record.Save(ctx, tx, r, audit.Line{Record: "loans.rule"}, version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		x, err := Rules(ctx, tx)
		if err != nil {
			return nil, err
		}
		values := keptRules(x)
		return &values, nil
	}, func() error {
		in.Version = 0
		text, err := json.Marshal(in)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO loans.rule (version, content, change_id) VALUES ($1, $2, $3)`, version+1, string(text), r.ID)
		return err
	})
}

// Limits gives the limits in money and who is nearest to each.
func Limits(ctx context.Context, q database.Querier) (out coreapi.LoanLimits, err error) {
	out.Items = []coreapi.LoanLimitUse{}
	r, err := Rules(ctx, q)
	if err != nil {
		return out, err
	}
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, home.GroupCurrency)
	if err != nil {
		return out, err
	}
	places := int32(currency.Decimals())
	out.Currency = home.GroupCurrency
	capital, err := ledger.Capital(ctx, q, out.Currency)
	if err != nil {
		return out, err
	}
	var all, staff, most decimal.Decimal
	if err := q.QueryRow(ctx, `SELECT coalesce(sum(amount) FILTER (WHERE NOT guarantee), 0), coalesce(sum(amount) FILTER (WHERE insider), 0) FROM loans.promised WHERE currency = $1`, out.Currency).Scan(&all, &staff); err != nil {
		return out, err
	}
	out.Capital, out.Loans = capital.StringFixed(places), all.StringFixed(places)
	add := func(what coreapi.LoanLimitUseWhat, limit *string, of, used decimal.Decimal, by string) {
		if limit == nil {
			return
		}
		x := coreapi.LoanLimitUse{What: what, Limit: *limit, Money: ptr(decimal.Max(of, decimal.Zero).Mul(*figure(limit)).DivRound(hundred, places).StringFixed(places)), Used: ptr(used.StringFixed(places))}
		if by != "" {
			x.By = &by
		}
		out.Items = append(out.Items, x)
	}
	// most gives the client or the sector with the largest sum.
	largest := func(sql string, to any, more ...any) error {
		err := q.QueryRow(ctx, sql, append([]any{out.Currency}, more...)...).Scan(to, &most)
		if errors.Is(err, pgx.ErrNoRows) {
			most, err = decimal.Zero, nil
		}
		return err
	}
	who, aside, err := asides(ctx, q, out.Currency)
	if err != nil {
		return out, err
	}
	var client uuid.UUID
	if err := largest(`SELECT client_id, sum(amount) AS s FROM (SELECT client_id, amount FROM loans.promised WHERE currency = $1 UNION ALL SELECT * FROM unnest($2::uuid[], $3::numeric[])) p GROUP BY client_id ORDER BY s DESC, client_id LIMIT 1`, &client, who, aside); err != nil {
		return out, err
	}
	names, err := clients.Names(ctx, q, []uuid.UUID{client})
	if err != nil {
		return out, err
	}
	add(coreapi.LimitOneClient, r.OneClient, capital, most, names[client])
	// Each group of connected clients has the same smallest key.
	client = uuid.Nil
	if err := largest(`
		WITH RECURSIVE pair AS (SELECT client_id AS a, with_id AS b FROM loans.connection WHERE until IS NULL AND with_id IS NOT NULL UNION ALL SELECT with_id, client_id FROM loans.connection WHERE until IS NULL AND with_id IS NOT NULL),
			way AS (SELECT a, a AS b FROM pair UNION SELECT w.a, p.b FROM way w JOIN pair p ON p.a = w.b),
			circle AS (SELECT a AS client_id, min(b::text) AS first FROM way GROUP BY a)
		SELECT x.first::uuid, sum(x.amount) AS s FROM (
			SELECT c.first, p.amount FROM circle c JOIN loans.promised p USING (client_id)
			WHERE p.currency = $1 AND (NOT p.guarantee OR NOT EXISTS (
				SELECT FROM loans.promised o JOIN circle d ON d.client_id = o.client_id WHERE o.application_id = p.application_id AND NOT o.guarantee AND d.first = c.first))
			UNION ALL SELECT c.first, a.amount FROM circle c JOIN unnest($2::uuid[], $3::numeric[]) a (client_id, amount) USING (client_id)) x
		GROUP BY x.first ORDER BY s DESC, x.first LIMIT 1`, &client, who, aside); err != nil {
		return out, err
	}
	if names, err = clients.Names(ctx, q, []uuid.UUID{client}); err != nil {
		return out, err
	}
	by := names[client]
	if by != "" {
		by += " and connected clients"
	}
	add(coreapi.LimitConnected, r.Connected, capital, most, by)
	add(coreapi.LimitStaff, r.Staff, capital, staff, "")
	var sector string
	if err := largest(`SELECT coalesce(sector, 'Without a sector'), sum(amount) AS s FROM loans.promised WHERE currency = $1 AND NOT guarantee GROUP BY sector ORDER BY s DESC, sector LIMIT 1`, &sector); err != nil {
		return out, err
	}
	add(coreapi.LimitSector, r.Sector, all, most, sector)
	return out, nil
}
