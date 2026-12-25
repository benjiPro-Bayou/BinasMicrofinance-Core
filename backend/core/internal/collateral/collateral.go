// Package collateral keeps what clients can give as security for a loan: what
// it is, how much of it, and what it is worth. Which loans it covers comes
// with the loans.
package collateral

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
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

// Record is how the audit trail calls it. The key there is the one of the
// client.
const Record = "collateral.item"

// most things of one client.
const most = 200

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "collateral.item.view", Kind: action.View, Text: "See what clients can give as security", Needs: []action.Name{"clients.client.view"}},
		{Name: "collateral.item.save", Kind: action.Change, Text: "Add and change what clients can give as security", Needs: []action.Name{"clients.client.view", "collateral.item.view"}},
	}
}

// item is one thing of a client.
type item struct {
	ID, Client, Type uuid.UUID
	Name             string
	Quantity         decimal.Decimal
	ValuedAt         *decimal.Decimal
	ValuedOn         *day.Date
	ValueUntil       *day.Date
	Insurance        *string
	InsuredUntil     *day.Date
	Note             *string
	Files            []uuid.UUID
	Status           coreapi.CollateralStatus
	Reason           *string
	AddedOn          day.Date
	Version          int
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]item, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, type_id, name, quantity, valued_at, valued_on, value_until, insurance, insured_until, note, files, status, reason, added_on, version FROM collateral.item `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[item])
}

// worth is what it is worth today, and how much of that can be lent.
func (i item) worth(t products.CollateralType) (value, lending money.Amount, err error) {
	if i.ValuedAt != nil {
		value, err = money.FromDecimal(*i.ValuedAt, t.Money)
	} else {
		value, err = t.Value(i.Quantity)
	}
	if err != nil {
		return value, lending, err
	}
	lending, err = t.Lending(value)
	return value, lending, err
}

func find(types []products.CollateralType, id uuid.UUID) *products.CollateralType {
	if n := slices.IndexFunc(types, func(t products.CollateralType) bool { return t.Id == id }); n >= 0 {
		return &types[n]
	}
	return nil
}

// Types gives what a client can give today.
func Types(ctx context.Context, q database.Querier) (out coreapi.CollateralTypeList, err error) {
	out.Items = []coreapi.CollateralType{}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	types, err := products.CollateralTypes(ctx, q, today)
	for _, t := range types {
		if t.Open {
			out.Items = append(out.Items, t.CollateralType)
		}
	}
	return out, err
}

// List gives what a client has, first what is still there.
func List(ctx context.Context, q database.Querier, client uuid.UUID) (out coreapi.ClientCollateral, err error) {
	out.Items, out.Totals = []coreapi.Collateral{}, []coreapi.CollateralTotal{}
	if _, err := clients.Place(ctx, q, client); err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	types, err := products.CollateralTypes(ctx, q, today)
	if err != nil {
		return out, err
	}
	list, err := read(ctx, q, `WHERE client_id = $1 ORDER BY status DESC, id`, client)
	if err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	for _, i := range list {
		ids = append(ids, i.Files...)
	}
	known, err := files.Facts(ctx, q, ids)
	if err != nil {
		return out, err
	}
	totals, currencies := map[string][2]money.Amount{}, []string{}
	for _, i := range list {
		t := find(types, i.Type)
		if t == nil {
			return out, fmt.Errorf("the type of %s does not count today", i.ID)
		}
		value, lending, err := i.worth(*t)
		if err != nil {
			return out, err
		}
		x := coreapi.Collateral{Id: i.ID, Version: i.Version, Type: t.CollateralType, Name: i.Name, Quantity: i.Quantity.String(), Value: value.String(), Lending: lending.String(),
			ValuedOn: i.ValuedOn, ValueUntil: i.ValueUntil, ValueOver: i.ValueUntil != nil && i.ValueUntil.Before(today), Insurance: i.Insurance, InsuredUntil: i.InsuredUntil, Note: i.Note,
			Files: []coreapi.File{}, Status: i.Status, Reason: i.Reason, AddedOn: i.AddedOn}
		if i.ValuedAt != nil {
			x.ValuedAt = &x.Value
		}
		for _, id := range i.Files {
			x.Files = append(x.Files, known[id])
		}
		out.Items = append(out.Items, x)
		if i.Status != coreapi.CollateralHere {
			continue
		}
		sum, there := totals[t.Currency]
		if !there {
			sum, currencies = [2]money.Amount{money.Zero(t.Money), money.Zero(t.Money)}, append(currencies, t.Currency)
		}
		for n, a := range []money.Amount{value, lending} {
			if sum[n], err = sum[n].Add(a); err != nil {
				return out, err
			}
		}
		totals[t.Currency] = sum
	}
	slices.Sort(currencies)
	for _, code := range currencies {
		out.Totals = append(out.Totals, coreapi.CollateralTotal{Currency: code, Value: totals[code][0].String(), Lending: totals[code][1].String()})
	}
	return out, nil
}

// kept is a thing as the second person and the audit trail read it.
func kept(i item, t products.CollateralType, client string) (map[string]any, error) {
	value, lending, err := i.worth(t)
	out := map[string]any{"name": client, "item": i.Name, "type": i.Type, "quantity": i.Quantity.String() + " " + strings.ReplaceAll(string(t.Unit), "_", " "), "value": t.Currency + " " + value.String(),
		"lending": t.Currency + " " + lending.String(), "files": i.Files, "status": i.Status}
	for name, v := range map[string]*day.Date{"valued_on": i.ValuedOn, "value_until": i.ValueUntil, "insured_until": i.InsuredUntil} {
		if v != nil {
			out[name] = v
		}
	}
	for name, v := range map[string]*string{"insurance": i.Insurance, "note": i.Note, "reason": i.Reason} {
		if v != nil {
			out[name] = v
		}
	}
	return out, err
}

// Save adds a thing of a client or changes it.
func Save(ctx context.Context, tx pgx.Tx, r change.Record, client, id uuid.UUID, in coreapi.CollateralInput) (int, error) {
	c, err := clients.Open(ctx, tx, client)
	if err != nil {
		return 0, err
	}
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	types, err := products.CollateralTypes(ctx, tx, r.BusinessDate)
	if err != nil {
		return 0, err
	}
	one := func() (*item, error) {
		list, err := read(ctx, tx, `WHERE id = $1 AND client_id = $2`, id, client)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return &list[0], nil
	}
	before, err := one()
	if err != nil {
		return 0, err
	}
	now, err := check(types, r.BusinessDate, before, in)
	if err != nil {
		return 0, err
	}
	if before == nil {
		var there int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM collateral.item WHERE client_id = $1`, client).Scan(&there); err != nil {
			return 0, err
		}
		if there >= most {
			return 0, httpapi.Wrong("name", "too_many", fmt.Sprintf("a client can have at most %d things here", most))
		}
	}
	if err := files.Attach(ctx, tx, r, "files", clients.Record, client, now.Files); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, r, audit.Line{Record: Record, ID: client, Office: c.Office}, in.Version, map[string]error{"item_pkey": record.Changed}, func() (*map[string]any, error) {
		i, err := one()
		if err != nil || i == nil {
			return nil, err
		}
		values, err := kept(*i, *find(types, i.Type), c.Name)
		return &values, err
	}, func() error {
		return record.Write(ctx, tx, in.Version, `
			INSERT INTO collateral.item (id, client_id, type_id, name, quantity, valued_at, valued_on, value_until, insurance, insured_until, note, files, status, reason, change_id, added_on, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17::integer + 1)`, `
			UPDATE collateral.item SET type_id = $3, name = $4, quantity = $5, valued_at = $6, valued_on = $7, value_until = $8, insurance = $9, insured_until = $10, note = $11, files = $12, status = $13,
				reason = $14, change_id = $15, version = version + 1
			WHERE id = $1 AND client_id = $2 AND added_on = $16 AND version = $17`,
			id, client, now.Type, now.Name, now.Quantity, now.ValuedAt, now.ValuedOn, now.ValueUntil, now.Insurance, now.InsuredUntil, now.Note, now.Files, now.Status, now.Reason, r.ID, now.AddedOn)
	})
}

