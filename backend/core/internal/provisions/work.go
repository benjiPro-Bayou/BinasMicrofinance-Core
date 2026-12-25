package provisions

import (
	"context"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// facts is how a loan stood. They never change, so the provision can be worked
// out again later with other rules.
type facts struct {
	loan, product       uuid.UUID
	currency            money.Currency
	principal, security decimal.Decimal
	owed                []decimal.Decimal
	late                int
	changedOn           *day.Date
	lost                bool
	rate                decimal.Decimal
}

// result is what is put aside for a loan, both ways. Books are empty when no
// rule is there for the loan.
type result struct {
	group               string
	from, to            *int
	rate                *decimal.Decimal
	days, own           decimal.Decimal
	stage               string
	daysBooks, ownBooks *products.ProvisionBooks
}

// work applies the rules to one loan at the end of a month.
func work(rules []products.ProvisionRule, f facts, ends day.Date) (r result, err error) {
	rounding := calculation.Rounding{Decimals: int32(f.currency.Decimals()), HalfEven: f.currency.Rounding() == money.HalfEven}
	for _, rule := range rules {
		switch {
		case !rule.For(f.product):
		case rule.Own && r.ownBooks == nil:
			worse := f.changedOn != nil && f.changedOn.DaysTo(ends) < rule.NewTerms
			stage := rule.Stages.Of(f.late, worse, f.lost)
			loss := rule.Loss
			loss.Rate = f.rate
			if r.own, err = loss.Expected(stage, f.owed, rounding); err != nil {
				return r, err
			}
			r.stage, r.ownBooks = strconv.Itoa(stage), &rule.Books
		case !rule.Own && r.daysBooks == nil:
			x, err := rule.Category(f.late)
			if err != nil {
				return r, err
			}
			r.group, r.from, r.to, r.rate = x.Name, &x.From, x.To, &x.Rate
			r.days, r.daysBooks = x.Provision(f.principal, f.security, rule.SecurityShare, rounding), &x.Books
		}
	}
	return r, nil
}

func sides(b *products.ProvisionBooks) (account, expense *uuid.UUID) {
	if b == nil {
		return nil, nil
	}
	return &b.Account, &b.Expense
}

// Take writes down how these loans stand at the end of the month that ends
// today, and works out what is put aside for them.
func Take(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	id, err := begin(ctx, tx, c)
	if err != nil {
		return err
	}
	rules, err := products.ProvisionRules(ctx, tx, c.BusinessDate)
	if err != nil {
		return err
	}
	list, err := loans.Exposures(ctx, tx, ids, c.BusinessDate)
	if err != nil {
		return err
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"provisions", "loan"}, []string{"month_id", "loan_id", "number", "office_id", "product_id", "currency", "principal", "carried", "owed", "security", "late_days", "changed_on", "lost", "rate",
		"r_group", "r_from", "r_to", "r_rate", "r_amount", "r_account", "r_expense", "o_group", "o_amount", "o_account", "o_expense"}, pgx.CopyFromSlice(len(list), func(n int) ([]any, error) {
		x := list[n]
		r, err := work(rules, facts{loan: x.Loan, product: x.Product, currency: x.Currency, principal: x.Principal, security: x.Security, owed: x.Owed, late: x.LateDays, changedOn: x.ChangedOn, lost: x.Lost, rate: x.Rate}, c.BusinessDate)
		if err != nil {
			return nil, err
		}
		account, expense := sides(r.daysBooks)
		ownAccount, ownExpense := sides(r.ownBooks)
		return []any{id, x.Loan, x.Number, x.Office, x.Product, x.Currency.Code(), x.Principal, x.Owed[0], x.Owed, x.Security, x.LateDays, x.ChangedOn, x.Lost, x.Rate,
			r.group, r.from, r.to, r.rate, r.days, account, expense, r.stage, r.own, ownAccount, ownExpense}, nil
	}))
	return err
}

// begin gives the month that ends today, and makes it when it is not there.
func begin(ctx context.Context, tx pgx.Tx, c change.Record) (id uuid.UUID, err error) {
	if _, err = tx.Exec(ctx, `INSERT INTO provisions.month (ends_on, change_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, c.BusinessDate, c.ID); err != nil {
		return id, err
	}
	return id, tx.QueryRow(ctx, `SELECT id FROM provisions.month WHERE ends_on = $1`, c.BusinessDate).Scan(&id)
}

// Done adds the loans of the month that ends today up. A month without loans
// is there too when something may still lie in the books.
func Done(ctx context.Context, tx pgx.Tx, c change.Record) error {
	ends, err := Ends(ctx, tx, c.BusinessDate)
	if err != nil || !ends {
		return err
	}
	var some bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM provisions.month)`).Scan(&some); err != nil || !some {
		return err
	}
	id, err := begin(ctx, tx, c)
	if err != nil {
		return err
	}
	return addUp(ctx, tx, c, id)
}

