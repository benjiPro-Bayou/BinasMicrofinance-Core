package door

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/client/internal/budgets"
	"binascore.local/backend/client/internal/cards"
	"binascore.local/backend/client/internal/paper"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/inside"
)

// Payments, the cards they come from, and the budgets. The core moves the
// money. The cards, the categories and the budgets stay here and are never
// sent to it.

func (d *Door) ListPayPlaces(ctx context.Context, r clientapi.ListPayPlacesRequestObject) (clientapi.ListPayPlacesResponseObject, error) {
	out, err := page[clientapi.PayPlaces](ctx, d, "/pay/places", map[string]any{"language": r.Params.Language})
	return clientapi.ListPayPlaces200JSONResponse(out), err
}

func (d *Door) FindReceiver(ctx context.Context, r clientapi.FindReceiverRequestObject) (clientapi.FindReceiverResponseObject, error) {
	out, err := page[clientapi.Receiver](ctx, d, "/pay/find", r.Body)
	return clientapi.FindReceiver200JSONResponse(out), err
}

func (d *Door) AskPayment(ctx context.Context, r clientapi.AskPaymentRequestObject) (clientapi.AskPaymentResponseObject, error) {
	out, err := page[clientapi.PayQuestion](ctx, d, "/pay/ask", r.Body)
	if err != nil {
		return nil, err
	}
	if out.Category != nil { // the mini app says what it is for
		return clientapi.AskPayment200JSONResponse(out), nil
	}
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	out.Category, err = budgets.Suggest(ctx, from(ctx).in.Pool, me.Client, out.Kind, r.Body.BillerId)
	return clientapi.AskPayment200JSONResponse(out), err
}

// MakePayment keeps the category before the money moves, so that a payment
// that counts always has one.
func (d *Door) MakePayment(ctx context.Context, r clientapi.MakePaymentRequestObject) (clientapi.MakePaymentResponseObject, error) {
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	pool := from(ctx).in.Pool
	category := r.Body.Category
	if category != nil {
		if err := budgets.Say(ctx, pool, me.Client, r.Body.Id, *category, nil); err != nil {
			return nil, err
		}
	}
	r.Body.Category = nil
	out, err := page[clientapi.Receipt](ctx, d, "/pay/make", r.Body)
	if err != nil {
		return nil, err
	}
	// The money has moved. Whatever goes wrong from here on must not look as if it had not.
	if category != nil && out.Kind == clientapi.PayToBiller && out.PlaceId != nil {
		if err := budgets.Say(ctx, pool, me.Client, out.Id, *category, out.PlaceId); err != nil {
			d.log.Error("the biller of a category was not kept", "institution", from(ctx).in.Code, "error", err.Error())
		}
	}
	list := []clientapi.Receipt{out}
	if err := budgets.Fill(ctx, pool, me.Client, list); err != nil {
		d.log.Error("the category of a payment was not read", "institution", from(ctx).in.Code, "error", err.Error())
	}
	if budgets.Counts(out.Kind) {
		go d.tell(context.WithoutCancel(ctx), me)
	}
	return clientapi.MakePayment200JSONResponse(list[0]), nil
}

func (d *Door) who(ctx context.Context) (clientapi.Me, error) {
	return ask[clientapi.Me](ctx, d, "/session", nil, from(ctx).proof())
}

// currency is the one of the institution. Only money in it has a budget and pays by itself.
func currency(me clientapi.Me) string {
	if me.Currency == nil {
		return ""
	}
	return *me.Currency
}

func (d *Door) payments(ctx context.Context, client uuid.UUID, month string) (clientapi.Payments, error) {
	out, err := page[clientapi.Payments](ctx, d, "/pay/month", map[string]any{"month": month})
	if err == nil {
		err = budgets.Fill(ctx, from(ctx).in.Pool, client, out.Items)
	}
	return out, err
}

func (d *Door) ListPayments(ctx context.Context, r clientapi.ListPaymentsRequestObject) (clientapi.ListPaymentsResponseObject, error) {
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	out, err := d.payments(ctx, me.Client, r.Params.Month)
	return clientapi.ListPayments200JSONResponse(out), err
}

func (d *Door) receipt(ctx context.Context, client, id uuid.UUID) (clientapi.Receipt, error) {
	out, err := page[clientapi.Receipt](ctx, d, "/pay/one", about{id})
	if err != nil {
		return out, err
	}
	list := []clientapi.Receipt{out}
	err = budgets.Fill(ctx, from(ctx).in.Pool, client, list)
	return list[0], err
}

func (d *Door) GetPayment(ctx context.Context, r clientapi.GetPaymentRequestObject) (clientapi.GetPaymentResponseObject, error) {
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	out, err := d.receipt(ctx, me.Client, r.Id)
	return clientapi.GetPayment200JSONResponse(out), err
}

