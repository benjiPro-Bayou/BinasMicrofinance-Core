package ledger

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// Accounts gives the chart, sorted by code.
func Accounts(ctx context.Context, q database.Querier) ([]coreapi.LedgerAccount, error) {
	return accounts(ctx, q, `true`)
}

func accounts(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.LedgerAccount, error) {
	rows, err := q.Query(ctx, `SELECT id, version, code, name, kind, header, parent_id, tag, manual, cash_flow, description, status FROM ledger.account WHERE `+where+` ORDER BY code COLLATE "C"`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (a coreapi.LedgerAccount, err error) {
		return a, r.Scan(&a.Id, &a.Version, &a.Code, &a.Name, &a.Kind, &a.Header, &a.ParentId, &a.Tag, &a.Manual, &a.CashFlow, &a.Description, &a.Status)
	})
	if list == nil {
		list = []coreapi.LedgerAccount{}
	}
	return list, err
}

func account(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.LedgerAccount, error) {
	list, err := accounts(ctx, q, `id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

var accountCode = regexp.MustCompile(`^[0-9A-Z][0-9A-Z.-]{0,19}$`)

func SaveAccount(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LedgerAccountInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	in.Code, in.Description, in.Tag = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Description), noEmpty(in.Tag)
	if err := record.Texts(map[string]*string{"code": &in.Code, "name": &in.Name, "tag": in.Tag}); err != nil {
		return 0, err
	}
	if !accountCode.MatchString(in.Code) {
		return 0, httpapi.Wrong("code", "account_code_form", "a code has digits, capital letters, points and lines, at most 20")
	}
	if in.ParentId != nil {
		all, err := Accounts(ctx, tx)
		if err != nil {
			return 0, err
		}
		// No account lies below itself, over however many steps.
		for at := in.ParentId; at != nil; {
			if *at == id {
				return 0, httpapi.Wrong("parent_id", "parent_wrong", "an account cannot belong to one below it")
			}
			n := slices.IndexFunc(all, func(a coreapi.LedgerAccount) bool { return a.Id == *at })
			if n < 0 {
				return 0, httpapi.Wrong("parent_id", "not_found", "this account does not exist")
			}
			at = all[n].ParentId
		}
	}
	if in.CashFlow == nil {
		flow := coreapi.CashFlowOperating
		if in.Kind == coreapi.Equity {
			flow = coreapi.CashFlowFinancing
		}
		if old, err := account(ctx, tx, id); err != nil {
			return 0, err
		} else if old != nil {
			flow = old.CashFlow
		}
		in.CashFlow = &flow
	}
	if in.Manual != coreapi.LedgerManualNone {
		for _, name := range notByHand {
			if used, err := Chosen(ctx, tx, name); err != nil {
				return 0, err
			} else if used == id {
				return 0, httpapi.Wrong("manual", "system_account", "only the system books on this account")
			}
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "ledger.account", ID: id}, in.Version, byConstraint,
		func() (*coreapi.LedgerAccount, error) { return account(ctx, tx, id) }, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO ledger.account (id, code, name, kind, header, parent_id, tag, manual, cash_flow, description, status, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13 + 1)`, `
				UPDATE ledger.account SET code = $2, name = $3, kind = $4, header = $5, parent_id = $6, tag = $7, manual = $8, cash_flow = $9, description = $10, status = $11,
					change_id = $12, version = version + 1 WHERE id = $1 AND version = $13`,
				id, in.Code, in.Name, in.Kind, in.Header, in.ParentId, in.Tag, in.Manual, in.CashFlow, in.Description, in.Status, c.ID)
		})
}

// DeleteAccount only takes away what was never used. The database looks for
// entries, rules, activities and accounts below it.
func DeleteAccount(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, version int) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	old, err := account(ctx, tx, id)
	if err != nil {
		return err
	}
	if old == nil {
		return record.NotFound
	}
	if old.Version != version {
		return record.Changed
	}
	if _, err = tx.Exec(ctx, `DELETE FROM ledger.account WHERE id = $1`, id); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
			return errInUse
		}
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "ledger.account", ID: id, Old: old})
}

