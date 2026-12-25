package products

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Deposits is what a product with a term says beside its interest.
type Deposits struct {
	Least, Usual, Most            decimal.Decimal // zero: no limit
	TermLeast, TermMost, TermStep int             // then in multiples of
	Unit                          calculation.Unit
	// How often the client pays. Zero for a fixed deposit, which is paid once.
	Every     int
	EveryUnit calculation.Unit
	Renewal   calculation.Renewal // when the client chooses nothing
	DayOff    string              // keep, next or next_earning

	early     *decimal.Decimal // taken off the rate
	tillThen  bool             // the rate of the time it was kept
	earlyDays int              // no interest before so many days

	Forward     bool // extra payments go to the next parts
	Withdrawals bool // money can go out before the end
	Missed      *calculation.Missed
	chart       content
}

// Saver is what the extra rates look at.
type Saver struct {
	Gender, Classification string
	Age                    *int
}

// depositsOf reads what only a deposit with a term has.
func depositsOf(kind string, c content) *Deposits {
	if kind == Savings {
		return nil
	}
	d := Deposits{Least: c.decimal("deposit_least"), Usual: c.decimal("deposit_usual"), Most: c.decimal("deposit_most"),
		TermLeast: c.number("term_least"), TermMost: c.number("term_most"), TermStep: c.number("term_multiple"), Unit: calculation.Unit(c.text("term_unit")),
		Every: c.number("every"), EveryUnit: calculation.Unit(c.text("unit")), Renewal: calculation.Renewal(c.text("renewal")), DayOff: c.text("day_off"),
		tillThen: c.yes("early_penalty") && c.text("early_penalty_on") == "till_closing", earlyDays: c.number("early_days"),
		Forward: c.yes("extra_forward"), Withdrawals: c.yes("withdrawals"), chart: c}
	if c.yes("early_penalty") {
		less := c.decimal("early_penalty_rate")
		d.early = &less
	}
	if d.Renewal == "" {
		d.Renewal = calculation.PayOut
	}
	if c.yes("mandatory") {
		// The fee is a charge of the product, on what is missing. So a fee of
		// 100 percent here gives the missing amount.
		d.Missed = &calculation.Missed{Days: c.number("missed_days"), FeePercent: decimal.NewFromInt(100), Longer: c.yes("missed_longer"), Less: c.decimal("missed_less"), LessFrom: c.number("missed_from")}
	}
	return &d
}

// Fits says in words what is wrong with an amount and a term.
func (d *Deposits) Fits(term int, amount decimal.Decimal) (field, text string) {
	switch {
	case amount.LessThan(d.Least):
		return "amount", "at least " + d.Least.String()
	case d.Most.IsPositive() && amount.GreaterThan(d.Most):
		return "amount", "at most " + d.Most.String()
	case term < d.TermLeast || term > d.TermMost:
		return "term", fmt.Sprintf("from %d to %d", d.TermLeast, d.TermMost)
	case d.TermStep > 0 && (term-d.TermLeast)%d.TermStep != 0:
		return "term", fmt.Sprintf("%d and then in multiples of %d", d.TermLeast, d.TermStep)
	}
	return "", ""
}

// Rate gives the interest for an amount and a term, with what some clients get
// on top. False: the chart has no row for them.
func (d *Deposits) Rate(term int, amount decimal.Decimal, who Saver) (decimal.Decimal, bool) {
	rate, found := chartRate(d.chart, term, amount)
	return rate.Add(d.extra(who)), found
}

// ChartRow is one line of the interest chart. Zero: no end.
type ChartRow struct {
	TermFrom, TermTo           int
	AmountFrom, AmountTo, Rate decimal.Decimal
}

// Chart gives the whole chart for one client.
func (d *Deposits) Chart(who Saver) (out []ChartRow) {
	more := d.extra(who)
	for _, x := range d.chart.rows("chart") {
		out = append(out, ChartRow{x.number("term_from"), x.number("term_to"), x.decimal("amount_from"), x.decimal("amount_to"), x.decimal("rate").Add(more)})
	}
	return out
}

func (d *Deposits) extra(who Saver) (more decimal.Decimal) {
	for _, x := range d.chart.rows("extra_rates") {
		if x.suits(who) {
			more = more.Add(x.decimal("adds"))
		}
	}
	return more
}

func (c content) suits(who Saver) bool {
	switch c.text("field") {
	case "gender":
		return strings.EqualFold(c.text("value"), who.Gender)
	case "classification":
		return strings.EqualFold(c.text("value"), who.Classification)
	}
	age, err := strconv.Atoi(c.text("value"))
	if err != nil || who.Age == nil {
		return false
	}
	switch c.text("is") {
	case "less":
		return *who.Age < age
	case "more":
		return *who.Age > age
	}
	return *who.Age == age
}

// Early gives the rate when a deposit ends before its time. The agreed rate
// counts for the whole term; some products give the rate of the time that the
// money was there, and take something off.
func (d *Deposits) Early(agreed, amount decimal.Decimal, from, until day.Date, who Saver) decimal.Decimal {
	if from.DaysTo(until) < d.earlyDays {
		return decimal.Zero
	}
	if d.early == nil {
		return agreed
	}
	if d.tillThen {
		kept := 0
		for kept < d.TermMost && !until.Before(calculation.After(from, kept+1, d.Unit)) {
			kept++
		}
		found := false
		if agreed, found = d.Rate(kept, amount, who); !found {
			return decimal.Zero
		}
	}
	return decimal.Max(agreed.Sub(*d.early), decimal.Zero)
}

// TermsAt gives the terms of an account that keeps the version of its first
// day. Taxes, charges and the account type are those of the day `on`.
func TermsAt(ctx context.Context, q database.Querier, id uuid.UUID, version int, on day.Date) (t AccountTerms, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	found, err := collect(ctx, q, `WHERE i.id = $1 AND v.version = $2`, id, version)
	if err != nil || len(found) == 0 {
		return t, err
	}
	return r.accountTerms(found[0])
}
