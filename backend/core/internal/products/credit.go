package products

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// LoanPolicy says who can get a loan of a product, and who decides.
type LoanPolicy struct {
	Currency  string
	Type      string // the kind of loan; "other" goes to everybody
	WomenOnly bool
	// Ages in whole years; zero is no limit.
	AgeLeast, AgeMost, AgeAtTheEnd int
	FromPay                        bool // the employer pays from the pay
	SecurityPercent                decimal.Decimal
	GuaranteePercent               decimal.Decimal
	SavingsPercent                 decimal.Decimal // of the loan, held in the savings of the client
	CommitteeAbove                 *decimal.Decimal
	ActiveMost                     int // of loans at the same time
	ScoreLeast                     int
	BureauCheck                    bool
	AboveAsked, Changeable         bool
	CountUsual                     int
	RateUsual                      *decimal.Decimal
	Cycles                         []LoanCycle
	// Never are loan products that a client cannot have together with this one.
	Never []uuid.UUID
}

// LoanCycle holds what counts from a certain loan of a client on.
type LoanCycle struct {
	From       int
	AmountMost *decimal.Decimal
	CountMost  int
	Rate       *decimal.Decimal
}

// Cycle gives what counts for the loan with this number, or nothing.
func (p LoanPolicy) Cycle(number int) (out *LoanCycle) {
	for n, c := range p.Cycles {
		if c.From <= number && (out == nil || c.From > out.From) {
			out = &p.Cycles[n]
		}
	}
	return out
}

func (c content) figureOf(name string) *decimal.Decimal {
	if !c.has(name) {
		return nil
	}
	return ptr(c.decimal(name))
}

// PolicyOf reads the policy of a product as it counts on a day.
func PolicyOf(ctx context.Context, q database.Querier, id uuid.UUID, on day.Date) (p LoanPolicy, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	found, err := r.counting(id)
	if err != nil {
		return p, err
	}
	if len(found) == 0 || found[0].kind != Loan {
		return p, wrong("product_id", "item_not_active", "this product does not count on this day")
	}
	c := content(found[0].Content)
	if c.has("close_date") && c.date("close_date").Before(on) {
		return p, wrong("product_id", "item_not_active", "there are no new loans of this product any more")
	}
	p = LoanPolicy{Currency: c.text("currency"), Type: c.text("loan_type"), WomenOnly: c.yes("women_only"), AgeLeast: c.number("age_least"), AgeMost: c.number("age_now_most"), AgeAtTheEnd: c.number("age_most"), FromPay: c.yes("from_pay"),
		SecurityPercent: c.decimal("security_percent"), SavingsPercent: c.decimal("savings_percent"), CommitteeAbove: c.figureOf("committee_above"), ActiveMost: c.number("active_most"), ScoreLeast: c.number("score_least"), BureauCheck: c.yes("bureau_check"),
		AboveAsked: c.yes("above_asked"), Changeable: c.yes("changeable"), CountUsual: c.number("count_usual"), RateUsual: c.figureOf("rate_usual")}
	if c.yes("guarantee") {
		p.GuaranteePercent = c.decimal("guarantee_percent")
	}
	for _, row := range c.rows("cycles") {
		p.Cycles = append(p.Cycles, LoanCycle{From: row.number("from"), AmountMost: row.figureOf("amount_most"), CountMost: row.number("count_most"), Rate: row.figureOf("rate")})
	}
	mixes, err := counting(ctx, q, mix, on)
	if err != nil {
		return p, err
	}
	for _, m := range mixes {
		if string(m.Status) != "active" {
			continue
		}
		x := content(m.Content)
		product, others := x.id("product"), x.ids("never_with")
		if product == id {
			p.Never = append(p.Never, others...)
		} else if slices.Contains(others, id) {
			p.Never = append(p.Never, product)
		}
	}
	return p, nil
}