// MakeReceiptFile has no password: a receipt is there to be handed on. The
// category is not on it.
func (d *Door) MakeReceiptFile(ctx context.Context, r clientapi.MakeReceiptFileRequestObject) (clientapi.MakeReceiptFileResponseObject, error) {
	p, err := page[clientapi.Receipt](ctx, d, "/pay/one", about{r.Id})
	if err != nil {
		return nil, err
	}
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	s, err := d.start(ctx)
	if err != nil {
		return nil, err
	}
	v := from(ctx)
	h := paper.Head{Institution: s.Name, Color: s.Color, Check: "https://" + v.host + "/app/check", Language: "en"}
	if r.Params.Language != nil {
		h.Language = *r.Params.Language
	}
	out, err := paper.MakeReceipt(ctx, v.in.Pool, h, me.Name, p)
	return clientapi.MakeReceiptFile200JSONResponse(out), err
}

func (d *Door) SetPaymentCategory(ctx context.Context, r clientapi.SetPaymentCategoryRequestObject) (clientapi.SetPaymentCategoryResponseObject, error) {
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	// The core says whether this is a payment of this client.
	p, err := d.receipt(ctx, me.Client, r.Id)
	if err != nil {
		return nil, err
	}
	if budgets.Counts(p.Kind) {
		var place *uuid.UUID
		if p.Kind == clientapi.PayToBiller {
			place = p.PlaceId
		}
		if err := budgets.Say(ctx, from(ctx).in.Pool, me.Client, p.Id, r.Body.Category, place); err != nil {
			return nil, err
		}
		go d.tell(context.WithoutCancel(ctx), me)
	}
	return clientapi.SetPaymentCategory200JSONResponse{Done: true}, nil
}

func (d *Door) GetBudgets(ctx context.Context, r clientapi.GetBudgetsRequestObject) (clientapi.GetBudgetsResponseObject, error) {
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	month := ""
	if r.Params.Month != nil {
		month = *r.Params.Month
	}
	out, err := d.budgets(ctx, me, month)
	if err != nil {
		return nil, err
	}
	if month == "" {
		go d.tell(context.WithoutCancel(ctx), me) // what the core did not take before
	}
	return clientapi.GetBudgets200JSONResponse(out), nil
}

// budgets are those of a month, or of this one in the books of the core.
func (d *Door) budgets(ctx context.Context, me clientapi.Me, month string) (out clientapi.Budgets, err error) {
	asked := month
	if asked == "" {
		asked = time.Now().UTC().Format("2006-01")
	}
	list, err := d.payments(ctx, me.Client, asked)
	if err != nil {
		return out, err
	}
	if now := list.Today.String()[:7]; month == "" && now != asked {
		if list, err = d.payments(ctx, me.Client, now); err != nil {
			return out, err
		}
		asked = now
	}
	return budgets.Month(ctx, from(ctx).in.Pool, me.Client, asked, currency(me), list.Items)
}

func (d *Door) SaveBudget(ctx context.Context, r clientapi.SaveBudgetRequestObject) (clientapi.SaveBudgetResponseObject, error) {
	me, err := d.who(ctx)
	if err != nil {
		return nil, err
	}
	now, err := d.budgets(ctx, me, "")
	if err != nil {
		return nil, err
	}
	if err := budgets.Save(ctx, from(ctx).in.Pool, me.Client, now.Month, *r.Body); err != nil {
		return nil, err
	}
	go d.tell(context.WithoutCancel(ctx), me)
	return clientapi.SaveBudget200JSONResponse{Done: true}, nil
}

// tell sends a message for each level that was reached. When the core does not
// answer it tries again twice, and after that with the next visit of the client.
func (d *Door) tell(ctx context.Context, me clientapi.Me) {
	for _, wait := range []time.Duration{0, 10 * time.Second, 30 * time.Second} {
		time.Sleep(wait)
		err := d.tellOnce(ctx, me)
		if err == nil {
			return
		}
		d.log.Warn("a budget was not told", "institution", from(ctx).in.Code, "error", err.Error())
	}
}

func (d *Door) tellOnce(ctx context.Context, me clientapi.Me) error {
	pool := from(ctx).in.Pool
	b, err := d.budgets(ctx, me, "")
	if err != nil {
		return err
	}
	levels, err := budgets.Reached(ctx, pool, me.Client, b)
	if err != nil {
		return err
	}
	told := []clientapi.PayCategory{}
	for _, l := range levels {
		// Whoever passes both levels at once hears only of the limit.
		if !slices.Contains(told, l.Category) {
			if _, err := page[inside.PhoneDone](ctx, d, "/budget", map[string]any{"full": l.Full}); err != nil {
				budgets.Free(ctx, pool, me.Client, l)
				return err
			}
			told = append(told, l.Category)
		}
		if err := budgets.Told(ctx, pool, me.Client, l); err != nil {
			return err
		}
	}
	return nil
}