func noEmpty(t *string) *string {
	if t == nil || strings.TrimSpace(*t) == "" {
		return nil
	}
	return t
}

// Activity is something the system books by itself. The list grows with the
// modules; people choose the account of each.
type Activity string

const (
	CashAtVault       Activity = "cash_at_vault"
	CashWithTellers   Activity = "cash_with_tellers"
	AssetTransfer     Activity = "asset_transfer"
	LiabilityTransfer Activity = "liability_transfer"
	BetweenOffices    Activity = "between_offices"
	FundSource        Activity = "fund_source"
	OpeningBalances   Activity = "opening_balances"
	DividendPayable   Activity = "dividend_payable"
	CashShortage      Activity = "cash_shortage"
	CashSurplus       Activity = "cash_surplus"
	RemittancesToPay  Activity = "remittances_to_pay"
	RemittanceFees    Activity = "remittance_fees"
	BillsToGiveBack   Activity = "bills_to_give_back"
	FieldPayouts      Activity = "field_payouts"
	MoneyBack         Activity = "money_back"
	CashRounding      Activity = "cash_rounding"
	Suspense          Activity = "suspense"
	RetainedEarnings  Activity = "retained_earnings"
)

// notByHand are the activities whose account belongs to the system alone. A
// check of every night compares them with what the system knows.
var notByHand = []Activity{BetweenOffices, Suspense, RemittancesToPay, BillsToGiveBack, FieldPayouts}

type activity struct {
	name  Activity
	text  string
	kinds []coreapi.LedgerKind
}

var activities = []activity{
	{CashAtVault, "Cash at the vault", []coreapi.LedgerKind{coreapi.Asset}},
	{CashWithTellers, "Cash with tellers", []coreapi.LedgerKind{coreapi.Asset}},
	{AssetTransfer, "Loan on its way to another office", []coreapi.LedgerKind{coreapi.Asset}},
	{LiabilityTransfer, "Savings on their way to another office", []coreapi.LedgerKind{coreapi.Liability}},
	{BetweenOffices, "What one office owes another", []coreapi.LedgerKind{coreapi.Asset, coreapi.Liability}},
	{FundSource, "Money for loans", []coreapi.LedgerKind{coreapi.Asset}},
	{OpeningBalances, "Opening balances", []coreapi.LedgerKind{coreapi.Equity}},
	{DividendPayable, "Dividend to pay", []coreapi.LedgerKind{coreapi.Liability}},
	{CashShortage, "Cash that was missing at a count", []coreapi.LedgerKind{coreapi.Expense, coreapi.Asset}},
	{CashSurplus, "Cash that was too much at a count", []coreapi.LedgerKind{coreapi.Income, coreapi.Liability}},
	{RemittancesToPay, "Money sent by name that nobody fetched yet", []coreapi.LedgerKind{coreapi.Liability}},
	{RemittanceFees, "Fees for money sent by name", []coreapi.LedgerKind{coreapi.Income}},
	{BillsToGiveBack, "Cash for bills that came back and was not fetched yet", []coreapi.LedgerKind{coreapi.Liability}},
	{FieldPayouts, "Paid out by field officers and not counted yet", []coreapi.LedgerKind{coreapi.Liability}},
	{MoneyBack, "Money given back after a complaint", []coreapi.LedgerKind{coreapi.Expense, coreapi.Income}},
	{CashRounding, "Cents that no coin pays, at the end of a loan", []coreapi.LedgerKind{coreapi.Income, coreapi.Expense}},
	{Suspense, "Money that is not matched yet", []coreapi.LedgerKind{coreapi.Liability, coreapi.Asset}},
	{RetainedEarnings, "Result of the years that ended", []coreapi.LedgerKind{coreapi.Equity}},
}

