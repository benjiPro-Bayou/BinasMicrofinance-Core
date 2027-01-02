// Package field is for the app of loan officers outside the office: on which
// phone it works, what an officer collected and paid out there, and whom the
// officer visits. Cash that a client gave is in the hand of the officer when
// it is heard of here, so it is always kept, also when it does not fit.
package field

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	recordPhone      = "field.phone"
	recordRule       = "field.rule"
	recordCollection = "field.collection"
	recordPayout     = "field.payout"
	recordVisit      = "field.visit"
)

func Actions() []action.Definition {
	places := []action.Name{"organisation.office.view"}
	return []action.Definition{
		{Name: "field.phone.challenge", Kind: action.Guest, Text: "Get something that the phone signs"},
		{Name: "field.phone.enter", Kind: action.Guest, Text: "Open the field app again with the key of the phone"},
		{Name: "field.own.view", Kind: action.Own, Text: "See the own phone and the cash the own hand holds"},
		{Name: "field.own.add", Kind: action.Own, Text: "Ask for the field app on this phone"},
		{Name: "field.phone.view", Kind: action.View, Text: "See phones of field officers", Needs: places},
		{Name: "field.phone.approve", Kind: action.Change, Check: action.Apart, Text: "Let the phone of a field officer in"},
		{Name: "field.phone.block", Kind: action.Change, Check: action.Afterwards, Text: "Block the phone of a field officer and erase its data"},
		{Name: "field.rule.view", Kind: action.View, Text: "See how much cash officers may carry and how long without a connection"},
		{Name: "field.rule.save", Kind: action.Change, Text: "Change how much cash officers may carry and how long without a connection"},
		{Name: "field.cash.view", Kind: action.View, Text: "See the cash that field officers hold", Needs: places},
		{Name: "field.cash.save", Kind: action.Money, Check: action.Apart, Text: "Collect cash from clients outside the office and hand it over", Needs: append(places, "clients.client.view", "loans.account.view", "accounts.account.view", "collections.sheet.view")},
		{Name: "field.cash.correct", Kind: action.Money, Text: "Correct what a field officer collected"},
		{Name: "field.cash.pay", Kind: action.Money, Text: "Pay a withdrawal outside the office from collected cash", Needs: append(places, "clients.client.view", "accounts.account.view")},
		{Name: "field.visit.view", Kind: action.View, Text: "See visits to clients", Needs: append(places, "clients.client.view")},
		{Name: "field.visit.save", Kind: action.Change, Check: action.Apart, Text: "Plan visits to clients and write down how they went"},
	}
}

type Module struct {
	Access   *access.Module
	Accounts *accounts.Module
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errStaff   = problem("no_employee", "your user belongs to no member of staff; ask an administrator to choose one")
	errProof   = problem("proof_wrong", "this is not signed by the phone, or too late")
	errBlocked = httpapi.Problem{Status: http.StatusForbidden, Code: "phone_blocked", Message: "this phone is blocked and its data is erased"}
	errWaits   = httpapi.Problem{Status: http.StatusForbidden, Code: "phone_waits", Message: "the office has not let this phone in yet"}
	errUnknown = httpapi.Problem{Status: http.StatusForbidden, Code: "phone_unknown", Message: "sign in with your password and a code first"}
	errAgain   = httpapi.Problem{Status: http.StatusForbidden, Code: "password_again", Message: "sign in with your password and a code again"}
	errOwn     = problem("own_phone", "somebody else lets your own phone in")
	errOver    = problem("field_over", "this is handed over or ended already")
	errLess    = httpapi.Wrong("amount", "holds_less", "you hold less cash than this")
	errNothing = problem("nothing_held", "there is no cash to hand over")
	errPaidOut = problem("paid_more", "more was paid out than is left to hand over; correct the other entries first")
)

// Join lets everything go along when two records of a client are joined.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		for _, table := range []string{"collection", "payout", "visit"} {
			if _, err := tx.Exec(ctx, `UPDATE field.`+table+` SET client_id = $2 WHERE client_id = $1`, from, to); err != nil {
				return err
			}
		}
		return nil
	})
}

func currencyOfAll(ctx context.Context, q database.Querier) (string, error) {
	top, err := organisation.TopOffice(ctx, q)
	if err != nil {
		return "", err
	}
	return organisation.OfficeCurrency(ctx, q, top)
}

// Rule gives what counts on the phones. Version 0 means that nobody chose yet.
func Rule(ctx context.Context, q database.Querier) (r coreapi.FieldRule, err error) {
	r = coreapi.FieldRule{MostCash: "50000", OfflineHours: 48, LockMinutes: 5, PasswordDays: 30}
	if r.Currency, err = currencyOfAll(ctx, q); err != nil {
		return r, err
	}
	var most decimal.Decimal
	err = q.QueryRow(ctx, `SELECT most_cash, offline_hours, lock_minutes, password_days, version FROM field.rule`).Scan(&most, &r.OfflineHours, &r.LockMinutes, &r.PasswordDays, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	r.MostCash = most.String()
	return r, err
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.FieldRuleInput) (int, error) {
	code, err := currencyOfAll(ctx, tx)
	if err != nil {
		return 0, err
	}
	most, err := amountOf(ctx, tx, "most_cash", in.MostCash, code)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: recordRule}, in.Version, map[string]error{"rule_pkey": record.Changed},
		func() (*coreapi.FieldRule, error) {
			r, err := Rule(ctx, tx)
			if err != nil || r.Version == 0 {
				return nil, err
			}
			return &r, nil
		}, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO field.rule (most_cash, offline_hours, lock_minutes, password_days, change_id, version) VALUES ($1, $2, $3, $4, $5, $6 + 1)`,
				`UPDATE field.rule SET most_cash = $1, offline_hours = $2, lock_minutes = $3, password_days = $4, change_id = $5, version = version + 1 WHERE version = $6`,
				most, in.OfflineHours, in.LockMinutes, in.PasswordDays, c.ID)
		})
}

func amountOf(ctx context.Context, q database.Querier, field, text, code string) (decimal.Decimal, error) {
	currency, err := organisation.Currency(ctx, q, code)
	if err != nil {
		return decimal.Zero, err
	}
	a, err := money.Parse(text, currency)
	if err != nil {
		return decimal.Zero, httpapi.Wrong(field, "too_many_decimals", "this is no amount in "+code)
	}
	if !a.IsPositive() {
		return decimal.Zero, httpapi.Wrong(field, "field_wrong", "this must be more than zero")
	}
	return a.Decimal(), nil
}

// texts writes amounts of a currency.
func texts(ctx context.Context, q database.Querier, code string) (func(decimal.Decimal) string, error) {
	c, err := organisation.Currency(ctx, q, code)
	return func(d decimal.Decimal) string { return d.StringFixed(int32(c.Decimals())) }, err
}

// officer is who works outside: the user, the member of staff and the office.
func officer(ctx context.Context, q database.Querier) (me access.Me, employee uuid.UUID, err error) {
	if me, err = access.Asks(ctx); err != nil {
		return me, employee, err
	}
	if employee, err = access.Employee(ctx, q, me.ID); err == nil && employee == uuid.Nil {
		err = errStaff
	}
	return me, employee, err
}
