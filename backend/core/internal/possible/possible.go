// Package possible keeps what may become a debt of a client to the
// institution but is none yet: guarantees, letters of credit and credit lines
// that nobody used. It stands outside the balance sheet, is shown under it, and
// counts in the lending limits.
package possible

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls a possible debt.
const Record = "possible.debt"

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "organisation.office.view"}
	return []action.Definition{
		{Name: "possible.debt.view", Kind: action.View, Text: "See guarantees, letters of credit and unused credit lines", Needs: see},
		{Name: "possible.debt.save", Kind: action.Change, Text: "Write down guarantees, letters of credit and credit lines", Needs: see},
		{Name: "possible.debt.end", Kind: action.Change, Text: "Say that a guarantee or credit line was used or ended", Needs: see},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var errClosed = problem("possible_closed", "nothing can come of this any more")

// debt is one as the database keeps it.
type debt struct {
	id, client, office     uuid.UUID
	number                 int64
	kind                   coreapi.PossibleDebtKind
	beneficiary            string
	currency               string
	amount, used, security decimal.Decimal
	securityIs, note       *string
	starts, ends           day.Date
	closedOn               *day.Date
	closedAs               *coreapi.PossibleDebtState
	version                int
}

func (d debt) left() decimal.Decimal {
	if d.closedOn != nil {
		return decimal.Zero
	}
	return d.amount.Sub(d.used)
}

func text(number int64) string { return fmt.Sprintf("P-%d", number) }

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]debt, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.number, d.kind, d.client_id, d.office_id, d.beneficiary, d.currency, d.amount::numeric, d.used::numeric, d.security::numeric, d.security_is, d.note, d.starts_on, d.ends_on, d.closed_on, d.closed_as, d.version
		FROM possible.debt d `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (d debt, err error) {
		return d, r.Scan(&d.id, &d.number, &d.kind, &d.client, &d.office, &d.beneficiary, &d.currency, &d.amount, &d.used, &d.security, &d.securityIs, &d.note, &d.starts, &d.ends, &d.closedOn, &d.closedAs, &d.version)
	})
}

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*debt, error) {
	list, err := read(ctx, q, `WHERE d.id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

var kinds = map[coreapi.PossibleDebtKind]string{coreapi.PossibleGuarantee: "Guarantee", coreapi.PossibleLetterOfCredit: "Letter of credit", coreapi.PossibleCreditLine: "Credit line"}

func values(d debt, client string) map[string]any {
	state := "Open"
	if d.closedAs != nil {
		state = map[coreapi.PossibleDebtState]string{coreapi.PossibleUsed: "Used", coreapi.PossibleEnded: "Ended"}[*d.closedAs]
	}
	return map[string]any{"name": kinds[d.kind] + " " + text(d.number), "client": client, "for whom": d.beneficiary, "currency": d.currency, "amount": d.amount.String(), "used": d.used.String(), "security": d.security.String(),
		"what the security is": d.securityIs, "first day": d.starts, "last day": d.ends, "note": d.note, "state": state}
}

// store saves a possible debt with how it stands after the change.
func store(ctx context.Context, tx pgx.Tx, c change.Record, d debt, what coreapi.PossibleDebtStepWhat, amount *decimal.Decimal, note *string) (int, error) {
	names, err := clients.Names(ctx, tx, []uuid.UUID{d.client})
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: d.id, Office: d.office}, d.version, map[string]error{"debt_pkey": record.Changed}, func() (*map[string]any, error) {
		x, err := one(ctx, tx, d.id, "")
		if err != nil || x == nil {
			return nil, err
		}
		v := values(*x, names[x.client])
		return &v, nil
	}, func() error {
		if err := record.Write(ctx, tx, d.version, `
			INSERT INTO possible.debt (id, kind, client_id, office_id, currency, beneficiary, amount, used, security, security_is, starts_on, ends_on, closed_on, closed_as, note, change_id, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17::integer + 1)`, `
			UPDATE possible.debt SET beneficiary = $6, amount = $7, used = $8, security = $9, security_is = $10, starts_on = $11, ends_on = $12, closed_on = $13, closed_as = $14, note = $15, change_id = $16, version = version + 1
			WHERE id = $1 AND kind = $2 AND client_id = $3 AND office_id = $4 AND currency = $5 AND version = $17`,
			d.id, d.kind, d.client, d.office, d.currency, d.beneficiary, d.amount, d.used, d.security, d.securityIs, d.starts, d.ends, d.closedOn, d.closedAs, d.note, c.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO possible.step (debt_id, version, what, on_day, amount, open, security, ends_on, note, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			d.id, d.version+1, what, c.BusinessDate, amount, d.left(), d.security, d.ends, note, c.ID)
		return err
	})
}

// parse reads an amount of a form with the decimals of its currency.
func parse(field, text string, c money.Currency) (decimal.Decimal, error) {
	a, err := money.Parse(text, c)
	if err != nil {
		return decimal.Zero, httpapi.Wrong(field, "field_wrong", err.Error())
	}
	return a.Decimal(), nil
}

