package counter

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// rule says up to which amounts a counter works on its own. Both count for one
// client on one day, in the currency of the institution.
type rule struct {
	id               uuid.UUID
	office           *uuid.UUID
	alone, elsewhere decimal.Decimal
	reason           string
	ended            bool
	version          int
	currency         string
}

func rules(ctx context.Context, q database.Querier, rest string, args ...any) ([]rule, error) {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return nil, err
	}
	found, err := q.Query(ctx, `SELECT id, office_id, alone::numeric, elsewhere::numeric, reason, ended, version FROM counter.rule `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, func(r pgx.CollectableRow) (x rule, err error) {
		x.currency = i.GroupCurrency
		return x, r.Scan(&x.id, &x.office, &x.alone, &x.elsewhere, &x.reason, &x.ended, &x.version)
	})
}

// ruleAt gives the amounts of an office: its own ones, or those of the nearest
// office above it. Without any, everything needs a second person.
func ruleAt(ctx context.Context, q database.Querier, office uuid.UUID) (rule, error) {
	above, err := organisation.OfficesAbove(ctx, q, office)
	if err != nil {
		return rule{}, err
	}
	near := append([]uuid.UUID{office}, above...)
	list, err := rules(ctx, q, `WHERE NOT ended AND (office_id IS NULL OR office_id = ANY($1)) ORDER BY array_position($1, office_id) NULLS LAST LIMIT 1`, near)
	if err != nil || len(list) == 0 {
		return rule{}, err
	}
	return list[0], nil
}

func Rules(ctx context.Context, q database.Querier) (out coreapi.CounterRuleList, err error) {
	out.Items = []coreapi.CounterRule{}
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return out, err
	}
	out.Currency = i.GroupCurrency
	text, err := places(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := rules(ctx, q, `WHERE NOT ended ORDER BY office_id IS NOT NULL, id`)
	if err != nil {
		return out, err
	}
	list = slices.DeleteFunc(list, func(r rule) bool { return r.office != nil && reach.Check(ctx, *r.office) != nil })
	var ids []uuid.UUID
	for _, r := range list {
		ids = append(ids, value(r.office))
	}
	names, err := organisation.OfficeNames(ctx, q, ids)
	if err != nil {
		return out, err
	}
	for _, r := range list {
		x := coreapi.CounterRule{Id: r.id, Version: r.version, Alone: text(r.currency, r.alone), Elsewhere: text(r.currency, r.elsewhere), Reason: r.reason}
		if r.office != nil {
			x.Office = &coreapi.Named{Id: *r.office, Name: names[*r.office]}
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// saveRule writes a rule with its line in the audit trail. Head office decides
// about it, because it says what a branch does alone.
func saveRule(ctx context.Context, tx pgx.Tx, c change.Record, r rule, version int) (int, error) {
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	c.AskedOf(top)
	name := "All offices"
	if r.office != nil {
		names, err := organisation.OfficeNames(ctx, tx, []uuid.UUID{*r.office})
		if err != nil {
			return 0, err
		}
		name = names[*r.office]
	}
	text, err := places(ctx, tx)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: RuleRecord, ID: r.id, Office: value(r.office)}, version,
		map[string]error{"rule_office": httpapi.Wrong("office_id", "has_rule", "this office has its amounts already; change those"), "rule_pkey": record.Changed}, func() (*map[string]any, error) {
			list, err := rules(ctx, tx, `WHERE id = $1`, r.id)
			if err != nil || len(list) == 0 {
				return nil, err
			}
			x := list[0]
			return &map[string]any{"name": name, "alone": x.currency + " " + text(x.currency, x.alone), "clients of other branches": x.currency + " " + text(x.currency, x.elsewhere), "reason": x.reason, "ended": x.ended}, nil
		}, func() error {
			return record.Write(ctx, tx, version, `INSERT INTO counter.rule (id, office_id, alone, elsewhere, reason, ended, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::integer + 1)`,
				`UPDATE counter.rule SET alone = $3, elsewhere = $4, reason = $5, ended = $6, change_id = $7, version = version + 1 WHERE id = $1 AND office_id IS NOT DISTINCT FROM $2 AND NOT ended AND version = $8`,
				r.id, r.office, r.alone, r.elsewhere, r.reason, r.ended, c.ID)
		})
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CounterRuleInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	r := rule{id: id, office: in.OfficeId, reason: in.Reason}
	if err := reach.Check(ctx, value(r.office)); err != nil {
		return 0, err
	}
	if r.office != nil && in.Version == 0 {
		if err := organisation.OpenOffice(ctx, tx, "office_id", *r.office); err != nil {
			return 0, err
		}
	}
	i, err := organisation.Institution(ctx, tx)
	if err != nil {
		return 0, err
	}
	currency, err := organisation.Currency(ctx, tx, i.GroupCurrency)
	if err != nil {
		return 0, err
	}
	for field, x := range map[string]struct {
		text string
		to   *decimal.Decimal
	}{"alone": {in.Alone, &r.alone}, "elsewhere": {in.Elsewhere, &r.elsewhere}} {
		if *x.to, err = decimal.NewFromString(x.text); err != nil {
			return 0, err // the agreement has checked it
		}
		if !x.to.Equal(x.to.Round(int32(currency.Decimals()))) {
			return 0, httpapi.Wrong(field, "too_many_decimals", "this currency has fewer digits after the point")
		}
	}
	return saveRule(ctx, tx, c, r, in.Version)
}

func EndRule(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CounterRuleEnd) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	list, err := rules(ctx, tx, `WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 || list[0].ended {
		return 0, record.NotFound
	}
	r := list[0]
	if err := reach.Check(ctx, value(r.office)); err != nil {
		return 0, err
	}
	r.reason, r.ended = in.Reason, true
	return saveRule(ctx, tx, c, r, in.Version)
}

// Start is what a new institution begins with, for all offices. Without it
// every payment needs a second person.
type Start struct {
	Alone     string `json:"alone"`
	Elsewhere string `json:"elsewhere"`
}

func Install(ctx context.Context, tx pgx.Tx, c change.Record, s Start) error {
	if s.Alone == "" && s.Elsewhere == "" {
		return nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = SaveRule(ctx, tx, c, id, coreapi.CounterRuleInput{Alone: s.Alone, Elsewhere: s.Elsewhere, Reason: "Sample of the start file"})
	return err
}
