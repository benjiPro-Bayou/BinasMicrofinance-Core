package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
)

// accountFiles are the files with the accounts of an old system. The savings
// come first, because deposits and shares can point to them. The money is in
// the opening balances of the ledger already.
func accountFiles() []imports.Kind {
	number := imports.Column{Name: "Number", Type: coreapi.ImportText, Must: true, Hint: "The number in the old system. The account is found by it for ever"}
	client := imports.Column{Name: "Client", Type: coreapi.ImportText, Hint: "Number of the client, here or in the old system"}
	currency := imports.Column{Name: "Currency", Type: coreapi.ImportText, Hint: "Three letters such as ETB"}
	product := func(what string) imports.Column {
		return imports.Column{Name: "Product", Type: coreapi.ImportText, Hint: "Name or short name of the " + what + " product"}
	}
	interest := imports.Column{Name: "Interest", Type: coreapi.ImportNumber, Hint: "Earned until yesterday and not paid into the account yet"}
	people := []imports.Column{
		{Name: "Officer", Type: coreapi.ImportText, Hint: "Code of the member of staff who looks after the account"},
		{Name: "Who signs", Type: coreapi.ImportChoice, Choices: []string{string(coreapi.SignAny), string(coreapi.SignTwo), string(coreapi.SignAll)}, Hint: "Empty means the rule of the product"},
		{Name: "All sign above", Type: coreapi.ImportNumber},
		{Name: "Blocked", Type: coreapi.ImportChoice, Choices: slices.Sorted(maps.Keys(blocks))},
		{Name: "Held", Type: coreapi.ImportNumber, Hint: "Money that must stay in the account"},
		{Name: "By order", Type: coreapi.ImportYesNo, Hint: "Yes when a court or an authority ordered it. Then only the compliance office can end it"},
		{Name: "Reason", Type: coreapi.ImportText, Hint: "Why it is blocked or held"},
		{Name: "Other person", Type: coreapi.ImportText, Hint: "Number of another owner or signer. An account with several has a row for each; the further rows have only this, the role and the number of the account"},
		{Name: "Role", Type: coreapi.ImportChoice, Choices: []string{string(coreapi.RoleOwner), string(coreapi.RoleSigner)}},
	}
	savings := slices.Concat([]imports.Column{number, client, product("savings"), currency,
		{Name: "Balance", Type: coreapi.ImportNumber}, interest,
		{Name: "Opened on", Type: coreapi.ImportDate}, {Name: "Last used on", Type: coreapi.ImportDate, Hint: "By the client. Empty means today. An account that was not used for long falls asleep in the first night"},
		{Name: "Overdraft", Type: coreapi.ImportNumber, Hint: "How far it may go below zero"}}, people, []imports.Column{
		{Name: "Child", Type: coreapi.ImportText, Hint: "Name, for an account with a guardian"}, {Name: "Child born on", Type: coreapi.ImportDate},
		{Name: "Goal", Type: coreapi.ImportText, Hint: "What the client saves for"}, {Name: "Goal amount", Type: coreapi.ImportNumber}, {Name: "Goal until", Type: coreapi.ImportDate}})
	deposits := slices.Concat([]imports.Column{number, client, product("deposit"), currency,
		{Name: "Balance", Type: coreapi.ImportNumber, Hint: "What is in the account now, with interest that was paid into it"}, interest,
		{Name: "Amount", Type: coreapi.ImportNumber, Hint: "The amount that was agreed, or that of each part"}, {Name: "Paid in", Type: coreapi.ImportNumber, Hint: "Only for a deposit by parts: all parts together, without interest. Empty means the balance"},
		{Name: "Began on", Type: coreapi.ImportDate}, {Name: "Term", Type: coreapi.ImportNumber, Hint: "A whole number, in the unit of the product"},
		{Name: "Rate", Type: coreapi.ImportNumber, Hint: "Percent a year that counts now"},
		{Name: "At the end", Type: coreapi.ImportChoice, Choices: []string{string(coreapi.EndPayOut), string(coreapi.EndRenewAmount), string(coreapi.EndRenewAll)}, Hint: "Empty means as the product says"},
		{Name: "Money goes to", Type: coreapi.ImportText, Hint: "Number of a savings account of the client. Load the savings first"}, {Name: "Interest goes to", Type: coreapi.ImportText, Hint: "Empty: it stays in the deposit"}}, people)
	must := func(list []imports.Column, names ...string) func(context.Context, database.Querier) ([]imports.Column, error) {
		list = slices.Clone(list)
		for n := range list {
			if slices.Contains(names, list[n].Name) {
				list[n].Must = true
			}
		}
		return fixed(list...)
	}
	const right = "ledger.opening.book" // it is a part of the opening balances
	return []imports.Kind{
		{Name: "savings_accounts", Text: "Savings accounts", Records: "Accounts", Right: right, Money: true, Key: []string{"Number"}, Grouped: true, Many: oldAccounts(savingsOf, []string{products.Savings}, "Opened on", "Balance"),
			Sums: sumsOfAccount, Found: foundAccounts, Columns: fixed(savings...)},
		{Name: "deposit_accounts", Text: "Deposits with a term", Records: "Deposits", Right: right, Money: true, Key: []string{"Number"}, Grouped: true,
			Many: oldAccounts(depositOf, []string{products.FixedDeposit, products.RecurringDeposit}, "Began on", "Balance", "Amount", "Term", "Rate"), Sums: sumsOfAccount, Found: foundAccounts, Columns: fixed(deposits...)},
		{Name: "share_accounts", Text: "Share accounts", Records: "Accounts", Right: right, Money: true, Key: []string{"Number"}, Grouped: true, Many: oldShares,
			Sums: func(r imports.Row) map[string]decimal.Decimal {
				n := amountOf(r, "Shares")
				return map[string]decimal.Decimal{"Shares": n, "Paid " + strings.ToUpper(r.Values["Currency"]): n.Mul(amountOf(r, "Price paid"))}
			},
			Found: func(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
				n, count, paid, err := shares.SumsOfOld(ctx, q, a.Records)
				out := map[string]decimal.Decimal{"Shares": count}
				for c, d := range paid {
					out["Paid "+c] = d
				}
				return n, out, err
			},
			Columns: must([]imports.Column{number, client, product("share"), currency, {Name: "Savings account", Type: coreapi.ImportText, Hint: "Number of the savings account of the client that pays for shares and gets the dividends. Load the savings first"},
				{Name: "Shares", Type: coreapi.ImportNumber, Hint: "Shares that were bought on different days or at different prices have a row for each"},
				{Name: "Price paid", Type: coreapi.ImportNumber, Hint: "For one share"}, {Name: "Bought on", Type: coreapi.ImportDate}},
				"Client", "Product", "Currency", "Savings account", "Shares", "Price paid", "Bought on")},
	}
}

