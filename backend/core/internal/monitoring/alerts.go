package monitoring

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type alert struct {
	coreapi.Alert
	number         int64
	client, office uuid.UUID
	owner, inquiry *uuid.UUID
	amount         decimal.Decimal
	usual          *decimal.Decimal
	change         uuid.UUID
	inquiryNumber  *int64
	places         int32
}

func alerts(ctx context.Context, q database.Querier, rest string, args ...any) ([]alert, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT x.id, x.number, x.rule, x.client_id, x.office_id, x.currency, x.amount, x.usual, x.payments, x.from_day, x.until_day, x.found_at, x.owner_id, x.due_on, x.state, x.reason, x.inquiry_id,
			(SELECT i.number FROM monitoring.inquiry i WHERE i.id = x.inquiry_id), x.version, x.change_id
		FROM monitoring.alert x `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (a alert, err error) {
		return a, r.Scan(&a.Id, &a.number, &a.Rule, &a.client, &a.office, &a.Currency, &a.amount, &a.usual, &a.Payments, &a.From, &a.Until, &a.FoundAt, &a.owner, &a.DueOn, &a.State, &a.Reason, &a.inquiry,
			&a.inquiryNumber, &a.Version, &a.change)
	})
	if err != nil {
		return nil, err
	}
	var who, offices, users []uuid.UUID
	for _, a := range list {
		who, offices = append(who, a.client), append(offices, a.office)
		if a.owner != nil {
			users = append(users, *a.owner)
		}
	}
	names, places, people, err := namesOf(ctx, q, who, offices, users)
	if err != nil {
		return nil, err
	}
	known := map[string]int32{}
	for n := range list {
		a := &list[n]
		if _, there := known[a.Currency]; !there {
			c, err := organisation.Currency(ctx, q, a.Currency)
			if err != nil {
				return nil, err
			}
			known[a.Currency] = int32(c.Decimals())
		}
		a.places = known[a.Currency]
		a.Number, a.Amount = alertNumber(a.number), a.amount.StringFixed(a.places)
		if a.usual != nil {
			usual := a.usual.StringFixed(a.places)
			a.Usual = &usual
		}
		a.Client, a.Office, a.Owner = named(names, a.client), named(places, a.office), owner(people, a.owner)
		a.Late = a.State == coreapi.AlertOpen && a.DueOn.Before(today)
		if a.inquiry != nil {
			a.Case = &coreapi.Named{Id: *a.inquiry, Name: caseNumber(*a.inquiryNumber)}
		}
	}
	return list, nil
}

func namesOf(ctx context.Context, q database.Querier, who, offices, users []uuid.UUID) (names, places, people map[uuid.UUID]string, err error) {
	if names, err = clients.Names(ctx, q, who); err != nil {
		return nil, nil, nil, err
	}
	if places, err = organisation.OfficeNames(ctx, q, offices); err != nil {
		return nil, nil, nil, err
	}
	people, err = access.Names(ctx, q, users)
	return names, places, people, err
}

func alertLine(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	list, err := alerts(ctx, q, `WHERE x.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	a := list[0]
	values := map[string]any{"name": a.Number + ", " + a.Client.Name, "client": a.client, "rule": ruleNames[a.Rule], "amount": a.Currency + " " + a.Amount, "payments": a.Payments, "from": a.From, "until": a.Until, "due_on": a.DueOn, "state": a.State}
	if a.Owner != nil {
		values["owner"] = a.Owner.Name
	}
	if a.Reason != nil {
		values["reason"] = *a.Reason
	}
	if a.Case != nil {
		values["case"] = a.Case.Name
	}
	return &values, nil
}

