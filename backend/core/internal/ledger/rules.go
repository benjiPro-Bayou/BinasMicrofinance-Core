package ledger

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

func Rules(ctx context.Context, q database.Querier) ([]coreapi.LedgerRule, error) {
	return rules(ctx, q, `true`)
}

func rules(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.LedgerRule, error) {
	rows, err := q.Query(ctx, `
		SELECT id, version, name, office_id, description, debit_tag, debit_many, credit_tag, credit_many, status,
			ARRAY(SELECT x.account_id FROM ledger.rule_account x JOIN ledger.account a ON a.id = x.account_id WHERE x.rule_id = r.id AND x.side = 'debit' ORDER BY a.code),
			ARRAY(SELECT x.account_id FROM ledger.rule_account x JOIN ledger.account a ON a.id = x.account_id WHERE x.rule_id = r.id AND x.side = 'credit' ORDER BY a.code)
		FROM ledger.rule r WHERE `+where+` ORDER BY name`, args...)
	if err != nil {
		return nil, err
	}
	var offices []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.LedgerRule, err error) {
		var office *uuid.UUID
		err = r.Scan(&x.Id, &x.Version, &x.Name, &office, &x.Description, &x.Debit.Tag, &x.Debit.Many, &x.Credit.Tag, &x.Credit.Many, &x.Status, &x.Debit.Accounts, &x.Credit.Accounts)
		if office != nil {
			x.Office = &coreapi.Named{Id: *office}
			offices = append(offices, *office)
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	for _, x := range list {
		if x.Office != nil {
			x.Office.Name = names[x.Office.Id]
		}
	}
	if list == nil {
		list = []coreapi.LedgerRule{}
	}
	return list, err
}

func rule(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.LedgerRule, error) {
	list, err := rules(ctx, q, `r.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LedgerRuleInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	in.Description = strings.TrimSpace(in.Description)
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	office := uuid.Nil
	if in.OfficeId != nil {
		office = *in.OfficeId
		if err := organisation.OpenOffice(ctx, tx, "office_id", office); err != nil {
			return 0, err
		}
	}
	all, err := Accounts(ctx, tx)
	if err != nil {
		return 0, err
	}
	for field, side := range map[string]*coreapi.LedgerRuleSide{"debit": &in.Debit, "credit": &in.Credit} {
		side.Tag = noEmpty(side.Tag)
		slices.SortFunc(side.Accounts, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		side.Accounts = slices.Compact(side.Accounts)
		if (side.Tag == nil) == (len(side.Accounts) == 0) {
			return 0, httpapi.Wrong(field, "rule_side", "choose accounts, or one tag")
		}
		for _, a := range side.Accounts {
			n := slices.IndexFunc(all, func(x coreapi.LedgerAccount) bool { return x.Id == a })
			if n < 0 || !takes(all[n], field) {
				return 0, httpapi.Wrong(field, "account_not_manual", "an account does not take this side by hand")
			}
		}
		if side.Tag != nil && !slices.ContainsFunc(all, func(a coreapi.LedgerAccount) bool { return a.Tag != nil && *a.Tag == *side.Tag }) {
			return 0, httpapi.Wrong(field, "tag_unknown", "no account has this tag")
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "ledger.rule", ID: id, Office: office}, in.Version, byConstraint,
		func() (*coreapi.LedgerRule, error) { return rule(ctx, tx, id) }, func() error {
			if err := record.Write(ctx, tx, in.Version, `
				INSERT INTO ledger.rule (id, name, office_id, description, debit_tag, debit_many, credit_tag, credit_many, status, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 + 1)`, `
				UPDATE ledger.rule SET name = $2, office_id = $3, description = $4, debit_tag = $5, debit_many = $6, credit_tag = $7, credit_many = $8, status = $9,
					change_id = $10, version = version + 1 WHERE id = $1 AND version = $11`,
				id, in.Name, in.OfficeId, in.Description, in.Debit.Tag, in.Debit.Many, in.Credit.Tag, in.Credit.Many, in.Status, c.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM ledger.rule_account WHERE rule_id = $1`, id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO ledger.rule_account (rule_id, side, account_id)
				SELECT $1::uuid, 'debit', a FROM unnest($2::uuid[]) a UNION ALL SELECT $1::uuid, 'credit', a FROM unnest($3::uuid[]) a`, id, in.Debit.Accounts, in.Credit.Accounts)
			return err
		})
}

// takes says whether people may book on this side of an account.
func takes(a coreapi.LedgerAccount, side string) bool {
	return !a.Header && a.Status == coreapi.LedgerAccountStatusActive && (a.Manual == coreapi.LedgerManualBoth || string(a.Manual) == side)
}