var blocks = map[string]coreapi.StopWhat{"withdrawals": coreapi.StopDebit, "deposits": coreapi.StopCredit, "everything": coreapi.StopAll}

func sumsOfAccount(r imports.Row) map[string]decimal.Decimal {
	c := strings.ToUpper(r.Values["Currency"])
	if c == "" {
		return nil // a further person
	}
	return map[string]decimal.Decimal{"Balance " + c: amountOf(r, "Balance"), "Interest " + c: amountOf(r, "Interest")}
}

func foundAccounts(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
	n, balance, interest, err := accounts.SumsOfOld(ctx, q, a.Records)
	out := map[string]decimal.Decimal{}
	for c := range balance {
		out["Balance "+c], out["Interest "+c] = balance[c], interest[c]
	}
	return n, out, err
}

// lookups is what the rows of one go name by a number or a name.
type lookups struct{ clients, staff, products, accounts map[string]uuid.UUID }

func lookUp(ctx context.Context, q database.Querier, records [][]imports.Row, kinds []string) (l lookups, err error) {
	from := map[string][]string{}
	for _, rows := range records {
		for _, r := range rows {
			for _, column := range []string{"Client", "Other person", "Officer", "Product", "Savings account", "Money goes to", "Interest goes to"} {
				if v := r.Values[column]; v != "" {
					from[column] = append(from[column], v)
				}
			}
		}
	}
	if l.clients, err = clients.WithNumbers(ctx, q, slices.Concat(from["Client"], from["Other person"]), coreapi.ClientPersonKind, coreapi.ClientCompanyKind); err != nil {
		return l, err
	}
	// An old system can count groups apart, so a person goes before a group
	// with the same number.
	groups, err := clients.WithNumbers(ctx, q, from["Client"], coreapi.ClientGroupKind, coreapi.ClientCenterKind)
	if err != nil {
		return l, err
	}
	for number, id := range groups {
		if _, there := l.clients[number]; !there {
			l.clients[number] = id
		}
	}
	if l.staff, err = organisation.EmployeesWithCodes(ctx, q, from["Officer"]); err != nil {
		return l, err
	}
	named, err := products.Named(ctx, q, kinds...)
	if err != nil {
		return l, err
	}
	l.products = map[string]uuid.UUID{}
	for _, text := range from["Product"] {
		if id, there := named[strings.ToLower(text)]; there {
			l.products[text] = id
		}
	}
	l.accounts, err = accounts.WithNumbers(ctx, q, slices.Concat(from["Savings account"], from["Money goes to"], from["Interest goes to"]))
	return l, err
}

