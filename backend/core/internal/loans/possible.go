package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/possible"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

// possibleDebts gives guarantees, letters of credit and unused credit lines of
// clients. They count in the lending limits like a loan.
func possibleDebts(ctx context.Context, q database.Querier, clients ...uuid.UUID) ([]other, error) {
	list, err := possible.Open(ctx, q, clients...)
	if err != nil {
		return nil, err
	}
	out := make([]other, len(list))
	for n, p := range list {
		out[n] = other{application: p.ID, client: p.Client, currency: p.Currency, amount: p.Amount}
	}
	return out, nil
}

// owes gives what is promised to clients already, with their possible debts.
func (l *looker) owes(clients ...uuid.UUID) ([]other, error) {
	list, err := l.others(clients...)
	if err != nil {
		return nil, err
	}
	aside, err := possibleDebts(l.ctx, l.q, clients...)
	return append(list, aside...), err
}

// asides gives the possible debts of all clients in one currency as two lists,
// so that a query can add them to the loans.
func asides(ctx context.Context, q database.Querier, currency string) (clients []uuid.UUID, amounts []decimal.Decimal, err error) {
	list, err := possible.Open(ctx, q)
	for _, p := range list {
		if p.Currency == currency {
			clients, amounts = append(clients, p.Client), append(amounts, p.Amount)
		}
	}
	return clients, amounts, err
}

// CheckClient says whether a client, with those who are connected, is still
// within the lending limits. It is asked after a possible debt was written.
func CheckClient(ctx context.Context, q database.Querier, client uuid.UUID, currency string) error {
	r, err := Rules(ctx, q)
	if err != nil {
		return err
	}
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return err
	}
	one, joint := figure(r.OneClient), figure(r.Connected)
	if one == nil && joint == nil {
		return nil
	}
	if currency != home.GroupCurrency {
		return httpapi.Wrong("currency", "no_exchange_rate", "the lending limits are in "+home.GroupCurrency+", and there are no exchange rates yet")
	}
	c, err := organisation.Currency(ctx, q, currency)
	if err != nil {
		return err
	}
	capital, err := ledger.Capital(ctx, q, currency)
	if err != nil {
		return err
	}
	places := int32(c.Decimals())
	check := func(clients []uuid.UUID, most *decimal.Decimal, code, who string) error {
		if most == nil {
			return nil
		}
		// A guarantee for the loan of somebody in the same circle is the same money.
		var sum decimal.Decimal
		if err := q.QueryRow(ctx, `SELECT coalesce(sum(p.amount), 0)::numeric FROM loans.promised p WHERE p.client_id = ANY($1) AND p.currency = $2
			AND (NOT p.guarantee OR NOT EXISTS (SELECT FROM loans.promised o WHERE o.application_id = p.application_id AND NOT o.guarantee AND o.client_id = ANY($1)))`, clients, currency).Scan(&sum); err != nil {
			return err
		}
		aside, err := possibleDebts(ctx, q, clients...)
		if err != nil {
			return err
		}
		for _, p := range aside {
			if p.currency == currency {
				sum = sum.Add(p.amount)
			}
		}
		if limit := decimal.Max(capital, decimal.Zero).Mul(*most).DivRound(hundred, places); sum.GreaterThan(limit) {
			return httpapi.Wrong("amount", code, "with this, "+who+" "+currency+" "+sum.StringFixed(places)+"; the limit is "+limit.StringFixed(places)+", "+percent(*most)+" of the own capital")
		}
		return nil
	}
	if err := check([]uuid.UUID{client}, one, "above_one_client", "the client has loans and guarantees of"); err != nil {
		return err
	}
	all, err := together(ctx, q, client)
	if err != nil || len(all) < 2 {
		return err
	}
	return check(all, joint, "above_connected", "the connected clients have")
}

// NotPaidOut is the sum of the parts of running loans that were not paid out
// at the end of a day, and how many loans have one.
func NotPaidOut(ctx context.Context, q database.Querier, currency string, offices []uuid.UUID, on day.Date) (loans int, sum decimal.Decimal, err error) {
	return loans, sum, q.QueryRow(ctx, `
		SELECT count(DISTINCT a.id), coalesce(sum(t.amount), 0)::numeric FROM loans.account a JOIN loans.tranche t ON t.loan_id = a.id
		WHERE a.currency = $1 AND ($2::uuid[] IS NULL OR a.office_id = ANY($2)) AND (t.status = 'waiting' AND a.status = 'active' OR t.paid_on > $3)
			AND EXISTS (SELECT FROM loans.tranche f WHERE f.loan_id = a.id AND f.paid_on <= $3)`, currency, offices, on).Scan(&loans, &sum)
}
