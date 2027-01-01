package app

import (
	"context"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/paying"
	"binascore.local/backend/core/internal/surveys"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// What clients do in online banking and not in the app.

var errOnlyWeb = httpapi.Problem{Status: 409, Code: "only_online_banking", Message: "this works only in online banking"}

func (a *App) GetPayRule(ctx context.Context, _ coreapi.GetPayRuleRequestObject) (coreapi.GetPayRuleResponseObject, error) {
	out, err := paying.Rule(ctx, current(ctx).Pool)
	return coreapi.GetPayRule200JSONResponse(out), err
}

func (a *App) SavePayRule(ctx context.Context, r coreapi.SavePayRuleRequestObject) (coreapi.SavePayRuleResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return paying.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePayRule200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) webDoor(d *inside.Door) {
	mine(a, d, "POST /phones/repeats", repeats)
	opens(d, "POST /phones/repeats/new", func(ctx context.Context, i *program.Institution, in own[clientapi.RepeatInput]) (clientapi.Done, error) {
		channel, _, err := a.channel(ctx, i, in.Token)
		if err != nil {
			return done, err
		}
		if channel != coreapi.ChannelWeb {
			return done, errOnlyWeb
		}
		x := in.In
		return done, orSame(a.devices.Pays(ctx, i, in.Token, given(x.Pin), x.ToAccountId != nil, inside.PhoneProof{}, nil, paying.Repeats,
			func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, _ string) (decimal.Decimal, string, error) {
				return a.paying.Repeat(ctx, tx, k, c, x)
			}))
	})
	does(a, d, "POST /phones/repeats/stop", paying.Repeats, nil, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in about) error {
		return a.accounts.EndRepeat(ctx, tx, c, c.Actor.ID, in.ID)
	})
	mine(a, d, "POST /phones/surveys", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.Surveys, err error) {
		out.Items = []clientapi.Survey{}
		list, err := surveys.Asks(ctx, i.Pool, client)
		for _, s := range list {
			x := clientapi.Survey{Id: s.Id, Version: s.Version, Name: s.Name, Text: s.Description, Questions: []clientapi.SurveyQuestion{}}
			for _, y := range s.Questions {
				x.Questions = append(x.Questions, clientapi.SurveyQuestion{Question: y.Question, Answers: y.Answers})
			}
			out.Items = append(out.Items, x)
		}
		return out, err
	})
	type reply struct {
		Survey uuid.UUID             `json:"survey"`
		Input  clientapi.SurveyInput `json:"input"`
	}
	does(a, d, "POST /phones/surveys/answer", surveys.Answers, nil, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in reply) error {
		return surveys.Answer(ctx, tx, c, in.Input.Id, coreapi.ClientSurveyInput{SurveyId: in.Survey, SurveyVersion: in.Input.Version, TakenOn: c.BusinessDate, Answers: in.Input.Answers})
	})
	mine(a, d, "POST /phones/statements", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.Statements, err error) {
		out.Items = []clientapi.ReadyStatement{}
		if out.Monthly, err = accounts.MonthlyStatements(ctx, i.Pool, client); err != nil {
			return out, err
		}
		if out.Monthly == nil {
			out.Monthly = []uuid.UUID{}
		}
		list, err := accounts.ReadyStatements(ctx, i.Pool, client)
		for _, s := range list {
			out.Items = append(out.Items, clientapi.ReadyStatement{AccountId: s.Account, From: s.From, Until: s.Until, MadeOn: s.MadeOn})
		}
		return out, err
	})
	does(a, d, "POST /phones/statements/monthly", accounts.States, nil, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in clientapi.MonthlyInput) error {
		return accounts.SetMonthly(ctx, tx, c, c.Actor.ID, in.AccountId, in.On)
	})
	mine(a, d, "POST /phones/year", yearOf)
}