// needs says which cells of a row are empty and must not be.
func (c *cells) needs(row int, columns ...string) {
	for _, column := range columns {
		if c.rows[row].Values[column] == "" {
			c.wrong = append(c.wrong, imports.At{Row: c.rows[row].Number, Problem: httpapi.Problem{Field: column, Message: "this is empty"}})
		}
	}
}

func (c *cells) amount(row int, field, column string) *decimal.Decimal {
	if c.text(row, field, column) == nil {
		return nil
	}
	d := amountOf(c.rows[row], column)
	return &d
}

// opening reads what savings and deposits have in common.
func (l lookups) opening(c *cells, first string) (o accounts.Old) {
	for _, r := range c.rows[1:] {
		for _, column := range slices.Sorted(maps.Keys(r.Values)) {
			if !slices.Contains([]string{"Number", "Other person", "Role"}, column) {
				c.wrong = append(c.wrong, imports.At{Row: r.Number, Problem: httpapi.Problem{Field: column, Message: "only the first row of an account says this"}})
			}
		}
	}
	o.Number, o.Since, o.Currency = value(c.text(0, "number", "Number")), value(c.day(0, "since", first)), value(c.capital(0, "currency", "Currency"))
	o.Balance, o.Interest = value(c.amount(0, "balance", "Balance")), value(c.amount(0, "interest", "Interest"))
	o.In = coreapi.AccountOpening{ClientId: value(c.code(0, "client_id", "Client", "client with the number", l.clients)), ProductId: value(c.code(0, "product_id", "Product", "such product with the name", l.products)),
		StaffId: c.code(0, "staff_id", "Officer", "member of staff with the code", l.staff), AllAbove: c.text(0, "all_above", "All sign above"), People: []coreapi.AccountPersonInput{}}
	if t := c.text(0, "signing", "Who signs"); t != nil {
		rule := coreapi.SigningRule(*t)
		o.In.Signing = &rule
	}
	if t := c.text(0, "block", "Blocked"); t != nil {
		what := blocks[*t]
		o.Block = &what
	}
	o.Held, o.Order, o.Reason = c.amount(0, "held", "Held"), value(c.yes(0, "order", "By order")), value(c.text(0, "reason", "Reason"))
	c.text(0, "people", "Other person")
	for n := range c.rows {
		at := fmt.Sprintf("people.%d.", len(o.In.People))
		id, role := c.code(n, at+"client_id", "Other person", "client with the number", l.clients), c.text(n, at+"role", "Role")
		switch {
		case id != nil && role != nil:
			o.In.People = append(o.In.People, coreapi.AccountPersonInput{ClientId: *id, Role: coreapi.AccountRole(*role)})
		case id != nil:
			c.say(at+"role", "say whether this person is an owner or a signer")
		case role != nil || n > 0:
			c.say(at+"client_id", "write the number of the person")
		}
	}
	return o
}

func savingsOf(l lookups, c *cells) accounts.Old {
	o := l.opening(c, "Opened on")
	o.Used, o.In.Overdraft = c.day(0, "used", "Last used on"), c.text(0, "overdraft", "Overdraft")
	if name, born := c.text(0, "child.name", "Child"), c.day(0, "child.born_on", "Child born on"); name != nil && born != nil {
		o.In.Child = &coreapi.AccountChild{Name: *name, BornOn: *born}
	} else if name != nil || born != nil {
		c.say("child.name", "write the name of the child and the day of birth")
	}
	c.text(0, "child", "Child")
	name, amount, until := c.text(0, "goal.name", "Goal"), c.text(0, "goal.amount", "Goal amount"), c.day(0, "goal.until", "Goal until")
	if name != nil && amount != nil {
		o.In.Goal = &coreapi.AccountGoal{Name: *name, Amount: *amount, Until: until}
	} else if name != nil || amount != nil || until != nil {
		c.say("goal.name", "write what the goal is and how much")
	}
	c.text(0, "goal", "Goal")
	return o
}

func depositOf(l lookups, c *cells) accounts.Old {
	o := l.opening(c, "Began on")
	o.Rate, o.PaidIn = value(c.amount(0, "rate", "Rate")), c.amount(0, "paid_in", "Paid in")
	term := c.amount(0, "deposit.term", "Term")
	o.In.Deposit = &coreapi.TermOpening{Amount: value(c.text(0, "deposit.amount", "Amount")), ToId: c.code(0, "deposit.to_id", "Money goes to", "account with the number", l.accounts),
		InterestTo: c.code(0, "deposit.interest_to", "Interest goes to", "account with the number", l.accounts)}
	if term != nil {
		if o.In.Deposit.Term = int(term.IntPart()); !term.IsInteger() || !term.IsPositive() || term.GreaterThan(decimal.NewFromInt(4000)) {
			c.say("deposit.term", "write a whole number above zero")
		}
	}
	if t := c.text(0, "deposit.on_end", "At the end"); t != nil {
		end := coreapi.TermEnd(*t)
		o.In.Deposit.OnEnd = &end
	}
	return o
}

