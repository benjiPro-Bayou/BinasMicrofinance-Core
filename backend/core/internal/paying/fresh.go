package paying

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Somebody new gets less for some days. This is for online banking: there a
// thief needs no phone of the client, only what the client typed. The app is
// not held up, because its own key signs each payment.

const ruleRecord = "paying.rule"

func errFresh(most, currency string, days int) error {
	return httpapi.Wrong("amount", "new_receiver", "you pay this receiver for the first time; at most "+currency+" "+most+" in the first days")
}

func base(ctx context.Context, q database.Querier) (string, int32, error) {
	in, err := organisation.Institution(ctx, q)
	if err != nil {
		return "", 0, err
	}
	c, err := organisation.Currency(ctx, q, in.GroupCurrency)
	return in.GroupCurrency, int32(c.Decimals()), err
}

// Rule is what counts for somebody new. Before anybody changed it: three days
// and 5,000.
func Rule(ctx context.Context, q database.Querier) (r coreapi.PayRule, err error) {
	r.NewDays = 3
	most := decimal.NewFromInt(5000)
	err = q.QueryRow(ctx, `SELECT new_days, new_most::numeric, version FROM paying.rule`).Scan(&r.NewDays, &most, &r.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return r, err
	}
	currency, places, err := base(ctx, q)
	r.Currency, r.NewMost = &currency, most.StringFixed(places)
	return r, err
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.PayRule) (int, error) {
	most, err := decimal.NewFromString(in.NewMost)
	if err != nil {
		return 0, httpapi.Wrong("new_most", "amount_wrong", "this is not an amount")
	}
	if _, places, err := base(ctx, tx); err != nil {
		return 0, err
	} else if !most.Equal(most.Round(places)) {
		return 0, httpapi.Wrong("new_most", "too_many_decimals", "this currency has fewer digits after the point")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, in.Version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, err := Rule(ctx, tx)
		if err != nil || r.Version == 0 {
			return nil, err
		}
		return &map[string]any{"name": "Rules for online banking", "new_days": r.NewDays, "new_most": *r.Currency + " " + r.NewMost}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO paying.rule (new_days, new_most, change_id, version) VALUES ($1, $2, $3, $4 + 1)`,
			`UPDATE paying.rule SET new_days = $1, new_most = $2, change_id = $3, version = version + 1 WHERE version = $4`, in.NewDays, most, c.ID)
	})
}

// receiver is a print of who gets a payment, or nothing when it is a bill or
// stays with the client.
func receiver(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, in clientapi.PayAsked) ([]byte, error) {
	switch in.Kind {
	case clientapi.PayPerson:
		f, err := aliases.Use(ctx, q, k, client, *in.FoundId)
		if err != nil {
			return nil, err
		}
		if f.Bank != uuid.Nil {
			return k.SearchValue("paying.receiver", f.Bank.String()+"\n"+f.Shown), nil
		}
		return here(k, f.Account), nil
	case clientapi.PayToBank:
		return k.SearchValue("paying.receiver", in.BankId.String()+"\n"+value(in.Number)), nil
	}
	return nil, nil
}

func here(k *personal.Keys, account uuid.UUID) []byte {
	return k.SearchValue("paying.receiver", account.String())
}

// weigh says how much a receiver may still get. Nothing means no limit.
func weigh(ctx context.Context, q database.Querier, client uuid.UUID, who []byte, currency string, today day.Date) (left *decimal.Decimal, r coreapi.PayRule, err error) {
	if who == nil {
		return nil, r, nil
	}
	if r, err = Rule(ctx, q); err != nil || r.NewDays == 0 {
		return nil, r, err
	}
	var first *day.Date
	var sum decimal.Decimal
	if err := q.QueryRow(ctx, `SELECT min(business_date), coalesce(sum(amount), 0) FROM paying.payment WHERE client_id = $1 AND receiver = $2`, client, who).Scan(&first, &sum); err != nil {
		return nil, r, err
	}
	if first != nil && first.DaysTo(today) >= r.NewDays {
		return nil, r, nil
	}
	most, err := money.ParseDecimal(r.NewMost)
	if err != nil {
		return nil, r, err
	}
	if currency != *r.Currency { // nobody can add that up with the rest
		most, sum = decimal.Zero, decimal.Zero
	}
	rest := decimal.Max(most.Sub(sum), decimal.Zero)
	return &rest, r, nil
}

// Repeat begins a payment that repeats itself. One to somebody new is no
// larger than a single payment would be. It gives what goes to somebody else,
// so that the lower limit of a new browser counts for it as well.
func (m *Module) Repeat(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, in clientapi.RepeatInput) (out decimal.Decimal, currency string, err error) {
	client := c.Actor.ID
	payer, own, err := from(ctx, tx, client, in.AccountId)
	if err != nil {
		return out, currency, err
	}
	to := uuid.Nil
	switch {
	case in.ToAccountId != nil:
		if _, there := own[*in.ToAccountId]; !there {
			return out, currency, httpapi.Wrong("to_account_id", "account_not_usable", "choose one of your own accounts")
		}
		to = *in.ToAccountId
	case in.FoundId != nil:
		f, err := aliases.Use(ctx, tx, k, client, *in.FoundId)
		if err != nil {
			return out, currency, err
		}
		if f.Bank != uuid.Nil {
			return out, currency, httpapi.Wrong("found_id", "repeat_here", "only a payment that stays in this institution can repeat itself")
		}
		to = f.Account
	default:
		return out, currency, httpapi.Wrong("found_id", "field_missing", "look for the receiver first")
	}
	if to == payer.ID {
		return out, currency, httpapi.Wrong("to_account_id", "same_account", "choose another account")
	}
	amount, err := amountOf(ctx, tx, payer.Currency, &in.Amount)
	if err != nil {
		return out, currency, err
	}
	if _, mine := own[to]; !mine {
		left, r, err := weigh(ctx, tx, client, here(k, to), payer.Currency, c.BusinessDate)
		if err != nil {
			return out, currency, err
		}
		if left != nil && amount.Decimal().GreaterThan(*left) {
			return out, currency, errFresh(left.StringFixed(payer.Places), payer.Currency, r.NewDays)
		}
		out = amount.Decimal()
	}
	if in.UntilOn != nil && in.UntilOn.Before(in.FirstOn) {
		return out, currency, httpapi.Wrong("until_on", "days_turned", "the last day is before the first")
	}
	if in.FirstOn.Before(c.BusinessDate) {
		return out, currency, httpapi.Wrong("first_on", "day_passed", "this day has passed")
	}
	_, err = m.Accounts.AddStanding(ctx, tx, c, payer.ID, in.Id, coreapi.StandingInput{Name: in.Name, ToId: to, Amount: in.Amount, Every: in.Every, Unit: coreapi.AccountUnit(in.Unit), FirstOn: in.FirstOn, UntilOn: in.UntilOn, Tries: 3})
	return out, payer.Currency, err
}

// Stays says whether the money of a question stays with the client, so that
// online banking needs no new code for it.
func (m *Module) Stays(ctx context.Context, q database.Querier, client, id uuid.UUID) (yes bool, err error) {
	err = q.QueryRow(ctx, `SELECT kind IN ('own', 'loan') FROM paying.question WHERE id = $1 AND client_id = $2`, id, client).Scan(&yes)
	if errors.Is(err, pgx.ErrNoRows) { // over, or paid before, which Pay finds out
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM paying.payment WHERE id = $1 AND client_id = $2)`, id, client).Scan(&yes)
	}
	return yes, err
}