// Sold says that a thing of a client is gone, because a loan was not paid.
func Sold(ctx context.Context, tx pgx.Tx, r change.Record, client, id uuid.UUID, reason string) error {
	list, err := read(ctx, tx, `WHERE id = $1 AND client_id = $2 FOR UPDATE`, id, client)
	if err != nil || len(list) == 0 || list[0].Status == coreapi.CollateralGone {
		return err
	}
	types, err := products.CollateralTypes(ctx, tx, r.BusinessDate)
	if err != nil {
		return err
	}
	names, err := clients.Shorts(ctx, tx, []uuid.UUID{client})
	if err != nil {
		return err
	}
	i := list[0]
	_, err = record.Save(reach.Without(ctx), tx, r, audit.Line{Record: Record, ID: client, Office: names[client].Office}, i.Version, nil, func() (*map[string]any, error) {
		list, err := read(ctx, tx, `WHERE id = $1`, id)
		if err != nil {
			return nil, err
		}
		values, err := kept(list[0], *find(types, i.Type), names[client].Name)
		return &values, err
	}, func() error {
		_, err := tx.Exec(ctx, `UPDATE collateral.item SET status = 'gone', reason = $2, change_id = $3, version = version + 1 WHERE id = $1`, id, reason, r.ID)
		return err
	})
	return err
}