var accountForm = sync.OnceValues(func() (httpapi.Form, error) { return httpapi.NewForm(coreapi.Spec, "AccountOpening") })

// oldAccounts adds savings or deposits.
func oldAccounts(read func(lookups, *cells) accounts.Old, kinds []string, needs ...string) func() imports.Many {
	return func() imports.Many {
		return func(ctx context.Context, tx pgx.Tx, _ *program.Institution, r change.Record, trial bool, records [][]imports.Row) ([]imports.Made, error) {
			l, err := lookUp(ctx, tx, records, kinds)
			if err != nil {
				return nil, err
			}
			return bring(records, func(c *cells) (accounts.Old, error) {
				c.needs(0, append([]string{"Client", "Product", "Currency"}, needs...)...)
				o := read(l, c)
				if len(c.wrong) > 0 {
					return o, nil
				}
				return o, c.fits(accountForm, o.In)
			}, func(list []accounts.Old) ([]accounts.Brought, error) { return accounts.Bring(ctx, tx, r, trial, list) },
				func(b accounts.Brought) (uuid.UUID, []httpapi.Problem) { return b.ID, b.Wrong })
		}
	}
}

// bring reads all records, hands over those that can be read, and puts what is
// wrong with the others where it stands in the file.
func bring[T, B any](records [][]imports.Row, read func(*cells) (T, error), add func([]T) ([]B, error), result func(B) (uuid.UUID, []httpapi.Problem)) ([]imports.Made, error) {
	all, list, at := make([]*cells, len(records)), []T{}, []int{}
	for n, rows := range records {
		c := newCells(rows)
		all[n] = c
		one, err := read(c)
		if err != nil {
			return nil, err
		}
		if len(c.wrong) == 0 {
			list, at = append(list, one), append(at, n)
		}
	}
	done, err := add(list)
	if err != nil {
		return nil, err
	}
	out := make([]imports.Made, len(records))
	for n, b := range done {
		id, wrong := result(b)
		out[at[n]].ID = id
		for _, p := range wrong {
			all[at[n]].say(p.Field, p.Message)
		}
	}
	for n := range out {
		out[n].Err = all[n].err()
	}
	return out, nil
}

func oldShares() imports.Many {
	return func(ctx context.Context, tx pgx.Tx, _ *program.Institution, r change.Record, trial bool, records [][]imports.Row) ([]imports.Made, error) {
		l, err := lookUp(ctx, tx, records, []string{products.Share})
		if err != nil {
			return nil, err
		}
		return bring(records, func(c *cells) (shares.Old, error) {
			o := shares.Old{Number: value(c.text(0, "number", "Number")), Client: value(c.code(0, "client", "Client", "client with the number", l.clients)), Product: value(c.code(0, "product", "Product", "such product with the name", l.products)),
				Currency: value(c.capital(0, "currency", "Currency")), Money: value(c.code(0, "money", "Savings account", "account with the number", l.accounts))}
			for n, row := range c.rows {
				for _, column := range []string{"Client", "Product", "Currency", "Savings account"} {
					if !strings.EqualFold(row.Values[column], c.rows[0].Values[column]) {
						c.wrong = append(c.wrong, imports.At{Row: row.Number, Problem: httpapi.Problem{Field: column, Message: fmt.Sprintf("this is not the same as in row %d", c.rows[0].Number)}})
					}
				}
				at := fmt.Sprintf("lots.%d.", n)
				count := value(c.amount(n, at+"shares", "Shares"))
				if !count.IsInteger() || count.GreaterThan(decimal.NewFromInt(1_000_000_000)) {
					c.say(at+"shares", "write a whole number")
				}
				o.Lots = append(o.Lots, shares.OldLot{Shares: count.IntPart(), Price: value(c.amount(n, at+"price", "Price paid")), BoughtOn: value(c.day(n, at+"bought_on", "Bought on"))})
			}
			return o, nil
		}, func(list []shares.Old) ([]shares.Brought, error) { return shares.Bring(ctx, tx, r, trial, list) },
			func(b shares.Brought) (uuid.UUID, []httpapi.Problem) { return b.ID, b.Wrong })
	}
}