// Alerts gives what the rules found: open ones by their last day, decided ones
// with the newest first.
func Alerts(ctx context.Context, q database.Querier, p coreapi.ListAlertsParams) (out coreapi.AlertList, err error) {
	out.Items = []coreapi.Alert{}
	w := choose(ctx)
	order, next := ` ORDER BY x.due_on, x.id`, `(x.due_on, x.id) > (SELECT due_on, id FROM monitoring.alert WHERE id = ?)`
	switch value(p.List) {
	case coreapi.AlertsDecided:
		w.sql += ` AND x.state <> 'open'`
		order, next = ` ORDER BY x.id DESC`, `x.id < ?`
	case coreapi.AlertsMine:
		me, err := access.Asks(ctx)
		if err != nil {
			return out, err
		}
		w.and(`x.state = 'open' AND x.owner_id = ?`, me.ID)
	case coreapi.AlertsLate:
		today, err := organisation.BusinessDate(ctx, q)
		if err != nil {
			return out, err
		}
		w.and(`x.state = 'open' AND x.due_on < ?`, today)
	default:
		w.sql += ` AND x.state = 'open'`
	}
	if p.Rule != nil {
		w.and(`x.rule = ?`, *p.Rule)
	}
	if err := w.about(ctx, q, "A", p.Client, p.Office, p.Search); err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		w.and(next, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := alerts(ctx, q, w.sql+order+fmt.Sprintf(` LIMIT %d`, limit+1), w.args...)
	if err != nil {
		return out, err
	}
	list, out.Next = page(list, limit, func(a alert) uuid.UUID { return a.Id })
	for _, a := range list {
		out.Items = append(out.Items, a.Alert)
	}
	return out, nil
}

// seenAlert gives an alert to somebody who may see it.
func seenAlert(ctx context.Context, q database.Querier, id uuid.UUID) (alert, error) {
	w := choose(ctx)
	w.and(`x.id = ?`, id)
	list, err := alerts(ctx, q, w.sql, w.args...)
	if err != nil {
		return alert{}, err
	}
	if len(list) == 0 {
		return alert{}, record.NotFound
	}
	return list[0], nil
}

// Alert gives an alert with the payments behind it.
func (m *Module) Alert(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.AlertFull, err error) {
	const most = 100
	a, err := seenAlert(ctx, q, id)
	if err != nil {
		return out, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	out.Payments, out.Cases = []coreapi.AlertPayment{}, []coreapi.Named{}
	out.MayDecide = a.State == coreapi.AlertOpen && a.owner != nil && *a.owner == me.ID
	if a.State != coreapi.AlertOpen {
		made, err := m.Made(ctx, q, []uuid.UUID{a.change})
		if err != nil {
			return out, err
		}
		by := made[a.change].AskedBy
		a.DecidedBy = &by
	}
	out.Alert = a.Alert
	paid, err := accounts.PaidBy(ctx, q, a.client, a.Currency, a.From, a.Until, most+1)
	if err != nil {
		return out, err
	}
	if out.More = len(paid) > most; out.More {
		paid = paid[:most]
	}
	entries := make([]uuid.UUID, len(paid))
	for n, p := range paid {
		entries[n] = p.Entry
	}
	where, err := ledger.Places(ctx, q, entries)
	if err != nil {
		return out, err
	}
	offices := make([]uuid.UUID, 0, len(where))
	for _, o := range where {
		offices = append(offices, o)
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return out, err
	}
	for _, p := range paid {
		out.Payments = append(out.Payments, coreapi.AlertPayment{At: p.At, Day: p.Day, Office: places[where[p.Entry]], Kind: p.Kind, Cash: p.Cash, Amount: p.Amount.StringFixed(a.places), Account: &p.Account, Receipt: p.Receipt})
	}
	rows, err := q.Query(ctx, `SELECT id, number FROM monitoring.inquiry WHERE client_id = $1 AND state = 'open' ORDER BY id`, a.client)
	if err != nil {
		return out, err
	}
	var open uuid.UUID
	var number int64
	_, err = pgx.ForEachRow(rows, []any{&open, &number}, func() error {
		out.Cases = append(out.Cases, coreapi.Named{Id: open, Name: caseNumber(number)})
		return nil
	})
	return out, err
}

// heldAlert locks an alert that somebody wants to change.
func heldAlert(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (alert, error) {
	list, err := alerts(ctx, tx, `WHERE x.id = $1 FOR UPDATE OF x`, id)
	switch {
	case err != nil:
		return alert{}, err
	case len(list) == 0:
		return alert{}, record.NotFound
	case reach.Check(ctx, list[0].office) != nil:
		return alert{}, record.NotFound
	case list[0].State != coreapi.AlertOpen:
		return alert{}, errDecided
	case list[0].Version != version:
		return alert{}, record.Changed
	}
	return list[0], nil
}

func (a alert) save(ctx context.Context, tx pgx.Tx, c change.Record, write func() error) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: AlertRecord, ID: a.Id, Office: a.office}, a.Version, nil, func() (*map[string]any, error) { return alertLine(ctx, tx, a.Id) }, write)
}

// PassAlert gives an alert to somebody else.
func (m *Module) PassAlert(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.MonitoringPass) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	a, err := heldAlert(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if a.owner != nil && *a.owner == in.OwnerId {
		return 0, httpapi.Wrong("owner_id", "same_person", "this person has it already")
	}
	if err := mayOwn(ctx, tx, decidesAlerts, in.OwnerId, a.office); err != nil {
		return 0, err
	}
	version, err := a.save(ctx, tx, c, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.alert SET owner_id = $2, change_id = $3, version = version + 1 WHERE id = $1 AND version = $4`, id, in.OwnerId, c.ID)
	})
	if err != nil || c.Trial() || in.OwnerId == c.Actor.ID {
		return version, err
	}
	return version, m.Staff(ctx, tx, k, []uuid.UUID{in.OwnerId}, yours, nil)
}

// DecideAlert ends an alert: nothing was wrong, or it goes into a case.
func (m *Module) DecideAlert(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AlertDecision) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	a, err := heldAlert(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if a.owner == nil || *a.owner != c.Actor.ID {
		return 0, errNotYours
	}
	switch in.State {
	case coreapi.DecideNothing:
		in.CaseId = nil
	case coreapi.DecideCase:
		if in.CaseId == nil {
			return 0, httpapi.Wrong("case_id", "field_missing", "choose a case, or a number for a new one")
		}
	default:
		return 0, httpapi.Wrong("state", "not_in_list", "this is not one of the choices")
	}
	var opened bool
	version, err := a.save(ctx, tx, c, func() error {
		if in.CaseId != nil {
			if opened, err = into(ctx, tx, c, *in.CaseId, a, in.Reason); err != nil {
				return err
			}
		}
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.alert SET state = $2, reason = $3, inquiry_id = $4, change_id = $5, version = version + 1 WHERE id = $1 AND version = $6`,
			id, in.State, in.Reason, in.CaseId, c.ID)
	})
	if err != nil || !opened {
		return version, err
	}
	// After the alert, so that the request is about the alert.
	line, err := caseLine(ctx, tx, *in.CaseId)
	if err != nil {
		return version, err
	}
	return version, audit.Changed(ctx, tx, c, audit.Line{Record: CaseRecord, ID: *in.CaseId, Office: a.office, New: line})
}
