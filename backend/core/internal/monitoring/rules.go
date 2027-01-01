package monitoring

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

var kinds = []coreapi.MonitoringRuleKind{coreapi.RuleUnusual, coreapi.RuleManySmall, coreapi.RuleInAndOut, coreapi.RuleSlept, coreapi.RuleLargeCash,
	coreapi.RuleHoldNew, coreapi.RuleHoldFast, coreapi.RuleHoldSlept, coreapi.RuleHoldSent}

var ruleNames = map[coreapi.MonitoringRuleKind]string{
	coreapi.RuleUnusual: "Far more than usual", coreapi.RuleManySmall: "Many small cash deposits",
	coreapi.RuleInAndOut: "Money comes in and leaves at once", coreapi.RuleSlept: "An account that slept is used",
	coreapi.RuleLargeCash: "Large cash on one day",
	coreapi.RuleHoldNew:   "Payment waits: much money leaves a new client", coreapi.RuleHoldFast: "Payment waits: money that just came leaves",
	coreapi.RuleHoldSlept: "Payment waits: an account that slept is used", coreapi.RuleHoldSent: "Payment waits: money sent by name is fetched soon",
}

func hasPercent(k coreapi.MonitoringRuleKind) bool {
	return k == coreapi.RuleManySmall || k == coreapi.RuleInAndOut || k == coreapi.RuleHoldFast
}
func hasTimes(k coreapi.MonitoringRuleKind) bool {
	return k == coreapi.RuleUnusual || k == coreapi.RuleManySmall
}

type rule struct {
	kind           coreapi.MonitoringRuleKind
	active         bool
	amount         decimal.Decimal
	percent, times *int
	days           int
	reason         string
	version        int
}

func rules(ctx context.Context, q database.Querier) (map[coreapi.MonitoringRuleKind]rule, error) {
	rows, err := q.Query(ctx, `SELECT rule, active, amount::numeric, percent, times, days, reason, version FROM monitoring.rule`)
	if err != nil {
		return nil, err
	}
	out := map[coreapi.MonitoringRuleKind]rule{}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x rule, err error) {
		return x, r.Scan(&x.kind, &x.active, &x.amount, &x.percent, &x.times, &x.days, &x.reason, &x.version)
	})
	for _, x := range list {
		out[x.kind] = x
	}
	return out, err
}

// base gives the currency in which the rules are written.
func base(ctx context.Context, q database.Querier) (money.Currency, error) {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return money.Currency{}, err
	}
	return organisation.Currency(ctx, q, i.GroupCurrency)
}

