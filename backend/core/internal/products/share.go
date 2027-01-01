package products

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// ShareTerms is a share product as it counts on one day.
type ShareTerms struct {
	Product           uuid.UUID
	Name, Description string
	Code              int
	Currency          money.Currency
	Rounding          calculation.Rounding
	Price             decimal.Decimal // of one share on that day
	ToIssue           int
	// For each client; zero for no limit.
	Least, Usual, Most int
	// Shares cannot be given back for LockDays after they were bought. An
	// account gets no dividend before it is ActiveDays old.
	LockDays, ActiveDays int
	Inactive             bool // clients who are not active get dividends too
	Charges              []Charge
	Taxes                Taxes // on dividends
	// Difference takes what a share is worth more or less than was paid for it.
	Equity, Difference uuid.UUID
	Open               bool // for new shares
}

// priceOn is the last market price that began until a day.
func (c content) priceOn(date string) decimal.Decimal {
	price, last := c.decimal("price"), ""
	for _, row := range c.rows("market") {
		if from := row.text("from"); from <= date && from > last {
			price, last = row.decimal("price"), from
		}
	}
	return price
}

// SharesOf gives the terms of a share product on a day. A closed product still
// takes its shares back, but sells no new ones.
func SharesOf(ctx context.Context, q database.Querier, id uuid.UUID, on day.Date) (t ShareTerms, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	found, err := r.counting(id)
	if err != nil || len(found) == 0 || found[0].kind != Share {
		return t, err
	}
	s := found[0]
	c := content(s.Content)
	currency, err := organisation.Currency(ctx, q, c.text("currency"))
	if err != nil {
		return t, err
	}
	r.takes(currency)
	t = ShareTerms{Product: s.Id, Name: s.Name, Description: c.text("description"), Currency: currency, Rounding: calculation.Rounding{Decimals: int32(r.places), HalfEven: r.halfEven},
		Price: c.priceOn(on.String()), ToIssue: c.number("to_issue"), Least: c.number("least"), Usual: c.number("usual"), Most: c.number("most"), LockDays: c.number("lock_in_days"), ActiveDays: c.number("active_days"),
		Inactive: c.yes("dividends_inactive"), Equity: c.id("equity"), Difference: c.id("difference"), Open: s.Status == coreapi.ItemActive}
	if s.Code != nil {
		t.Code = *s.Code
	}
	if t.Taxes, err = r.taxList(c.id("tax_group")); err != nil {
		return t, err
	}
	for _, id := range c.ids("charges") {
		ch, err := r.chargeOf(id, c.id("fee_income"), "shares")
		if err != nil {
			return t, err
		}
		if ch != nil {
			t.Charges = append(t.Charges, *ch)
		}
	}
	return t, nil
}

// ShareProducts gives every share product that counts on a day.
func ShareProducts(ctx context.Context, q database.Querier, on day.Date) ([]ShareTerms, error) {
	ids, err := idsOf(ctx, q, Share)
	if err != nil {
		return nil, err
	}
	out := []ShareTerms{}
	for _, id := range ids {
		t, err := SharesOf(ctx, q, id, on)
		if err != nil {
			return nil, err
		}
		if t.Product != uuid.Nil {
			out = append(out, t)
		}
	}
	return out, nil
}

// Descriptions gives what the products of loans say about themselves.
func Descriptions(ctx context.Context, q database.Querier, on day.Date) (map[uuid.UUID]string, error) {
	list, err := counting(ctx, q, Loan, on)
	out := map[uuid.UUID]string{}
	for _, f := range list {
		out[f.Id] = content(f.Content).text("description")
	}
	return out, err
}
