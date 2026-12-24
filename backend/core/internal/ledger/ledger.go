// Package ledger keeps the books: the chart of accounts and every entry. Only
// this package books. Other modules say what happened, in the same
// transaction, and the database itself refuses what does not balance.
package ledger

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	offices := action.Name("organisation.office.view")
	currencies := action.Name("organisation.currency.view")
	accounts := action.Name("ledger.account.view")
	return []action.Definition{
		{Name: accounts, Kind: action.View, Text: "See the chart of accounts"},
		{Name: "ledger.account.save", Kind: action.Change, Text: "Add or change an account of the ledger"},
		{Name: "ledger.account.delete", Kind: action.Change, Text: "Delete an account that was never used"},
		{Name: "ledger.mapping.view", Kind: action.View, Text: "See which account belongs to which activity"},
		{Name: "ledger.mapping.save", Kind: action.Change, Text: "Choose the account of an activity", Needs: []action.Name{accounts}},
		{Name: "ledger.rule.view", Kind: action.View, Text: "See accounting rules"},
		{Name: "ledger.rule.save", Kind: action.Change, Text: "Add or change an accounting rule", Needs: []action.Name{accounts, offices}},
		{Name: "ledger.entry.view", Kind: action.View, Text: "See the entries of the ledger", Needs: []action.Name{accounts, offices}},
		{Name: "ledger.entry.book", Kind: action.Money, Text: "Book an entry by hand", Needs: []action.Name{accounts, offices, currencies, "ledger.rule.view", "organisation.payment_type.view"}},
		{Name: "ledger.entry.reverse", Kind: action.Money, Text: "Reverse an entry that was booked by hand", Needs: []action.Name{accounts, offices}},
		{Name: "ledger.opening.book", Kind: action.Money, Text: "Book opening balances", Needs: []action.Name{accounts, offices, currencies}},
	}
}

func problem(status int, code, message string) httpapi.Problem {
	return httpapi.Problem{Status: status, Code: code, Message: message}
}

var (
	ErrNotEnough = problem(http.StatusConflict, "not_enough_money", "there is not enough money on this account")
	errInUse     = problem(http.StatusConflict, "account_used", "this account has entries or belongs to a rule or an activity, so it stays; switch it off instead")
)

// The rules that the database itself holds, in words for the form.
var byConstraint = map[string]error{
	"account_pkey":       record.Changed,
	"mapping_pkey":       record.Changed,
	"rule_pkey":          record.Changed,
	"account_code":       httpapi.Wrong("code", "code_used", "another account has this code"),
	"account_parent":     httpapi.Wrong("parent_id", "parent_wrong", "an account belongs to a header of the same kind; a header with accounts keeps its kind"),
	"header_not_manual":  httpapi.Wrong("manual", "header_not_manual", "nothing is booked on a header"),
	"account_in_use":     httpapi.Wrong("kind", "account_in_use", "the kind and use of an account with entries stay"),
	"rule_name":          httpapi.Wrong("name", "name_used", "another rule has this name"),
	"rule_account_known": httpapi.Wrong("debit", "not_found", "this account does not exist"),
	"reversed_once":      problem(http.StatusConflict, "reversed_already", "this entry was reversed already"),
	"entry_balanced":     httpapi.Wrong("lines", "not_balanced", "debit and credit are not equal"),
	"entry_date":         httpapi.Wrong("date", "date_later", "the date is too far in the future"),
	"account_header":     httpapi.Wrong("lines", "account_header", "a header takes no entries; choose an account below it"),
	"account_disabled":   httpapi.Wrong("lines", "account_disabled", "an account is switched off"),
	"account_not_manual": httpapi.Wrong("lines", "account_not_manual", "an account does not take this side by hand"),
	"customer_fits":      problem(http.StatusConflict, "customer_account", "this client account is closed or does not fit"),
	"balance_enough":     ErrNotEnough,
}

func inWords(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && byConstraint[pg.ConstraintName] != nil {
		return byConstraint[pg.ConstraintName]
	}
	return err
}

// lock keeps changes of the chart, the rules and the activities in a row.
func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310031)`)
	return err
}

// Names gives the names of accounts and rules among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `
		SELECT id, code || ' ' || name FROM ledger.account WHERE id = ANY($1)
		UNION ALL SELECT id, name FROM ledger.rule WHERE id = ANY($1)`, ids)
}