// Rules gives all rules, also those that nobody has set yet: they are off.
func Rules(ctx context.Context, q database.Querier) (out coreapi.MonitoringRuleList, err error) {
	all, err := rules(ctx, q)
	if err != nil {
		return out, err
	}
	currency, err := base(ctx, q)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT rule, count(*) FROM monitoring.alert WHERE id >= platform.first_key_of(now() - interval '30 days') GROUP BY 1`)
	if err != nil {
		return out, err
	}
	found := map[coreapi.MonitoringRuleKind]int64{}
	var kind coreapi.MonitoringRuleKind
	var n int64
	if _, err := pgx.ForEachRow(rows, []any{&kind, &n}, func() error { found[kind] = n; return nil }); err != nil {
		return out, err
	}
	for _, k := range kinds {
		r, known := all[k]
		if !known {
			r.days = 1
		}
		out.Items = append(out.Items, coreapi.MonitoringRule{Rule: k, Active: r.active, Currency: currency.Code(), Amount: r.amount.StringFixed(int32(currency.Decimals())),
			Percent: r.percent, Times: r.times, Days: r.days, Reason: r.reason, Version: r.version, Found: found[k]})
	}
	return out, nil
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, kind coreapi.MonitoringRuleKind, in coreapi.MonitoringRuleInput) (int, error) {
	if !kind.Valid() {
		return 0, record.NotFound
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	for _, f := range []struct {
		field string
		given *int
		wants bool
	}{{"percent", in.Percent, hasPercent(kind)}, {"times", in.Times, hasTimes(kind)}} {
		if f.wants && f.given == nil {
			return 0, httpapi.Wrong(f.field, "field_missing", "this rule needs it")
		}
		if !f.wants && f.given != nil {
			return 0, httpapi.Wrong(f.field, "field_wrong", "this rule does not use it")
		}
	}
	currency, err := base(ctx, tx)
	if err != nil {
		return 0, err
	}
	amount, err := money.Parse(in.Amount, currency)
	if err != nil || amount.Decimal().IsNegative() || !amount.IsPositive() && kind != coreapi.RuleSlept && kind != coreapi.RuleHoldSlept {
		return 0, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, in.Version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		all, err := rules(ctx, tx)
		r, known := all[kind]
		if err != nil || !known {
			return nil, err
		}
		values := map[string]any{"name": ruleNames[kind], "active": r.active, "amount": r.amount, "days": r.days, "reason": r.reason}
		if r.percent != nil {
			values["percent"] = *r.percent
		}
		if r.times != nil {
			values["times"] = *r.times
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO monitoring.rule (rule, active, amount, percent, times, days, reason, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9 + 1)`,
			`UPDATE monitoring.rule SET active = $2, amount = $3, percent = $4, times = $5, days = $6, reason = $7, change_id = $8, version = version + 1 WHERE rule = $1 AND version = $9`,
			kind, in.Active, amount.Decimal(), in.Percent, in.Times, in.Days, in.Reason, c.ID)
	})
}

// Until somebody sets them, these days count.
const alertDays, caseDays = 2, 10

func Days(ctx context.Context, q database.Querier) (coreapi.MonitoringDays, error) {
	d := coreapi.MonitoringDays{Alerts: alertDays, Cases: caseDays}
	err := q.QueryRow(ctx, `SELECT alerts, cases, version FROM monitoring.setting`).Scan(&d.Alerts, &d.Cases, &d.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return d, err
}

func SaveDays(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.MonitoringDays) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, in.Version, map[string]error{"setting_pkey": record.Changed}, func() (*map[string]any, error) {
		d, err := Days(ctx, tx)
		if err != nil || d.Version == 0 {
			return nil, err
		}
		return &map[string]any{"name": "Days to answer alerts and cases", "alerts": d.Alerts, "cases": d.Cases}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO monitoring.setting (alerts, cases, change_id, version) VALUES ($1, $2, $3, $4 + 1)`,
			`UPDATE monitoring.setting SET alerts = $1, cases = $2, change_id = $3, version = version + 1 WHERE version = $4`, in.Alerts, in.Cases, c.ID)
	})
}

// Start holds the rules of a new institution.
type Start struct {
	Rules []struct {
		Rule    coreapi.MonitoringRuleKind `json:"rule"`
		Amount  string                     `json:"amount"`
		Percent *int                       `json:"percent"`
		Times   *int                       `json:"times"`
		Days    int                        `json:"days"`
		// Off: a sample must not stop real payments before somebody looked at it.
		Off bool `json:"off"`
	} `json:"rules"`
	Alerts int `json:"alert_days"`
	Cases  int `json:"case_days"`
}

func Install(ctx context.Context, tx pgx.Tx, c change.Record, s Start) error {
	for _, r := range s.Rules {
		if _, err := SaveRule(ctx, tx, c, r.Rule, coreapi.MonitoringRuleInput{Active: !r.Off, Amount: r.Amount, Percent: r.Percent, Times: r.Times, Days: r.Days, Reason: "Sample of the start file"}); err != nil {
			return err
		}
	}
	if s.Alerts == 0 || s.Cases == 0 {
		return nil
	}
	_, err := SaveDays(ctx, tx, c, coreapi.MonitoringDays{Alerts: s.Alerts, Cases: s.Cases})
	return err
}