// check brings a thing from the form.
func check(types []products.CollateralType, today day.Date, before *item, in coreapi.CollateralInput) (i item, err error) {
	for _, t := range []**string{&in.Insurance, &in.Note, &in.Reason} {
		if *t != nil && strings.TrimSpace(**t) == "" {
			*t = nil
		}
	}
	if err := record.Texts(map[string]*string{"name": &in.Name, "insurance": in.Insurance, "note": in.Note, "reason": in.Reason}); err != nil {
		return i, err
	}
	i = item{Type: in.TypeId, Name: in.Name, ValuedOn: in.ValuedOn, ValueUntil: in.ValueUntil, Insurance: in.Insurance, InsuredUntil: in.InsuredUntil, Note: in.Note, Files: in.Files,
		Status: in.Status, AddedOn: today}
	if before != nil {
		i.AddedOn = before.AddedOn
	}
	t := find(types, in.TypeId)
	if t == nil || !t.Open && (before == nil || before.Type != in.TypeId) {
		return i, httpapi.Wrong("type_id", "item_not_active", "this type does not count today")
	}
	if i.Quantity, err = decimal.NewFromString(in.Quantity); err != nil {
		return i, err // the agreement has checked it
	}
	if !i.Quantity.IsPositive() {
		return i, httpapi.Wrong("quantity", "field_wrong", "this must be more than zero")
	}
	switch {
	case in.ValuedAt != nil:
		v, err := money.Parse(*in.ValuedAt, t.Money)
		if err != nil {
			return i, httpapi.Wrong("valued_at", "too_many_decimals", fmt.Sprintf("at most %d digits after the point", t.Money.Decimals()))
		}
		value := v.Decimal()
		i.ValuedAt = &value
		if in.ValuedOn == nil {
			return i, httpapi.Wrong("valued_on", "field_missing", "say on which day it was valued")
		}
		if today.Before(*in.ValuedOn) {
			return i, httpapi.Wrong("valued_on", "date_wrong", "this day has not come yet")
		}
		if in.ValueUntil != nil && in.ValueUntil.Before(*in.ValuedOn) {
			return i, httpapi.Wrong("value_until", "date_wrong", "this is before the day of the valuation")
		}
	case in.ValuedOn != nil || in.ValueUntil != nil:
		return i, httpapi.Wrong("valued_at", "field_missing", "write the value that somebody found")
	}
	if in.InsuredUntil != nil && in.Insurance == nil {
		return i, httpapi.Wrong("insurance", "field_missing", "write who insures it")
	}
	if in.Status == coreapi.CollateralGone {
		if before == nil {
			return i, httpapi.Wrong("status", "status_wrong", "a new thing is here")
		}
		if i.Reason = in.Reason; i.Reason == nil {
			return i, httpapi.Wrong("reason", "field_missing", "say why it is gone")
		}
	}
	return i, nil
}

// Join lets the things of a client go along when two records are joined.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE collateral.item SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}
