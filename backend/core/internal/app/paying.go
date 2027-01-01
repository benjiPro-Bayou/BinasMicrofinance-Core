package app

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/paying"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// payDoor is how clients pay by themselves.
func (a *App) payDoor(d *inside.Door) {
	type speaks struct {
		Language string `json:"language"`
	}
	opens(d, "POST /phones/pay/places", func(ctx context.Context, i *program.Institution, in own[speaks]) (out clientapi.PayPlaces, err error) {
		channel, _, err := a.channel(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		return payPlaces(ctx, i, channel, in.In.Language)
	})
	mine(a, d, "POST /phones/pay/find", func(ctx context.Context, i *program.Institution, client uuid.UUID, in clientapi.ReceiverQuestion) (out clientapi.Receiver, err error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		if len([]rune(in.Value)) < 3 || len(in.Value) > 200 {
			return out, aliases.ErrUnknown
		}
		f, err := a.payments.FindAlias(ctx, i, k, change.Actor{Kind: change.Client, ID: client}, coreapi.AliasSearch{Value: in.Value, Currency: in.Currency})
		out = clientapi.Receiver{Id: f.Id, Shown: f.Shown, Name: f.Name, Here: f.Here, Payer: f.Payer}
		if f.Bank != nil {
			out.Bank = &f.Bank.Name
		}
		return out, err
	})
	opens(d, "POST /phones/pay/ask", func(ctx context.Context, i *program.Institution, in own[clientapi.PayAsked]) (out clientapi.PayQuestion, err error) {
		channel, client, err := a.channel(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		return a.paying.Ask(reach.Without(ctx), i, k, client, channel, in.In)
	})
	opens(d, "POST /phones/pay/make", func(ctx context.Context, i *program.Institution, in own[clientapi.PayYes]) (out clientapi.Receipt, err error) {
		yes := in.In
		signs := []string{yes.Id.String(), yes.Total}
		if yes.Later != nil {
			signs = append(signs, yes.Later.LoanId.String(), yes.Later.Terms)
		}
		fresh, err := a.devices.Fresh(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		channel, client, err := a.channel(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		stays, err := a.paying.Stays(ctx, i.Pool, client, yes.Id)
		if err != nil {
			return out, err
		}
		err = a.devices.Pays(ctx, i, in.Token, given(yes.Pin), stays, proofOf(yes.Proof), signs, paying.Makes,
			func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, phone string) (decimal.Decimal, string, error) {
				return a.paying.Pay(ctx, tx, k, c, channel, yes, phone, fresh)
			})
		if err != nil && !errors.Is(err, record.Same) {
			return out, err
		}
		return a.receipt(reach.Without(ctx), i, client, about{yes.Id})
	})
	mine(a, d, "POST /phones/pay/one", a.receipt)
	// The client program knows the budgets. The core hears only that one of them reached a level.
	type level struct {
		Full bool `json:"full"`
	}
	mine(a, d, "POST /phones/budget", func(ctx context.Context, i *program.Institution, client uuid.UUID, in level) (clientapi.Done, error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return done, err
		}
		kind := paying.BudgetNear
		if in.Full {
			kind = paying.BudgetFull
		}
		return done, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			_, err := a.tellClient(ctx, tx, k, client, kind, func(string) map[string]string { return map[string]string{} })
			return err
		})
	})
	type month struct {
		Month string `json:"month"`
	}
	mine(a, d, "POST /phones/pay/month", func(ctx context.Context, i *program.Institution, client uuid.UUID, in month) (out clientapi.Payments, err error) {
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		return a.paying.Month(ctx, i.Pool, k, client, in.Month)
	})
}

// channel says where who is signed in came from, and who it is.
func (a *App) channel(ctx context.Context, i *program.Institution, token string) (coreapi.PayChannel, uuid.UUID, error) {
	client, _, err := a.devices.Client(ctx, i, token)
	if err != nil {
		return "", client, err
	}
	web, err := a.devices.IsWeb(ctx, i, token)
	if web {
		return coreapi.ChannelWeb, client, err
	}
	return coreapi.ChannelApp, client, err
}

func given(pin *clientapi.PIN) string {
	if pin == nil {
		return ""
	}
	return *pin
}

func proofOf(p *clientapi.Proof) inside.PhoneProof {
	if p == nil {
		return inside.PhoneProof{}
	}
	return inside.PhoneProof{Nonce: p.Nonce, Signature: p.Signature}
}

func (a *App) receipt(ctx context.Context, i *program.Institution, client uuid.UUID, in about) (out clientapi.Receipt, err error) {
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	return a.paying.One(ctx, i.Pool, k, client, in.ID)
}

// payPlaces are the banks and billers of a channel, in the words of the client.
func payPlaces(ctx context.Context, i *program.Institution, channel coreapi.PayChannel, language string) (out clientapi.PayPlaces, err error) {
	out = clientapi.PayPlaces{Banks: []clientapi.PayBank{}, Billers: []clientapi.PayBiller{}}
	banks, err := partners.Banks(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	for _, b := range banks {
		if b.Active {
			out.Banks = append(out.Banks, clientapi.PayBank{Id: b.Id, Name: b.Name, Kind: string(b.Kind)})
		}
	}
	_, main, _, err := organisation.Languages(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	words := func(t coreapi.MenuTexts) string {
		if text := t[language]; text != "" {
			return text
		}
		return t[main]
	}
	all, err := payments.Billers(ctx, i.Pool, channel)
	for _, b := range all.Items {
		x := clientapi.PayBiller{Id: b.Id, Name: b.Name, NumberName: b.NumberName, Currency: b.Currency, Finds: b.Arrives != coreapi.BillerArrives(coreapi.BillsNone), Least: b.Least, Most: b.Most, Forms: []clientapi.PayForm{}}
		for _, f := range b.Forms {
			form := clientapi.PayForm{Id: f.Id, Title: words(f.Titles), Fields: []clientapi.PayField{}}
			for _, e := range f.Fields {
				if e.Fixed != nil || e.Found != nil { // nobody fills these in
					continue
				}
				y := clientapi.PayField{Key: e.Key, Kind: string(e.Kind), Label: words(e.Labels), Needed: e.Needed, Least: e.Least, Most: e.Most, Choices: []clientapi.PayChoice{}}
				if e.Help != nil {
					if text := words(*e.Help); text != "" {
						y.Help = &text
					}
				}
				if e.Choices != nil {
					for _, c := range *e.Choices {
						y.Choices = append(y.Choices, clientapi.PayChoice{Value: c.Value, Label: words(c.Labels)})
					}
				}
				form.Fields = append(form.Fields, y)
			}
			x.Forms = append(x.Forms, form)
		}
		out.Billers = append(out.Billers, x)
	}
	return out, err
}