func Activities(ctx context.Context, q database.Querier) ([]coreapi.LedgerActivity, error) {
	rows, err := q.Query(ctx, `SELECT m.activity, m.version, a.id, a.code, a.name, a.kind FROM ledger.mapping m JOIN ledger.account a ON a.id = m.account_id`)
	if err != nil {
		return nil, err
	}
	chosen := map[string]coreapi.LedgerActivity{}
	for rows.Next() {
		var a coreapi.LedgerActivity
		a.Account = &coreapi.LedgerAccountShort{}
		if err := rows.Scan(&a.Activity, &a.Version, &a.Account.Id, &a.Account.Code, &a.Account.Name, &a.Account.Kind); err != nil {
			return nil, err
		}
		chosen[a.Activity] = a
	}
	list := make([]coreapi.LedgerActivity, len(activities))
	for n, d := range activities {
		list[n] = chosen[string(d.name)]
		list[n].Activity, list[n].Text, list[n].Kinds = string(d.name), d.text, d.kinds
	}
	return list, rows.Err()
}

func SaveActivity(ctx context.Context, tx pgx.Tx, c change.Record, name string, in coreapi.LedgerActivityInput) (int, error) {
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	n := slices.IndexFunc(activities, func(a activity) bool { return string(a.name) == name })
	if n < 0 {
		return 0, record.NotFound
	}
	a, err := account(ctx, tx, in.AccountId)
	if err != nil {
		return 0, err
	}
	if a == nil || a.Header || a.Status != coreapi.LedgerAccountStatusActive || !slices.Contains(activities[n].kinds, a.Kind) {
		return 0, httpapi.Wrong("account_id", "account_kind", "choose an active account of the right kind that is no header")
	}
	if slices.Contains(notByHand, activities[n].name) {
		if a.Manual != coreapi.LedgerManualNone {
			return 0, httpapi.Wrong("account_id", "system_account", "only the system books on this account, so choose one that takes no entries by hand")
		}
		before, err := Chosen(ctx, tx, activities[n].name)
		if err != nil {
			return 0, err
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ledger.line WHERE account_id = $1)`, a.Id).Scan(&used); err != nil {
			return 0, err
		}
		if used && a.Id != before {
			return 0, httpapi.Wrong("account_id", "account_used_before", "this account has entries already; choose a new one")
		}
	}
	type kept struct {
		Name    string    `json:"name"`
		Account uuid.UUID `json:"account_id"`
		Version int       `json:"version"`
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "ledger.mapping"}, in.Version, byConstraint, func() (*kept, error) {
		k := kept{Name: activities[n].text}
		err := tx.QueryRow(ctx, `SELECT account_id, version FROM ledger.mapping WHERE activity = $1`, name).Scan(&k.Account, &k.Version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return &k, err
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO ledger.mapping (activity, account_id, change_id, version) VALUES ($1, $2, $3, $4 + 1)`,
			`UPDATE ledger.mapping SET account_id = $2, change_id = $3, version = version + 1 WHERE activity = $1 AND version = $4`, name, in.AccountId, c.ID)
	})
}

// chosen gives the account of an activity, or nothing.
func Chosen(ctx context.Context, q database.Querier, name Activity) (id uuid.UUID, err error) {
	err = q.QueryRow(ctx, `SELECT account_id FROM ledger.mapping WHERE activity = $1`, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, nil
	}
	return id, err
}

// AccountFor gives the account of an activity. Without one, nothing is booked.
func AccountFor(ctx context.Context, q database.Querier, name Activity) (id uuid.UUID, err error) {
	err = q.QueryRow(ctx, `SELECT account_id FROM ledger.mapping WHERE activity = $1`, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		text := string(name)
		for _, a := range activities {
			if a.name == name {
				text = a.text
			}
		}
		return id, problem(http.StatusConflict, "activity_without_account", "no account is chosen for: "+text)
	}
	return id, err
}

// Usable says whether a setting may book on this account: active, no header,
// and of one of these kinds.
func Usable(ctx context.Context, q database.Querier, id uuid.UUID, kinds []coreapi.LedgerKind) (bool, error) {
	a, err := account(ctx, q, id)
	return a != nil && !a.Header && a.Status == coreapi.LedgerAccountStatusActive && slices.Contains(kinds, a.Kind), err
}