func (d *Door) GetCards(ctx context.Context, _ clientapi.GetCardsRequestObject) (clientapi.GetCardsResponseObject, error) {
	me, accounts, err := d.accounts(ctx)
	if err != nil {
		return nil, err
	}
	in := from(ctx).in
	k, err := in.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := cards.Of(ctx, in.Pool, k, me.Client, currency(me), accounts)
	return clientapi.GetCards200JSONResponse(out), err
}

func (d *Door) accounts(ctx context.Context) (me clientapi.Me, list []clientapi.Account, err error) {
	if me, err = d.who(ctx); err != nil {
		return me, nil, err
	}
	all, err := page[clientapi.Accounts](ctx, d, "/accounts", nil)
	return me, all.Items, err
}

func (d *Door) SaveCards(ctx context.Context, r clientapi.SaveCardsRequestObject) (clientapi.SaveCardsResponseObject, error) {
	me, accounts, err := d.accounts(ctx)
	if err != nil {
		return nil, err
	}
	in := from(ctx).in
	k, err := in.Keys(ctx)
	if err != nil {
		return nil, err
	}
	err = cards.Save(ctx, in.Pool, k, me.Client, currency(me), accounts, *r.Body)
	return clientapi.SaveCards200JSONResponse{Done: true}, err
}

func (d *Door) ListAliases(ctx context.Context, _ clientapi.ListAliasesRequestObject) (clientapi.ListAliasesResponseObject, error) {
	out, err := ask[clientapi.Aliases](ctx, d, "/aliases", nil, from(ctx).proof())
	return clientapi.ListAliases200JSONResponse(out), err
}

func (d *Door) SaveAlias(ctx context.Context, r clientapi.SaveAliasRequestObject) (clientapi.SaveAliasResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/aliases/save", r.Body, from(ctx).proof())
	return clientapi.SaveAlias200JSONResponse(out), err
}

func (d *Door) SetAliasState(ctx context.Context, r clientapi.SetAliasStateRequestObject) (clientapi.SetAliasStateResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/aliases/state", r.Body, from(ctx).proof(), with("id", r.Id))
	return clientapi.SetAliasState200JSONResponse(out), err
}

func (d *Door) SendAliasCode(ctx context.Context, r clientapi.SendAliasCodeRequestObject) (clientapi.SendAliasCodeResponseObject, error) {
	out, err := ask[clientapi.AliasCode](ctx, d, "/aliases/code", nil, from(ctx).proof(), with("id", r.Id))
	return clientapi.SendAliasCode200JSONResponse(out), err
}

func (d *Door) ProveAlias(ctx context.Context, r clientapi.ProveAliasRequestObject) (clientapi.ProveAliasResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/aliases/proof", r.Body, from(ctx).proof(), with("id", r.Id))
	return clientapi.ProveAlias200JSONResponse(out), err
}

func (d *Door) ListReceivers(ctx context.Context, _ clientapi.ListReceiversRequestObject) (clientapi.ListReceiversResponseObject, error) {
	all, err := ask[inside.OwnNames](ctx, d, "/names", nil, from(ctx).proof())
	out := clientapi.ListReceivers200JSONResponse{Items: []clientapi.SavedReceiver{}}
	for _, x := range all.Receivers {
		r := clientapi.SavedReceiver{Id: x.ID, Name: x.Name, Shown: x.Shown}
		if x.Alias != "" {
			r.Alias = &x.Alias
		}
		if x.Number != "" {
			r.Number = &x.Number
		}
		if x.Bank != uuid.Nil {
			r.BankId = &x.Bank
		}
		out.Items = append(out.Items, r)
	}
	return out, err
}

func (d *Door) SaveReceiver(ctx context.Context, r clientapi.SaveReceiverRequestObject) (clientapi.SaveReceiverResponseObject, error) {
	x := inside.Receiver{Name: r.Body.Name, Shown: r.Body.Shown}
	if r.Body.Alias != nil {
		x.Alias = *r.Body.Alias
	}
	if r.Body.Number != nil {
		x.Number = *r.Body.Number
	}
	if r.Body.BankId != nil {
		x.Bank = *r.Body.BankId
	}
	out, err := ask[clientapi.Done](ctx, d, "/names/receiver", nil, from(ctx).proof(), with("receiver", x))
	return clientapi.SaveReceiver200JSONResponse(out), err
}

func (d *Door) RemoveReceiver(ctx context.Context, r clientapi.RemoveReceiverRequestObject) (clientapi.RemoveReceiverResponseObject, error) {
	out, err := ask[clientapi.Done](ctx, d, "/names/receiver", nil, from(ctx).proof(), with("receiver", inside.Receiver{ID: r.Id}), with("remove", true))
	return clientapi.RemoveReceiver200JSONResponse(out), err
}
