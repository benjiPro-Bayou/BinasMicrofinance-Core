package products

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// TaxTo is a tax that the client pays, and the ledger account that owes it to
// the tax office.
type TaxTo struct {
	Percent decimal.Decimal `json:"percent"`
	To      uuid.UUID       `json:"to"`
}

// LoanFee is where a fee of a loan goes, beside the fee in its contract.
type LoanFee struct {
	Name   string    `json:"name"`
	Income uuid.UUID `json:"income"`
	Taxes  []TaxTo   `json:"taxes,omitempty"`
}

// LoanBooks are the ledger accounts of a loan. A loan keeps those that it began
// with, so that what is taken back goes the same way.
type LoanBooks struct {
	Method         string                  `json:"method"` // accrual, cash or upfront
	Portfolio      uuid.UUID               `json:"portfolio"`
	Interest       uuid.UUID               `json:"interest"` // receivable, as the next two
	Fees           uuid.UUID               `json:"fees"`
	Penalties      uuid.UUID               `json:"penalties"`
	InterestIncome uuid.UUID               `json:"interest_income"`
	FeeIncome      uuid.UUID               `json:"fee_income"`
	PenaltyIncome  uuid.UUID               `json:"penalty_income"`
	Recovery       uuid.UUID               `json:"recovery"`
	Losses         uuid.UUID               `json:"losses"`
	Goodwill       uuid.UUID               `json:"goodwill"`
	Overpayment    uuid.UUID               `json:"overpayment"`
	FundSource     uuid.UUID               `json:"fund_source"`
	Funds          map[uuid.UUID]uuid.UUID `json:"funds,omitempty"` // by the payment type
	Charges        []LoanFee               `json:"charges,omitempty"`
	InterestTaxes  []TaxTo                 `json:"interest_taxes,omitempty"`
	PenaltyTaxes   []TaxTo                 `json:"penalty_taxes,omitempty"`
	Counts         bool                    `json:"counts"`     // in the loan cycle of the client
	PartsMost      int                     `json:"parts_most"` // one is all at once
	DefaultAfter   int                     `json:"default_after,omitempty"`
	// SavingsPercent of the loan are held in the savings until it ends.
	SavingsPercent decimal.Decimal `json:"-"`
	Code           int             `json:"-"`
}

// LoanBooksOf gives the books of a loan product as they count on a day. The
// taxes are in the order in which the contract has them.
func LoanBooksOf(ctx context.Context, q database.Querier, id uuid.UUID, version int, on day.Date) (b LoanBooks, err error) {
	l, _, err := loanOf(ctx, q, id, version, on)
	if err != nil {
		return b, err
	}
	c := l.c
	b = LoanBooks{Method: c.text("method_accounting"), Portfolio: c.id("portfolio"), Interest: c.id("interest_receivable"), Fees: c.id("fees_receivable"), Penalties: c.id("penalties_receivable"),
		InterestIncome: c.id("interest_income"), FeeIncome: c.id("fee_income"), PenaltyIncome: c.id("penalty_income"), Recovery: c.id("recovery_income"), Losses: c.id("losses"), Goodwill: c.id("goodwill"),
		Overpayment: c.id("overpayment"), FundSource: c.id("fund_source"), Counts: c.yes("counts_in_cycle"), PartsMost: 1, DefaultAfter: c.number("days_before_default"), SavingsPercent: c.decimal("savings_percent")}
	if c.yes("tranches") {
		b.PartsMost = c.number("tranches_most")
	}
	for _, row := range c.rows("payment_funds") {
		if b.Funds == nil {
			b.Funds = map[uuid.UUID]uuid.UUID{}
		}
		b.Funds[row.id("payment_type_id")] = row.id("account_id")
	}
	if b.InterestTaxes, err = l.r.taxesTo(c.id("interest_tax")); err != nil {
		return b, err
	}
	for _, id := range c.ids("charges") {
		f, when, err := l.r.loanFee(c, id, b.FeeIncome)
		if err != nil {
			return b, err
		}
		switch when {
		case "disbursal", "installment":
			b.Charges = append(b.Charges, f)
		case "overdue":
			b.PenaltyTaxes = f.Taxes
		}
	}
	return b, l.r.q.QueryRow(ctx, `SELECT coalesce(code, 0) FROM products.item WHERE id = $1`, id).Scan(&b.Code)
}

// loanFee gives a charge of a product, whose own row for its income comes
// before the account of the charge, and that before the one of the product.
func (r *reader) loanFee(product content, id, fees uuid.UUID) (f LoanFee, when string, err error) {
	found, err := r.record(id)
	if err != nil {
		return f, when, err
	}
	c := content(found.Content)
	f = LoanFee{Name: found.Name, Income: c.id("income_account")}
	for _, row := range product.rows("charge_incomes") {
		if row.id("charge") == id {
			f.Income = row.id("account_id")
		}
	}
	if f.Income == uuid.Nil {
		f.Income = fees
	}
	f.Taxes, err = r.taxesTo(c.id("tax_group"))
	return f, c.text("loan_when"), err
}

// taxesTo gives each tax of a group in its order. The contract of a loan takes
// all of them from the client.
func (r *reader) taxesTo(group uuid.UUID) (out []TaxTo, err error) {
	if group == uuid.Nil {
		return nil, nil
	}
	g, err := r.record(group)
	if err != nil {
		return nil, err
	}
	for _, id := range content(g.Content).ids("components") {
		t, err := r.record(id)
		if err != nil {
			return nil, err
		}
		c := content(t.Content)
		out = append(out, TaxTo{c.decimal("percent"), c.id("credit_account")})
	}
	return out, nil
}

// PartFee is a charge for paying out one more part of a loan.
type PartFee struct {
	LoanFee
	Amount decimal.Decimal
}

// PartFees gives the charges for a part of a loan as they count on a day.
func PartFees(ctx context.Context, q database.Querier, product uuid.UUID, on day.Date, amount decimal.Decimal, rounding calculation.Rounding) (out []PartFee, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	found, err := r.counting(product)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	c := content(found[0].Content)
	if err := r.currency(c.text("currency")); err != nil {
		return nil, err
	}
	for _, id := range c.ids("charges") {
		ch, err := r.anyVersion(id)
		if err != nil {
			return nil, err
		}
		if ch == nil || ch.Status != "active" || content(ch.Content).text("loan_when") != "tranche" {
			continue
		}
		f, _, err := r.loanFee(c, id, c.id("fee_income"))
		if err != nil {
			return nil, err
		}
		out = append(out, PartFee{f, rounding.Round(r.cost(content(ch.Content), amount, decimal.Zero, decimal.Zero))})
	}
	return out, nil
}