// Save writes one down or changes it. The client, the kind and the currency
// stay as they were.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PossibleDebtInput) (int, error) {
	for _, t := range []**string{&in.SecurityIs, &in.Note} {
		if *t != nil && **t == "" {
			*t = nil
		}
	}
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	d := debt{id: id, kind: in.Kind, client: in.ClientId, version: in.Version}
	what := coreapi.PossibleWritten
	if in.Version == 0 {
		client, err := clients.Open(ctx, tx, in.ClientId)
		if err != nil {
			return 0, err
		}
		d.office, d.currency = client.Office, in.Currency
	} else {
		x, err := held(ctx, tx, id, in.Version)
		if err != nil {
			return 0, err
		}
		if x.client != in.ClientId || x.kind != in.Kind || x.currency != in.Currency {
			return 0, httpapi.Wrong("client_id", "possible_fixed", "the client, the kind and the currency stay; end this one and write a new one down")
		}
		d, what = *x, coreapi.PossibleChanged
	}
	currency, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency)
	if err != nil {
		return 0, err
	}
	if in.Kind == coreapi.PossibleCreditLine {
		names, err := clients.Names(ctx, tx, []uuid.UUID{in.ClientId})
		if err != nil {
			return 0, err
		}
		in.Beneficiary = names[in.ClientId]
	}
	if err := record.Texts(map[string]*string{"beneficiary": &in.Beneficiary, "security_is": in.SecurityIs, "note": in.Note}); err != nil {
		return 0, err
	}
	if d.amount, err = parse("amount", in.Amount, currency); err != nil {
		return 0, err
	}
	if d.security, err = parse("security", in.Security, currency); err != nil {
		return 0, err
	}
	switch {
	case !d.amount.IsPositive():
		return 0, httpapi.Wrong("amount", "field_missing", "say how much it can become")
	case !d.amount.GreaterThan(d.used):
		return 0, httpapi.Wrong("amount", "too_little", "more than this was used already: "+d.used.StringFixed(int32(currency.Decimals())))
	case d.security.IsPositive() && in.SecurityIs == nil:
		return 0, httpapi.Wrong("security_is", "field_missing", "say what the security is")
	case c.BusinessDate.Before(in.StartsOn):
		return 0, httpapi.Wrong("starts_on", "date_future", "this day has not come yet")
	case in.EndsOn.Before(c.BusinessDate):
		return 0, httpapi.Wrong("ends_on", "due_past", "the last day is today or later")
	}
	d.beneficiary, d.securityIs, d.starts, d.ends, d.note = in.Beneficiary, in.SecurityIs, in.StartsOn, in.EndsOn, in.Note
	return store(ctx, tx, c, d, what, nil, in.Note)
}

// held is one that somebody wants to change.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*debt, error) {
	d, err := one(ctx, tx, id, `FOR UPDATE`)
	switch {
	case err != nil:
		return nil, err
	case d == nil:
		return nil, record.NotFound
	}
	if err := reach.Check(ctx, d.office); err != nil {
		return nil, err
	}
	switch {
	case d.closedOn != nil:
		return nil, errClosed
	case d.version != version:
		return nil, record.Changed
	}
	return d, nil
}

func closed(d *debt, as coreapi.PossibleDebtState, on day.Date) { d.closedAs, d.closedOn = &as, &on }

// Use says that a part became a real debt. The payment itself is booked where
// it happens.
func Use(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PossibleDebtUse) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	currency, err := organisation.Currency(ctx, tx, d.currency)
	if err != nil {
		return 0, err
	}
	amount, err := parse("amount", in.Amount, currency)
	if err != nil {
		return 0, err
	}
	switch {
	case !amount.IsPositive():
		return 0, httpapi.Wrong("amount", "field_missing", "say how much was used")
	case amount.GreaterThan(d.left()):
		return 0, httpapi.Wrong("amount", "too_much", "only "+d.left().StringFixed(int32(currency.Decimals()))+" is left")
	}
	if d.used = d.used.Add(amount); d.used.Equal(d.amount) {
		closed(d, coreapi.PossibleUsed, c.BusinessDate)
	}
	return store(ctx, tx, c, *d, coreapi.PossiblePartUsed, &amount, &in.Note)
}

// End says that nothing can come of it any more.
func End(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PossibleDebtEnd) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	closed(d, coreapi.PossibleEnded, c.BusinessDate)
	return store(ctx, tx, c, *d, coreapi.PossibleIsEnded, nil, &in.Note)
}

// Join keeps a client open who still has one, and lets them go along when two
// records are joined.
func Join(c *clients.Module) {
	c.Holds = append(c.Holds, func(ctx context.Context, q database.Querier, client uuid.UUID) (out []string, err error) {
		list, err := read(ctx, q, `WHERE d.client_id = $1 AND d.closed_on IS NULL ORDER BY d.id LIMIT 5`, client)
		for _, d := range list {
			out = append(out, strings.ToLower(kinds[d.kind])+" "+text(d.number)+" is open")
		}
		return out, err
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE possible.debt SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}
