package complaints

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Answer ends a complaint. If the client is right, money can go back to an
// account of the client in the same transaction.
func (m *Module) Answer(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ComplaintAnswer) (int, error) {
	if !in.Result.Valid() {
		return 0, httpapi.Wrong("result", "not_in_list", "this is not one of the choices")
	}
	if err := record.Texts(map[string]*string{"answer": &in.Answer, "lesson": in.Lesson}); err != nil {
		return 0, err
	}
	x, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if x.owner != c.Actor.ID {
		return 0, errNotYours
	}
	back, err := m.back(ctx, tx, x, in)
	if err != nil {
		return 0, err
	}
	version, err := m.save(ctx, tx, c, x, func() error {
		return record.Write(ctx, tx, in.Version, "", `
			UPDATE complaints.complaint SET state = 'answered', result = $2, answer = $3, lesson = $4, answered_on = $5, money_back = $6, currency = $7, account_id = $8,
				change_id = $9, version = version + 1 WHERE id = $1 AND version = $10`,
			id, in.Result, in.Answer, in.Lesson, c.BusinessDate, back.amount, back.currency, back.account, c.ID)
	})
	if err != nil {
		return version, err
	}
	// After the complaint, so that a request to answer is about the complaint and
	// not about the account.
	if back.booking != nil {
		if _, err := m.Accounts.Book(ctx, tx, c, *back.booking); err != nil {
			return version, err
		}
	}
	if err := note(ctx, tx, c, id, coreapi.ComplaintAnswered, nil, nil); err != nil || c.Trial() || x.Way != coreapi.AnswerBySms {
		return version, err
	}
	_, err = m.Tell(ctx, tx, k, x.client, answered, func(string) map[string]string { return map[string]string{"number": x.Number, "answer": in.Answer} })
	return version, err
}

// paid is the money that goes back, or nothing.
type paid struct {
	amount, currency *string
	account          *uuid.UUID
	booking          *accounts.Other
}

func (m *Module) back(ctx context.Context, tx pgx.Tx, x *complaint, in coreapi.ComplaintAnswer) (p paid, err error) {
	switch {
	case in.MoneyBack == nil:
		return p, nil
	case in.Result == coreapi.ClientIsNotRight:
		return p, httpapi.Wrong("money_back", "money_without_right", "money goes back only when the client is right, at least partly")
	case in.AccountId == nil:
		return p, httpapi.Wrong("account_id", "field_missing", "choose the account that gets the money")
	}
	found, err := accounts.Briefs(ctx, tx, []uuid.UUID{*in.AccountId})
	if err != nil {
		return p, err
	}
	to, there := found[*in.AccountId]
	if !there || to.Client != x.client {
		return p, httpapi.Wrong("account_id", "account_of_other", "this is no account of the client")
	}
	currency, err := organisation.Currency(ctx, tx, to.Currency)
	if err != nil {
		return p, err
	}
	amount, err := money.Parse(*in.MoneyBack, currency)
	if err != nil || !amount.IsPositive() {
		return p, httpapi.Wrong("money_back", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	cost, err := ledger.AccountFor(ctx, tx, ledger.MoneyBack)
	if err != nil {
		return p, err
	}
	sum := amount.Decimal().String()
	return paid{amount: &sum, currency: &to.Currency, account: &to.ID, booking: &accounts.Other{
		Account: to.ID, Kind: coreapi.MoveMoneyBack, Amount: amount.Decimal(), Source: "complaints.money_back", SourceID: x.Id,
		Lines: []ledger.Line{{Office: to.Office, Account: cost, Debit: amount}}, What: "money back", Note: "Complaint " + x.Number,
	}}, nil
}

// usual counts until somebody sets the days.
const usual = 10

func Rule(ctx context.Context, q database.Querier) (coreapi.ComplaintRule, error) {
	r := coreapi.ComplaintRule{Days: usual}
	err := q.QueryRow(ctx, `SELECT days, version FROM complaints.rule`).Scan(&r.Days, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return r, err
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.ComplaintRule) (int, error) {
	if in.Days < 1 || in.Days > 60 {
		return 0, httpapi.Wrong("days", "number_wrong", "1 to 60 working days")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, in.Version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, err := Rule(ctx, tx)
		if err != nil || r.Version == 0 {
			return nil, err
		}
		return &map[string]any{"name": "Days to answer a complaint", "days": r.Days}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO complaints.rule (days, change_id, version) VALUES ($1, $2, $3 + 1)`,
			`UPDATE complaints.rule SET days = $1, change_id = $2, version = version + 1 WHERE version = $3`, in.Days, c.ID)
	})
}
