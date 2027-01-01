package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/recovery"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// officeParts lets every office with clients go through the night on its own.
func officeParts(ctx context.Context, tx pgx.Tx, _ day.Date) (list []jobs.Part, err error) {
	ids, err := organisation.OpenOffices(ctx, tx)
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, tx, ids)
	for _, id := range ids {
		list = append(list, jobs.Part{Name: names[id], About: id})
	}
	return list, err
}

// accountSteps are the steps of the day end that work on savings and
// deposits, by their names.
func accountSteps(m *accounts.Module) map[string]jobs.Step {
	next := func(find func(context.Context, pgx.Tx, day.Date, uuid.UUID, int) ([]uuid.UUID, error)) func(context.Context, pgx.Tx, day.Date, jobs.Part, uuid.UUID, int) ([]uuid.UUID, error) {
		return func(ctx context.Context, tx pgx.Tx, date day.Date, _ jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
			return find(ctx, tx, date, after, limit)
		}
	}
	return map[string]jobs.Step{
		"standing":     {Name: "standing", Text: "Pay the standing instructions", Next: next(accounts.Due), Do: m.Run},
		"missed":       {Name: "missed", Text: "Look for deposits that were missed", Next: next(accounts.Missing), Do: accounts.Missed, Failed: accounts.Lock},
		"interest_out": {Name: "interest_out", Text: "Send the interest of deposits to other accounts", Next: next(accounts.Given), Do: m.Give},
		"deposits":     {Name: "deposits", Text: "Pay out or renew deposits whose term is over", Next: next(accounts.Mature), Do: m.End, Failed: accounts.Lock},
		"monthly":      {Name: "monthly", Text: "Make the statements ready that clients get each month", Next: next(accounts.Stating), Do: accounts.State},
		"stops":        {Name: "stops", Text: "End blocks and holds whose time is over", Next: next(accounts.Ending), Do: accounts.EndStops},
		"charges": {Name: "charges", Text: "Take the charges of accounts", Parts: officeParts, Do: accounts.Charges, Failed: accounts.Lock,
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Charged(ctx, tx, date, p.About, after, limit)
			}},
		"interest": {Name: "interest", Text: "Calculate and book interest with tax", Parts: officeParts, Do: accounts.Interest, Failed: accounts.Lock,
			Next: func(ctx context.Context, tx pgx.Tx, _ day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Earning(ctx, tx, p.About, after, limit)
			}},
		"unused": {Name: "unused", Text: "Warn clients who do not use their accounts, and mark those accounts", Do: accounts.Rest,
			Parts: func(ctx context.Context, tx pgx.Tx, date day.Date) (list []jobs.Part, err error) {
				watched, err := accounts.Watched(ctx, tx, date)
				for _, t := range watched {
					list = append(list, jobs.Part{Name: t.Name, About: t.Product})
				}
				return list, err
			},
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Unused(ctx, tx, date, p.About, after, limit)
			}},
	}
}

