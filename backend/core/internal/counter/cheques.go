package counter

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type cheque struct {
	Payment         uuid.UUID
	Office, Account uuid.UUID
	Number, Bank    string
	Currency        string
	Amount          decimal.Decimal
	Receipt         string
	Date            day.Date
	State           coreapi.ChequeState
	Ended           *day.Date
	Reason          *string
	Charge          *uuid.UUID
	Version         int
}

func cheques(ctx context.Context, q database.Querier, rest string, args ...any) ([]cheque, error) {
	found, err := q.Query(ctx, `SELECT payment_id, office_id, account_id, number, bank, currency, amount, receipt, business_date, state, ended_on, reason, charge_id, version FROM counter.cheque `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, pgx.RowToStructByPos[cheque])
}

// fits checks a cheque before its money is booked.
func fits(ctx context.Context, tx pgx.Tx, b accounts.Brief, in *coreapi.CounterCheque) error {
	if err := record.Texts(map[string]*string{"cheque.number": &in.Number, "cheque.bank": &in.Bank}); err != nil {
		return err
	}
	types, err := organisation.PaymentTypes(ctx, tx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(types, func(t coreapi.PaymentType) bool { return t.Id == in.PaymentTypeId && t.IsCash }) {
		return httpapi.Wrong("cheque.payment_type_id", "field_wrong", "a cheque is not cash")
	}
	if b.Kind != coreapi.AccountSavings || b.Status != coreapi.AccountActive {
		return httpapi.Wrong("account_id", "cheque_needs_savings", "a cheque goes only to a savings account in use, because it can come back")
	}
	return nil
}

// holds writes the cheque down and holds its money until the other bank paid.
func holds(ctx context.Context, tx pgx.Tx, c change.Record, d at, p payment) error {
	id := p.booked.EntryId
	if _, err := tx.Exec(ctx, `
		INSERT INTO counter.cheque (payment_id, office_id, account_id, client_id, payment_type_id, number, bank, currency, amount, receipt, business_date, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		id, d.Office, p.brief.ID, p.brief.Client, p.cheque.PaymentTypeId, p.cheque.Number, p.cheque.Bank, p.brief.Currency, p.amount, value(p.booked.Receipt), c.BusinessDate, c.ID); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "cheque_once" {
			return httpapi.Wrong("cheque.number", "cheque_twice", "this cheque was paid in already")
		}
		return err
	}
	return accounts.HoldFor(ctx, tx, c, p.brief.ID, id, p.amount, "Cheque "+p.cheque.Number+" is not paid yet")
}

func Cheques(ctx context.Context, q database.Querier, p coreapi.ListChequesParams) (out coreapi.ChequeList, err error) {
	out.Items = []coreapi.Cheque{}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices := reach.List(ctx)
	if p.Office != nil {
		if err := reach.Check(ctx, *p.Office); err != nil {
			return out, err
		}
		offices = []uuid.UUID{*p.Office}
	}
	var number *string
	var about, who []uuid.UUID
	if p.Text != nil {
		text := strings.TrimSpace(*p.Text)
		if about, who, err = accounts.Search(ctx, q, text, coreapi.NumberSavings); err != nil {
			return out, err
		}
		if strings.ContainsFunc(text, unicode.IsDigit) {
			number = &text
		}
	}
	limit := listing.Limit(p.Limit)
	list, err := cheques(ctx, q, `WHERE ($1::uuid[] IS NULL OR office_id = ANY($1)) AND ($2::uuid IS NULL OR payment_id < $2) AND ($3::text IS NULL OR state = $3)
		AND (NOT $4 OR number = $5 OR receipt = $5 OR account_id = ANY($6) OR client_id = ANY($7)) ORDER BY payment_id DESC LIMIT $8`, offices, before, p.State, p.Text != nil, number, about, who, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Payment}.Text()
	}
	out.Items, err = tell(ctx, q, list)
	return out, err
}

// Cheque gives one cheque.
func Cheque(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.Cheque, error) {
	list, err := cheques(ctx, q, `WHERE payment_id = $1`, id)
	if err != nil {
		return coreapi.Cheque{}, err
	}
	if len(list) == 0 {
		return coreapi.Cheque{}, record.NotFound
	}
	if err := reach.Check(ctx, list[0].Office); err != nil {
		return coreapi.Cheque{}, err
	}
	told, err := tell(ctx, q, list)
	if err != nil {
		return coreapi.Cheque{}, err
	}
	return told[0], nil
}

func tell(ctx context.Context, q database.Querier, list []cheque) ([]coreapi.Cheque, error) {
	out := make([]coreapi.Cheque, 0, len(list))
	var ids, at, charges []uuid.UUID
	for _, x := range list {
		ids, at, charges = append(ids, x.Account), append(at, x.Office), append(charges, value(x.Charge))
	}
	parties, err := accounts.Parties(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, at)
	if err != nil {
		return nil, err
	}
	known, err := products.Names(ctx, q, charges)
	if err != nil {
		return nil, err
	}
	text, err := places(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		y := coreapi.Cheque{Id: x.Payment, Day: x.Date, Office: coreapi.Named{Id: x.Office, Name: names[x.Office]}, Account: parties[x.Account], Currency: x.Currency, Amount: text(x.Currency, x.Amount), Number: x.Number, Bank: x.Bank,
			State: x.State, Receipt: x.Receipt, EndedOn: x.Ended, Reason: x.Reason}
		if x.Charge != nil {
			name := known[*x.Charge]
			y.Charge = &name
		}
		out = append(out, y)
	}
	return out, nil
}

// EndCheque lets the money of a cheque go once it is paid. When the cheque came
// back, it takes the money from the account and adds the charge.
func (m *Module) EndCheque(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ChequeEnd) (int, error) {
	list, err := cheques(ctx, tx, `WHERE payment_id = $1 FOR UPDATE`, id)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, record.NotFound
	}
	x := list[0]
	if err := reach.Check(ctx, x.Office); err != nil {
		return 0, err
	}
	if x.State != coreapi.ChequeWaiting {
		return 0, problem("cheque_over", "this cheque was ended already")
	}
	c.ServedAt(x.Office)
	back := in.State == coreapi.ChequeEndReturned
	if err := words(map[string]**string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	switch {
	case back && in.Reason == nil:
		return 0, httpapi.Wrong("reason", "field_missing", "say why the cheque came back")
	case !back && in.ChargeId != nil:
		return 0, httpapi.Wrong("charge_id", "field_wrong", "a charge is only for a cheque that came back")
	}
	ctx = reach.Without(ctx)
	first, err := one(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	state, why := coreapi.ChequePaid, "The cheque was paid"
	if back {
		state, why = coreapi.ChequeReturned, *in.Reason
	}
	if _, err := tx.Exec(ctx, `UPDATE counter.cheque SET state = $2, ended_on = $3, reason = $4, charge_id = $5, end_id = $6, version = version + 1 WHERE payment_id = $1`, id, state, c.BusinessDate, in.Reason, in.ChargeId, c.ID); err != nil {
		return 0, err
	}
	parties, err := accounts.Parties(ctx, tx, []uuid.UUID{x.Account})
	if err != nil {
		return 0, err
	}
	text, err := places(ctx, tx)
	if err != nil {
		return 0, err
	}
	told := map[string]any{"name": parties[x.Account].Name, "account": parties[x.Account].Number, "cheque": x.Number + ", " + x.Bank, "amount": x.Currency + " " + text(x.Currency, x.Amount)}
	old, now := copied(told, "state", coreapi.ChequeWaiting), copied(told, "state", state)
	if back {
		now["reason"] = why
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: ChequeRecord, ID: id, Office: x.Office, Old: old, New: now}); err != nil {
		return 0, err
	}
	if err := accounts.LetGo(ctx, tx, c, x.Account, id, why); err != nil {
		return 0, err
	}
	if !back {
		return x.Version + 1, nil
	}
	d := at{Desk: cash.Desk{Office: x.Office}, book: *m.Accounts}
	d.book.Counter = x.Office
	if _, err := m.takeBack(ctx, tx, c, d, first, why); err != nil {
		return 0, err
	}
	if in.ChargeId != nil {
		item, err := uuid.NewV7()
		if err != nil {
			return 0, err
		}
		note := "Cheque " + x.Number + " came back"
		if _, err := m.Accounts.AddCharge(ctx, tx, c, x.Account, item, coreapi.AccountChargeInput{ChargeId: *in.ChargeId, Note: &note}); err != nil {
			return 0, err
		}
	}
	return x.Version + 1, nil
}

func copied(from map[string]any, name string, v any) map[string]any {
	out := map[string]any{name: v}
	for k, x := range from {
		out[k] = x
	}
	return out
}