func repeats(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.Repeats, err error) {
	out.Items = []clientapi.Repeat{}
	if out.Today, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	list, err := accounts.Repeats(ctx, i.Pool, client)
	for _, s := range list {
		x := clientapi.Repeat{Id: s.Id, Name: s.Name, AccountId: s.From.Id, AccountNumber: s.From.Number, To: "…" + s.To.Number[max(len(s.To.Number)-4, 0):], Currency: s.Currency, Amount: s.Amount, Every: s.Every, Unit: clientapi.RepeatUnit(s.Unit),
			FirstOn: s.FirstOn, UntilOn: s.UntilOn, NextOn: s.NextOn, State: clientapi.RepeatState(s.Status)}
		if len(s.Runs) > 0 {
			x.LastOn, x.Last = &s.Runs[0].LastOn, ptr(clientapi.RepeatLast(s.Runs[0].Status))
		}
		out.Items = append(out.Items, x)
	}
	return out, err
}

type year struct {
	Year int `json:"year"`
}

// yearOf puts together what the tax office asks for. A year that runs is told
// until today.
func yearOf(ctx context.Context, i *program.Institution, client uuid.UUID, in year) (out clientapi.Year, err error) {
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	if in.Year > today.Year() {
		return out, httpapi.Wrong("year", "day_to_come", "this year has not begun")
	}
	if out.From, err = day.Parse(strconv.Itoa(in.Year) + "-01-01"); err != nil {
		return out, httpapi.Wrong("year", "date_wrong", "this is not a year")
	}
	out.Until = out.From.AddMonths(12).Add(-1)
	if out.Over = out.Until.Before(today); !out.Over {
		out.Until = today
	}
	names, err := clients.Names(ctx, i.Pool, []uuid.UUID{client})
	if err != nil {
		return out, err
	}
	out.Name, out.Year, out.Items = names[client], in.Year, []clientapi.YearLine{}
	places := map[string]int32{}
	written := func(amount decimal.Decimal, currency string) (string, error) {
		if _, known := places[currency]; !known {
			c, err := organisation.Currency(ctx, i.Pool, currency)
			if err != nil {
				return "", err
			}
			places[currency] = int32(c.Decimals())
		}
		return amount.StringFixed(places[currency]), nil
	}
	list, err := accounts.OfYear(ctx, i.Pool, client, out.From, out.Until)
	if err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	for _, x := range list {
		ids = append(ids, x.Id)
	}
	earned, err := accounts.EarnedIn(ctx, i.Pool, ids, out.From, out.Until)
	if err != nil {
		return out, err
	}
	for _, x := range list {
		_, end, _, err := accounts.Lines(ctx, i.Pool, x.Id, out.Until, out.Until)
		if err != nil {
			return out, err
		}
		line := clientapi.YearLine{Kind: clientapi.AccountKind(x.Kind), Number: x.Number, Product: x.Product.Name, Currency: x.Currency}
		if line.Balance, err = written(end, x.Currency); err != nil {
			return out, err
		}
		interest, _ := written(earned[x.Id].Interest, x.Currency)
		tax, _ := written(earned[x.Id].Tax, x.Currency)
		line.Interest, line.Tax = &interest, &tax
		out.Items = append(out.Items, line)
	}
	borrowed, err := loans.OfYear(ctx, i.Pool, client, out.From, out.Until)
	if err != nil {
		return out, err
	}
	ids = []uuid.UUID{}
	for _, x := range borrowed {
		ids = append(ids, x.Id)
	}
	paid, err := loans.InterestPaid(ctx, i.Pool, ids, out.From, out.Until)
	if err != nil {
		return out, err
	}
	for _, x := range borrowed {
		_, end, _, err := loans.Lines(ctx, i.Pool, x.Id, out.Until, out.Until)
		if err != nil {
			return out, err
		}
		line := clientapi.YearLine{Kind: clientapi.AccountKindLoan, Number: x.Number, Product: x.Product.Name, Currency: x.Currency}
		if line.Balance, err = written(end, x.Currency); err != nil {
			return out, err
		}
		interest, _ := written(paid[x.Id], x.Currency)
		line.Interest = &interest
		out.Items = append(out.Items, line)
	}
	return out, err
}
