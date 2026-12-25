package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
)

// lateColumns say what is not paid of one payment. A loan with several late
// payments has a row for each; the further rows have only these.
var lateColumns = []string{"Was due on", "Late principal", "Late interest", "Late fees", "Late penalties", "Late taxes"}

// loanFile are the loans of an old system in the middle of their life.
func loanFile() imports.Kind {
	text, number, date := coreapi.ImportText, coreapi.ImportNumber, coreapi.ImportDate
	columns := []imports.Column{
		{Name: "Number", Type: text, Must: true, Hint: "The number in the old system. The loan is found by it for ever"},
		{Name: "Client", Type: text, Hint: "Number of the client, here or in the old system"},
		{Name: "Product", Type: text, Hint: "Name or short name of the loan product. Its rules count from now on"},
		{Name: "Currency", Type: text, Hint: "Three letters such as ETB"},
		{Name: "Loan", Type: number, Hint: "The whole amount that the client got"},
		{Name: "Paid out on", Type: date},
		{Name: "Principal", Type: number, Hint: "What the client still owes of the loan, with what is late, without interest"},
		{Name: "Interest", Type: number, Hint: "Of the days since the last payment day until yesterday. It is not due yet"},
		{Name: "Next payment", Type: date, Hint: "The first one after today. Empty when all payments are late already"},
		{Name: "Payments left", Type: number, Hint: "How many come after today"},
		{Name: "Rate", Type: number, Hint: "Percent a year that counts now"},
		{Name: "Payment", Type: number, Hint: "Principal and interest of each payment, or only the principal when the product has equal parts of it. Empty: it is worked out"},
		{Name: "Only interest", Type: number, Hint: "How many of the next payments have no principal"},
		{Name: "Interest to come", Type: number, Hint: "Only with flat interest: that of all payments after today"},
		{Name: "Paid ahead", Type: number, Hint: "Money of the client that waits for the next payments"},
		{Name: lateColumns[0], Type: date, Hint: "A payment that is not paid, or not in full. Write the oldest first. A loan with several has a row for each; the further rows have only the number and these six columns"},
		{Name: lateColumns[1], Type: number}, {Name: lateColumns[2], Type: number}, {Name: lateColumns[3], Type: number}, {Name: lateColumns[4], Type: number}, {Name: lateColumns[5], Type: number},
		{Name: "Most days late", Type: number, Hint: "Ever. More than 30 means that the loan does not count as well paid"},
		{Name: "Days before new terms", Type: number, Hint: "Late days that the loan had when its terms were changed, while they still count"},
		{Name: "Officer", Type: text, Hint: "Code of the member of staff who looks after the loan. Empty means the one of the client"},
		{Name: "Group", Type: text, Hint: "Number of the group that stands for the loan"},
		{Name: "Savings account", Type: text, Hint: "Number of the account that pays. Load the savings first"},
		{Name: "By itself", Type: coreapi.ImportYesNo, Hint: "Yes when the client agreed that each payment is taken from that account"},
		{Name: "Purpose", Type: text}, {Name: "Business line", Type: text},
		{Name: "Staff", Type: coreapi.ImportYesNo, Hint: "Yes when the client works here or is a director"},
	}
	return imports.Kind{Name: "loan_accounts", Text: "Loans", Records: "Loans", Right: "ledger.opening.book", Money: true, Key: []string{"Number"}, Grouped: true, Many: oldLoans, Columns: fixed(columns...),
		Sums: func(r imports.Row) map[string]decimal.Decimal {
			costs := amountOf(r, "Interest")
			for _, column := range lateColumns[2:] {
				costs = costs.Add(amountOf(r, column))
			}
			c := strings.ToUpper(r.Values["Currency"])
			if c == "" { // a further late payment, in the currency of the loan
				return map[string]decimal.Decimal{"Interest and other costs": costs}
			}
			return map[string]decimal.Decimal{"Principal " + c: amountOf(r, "Principal"), "Interest and other costs": costs}
		},
		Found: func(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
			n, principal, costs, err := loans.SumsOfOld(ctx, q, a.Records)
			out, all := map[string]decimal.Decimal{}, decimal.Zero
			for c := range principal {
				out["Principal "+c], all = principal[c], all.Add(costs[c])
			}
			out["Interest and other costs"] = all
			return n, out, err
		}}
}