func (a *App) ListAccounts(ctx context.Context, r coreapi.ListAccountsRequestObject) (coreapi.ListAccountsResponseObject, error) {
	out, err := accounts.List(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListAccounts200JSONResponse(out), nil
}

func (a *App) GetAccountForm(ctx context.Context, r coreapi.GetAccountFormRequestObject) (coreapi.GetAccountFormResponseObject, error) {
	out, err := accounts.Form(ctx, current(ctx).Pool, r.Params.Client, r.Params.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.GetAccountForm200JSONResponse(out), nil
}

func (a *App) GetAccount(ctx context.Context, r coreapi.GetAccountRequestObject) (coreapi.GetAccountResponseObject, error) {
	i := current(ctx)
	out, err := accounts.Get(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if err := heldFor(ctx, i.Pool, &out.Account, out.Rules.Withdraw); err != nil {
		return nil, err
	}
	waits, err := waitsFor(ctx, i.Pool, r.Id, accounts.Record)
	if err != nil {
		return nil, err
	}
	if waits != nil {
		out.Waits = append(out.Waits, *waits)
	}
	return coreapi.GetAccount200JSONResponse(out), nil
}

func (a *App) ListAccountMovements(ctx context.Context, r coreapi.ListAccountMovementsRequestObject) (coreapi.ListAccountMovementsResponseObject, error) {
	out, err := accounts.Movements(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListAccountMovements200JSONResponse(out), nil
}

func (a *App) GetAccountEnding(ctx context.Context, r coreapi.GetAccountEndingRequestObject) (coreapi.GetAccountEndingResponseObject, error) {
	var out coreapi.AccountEnding
	undo := errors.New("only to look")
	err := pgx.BeginFunc(ctx, current(ctx).Pool, func(tx pgx.Tx) error {
		today, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		c, err := change.OnServer(ctx, tx, "accounts.status.change", today, change.ServerWork)
		if err != nil {
			return err
		}
		if out, err = a.accounts.Figures(ctx, tx, c, r.Id); err != nil {
			return err
		}
		return undo
	})
	if !errors.Is(err, undo) {
		return nil, err
	}
	return coreapi.GetAccountEnding200JSONResponse(out), nil
}

func (a *App) ListStandingInstructions(ctx context.Context, r coreapi.ListStandingInstructionsRequestObject) (coreapi.ListStandingInstructionsResponseObject, error) {
	out, err := accounts.Standings(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListStandingInstructions200JSONResponse(out), nil
}

func (a *App) OpenAccount(ctx context.Context, r coreapi.OpenAccountRequestObject) (coreapi.OpenAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		if err := a.limits.Opens(ctx, tx, r.Body.ClientId, r.Body.ProductId); err != nil {
			return 0, err
		}
		return a.accounts.Open(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) BlockAccount(ctx context.Context, r coreapi.BlockAccountRequestObject) (coreapi.BlockAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Stop(ctx, tx, c, r.Id, r.Item, coreapi.StopClient, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BlockAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountBlock(ctx context.Context, r coreapi.EndAccountBlockRequestObject) (coreapi.EndAccountBlockResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndStop(ctx, tx, c, r.Id, r.Item, false, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) OrderAccountBlock(ctx context.Context, r coreapi.OrderAccountBlockRequestObject) (coreapi.OrderAccountBlockResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Stop(ctx, tx, c, r.Id, r.Item, coreapi.StopOrder, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OrderAccountBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountOrder(ctx context.Context, r coreapi.EndAccountOrderRequestObject) (coreapi.EndAccountOrderResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndStop(ctx, tx, c, r.Id, r.Item, true, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountOrder200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AddAccountCharge(ctx context.Context, r coreapi.AddAccountChargeRequestObject) (coreapi.AddAccountChargeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.AddCharge(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddAccountCharge200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountCharge(ctx context.Context, r coreapi.EndAccountChargeRequestObject) (coreapi.EndAccountChargeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndCharge(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountCharge200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveAccountPeople(ctx context.Context, r coreapi.SaveAccountPeopleRequestObject) (coreapi.SaveAccountPeopleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.People(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAccountPeople200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveAccountOverdraft(ctx context.Context, r coreapi.SaveAccountOverdraftRequestObject) (coreapi.SaveAccountOverdraftResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Overdraft(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAccountOverdraft200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AssignAccount(ctx context.Context, r coreapi.AssignAccountRequestObject) (coreapi.AssignAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Assign(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AssignAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ChangeAccountStatus(ctx context.Context, r coreapi.ChangeAccountStatusRequestObject) (coreapi.ChangeAccountStatusResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Status(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeAccountStatus200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DepositMoney(ctx context.Context, r coreapi.DepositMoneyRequestObject) (coreapi.DepositMoneyResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Deposit(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DepositMoney200JSONResponse(out), nil
}

func (a *App) WithdrawMoney(ctx context.Context, r coreapi.WithdrawMoneyRequestObject) (coreapi.WithdrawMoneyResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Withdraw(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.WithdrawMoney200JSONResponse(out), nil
}

func (a *App) TransferMoney(ctx context.Context, r coreapi.TransferMoneyRequestObject) (coreapi.TransferMoneyResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Transfer(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TransferMoney200JSONResponse(out), nil
}

func (a *App) UndoAccountEntry(ctx context.Context, r coreapi.UndoAccountEntryRequestObject) (coreapi.UndoAccountEntryResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Undo(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UndoAccountEntry200JSONResponse(out), nil
}

func (a *App) SaveAccountTerm(ctx context.Context, r coreapi.SaveAccountTermRequestObject) (coreapi.SaveAccountTermResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Term(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAccountTerm200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GiveAccountNotice(ctx context.Context, r coreapi.GiveAccountNoticeRequestObject) (coreapi.GiveAccountNoticeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.GiveNotice(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.GiveAccountNotice200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountNotice(ctx context.Context, r coreapi.EndAccountNoticeRequestObject) (coreapi.EndAccountNoticeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndNotice(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountNotice200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) WritePaymentOrder(ctx context.Context, r coreapi.WritePaymentOrderRequestObject) (coreapi.WritePaymentOrderResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.WriteOrder(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.WritePaymentOrder200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SignPaymentOrder(ctx context.Context, r coreapi.SignPaymentOrderRequestObject) (coreapi.SignPaymentOrderResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Sign(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SignPaymentOrder200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndPaymentOrder(ctx context.Context, r coreapi.EndPaymentOrderRequestObject) (coreapi.EndPaymentOrderResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndOrder(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndPaymentOrder200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AddStandingInstruction(ctx context.Context, r coreapi.AddStandingInstructionRequestObject) (coreapi.AddStandingInstructionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.AddStanding(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddStandingInstruction200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndStandingInstruction(ctx context.Context, r coreapi.EndStandingInstructionRequestObject) (coreapi.EndStandingInstructionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndStanding(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndStandingInstruction200JSONResponse{SavedJSONResponse: s}, nil
}

// accountMessages are what clients hear about their accounts.
func accountMessages() []messages.Kind {
	field := func(name, text, sample string) messages.Field {
		return messages.Field{Name: name, Text: text, Sample: sample}
	}
	account, amount := field("account", "Last digits of the account", "4471"), field("amount", "Amount", "ETB 1,500.00")
	kind := func(kind, name, title, body string, more ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Accounts", Class: inside.PaymentClass, Fields: append([]messages.Field{account, amount}, more...), First: []string{inside.SMS}, Title: title, Body: body}
	}
	balance, number := field("balance", "Balance after it", "ETB 12,430.00"), field("number", "Number of the receipt or of the entry", "R-100482")
	receipt := func(name, title, body string) messages.Kind {
		k := kind(name, title, title, body, balance, number)
		k.Optional = true
		return k
	}
	since := field("since", "Day on which the client used it last", "2024-12-27")
	order := field("name", "Name of the standing instruction", "Rent share")
	return []messages.Kind{
		receipt(accounts.PaidIn, "Money came in", "[amount] came into your account ending in [account]. Balance: [balance]. No. [number]"),
		receipt(accounts.PaidOut, "Money went out", "[amount] went out of your account ending in [account]. Balance: [balance]. No. [number]. Was it not you? Go to your branch."),
		receipt(accounts.LoanIn, "Your loan is paid out", "Your loan is paid out: [amount] came into your account ending in [account]. Balance: [balance]. No. [number]"),
		receipt(accounts.LoanOut, "Your loan was paid", "[amount] went from your account ending in [account] to your loan. Balance: [balance]. No. [number]"),
		receipt(accounts.TakenBack, "A payment was taken back", "A payment of [amount] on your account ending in [account] was taken back. Balance: [balance]. No. [number]"),
		kind("accounts.standing_again", "Standing instruction waits for money", "Too little money", "[name], [amount]: there is too little money in your account ending in [account]. We try again until [until].", order, field("until", "Last day", "2026-12-27")),
		kind("accounts.standing_failed", "Standing instruction not paid", "Not paid", "[name], [amount] was not paid from your account ending in [account]. Please come to your branch.", order),
		kind("accounts.statement_ready", "Statement of the month ready", "Your statement is ready", "The statement from [from] until [until] of your account ending in [account] is ready. Open it in online banking, under Statements.", field("from", "First day", "2026-12-01"), field("until", "Last day", "2026-12-31")),
		kind("accounts.unused", "Account not used", "Account not used", "You have not used your account ending in [account] since [since]. Please use it before [until], or it is stopped until you come with your ID.", since, field("until", "Last day", "2026-12-27")),
		kind("accounts.dormant", "Account stopped, not used", "Account stopped", "Your account ending in [account] was not used since [since] and is stopped. Your money is safe. Please come to your branch with your ID.", since, field("until", "Day on which the money is moved away", "2026-12-27")),
		kind("accounts.unclaimed_soon", "Money of an unused account is moved soon", "Please come to your branch", "Nobody used your account ending in [account] since [since]. Please come with your ID before [until]. Then the money is moved away and kept for you.", since, field("until", "Last day", "2026-12-27")),
		kind("accounts.deposit_ended", "Deposit ended", "Your deposit ended", "The term of your deposit of [amount], account ending in [account], is over."),
		kind("accounts.deposit_renewed", "Deposit renewed", "Your deposit was renewed", "Your deposit of [amount], account ending in [account], was renewed until [until].", field("until", "Last day", "2027-12-27")),
	}
}

func (a *App) GetUnclaimedMoney(ctx context.Context, r coreapi.GetUnclaimedMoneyRequestObject) (coreapi.GetUnclaimedMoneyResponseObject, error) {
	out, err := accounts.Unclaimed(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetUnclaimedMoney200JSONResponse(out), nil
}

func (a *App) GetUnclaimedRule(ctx context.Context, _ coreapi.GetUnclaimedRuleRequestObject) (coreapi.GetUnclaimedRuleResponseObject, error) {
	out, err := accounts.UnclaimedRule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetUnclaimedRule200JSONResponse(out), nil
}

func (a *App) SaveUnclaimedRule(ctx context.Context, r coreapi.SaveUnclaimedRuleRequestObject) (coreapi.SaveUnclaimedRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return accounts.SaveUnclaimedRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveUnclaimedRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListHandovers(ctx context.Context, r coreapi.ListHandoversRequestObject) (coreapi.ListHandoversResponseObject, error) {
	out, err := accounts.Handovers(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListHandovers200JSONResponse(out), nil
}

func (a *App) MakeHandover(ctx context.Context, r coreapi.MakeHandoverRequestObject) (coreapi.MakeHandoverResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return accounts.Handover(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MakeHandover200JSONResponse{SavedJSONResponse: s}, nil
}

// runMessages sends the receipts of payments and what the night left. It has
// its own turn, so a receipt never waits for other work.
func (a *App) runMessages(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(2 * time.Second)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		if err := a.tellClients(ctx, i, time.Now().Add(10*time.Second)); err != nil && ctx.Err() == nil {
			a.log.Error("messages to clients do not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Second):
			}
		}
	}
}

// tellClients sends what payments and the night left for clients. Who has no phone hears
// it at the branch.
func (a *App) tellClients(ctx context.Context, i *program.Institution, until time.Time) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	for _, left := range []func(context.Context, pgx.Tx, int, func(uuid.UUID, string, map[string]string) error) (int, error){accounts.Tell, loans.Tell, recovery.Tell} {
		if err := a.tellThose(ctx, i, keys, left, until); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) tellThose(ctx context.Context, i *program.Institution, keys *personal.Keys, left func(context.Context, pgx.Tx, int, func(uuid.UUID, string, map[string]string) error) (int, error), until time.Time) error {
	for n := 1; n > 0 && time.Now().Before(until); {
		if err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
			n, err = left(ctx, tx, 100, func(client uuid.UUID, kind string, fields map[string]string) error {
				_, err := a.tellClient(ctx, tx, keys, client, kind, func(string) map[string]string { return fields })
				return err
			})
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// heldFor says for which loans the money of an account waits.
func heldFor(ctx context.Context, q database.Querier, a *coreapi.Account, rule coreapi.AccountRulesWithdraw) error {
	if rule != coreapi.TakeWithoutLoan {
		return nil
	}
	list, err := loans.Needing(ctx, q, a.Client.Id)
	if err == nil && len(list) > 0 {
		none, _ := decimal.NewFromString(a.Available)
		all := strings.Join(list, ", ")
		a.HeldFor, a.Available = &all, decimal.Zero.StringFixed(max(-none.Exponent(), 0))
	}
	return err
}
