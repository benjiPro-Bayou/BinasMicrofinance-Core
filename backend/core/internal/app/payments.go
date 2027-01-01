package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

// runPayments sends payments to partners a moment after they were booked.
func (a *App) runPayments(ctx context.Context, i *program.Institution) {
	failed := func(err error) {
		a.log.Error("a payment to a partner did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
	}
	s := a.payments.NewSender(i, failed)
	defer s.Wait()
	for {
		wait := 300 * time.Millisecond
		if _, err := s.Look(ctx); err != nil && ctx.Err() == nil {
			failed(err)
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (a *App) PreviewPartnerMessage(ctx context.Context, r coreapi.PreviewPartnerMessageRequestObject) (coreapi.PreviewPartnerMessageResponseObject, error) {
	out, err := a.payments.Preview(ctx, current(ctx), *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.PreviewPartnerMessage200JSONResponse(out), nil
}

func (a *App) TestPartner(ctx context.Context, r coreapi.TestPartnerRequestObject) (coreapi.TestPartnerResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.payments.Test(ctx, current(ctx), me.ID, r.Id, *r.Body, a.cfg.Environment == "live")
	if err != nil {
		return nil, err
	}
	return coreapi.TestPartner200JSONResponse(out), nil
}

// letIn refuses the start of a partner whose door we cannot open.
func (a *App) letIn(ctx context.Context, i *program.Institution, tx pgx.Tx, id uuid.UUID) error {
	w, err := partners.Newest(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(partners.SecretFields(w.Settings)) == 0 {
		return nil
	}
	place, err := secrets.Places(ctx, tx)
	if err != nil {
		return err
	}
	_, there, err := i.Vault.SavedAt(ctx, place(payments.SecretName(w.Partner.Code, false), payments.SecretBase(i.Code, w.Partner.Code, false)))
	if err == nil && !there {
		err = httpapi.Problem{Status: http.StatusConflict, Code: "partner_no_secret", Message: "the access for real payments is not in the secrets vault yet"}
	}
	return err
}

func (a *App) StartPartner(ctx context.Context, r coreapi.StartPartnerRequestObject) (coreapi.StartPartnerResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		if err := a.letIn(ctx, current(ctx), tx, r.Id); err != nil {
			return 0, err
		}
		return partners.Start(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StartPartner200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) StopPartner(ctx context.Context, r coreapi.StopPartnerRequestObject) (coreapi.StopPartnerResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return partners.Stop(ctx, tx, c, r.Id, r.Body.Reason)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StopPartner200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) OpenPartnerService(ctx context.Context, r coreapi.OpenPartnerServiceRequestObject) (coreapi.OpenPartnerServiceResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return partners.Reopen(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenPartnerService200JSONResponse{SavedJSONResponse: done}, nil
}

// GetPartnerHealth counts since midnight where the institution is.
func (a *App) GetPartnerHealth(ctx context.Context, r coreapi.GetPartnerHealthRequestObject) (coreapi.GetPartnerHealthResponseObject, error) {
	i := current(ctx)
	if _, err := partners.Full(ctx, i.Pool, r.Id, nil); err != nil {
		return nil, err
	}
	_, zone, err := access.Clock(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	at, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(at)
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, at)
	h, err := inside.Ask[inside.PartnerHealth](ctx, a.payments.Partner, i, "GET", "/partners/"+r.Id.String()+"/health?since="+url.QueryEscape(since.Format(time.RFC3339)), struct{}{})
	out := coreapi.GetPartnerHealth200JSONResponse{Away: errors.Is(err, inside.ErrAway), Payments: h.Payments, Paid: h.Paid, Failed: h.Failed, Unknown: h.Unknown, UsualMs: h.UsualMs}
	if err != nil && !out.Away {
		return nil, err
	}
	for hour := range now.Hour() + 1 {
		out.Hours = append(out.Hours, struct {
			Count int `json:"count"`
			Hour  int `json:"hour"`
		}{h.Hours[hour], hour})
	}
	return out, nil
}

func (a *App) ListPartnerMessages(ctx context.Context, r coreapi.ListPartnerMessagesRequestObject) (coreapi.ListPartnerMessagesResponseObject, error) {
	i := current(ctx)
	if _, err := partners.Full(ctx, i.Pool, r.Id, nil); err != nil {
		return nil, err
	}
	_, before, err := listing.ReadCursor(r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if before != nil {
		q.Set("before", before.String())
	}
	if r.Params.Reference != nil {
		q.Set("reference", *r.Params.Reference)
	}
	if r.Params.Result != nil {
		q.Set("result", string(*r.Params.Result))
	}
	list, err := inside.Ask[inside.PartnerMessages](ctx, a.payments.Partner, i, "GET", "/partners/"+r.Id.String()+"/messages?"+q.Encode(), struct{}{})
	out := coreapi.ListPartnerMessages200JSONResponse{Away: errors.Is(err, inside.ErrAway), Items: []coreapi.PartnerMessage{}}
	if err != nil && !out.Away {
		return nil, err
	}
	for _, m := range list.Items {
		x := coreapi.PartnerMessage{Id: m.ID, At: m.At, Service: coreapi.PartnerServiceName(m.Service), Test: m.Test, Came: m.Came, Reference: m.Reference, TookMs: m.TookMs, Sent: m.Sent, Answered: m.Answered, Amount: orNoText(m.Amount), Code: orNoText(m.Code), Problem: orNoText(m.Problem)}
		if m.Result != nil {
			result := coreapi.PartnerResult(*m.Result)
			x.Result = &result
		}
		out.Items = append(out.Items, x)
	}
	if list.More {
		out.Next = listing.Cursor{ID: list.Items[len(list.Items)-1].ID}.Text()
	}
	return out, nil
}

func orNoText(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func (a *App) GetPartnerMoney(ctx context.Context, r coreapi.GetPartnerMoneyRequestObject) (coreapi.GetPartnerMoneyResponseObject, error) {
	q := current(ctx).Pool
	out, err := payments.Money(ctx, q, r.Id)
	if err == nil {
		out.Waits, err = waitsFor(ctx, q, r.Id, payments.LoadRecord)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerMoney200JSONResponse(out), nil
}

// withKeys runs a change that seals or sends something about people.
func withKeys[T any](ctx context.Context, a *App, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (T, error)) (out T, err error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return out, err
	}
	return changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (T, error) { return work(ctx, tx, keys, c) })
}

func (a *App) LoadPartner(ctx context.Context, r coreapi.LoadPartnerRequestObject) (coreapi.LoadPartnerResponseObject, error) {
	out, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.PartnerMoneyNow, error) {
		if err := a.payments.Load(ctx, tx, k, c, r.Id, *r.Body); err != nil {
			return coreapi.PartnerMoneyNow{}, err
		}
		return payments.Money(ctx, tx, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.LoadPartner200JSONResponse(out), nil
}

func (a *App) QuotePartnerPayment(ctx context.Context, r coreapi.QuotePartnerPaymentRequestObject) (coreapi.QuotePartnerPaymentResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.payments.Quote(reach.Without(ctx), i, keys, me.ID, coreapi.ChannelTeller, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.QuotePartnerPayment200JSONResponse(out), nil
}

func (a *App) MakePartnerPayment(ctx context.Context, r coreapi.MakePartnerPaymentRequestObject) (coreapi.MakePartnerPaymentResponseObject, error) {
	out, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.PartnerPaymentMade, error) {
		return a.payments.Make(ctx, tx, k, c, *r.Body)
	})
	if err != nil {
		return nil, a.stopped(ctx, current(ctx), err)
	}
	return coreapi.MakePartnerPayment200JSONResponse(out), nil
}

func (a *App) ListBillers(ctx context.Context, _ coreapi.ListBillersRequestObject) (coreapi.ListBillersResponseObject, error) {
	out, err := payments.Billers(ctx, current(ctx).Pool, coreapi.ChannelTeller)
	if err != nil {
		return nil, err
	}
	return coreapi.ListBillers200JSONResponse(out), nil
}

func (a *App) ListBillerStates(ctx context.Context, _ coreapi.ListBillerStatesRequestObject) (coreapi.ListBillerStatesResponseObject, error) {
	out, err := payments.States(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListBillerStates200JSONResponse(out), nil
}

func (a *App) FindBill(ctx context.Context, r coreapi.FindBillRequestObject) (coreapi.FindBillResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.payments.FindBill(reach.Without(ctx), i, keys, coreapi.ChannelTeller, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.FindBill200JSONResponse(out), nil
}

func (a *App) PayBill(ctx context.Context, r coreapi.PayBillRequestObject) (coreapi.PayBillResponseObject, error) {
	out, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.PartnerPaymentMade, error) {
		return a.payments.PayBill(ctx, tx, k, c, *r.Body)
	})
	if err != nil {
		return nil, a.stopped(ctx, current(ctx), err)
	}
	return coreapi.PayBill200JSONResponse(out), nil
}

func (a *App) ListPartnerPayments(ctx context.Context, r coreapi.ListPartnerPaymentsRequestObject) (coreapi.ListPartnerPaymentsResponseObject, error) {
	q := current(ctx).Pool
	out, err := payments.List(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, payments.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListPartnerPayments200JSONResponse(out), nil
}

func (a *App) GetPartnerPayment(ctx context.Context, r coreapi.GetPartnerPaymentRequestObject) (coreapi.GetPartnerPaymentResponseObject, error) {
	q := current(ctx).Pool
	out, err := payments.Get(ctx, q, r.Id)
	if err == nil {
		out.Waits, err = waitsFor(ctx, q, r.Id, payments.Record)
	}
	if err == nil && out.Bill != nil {
		keys, no := current(ctx).Keys(ctx)
		if err = no; err == nil {
			err = payments.AddToken(ctx, q, keys, &out)
		}
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerPayment200JSONResponse(out), nil
}

func (a *App) DecidePartnerPayment(ctx context.Context, r coreapi.DecidePartnerPaymentRequestObject) (coreapi.DecidePartnerPaymentResponseObject, error) {
	done, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.Saved, error) {
		version, err := a.payments.Decide(ctx, tx, k, c, r.Id, *r.Body)
		return coreapi.Saved{Version: version}, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecidePartnerPayment200JSONResponse{SavedJSONResponse: coreapi.SavedJSONResponse(done)}, nil
}

// partnerDoor is what the partner program may ask for partners that stand
// outside. It has checked their key, their signature and where they are.
func (a *App) partnerDoor(keys *inside.Keys) *inside.Door {
	d := inside.NewDoor(a.institutions, keys, a.log)
	inside.Handle(d, "GET /asking/{partner}", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.PartnerAccess, error) {
		return a.payments.Access(ctx, i, r.PathValue("partner"))
	})
	inside.Handle(d, "POST /asking/{partner}/names", func(ctx context.Context, i *program.Institution, r *http.Request, in inside.PartnerAsksName) (inside.PartnerHearsName, error) {
		return a.payments.NameFor(ctx, i, r.PathValue("partner"), in)
	})
	inside.Handle(d, "POST /asking/{partner}/payments", func(ctx context.Context, i *program.Institution, r *http.Request, in inside.PartnerArrival) (inside.PartnerArrived, error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return inside.PartnerArrived{}, err
		}
		return a.payments.Arrive(ctx, i, k, r.PathValue("partner"), in)
	})
	inside.Handle(d, "POST /asking/{partner}/returns", func(ctx context.Context, i *program.Institution, r *http.Request, in inside.PartnerReturn) (inside.PartnerArrived, error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return inside.PartnerArrived{}, err
		}
		return a.payments.Returned(ctx, i, k, r.PathValue("partner"), in)
	})
	inside.Handle(d, "POST /asking/{partner}/people", func(ctx context.Context, i *program.Institution, r *http.Request, in inside.PartnerAsksPerson) (out inside.PartnerHearsPerson, err error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		id, err := a.payments.MiniAppsOf(ctx, i.Pool, r.PathValue("partner"), in.Test)
		if err != nil || in.Test {
			return inside.PartnerHearsPerson{Name: "Test Person", Phone: "+000000000"}, err
		}
		return miniapps.Who(ctx, i.Pool, k, id, in.Ticket)
	})
	inside.Handle(d, "POST /asking/{partner}/orders", func(ctx context.Context, i *program.Institution, r *http.Request, in inside.PartnerOrder) (out inside.PartnerOrderState, err error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		return a.payments.Order(ctx, i, k, r.PathValue("partner"), in)
	})
	inside.Handle(d, "GET /asking/{partner}/order", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (out inside.PartnerOrderState, err error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		q := r.URL.Query()
		return a.payments.OrderState(ctx, i, k, r.PathValue("partner"), q.Get("number"), q.Get("test") == "true")
	})
	inside.Handle(d, "GET /asking/{partner}/payment", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.PartnerArrived, error) {
		return a.payments.StatusFor(ctx, i, r.PathValue("partner"), r.URL.Query().Get("reference"))
	})
	inside.Handle(d, "GET /asking/{partner}/balance", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.PartnerBalance, error) {
		return a.payments.BalanceFor(ctx, i, r.PathValue("partner"))
	})
	return d
}

func (a *App) ListPartnerArrivals(ctx context.Context, r coreapi.ListPartnerArrivalsRequestObject) (coreapi.ListPartnerArrivalsResponseObject, error) {
	out, err := payments.Arrivals(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListPartnerArrivals200JSONResponse(out), nil
}

func (a *App) GetPartnerArrival(ctx context.Context, r coreapi.GetPartnerArrivalRequestObject) (coreapi.GetPartnerArrivalResponseObject, error) {
	q := current(ctx).Pool
	out, err := payments.Arrival(ctx, q, r.Id)
	if err == nil {
		out.Waits, err = waitsFor(ctx, q, r.Id, payments.Record)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerArrival200JSONResponse(out), nil
}

func (a *App) SendPartnerArrivalBack(ctx context.Context, r coreapi.SendPartnerArrivalBackRequestObject) (coreapi.SendPartnerArrivalBackResponseObject, error) {
	out, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.PartnerPaymentMade, error) {
		return a.payments.SendBack(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SendPartnerArrivalBack200JSONResponse(out), nil
}

func (a *App) BringPartnerPaymentBack(ctx context.Context, r coreapi.BringPartnerPaymentBackRequestObject) (coreapi.BringPartnerPaymentBackResponseObject, error) {
	done, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.Saved, error) {
		version, err := a.payments.GiveBack(ctx, tx, k, c, r.Id, *r.Body)
		return coreapi.Saved{Version: version}, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BringPartnerPaymentBack200JSONResponse{SavedJSONResponse: coreapi.SavedJSONResponse(done)}, nil
}

func (a *App) ListPartnerDisputes(ctx context.Context, r coreapi.ListPartnerDisputesRequestObject) (coreapi.ListPartnerDisputesResponseObject, error) {
	q := current(ctx).Pool
	out, err := payments.Disputes(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, payments.DisputeRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListPartnerDisputes200JSONResponse(out), nil
}

func (a *App) GetPartnerDispute(ctx context.Context, r coreapi.GetPartnerDisputeRequestObject) (coreapi.GetPartnerDisputeResponseObject, error) {
	q := current(ctx).Pool
	d, err := payments.Dispute(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, q, payments.DisputeRecord, []uuid.UUID{d.Id})
	if w, there := waits[d.Id]; there {
		d.Waits = &w
	}
	return coreapi.GetPartnerDispute200JSONResponse(d), err
}

func (a *App) SavePartnerDispute(ctx context.Context, r coreapi.SavePartnerDisputeRequestObject) (coreapi.SavePartnerDisputeResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return payments.SaveDispute(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePartnerDispute200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) ClosePartnerDispute(ctx context.Context, r coreapi.ClosePartnerDisputeRequestObject) (coreapi.ClosePartnerDisputeResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return payments.EndDispute(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ClosePartnerDispute200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) GetPartnerUnsettled(ctx context.Context, r coreapi.GetPartnerUnsettledRequestObject) (coreapi.GetPartnerUnsettledResponseObject, error) {
	q := current(ctx).Pool
	out, err := payments.Unsettled(ctx, q, r.Id, r.Params.Until)
	if err == nil {
		out.Waits, err = waitsFor(ctx, q, r.Id, payments.SettlementRecord)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerUnsettled200JSONResponse(out), nil
}

func (a *App) SettlePartner(ctx context.Context, r coreapi.SettlePartnerRequestObject) (coreapi.SettlePartnerResponseObject, error) {
	done, err := withKeys(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.Done, error) {
		return isDone, a.payments.Settle(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SettlePartner200JSONResponse(done), nil
}

func (a *App) ListPartnerSettlements(ctx context.Context, r coreapi.ListPartnerSettlementsRequestObject) (coreapi.ListPartnerSettlementsResponseObject, error) {
	out, err := payments.Settlements(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListPartnerSettlements200JSONResponse(out), nil
}

func (a *App) GetPartnerSettlement(ctx context.Context, r coreapi.GetPartnerSettlementRequestObject) (coreapi.GetPartnerSettlementResponseObject, error) {
	out, err := payments.Settlement(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerSettlement200JSONResponse(out), nil
}

func (a *App) GetPartnerDifferences(ctx context.Context, r coreapi.GetPartnerDifferencesRequestObject) (coreapi.GetPartnerDifferencesResponseObject, error) {
	out, err := payments.Differences(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerDifferences200JSONResponse(out), nil
}

func (a *App) SolvePartnerDifference(ctx context.Context, r coreapi.SolvePartnerDifferenceRequestObject) (coreapi.SolvePartnerDifferenceResponseObject, error) {
	done, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return payments.Solve(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SolvePartnerDifference200JSONResponse(done), nil
}

// partnerReport reads what a partner says went through it.
func partnerReport() imports.Kind {
	in := map[string]string{"partner": "Partner", "reference": "Reference", "date": "Date", "in": "Money in", "out": "Money out", "about": "Description"}
	return imports.Kind{Name: "partner_report", Text: "Report of a partner for payments", Right: payments.ReportRight, Key: []string{"Partner", "Reference", "Money in"},
		Columns: fixed(
			imports.Column{Name: "Partner", Type: coreapi.ImportText, Must: true, Hint: "The short code, as it is written under Partner integrations"},
			imports.Column{Name: "Reference", Type: coreapi.ImportText, Must: true, Hint: "Our reference or that of the partner"},
			imports.Column{Name: "Date", Type: coreapi.ImportDate, Must: true},
			imports.Column{Name: "Money in", Type: coreapi.ImportNumber, Hint: "For our clients, or given back to us"},
			imports.Column{Name: "Money out", Type: coreapi.ImportNumber, Hint: "From our clients to others, without what the partner takes"},
			imports.Column{Name: "Description", Type: coreapi.ImportText}),
		Add: func(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
			r := rows[0]
			id, err := payments.AddReportLine(ctx, tx, c, payments.ReportLine{Partner: r.Values["Partner"], Reference: r.Values["Reference"], Date: dayOf(r, "Date"), In: amountOf(r, "Money in"), Out: amountOf(r, "Money out"), About: r.Text("Description")})
			return id, inColumn(err, in)
		},
		Sums: func(r imports.Row) map[string]decimal.Decimal {
			return map[string]decimal.Decimal{"Money in": amountOf(r, "Money in"), "Money out": amountOf(r, "Money out")}
		},
		Found: func(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
			n, in, out, err := payments.ReportFound(ctx, q, a.Records)
			return n, map[string]decimal.Decimal{"Money in": in, "Money out": out}, err
		}}
}

// billFile reads the open bills that a biller sends each day.
func billFile() imports.Kind {
	in := map[string]string{"partner": "Biller", "number": "Customer number", "reference": "Bill", "name": "Name", "amount": "Amount", "period": "Period"}
	return imports.Kind{Name: "bill_file", Text: "Open bills of a biller", Right: payments.BillRight, Key: []string{"Biller", "Bill"},
		Columns: fixed(
			imports.Column{Name: "Biller", Type: coreapi.ImportText, Must: true, Hint: "The short code, as it is written under Partner integrations"},
			imports.Column{Name: "Customer number", Type: coreapi.ImportText, Must: true},
			imports.Column{Name: "Bill", Type: coreapi.ImportText, Must: true, Hint: "The number of the bill. A later file with the same number changes it"},
			imports.Column{Name: "Name", Type: coreapi.ImportText},
			imports.Column{Name: "Amount", Type: coreapi.ImportNumber, Must: true, Hint: "What is still to pay"},
			imports.Column{Name: "Due date", Type: coreapi.ImportDate},
			imports.Column{Name: "Period", Type: coreapi.ImportText, Hint: "Such as December 2026"}),
		Add: func(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
			r := rows[0]
			keys, err := i.Keys(ctx)
			if err != nil {
				return uuid.Nil, err
			}
			l := payments.BillLine{Partner: r.Values["Biller"], Number: r.Values["Customer number"], Reference: r.Values["Bill"], Name: r.Text("Name"), Period: r.Text("Period"), Amount: amountOf(r, "Amount")}
			if r.Values["Due date"] != "" {
				due := dayOf(r, "Due date")
				l.Due = &due
			}
			id, err := payments.AddBill(ctx, tx, keys, c, l)
			return id, inColumn(err, in)
		},
		Sums: func(r imports.Row) map[string]decimal.Decimal {
			return map[string]decimal.Decimal{"Amount": amountOf(r, "Amount")}
		},
		Found: func(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
			n, sum, err := payments.BillsFound(ctx, q, a.Records)
			return n, map[string]decimal.Decimal{"Amount": sum}, err
		}}
}

func (a *App) FindBillCash(ctx context.Context, r coreapi.FindBillCashRequestObject) (coreapi.FindBillCashResponseObject, error) {
	out, err := payments.FindCash(ctx, current(ctx).Pool, r.Params.Receipt)
	if err != nil {
		return nil, err
	}
	return coreapi.FindBillCash200JSONResponse(out), nil
}

func (a *App) GiveBillCash(ctx context.Context, r coreapi.GiveBillCashRequestObject) (coreapi.GiveBillCashResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.CashGiven, error) {
		return a.payments.GiveCash(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, a.stopped(ctx, current(ctx), err)
	}
	return coreapi.GiveBillCash200JSONResponse(out), nil
}

// tellPhone sends a message to somebody who is no client, in the main
// language.
func (a *App) tellPhone(ctx context.Context, tx pgx.Tx, keys *personal.Keys, phone personal.Text, kind string, values map[string]string) error {
	_, main, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return err
	}
	_, err = a.messages.Send(ctx, tx, keys, kind, messages.To{Phone: phone, Language: main}, values)
	return err
}