func loanOfRows(l lookups, groups map[string]uuid.UUID, c *cells) loans.Old {
	for _, r := range c.rows[1:] {
		for _, column := range slices.Sorted(maps.Keys(r.Values)) {
			if column != "Number" && !slices.Contains(lateColumns, column) {
				c.wrong = append(c.wrong, imports.At{Row: r.Number, Problem: httpapi.Problem{Field: column, Message: "only the first row of a loan says this"}})
			}
		}
	}
	count := func(field, column string) int {
		d := value(c.amount(0, field, column))
		if !d.IsInteger() || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(40000)) {
			c.say(field, "write a whole number")
			return 0
		}
		return int(d.IntPart())
	}
	o := loans.Old{Number: value(c.text(0, "number", "Number")), Currency: value(c.capital(0, "currency", "Currency")), Client: value(c.code(0, "client", "Client", "client with the number", l.clients)),
		Product: value(c.code(0, "product", "Product", "such product with the name", l.products)), Officer: c.code(0, "officer", "Officer", "member of staff with the code", l.staff), Group: c.code(0, "group", "Group", "group with the number", groups),
		Amount: value(c.amount(0, "amount", "Loan")), PaidOn: value(c.day(0, "paid_on", "Paid out on")), Principal: value(c.amount(0, "principal", "Principal")), Accrued: value(c.amount(0, "accrued", "Interest")), Ahead: value(c.amount(0, "ahead", "Paid ahead")),
		Next: c.day(0, "next", "Next payment"), Count: count("count", "Payments left"), Rate: c.amount(0, "rate", "Rate"), Payment: value(c.amount(0, "payment", "Payment")), OnlyInterest: count("only_interest", "Only interest"), Interest: c.amount(0, "interest", "Interest to come"),
		LateMost: count("late_most", "Most days late"), LateBefore: count("late_before", "Days before new terms"), Money: c.code(0, "money", "Savings account", "account with the number", l.accounts), Automatic: value(c.yes(0, "automatic", "By itself")), Staff: value(c.yes(0, "staff", "Staff")),
		Purpose: c.text(0, "purpose", "Purpose"), Sector: c.text(0, "sector", "Business line")}
	c.text(0, "late", lateColumns[0])
	for n, r := range c.rows {
		at := fmt.Sprintf("late.%d.", len(o.Late))
		on := c.day(n, at+"on", lateColumns[0])
		x := calculation.Arrear{On: value(on), Amounts: calculation.Amounts{Principal: value(c.amount(n, at+"principal", lateColumns[1])), Interest: value(c.amount(n, at+"interest", lateColumns[2])), Fee: value(c.amount(n, at+"fee", lateColumns[3])),
			Penalty: value(c.amount(n, at+"penalty", lateColumns[4])), Tax: value(c.amount(n, at+"tax", lateColumns[5]))}}
		switch {
		case on != nil:
			o.Late = append(o.Late, x)
		case n > 0 || slices.ContainsFunc(lateColumns, func(column string) bool { return r.Values[column] != "" }):
			c.say(at+"on", "write the day on which this was due")
		}
	}
	return o
}

func oldLoans() imports.Many {
	return func(ctx context.Context, tx pgx.Tx, _ *program.Institution, r change.Record, trial bool, records [][]imports.Row) ([]imports.Made, error) {
		l, err := lookUp(ctx, tx, records, []string{products.Loan})
		if err != nil {
			return nil, err
		}
		numbers := []string{}
		for _, rows := range records {
			if v := rows[0].Text("Group"); v != nil {
				numbers = append(numbers, *v)
			}
		}
		groups, err := clients.WithNumbers(ctx, tx, numbers, coreapi.ClientGroupKind)
		if err != nil {
			return nil, err
		}
		return bring(records, func(c *cells) (loans.Old, error) {
			c.needs(0, "Client", "Product", "Currency", "Loan", "Paid out on", "Principal")
			return loanOfRows(l, groups, c), nil
		}, func(list []loans.Old) ([]loans.Brought, error) { return loans.Bring(ctx, tx, r, trial, list) },
			func(b loans.Brought) (uuid.UUID, []httpapi.Problem) { return b.ID, b.Wrong })
	}
}
