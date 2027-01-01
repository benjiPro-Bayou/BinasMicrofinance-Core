package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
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
	out, err := a.payments.Quote(reach.Without(ctx), i, keys, coreapi.ChannelTeller, *r.Body)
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
