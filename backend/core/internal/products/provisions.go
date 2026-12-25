package products

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// ProvisionBooks are the two sides of a provision in the ledger.
type ProvisionBooks struct{ Account, Expense uuid.UUID }

// ProvisionCategory is a range of late days with its rate.
type ProvisionCategory struct {
	calculation.Group
	To    *int
	Books ProvisionBooks
}

// ProvisionRule says what is put aside for loans of some products, or of all.
type ProvisionRule struct {
	Products []uuid.UUID
	// The rule of the regulator. SecurityShare is how many percent of a
	// security make the risk smaller.
	Categories    []ProvisionCategory
	SecurityShare decimal.Decimal
	// The own estimate.
	Own      bool
	Stages   calculation.Stages
	NewTerms int // for so many days after new terms a loan is not in stage 1
	Loss     calculation.Loss
	Books    ProvisionBooks
}

func (r ProvisionRule) For(product uuid.UUID) bool {
	return r.Products == nil || slices.Contains(r.Products, product)
}

// Category gives the range of a loan with so many late days.
func (r ProvisionRule) Category(late int) (ProvisionCategory, error) {
	groups := make([]calculation.Group, len(r.Categories))
	for n, c := range r.Categories {
		groups[n] = c.Group
	}
	g, err := calculation.GroupOf(groups, late)
	if err != nil {
		return ProvisionCategory{}, err
	}
	return r.Categories[slices.IndexFunc(r.Categories, func(c ProvisionCategory) bool { return c.From == g.From })], nil
}

// ProvisionRules gives the criteria that count on a day.
func ProvisionRules(ctx context.Context, q database.Querier, on day.Date) (out []ProvisionRule, err error) {
	found, err := counting(ctx, q, provisioning, on)
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		c := content(f.Content)
		r := provisionRule(c)
		// Own criteria from before the three stages have no chances.
		if f.Status == coreapi.ItemActive && (len(r.Categories) > 0 || r.Own && len(r.Loss.Default) > 0) {
			out = append(out, r)
		}
	}
	return out, nil
}

func provisionRule(c content) ProvisionRule {
	r := ProvisionRule{Products: c.ids("products"), Own: c.text("counts_for") == "own", SecurityShare: c.decimal("security")}
	if !r.Own {
		for _, row := range c.rows("categories") {
			x := ProvisionCategory{Group: calculation.Group{Name: row.text("category"), From: row.number("from"), Rate: row.decimal("rate")}, Books: ProvisionBooks{row.id("provision_account"), row.id("expense_account")}}
			if row.has("to") {
				x.To = ptr(row.number("to"))
			}
			r.Categories = append(r.Categories, x)
		}
		return r
	}
	r.Stages, r.NewTerms, r.Loss.Given = calculation.Stages{Two: c.number("stage_two"), Three: c.number("stage_three")}, c.number("new_terms"), c.decimal("given")
	r.Books = ProvisionBooks{c.id("own_account"), c.id("own_expense")}
	for _, row := range c.rows("chances") {
		r.Loss.Default = append(r.Loss.Default, row.decimal("chance"))
	}
	return r
}