func addUp(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM provisions.sum WHERE month_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO provisions.sum (month_id, way, office_id, currency, grp, from_days, to_days, rate, account_id, expense_id, loans, balance, security, amount)
		SELECT month_id, 'regulator', office_id, currency, r_group, r_from, r_to, r_rate, r_account, r_expense, count(*), sum(principal), sum(security), sum(r_amount) FROM provisions.loan WHERE month_id = $1 GROUP BY 1, 3, 4, 5, 6, 7, 8, 9, 10
		UNION ALL
		SELECT month_id, 'own', office_id, currency, o_group, NULL, NULL, NULL, o_account, o_expense, count(*), sum(carried), sum(security), sum(o_amount) FROM provisions.loan WHERE month_id = $1 GROUP BY 1, 3, 4, 5, 9, 10`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE provisions.month SET state = 'ready', again = false, version = version + 1, change_id = $2 WHERE id = $1 AND state = 'working'`, id, c.ID); err != nil {
		return err
	}
	m, err := oneMonth(ctx, tx, id, "")
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: id, New: map[string]any{"name": m.name(), "state": "Worked out, not booked yet"}})
}

// Again asks for the provisions of a month once more, because the rules
// changed after its last day. How the loans stood stays as it was.
func Again(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, version int) error {
	m, err := held(ctx, tx, id, version)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE provisions.month SET state = 'working', again = true, version = version + 1, change_id = $2 WHERE id = $1`, id, c.ID); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: id, Old: map[string]any{"name": m.name(), "state": "Worked out, not booked yet"}, New: map[string]any{"name": m.name(), "state": "Is worked out again with the rules of today"}})
}

// held is a month that somebody wants to change. It concerns every office.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (month, error) {
	if err := reach.Check(ctx, uuid.Nil); err != nil {
		return month{}, err
	}
	m, err := oneMonth(ctx, tx, id, `FOR UPDATE`)
	switch {
	case err != nil:
		return m, err
	case m.state == coreapi.ProvisionBooked:
		return m, errBooked
	case m.state == coreapi.ProvisionWorking:
		return m, errWorking
	case m.version != version:
		return m, record.Changed
	}
	return m, nil
}

// Waiting gives the loans of the month that is worked out again.
func Waiting(ctx context.Context, q database.Querier, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT loan_id FROM provisions.loan WHERE month_id = (SELECT id FROM provisions.month WHERE again) AND loan_id > $1 ORDER BY loan_id LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Redo works these loans out again with the rules of today.
func Redo(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	found, err := months(ctx, tx, `WHERE m.again`)
	if err != nil || len(found) == 0 {
		return err
	}
	m := found[0]
	rules, err := products.ProvisionRules(ctx, tx, c.BusinessDate)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT loan_id, product_id, currency, principal::numeric, security::numeric, owed, late_days, changed_on, lost, rate FROM provisions.loan WHERE month_id = $1 AND loan_id = ANY($2)`, m.id, ids)
	if err != nil {
		return err
	}
	var codes []string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (f facts, err error) {
		var code string
		err = r.Scan(&f.loan, &f.product, &code, &f.principal, &f.security, &f.owed, &f.late, &f.changedOn, &f.lost, &f.rate)
		codes = append(codes, code)
		return f, err
	})
	if err != nil {
		return err
	}
	known := map[string]money.Currency{}
	b := &pgx.Batch{}
	for n, f := range list {
		if _, there := known[codes[n]]; !there {
			if known[codes[n]], err = organisation.Currency(ctx, tx, codes[n]); err != nil {
				return err
			}
		}
		f.currency = known[codes[n]]
		r, err := work(rules, f, m.ends)
		if err != nil {
			return err
		}
		account, expense := sides(r.daysBooks)
		ownAccount, ownExpense := sides(r.ownBooks)
		b.Queue(`UPDATE provisions.loan SET r_group = $3, r_from = $4, r_to = $5, r_rate = $6, r_amount = $7, r_account = $8, r_expense = $9, o_group = $10, o_amount = $11, o_account = $12, o_expense = $13 WHERE month_id = $1 AND loan_id = $2`,
			m.id, f.loan, r.group, r.from, r.to, r.rate, r.days, account, expense, r.stage, r.own, ownAccount, ownExpense)
	}
	return tx.SendBatch(ctx, b).Close()
}

// Redone adds the month up that was worked out again.
func Redone(ctx context.Context, tx pgx.Tx, c change.Record) error {
	found, err := months(ctx, tx, `WHERE m.again`)
	if err != nil || len(found) == 0 {
		return err
	}
	return addUp(ctx, tx, c, found[0].id)
}
