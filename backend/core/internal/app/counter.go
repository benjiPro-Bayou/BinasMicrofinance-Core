package app

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func (a *App) FindCounterAccounts(ctx context.Context, r coreapi.FindCounterAccountsRequestObject) (coreapi.FindCounterAccountsResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out := coreapi.CounterFound{Items: []coreapi.CounterChoice{}}
	if r.Params.Text != nil {
		if out, err = counter.Find(ctx, current(ctx).Pool, me.ID, *r.Params.Text); err != nil {
			return nil, err
		}
	}
	return coreapi.FindCounterAccounts200JSONResponse(out), nil
}

// GetCounterAccount gives what a teller compares with the person at the
// counter. The trail keeps who looks at a client of another branch.
func (a *App) GetCounterAccount(ctx context.Context, r coreapi.GetCounterAccountRequestObject) (coreapi.GetCounterAccountResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	own := ctx
	ctx, b, desk, err := counter.Look(ctx, i.Pool, me.ID, r.Id)
	if err != nil {
		return nil, err
	}
	x, err := accounts.Get(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if err := heldFor(ctx, i.Pool, &x.Account, x.Rules.Withdraw); err != nil {
		return nil, err
	}
	out := coreapi.CounterAccount{Account: x.Account, Elsewhere: desk != nil && desk.Office != b.Office, Signing: x.Signing, AllAbove: x.AllAbove, People: x.People, Child: x.Child, Papers: []coreapi.CounterPapers{},
		Orders: slices.DeleteFunc(x.PaymentOrders, func(o coreapi.PaymentOrder) bool {
			return o.Status != coreapi.OrderReady && o.Status != coreapi.OrderWaiting
		})}
	who, err := counter.OfClient(ctx, i.Pool, b)
	if err != nil {
		return nil, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range who {
		c, err := clients.Get(ctx, i.Pool, keys, x.Account.OpenedOn, id)
		if err != nil {
			return nil, err
		}
		if id == b.Client && c.Client.Mobile != nil {
			out.Mobile = *c.Client.Mobile
		}
		out.Papers = append(out.Papers, coreapi.CounterPapers{Client: id, Items: slices.DeleteFunc(c.Papers, func(p coreapi.ClientPaper) bool { return p.Status != coreapi.PaperActive || !atCounter(p.Kind) })})
	}
	if reach.Check(own, b.Office) != nil {
		l := audit.Line{Record: accounts.Record, ID: r.Id, Office: desk.Office, New: map[string]any{"name": x.Account.Client.Name, "number": b.Number, "drawer": desk.Drawer}}
		if err := noted(ctx, i, "counter.payment.view", l); err != nil {
			return nil, err
		}
	}
	return coreapi.GetCounterAccount200JSONResponse(out), nil
}

// atCounter: these papers say who somebody is.
func atCounter(k coreapi.ClientPaperKind) bool {
	return k == coreapi.PaperIdentity || k == coreapi.PaperPhoto || k == coreapi.PaperSignature
}

func (a *App) GetCounterFile(ctx context.Context, r coreapi.GetCounterFileRequestObject) (coreapi.GetCounterFileResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	ctx, b, desk, err := counter.Look(ctx, i.Pool, me.ID, r.Id)
	if err != nil {
		return nil, err
	}
	who, err := counter.OfClient(ctx, i.Pool, b)
	if err != nil {
		return nil, err
	}
	for _, id := range who {
		kind, name, err := clients.PaperOf(ctx, i.Pool, id, r.File)
		if err != nil {
			return nil, err
		}
		if !atCounter(kind) {
			continue
		}
		if kind == coreapi.PaperIdentity {
			office := b.Office
			if desk != nil {
				office = desk.Office
			}
			if err := noted(ctx, i, "counter.payment.view", audit.Line{Record: clients.Record, ID: id, Office: office, New: map[string]any{"name": name, "file": r.File}}); err != nil {
				return nil, err
			}
		}
		content, size, err := a.files.Read(ctx, i, r.File)
		if err != nil {
			return nil, err
		}
		return coreapi.GetCounterFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
	}
	return nil, record.NotFound
}

func (a *App) GetCounterPossible(ctx context.Context, r coreapi.GetCounterPossibleRequestObject) (coreapi.GetCounterPossibleResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	ctx, b, desk, err := counter.Look(ctx, i.Pool, me.ID, r.Id)
	if err != nil {
		return nil, err
	}
	out, err := counter.Room(ctx, i.Pool, desk, b, r.Params.Cash)
	if err != nil {
		return nil, err
	}
	out.Limits, err = a.limits.Of(ctx, i.Pool, b.Client, coreapi.GetClientLimitsParams{Cash: r.Params.Cash, Account: &b.ID, Office: &desk.Office, Amount: r.Params.Amount})
	if err != nil {
		return nil, err
	}
	return coreapi.GetCounterPossible200JSONResponse(out), nil
}

func (a *App) DepositAtCounter(ctx context.Context, r coreapi.DepositAtCounterRequestObject) (coreapi.DepositAtCounterResponseObject, error) {
	out, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.CounterDone, error) {
		return a.counter.Deposit(ctx, tx, k, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DepositAtCounter200JSONResponse(out), nil
}

func (a *App) WithdrawAtCounter(ctx context.Context, r coreapi.WithdrawAtCounterRequestObject) (coreapi.WithdrawAtCounterResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.CounterDone, error) {
		return a.counter.Withdraw(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, a.stopped(ctx, current(ctx), err)
	}
	return coreapi.WithdrawAtCounter200JSONResponse(out), nil
}

func (a *App) TransferAtCounter(ctx context.Context, r coreapi.TransferAtCounterRequestObject) (coreapi.TransferAtCounterResponseObject, error) {
	out, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.CounterDone, error) {
		return a.counter.Transfer(ctx, tx, k, c, *r.Body)
	})
	if err != nil {
		return nil, a.stopped(ctx, current(ctx), err)
	}
	return coreapi.TransferAtCounter200JSONResponse(out), nil
}

func (a *App) OpenAtCounter(ctx context.Context, r coreapi.OpenAtCounterRequestObject) (coreapi.OpenAtCounterResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (done coreapi.CounterDone, err error) {
		if err := a.limits.Opens(ctx, tx, r.Body.Account.ClientId, r.Body.Account.ProductId); err != nil {
			return done, err
		}
		return a.counter.Open(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenAtCounter200JSONResponse(out), nil
}

func (a *App) UndoCounterPayment(ctx context.Context, r coreapi.UndoCounterPaymentRequestObject) (coreapi.UndoCounterPaymentResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.CounterDone, error) {
		return a.counter.Undo(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UndoCounterPayment200JSONResponse(out), nil
}

func (a *App) ListCounterPayments(ctx context.Context, r coreapi.ListCounterPaymentsRequestObject) (coreapi.ListCounterPaymentsResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := counter.Payments(ctx, current(ctx).Pool, me.ID, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCounterPayments200JSONResponse(out), nil
}

func (a *App) GetCounterPayment(ctx context.Context, r coreapi.GetCounterPaymentRequestObject) (coreapi.GetCounterPaymentResponseObject, error) {
	out, err := counter.Payment(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetCounterPayment200JSONResponse(out), nil
}

func (a *App) ListCounterRules(ctx context.Context, _ coreapi.ListCounterRulesRequestObject) (coreapi.ListCounterRulesResponseObject, error) {
	i := current(ctx)
	out, err := counter.Rules(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, i.Pool, counter.RuleRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListCounterRules200JSONResponse(out), nil
}

func (a *App) SaveCounterRule(ctx context.Context, r coreapi.SaveCounterRuleRequestObject) (coreapi.SaveCounterRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return counter.SaveRule(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCounterRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndCounterRule(ctx context.Context, r coreapi.EndCounterRuleRequestObject) (coreapi.EndCounterRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return counter.EndRule(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndCounterRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetUnchecked(ctx context.Context, r coreapi.GetUncheckedRequestObject) (coreapi.GetUncheckedResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := counter.Unchecked(ctx, current(ctx).Pool, me.ID, r.Params.Office, r.Params.Day)
	if err != nil {
		return nil, err
	}
	return coreapi.GetUnchecked200JSONResponse(out), nil
}

func (a *App) ReadUnchecked(ctx context.Context, r coreapi.ReadUncheckedRequestObject) (coreapi.ReadUncheckedResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return counter.Read(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReadUnchecked200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListUncheckedDays(ctx context.Context, r coreapi.ListUncheckedDaysRequestObject) (coreapi.ListUncheckedDaysResponseObject, error) {
	out, err := counter.UncheckedDays(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListUncheckedDays200JSONResponse(out), nil
}

func (a *App) ListCheques(ctx context.Context, r coreapi.ListChequesRequestObject) (coreapi.ListChequesResponseObject, error) {
	i := current(ctx)
	out, err := counter.Cheques(ctx, i.Pool, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, i.Pool, counter.ChequeRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListCheques200JSONResponse(out), nil
}

func (a *App) GetCheque(ctx context.Context, r coreapi.GetChequeRequestObject) (coreapi.GetChequeResponseObject, error) {
	i := current(ctx)
	out, err := counter.Cheque(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, i.Pool, counter.ChequeRecord, []uuid.UUID{out.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[out.Id]; there {
		out.Waits = &w
	}
	return coreapi.GetCheque200JSONResponse(out), nil
}

func (a *App) EndCheque(ctx context.Context, r coreapi.EndChequeRequestObject) (coreapi.EndChequeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.counter.EndCheque(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndCheque200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) FindCounterLoans(ctx context.Context, r coreapi.FindCounterLoansRequestObject) (coreapi.FindCounterLoansResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out := coreapi.CounterLoans{Items: []coreapi.CounterLoanChoice{}}
	if r.Params.Text != nil {
		if out, err = counter.FindLoans(ctx, current(ctx).Pool, me.ID, *r.Params.Text); err != nil {
			return nil, err
		}
	}
	return coreapi.FindCounterLoans200JSONResponse(out), nil
}

// GetCounterLoan opens a loan for whoever takes its payment. The trail keeps
// who looks at a loan of another branch.
func (a *App) GetCounterLoan(ctx context.Context, r coreapi.GetCounterLoanRequestObject) (coreapi.GetCounterLoanResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	out, err := counter.Loan(ctx, i.Pool, me.ID, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	// Only the first look is kept, not each amount that somebody tries.
	if l := out.Loan; r.Params.Amount == nil && r.Params.What == nil && reach.Check(ctx, l.Office.Id) != nil {
		if err := noted(ctx, i, "counter.payment.view", audit.Line{Record: loans.AccountRecord, ID: l.Id, Office: l.Office.Id, New: map[string]any{"name": l.Client.Name, "number": l.Number}}); err != nil {
			return nil, err
		}
	}
	return coreapi.GetCounterLoan200JSONResponse(out), nil
}

func (a *App) PayLoanAtCounter(ctx context.Context, r coreapi.PayLoanAtCounterRequestObject) (coreapi.PayLoanAtCounterResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.CounterDone, error) {
		return a.counter.PayLoan(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayLoanAtCounter200JSONResponse(out), nil
}
