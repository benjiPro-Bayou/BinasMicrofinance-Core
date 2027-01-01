package app

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/core/internal/wallets"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

func (a *App) GetWallets(ctx context.Context, _ coreapi.GetWalletsRequestObject) (coreapi.GetWalletsResponseObject, error) {
	q := current(ctx).Pool
	out, err := wallets.State(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = wallets.ID(x.Currency)
	}
	waits, err := approvals.Waiting(ctx, q, wallets.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[ids[n]]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.GetWallets200JSONResponse(out), nil
}

func (a *App) ListWalletDays(ctx context.Context, r coreapi.ListWalletDaysRequestObject) (coreapi.ListWalletDaysResponseObject, error) {
	out, err := wallets.Days(ctx, current(ctx).Pool, r.Params.Currency)
	if err != nil {
		return nil, err
	}
	return coreapi.ListWalletDays200JSONResponse(out), nil
}

func (a *App) SaveWalletCover(ctx context.Context, r coreapi.SaveWalletCoverRequestObject) (coreapi.SaveWalletCoverResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return wallets.SaveCover(ctx, tx, c, r.Currency, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveWalletCover200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) MoveWalletMoney(ctx context.Context, r coreapi.MoveWalletMoneyRequestObject) (coreapi.MoveWalletMoneyResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return 1, wallets.Move(ctx, tx, c, r.Currency, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MoveWalletMoney200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) ListPhoneLoans(ctx context.Context, _ coreapi.ListPhoneLoansRequestObject) (coreapi.ListPhoneLoansResponseObject, error) {
	q := current(ctx).Pool
	list, err := phoneloans.List(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, phoneloans.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return coreapi.ListPhoneLoans200JSONResponse{Items: list}, nil
}

func (a *App) SavePhoneLoan(ctx context.Context, r coreapi.SavePhoneLoanRequestObject) (coreapi.SavePhoneLoanResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return phoneloans.Save(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePhoneLoan200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) StopPhoneLoan(ctx context.Context, r coreapi.StopPhoneLoanRequestObject) (coreapi.StopPhoneLoanResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return phoneloans.Stop(ctx, tx, c, r.Id, r.Body.Reason)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StopPhoneLoan200JSONResponse{SavedJSONResponse: done}, nil
}

// advanceStep takes the share of each advance, before late days are counted.
func advanceStep(m *phoneloans.Module) jobs.Step {
	return jobs.Step{Name: "advances", Text: "Pay advances with their share of what came in", Parts: officeParts, Do: m.TakeShares,
		Next: func(ctx context.Context, tx pgx.Tx, date day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
			return phoneloans.Sharing(ctx, tx, date, p.About, after, limit)
		}}
}

// walletDoor is how clients open a wallet and take loans on the phone.
func (a *App) walletDoor(d *inside.Door) {
	mine(a, d, "POST /phones/wallets", func(ctx context.Context, i *program.Institution, client uuid.UUID, _ nothing) (out clientapi.WalletChoices, err error) {
		out.Items = []clientapi.WalletChoice{}
		list, most, err := accounts.WalletChoices(ctx, i.Pool, client)
		if err != nil || len(list) == 0 {
			return out, err
		}
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		mobile, _, _, err := clients.Contact(ctx, i.Pool, k, client)
		if err != nil {
			return out, err
		}
		number := []rune(mobile.Reveal())
		for _, t := range list {
			code, places := t.Currency.Code(), int32(t.Currency.Decimals())
			x := clientapi.WalletChoice{Id: t.Product, Name: t.Name, Currency: code, Phone: "••" + string(number[max(0, len(number)-4):])}
			if t.Description != "" {
				x.Text = &t.Description
			}
			limit := most[code]
			if own := t.Type.BalanceMost; own.IsPositive() && (limit == nil || own.LessThan(*limit)) {
				limit = &own
			}
			if limit != nil {
				x.BalanceMost = ptr(limit.StringFixed(places))
			}
			out.Items = append(out.Items, x)
		}
		return out, nil
	})
	does(a, d, "POST /phones/wallets/open", wallets.Opens, func(in clientapi.WalletOpen) *string { return &in.Pin }, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, in clientapi.WalletOpen) error {
		if err := a.accounts.OpenWallet(ctx, tx, c, in.Id, in.ProductId); err != nil {
			return err
		}
		return aliases.ForWallet(ctx, tx, k, c, in.Id)
	})

	type speaks struct {
		Language string `json:"language"`
	}
	opens(d, "POST /phones/phone-loans", func(ctx context.Context, i *program.Institution, in own[speaks]) (out clientapi.PhoneLoans, err error) {
		client, fresh, err := a.freshClient(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		return phoneloans.Shown(ctx, i.Pool, client, in.In.Language, fresh)
	})
	type asking struct {
		Offer uuid.UUID                   `json:"offer"`
		Ask   clientapi.PhoneLoanQuestion `json:"ask"`
	}
	opens(d, "POST /phones/phone-loans/cost", func(ctx context.Context, i *program.Institution, in own[asking]) (out clientapi.PhoneLoanFacts, err error) {
		client, fresh, err := a.freshClient(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		x := in.In.Ask
		f, terms, share, err := phoneloans.Facts(ctx, i.Pool, k, client, phoneloans.Ask{Offer: in.In.Offer, Account: x.AccountId, Amount: x.Amount, Language: x.Language, Count: x.Count, NewPhone: fresh})
		if err != nil {
			return out, err
		}
		return ofFacts(f, x.Amount, terms, share), nil
	})
	type taking struct {
		Offer uuid.UUID              `json:"offer"`
		Yes   clientapi.PhoneLoanYes `json:"yes"`
	}
	opens(d, "POST /phones/phone-loans/take", func(ctx context.Context, i *program.Institution, in own[taking]) (clientapi.Done, error) {
		fresh, err := a.devices.Fresh(ctx, i, in.Token)
		if err != nil {
			return done, err
		}
		x := in.In.Yes
		return done, orSame(a.devices.Pays(ctx, i, in.Token, given(x.Pin), false, proofOf(x.Proof), []string{x.LoanId.String(), x.Terms}, phoneloans.Takes,
			func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, phone string) (decimal.Decimal, string, error) {
				return a.phoneLoans.Take(ctx, tx, k, c, phoneloans.Ask{Offer: in.In.Offer, Loan: x.LoanId, Account: x.AccountId, Amount: x.Amount, Language: x.Language, Count: x.Count, NewPhone: fresh},
					signedBy(x.Terms, phone, x.Proof))
			}))
	})
	type ending struct {
		about
		PIN string `json:"pin"`
	}
	does(a, d, "POST /phones/loans/give-back", phoneloans.Gives, func(in ending) *string { return &in.PIN }, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in ending) error {
		return a.phoneLoans.GiveBack(ctx, tx, c, in.ID)
	})
}

// signedBy is the yes to a loan. In online banking a code took the place of
// the signature.
func signedBy(terms, phone string, p *clientapi.Proof) phoneloans.Yes {
	proof := proofOf(p)
	return phoneloans.Yes{Terms: terms, Phone: phone, Nonce: proof.Nonce, Signature: append([]byte{}, proof.Signature...)}
}

// freshClient gives who is signed in, and whether the phone is so new that it
// gets no loan.
func (a *App) freshClient(ctx context.Context, i *program.Institution, token string) (client uuid.UUID, fresh bool, err error) {
	if client, _, err = a.devices.Client(ctx, i, token); err != nil {
		return client, false, err
	}
	fresh, err = a.devices.Fresh(ctx, i, token)
	return client, fresh, err
}

func ofFacts(f coreapi.LoanFacts, amount, terms string, share *int) clientapi.PhoneLoanFacts {
	t := f.Terms
	lines := func(list []coreapi.LoanFactsLine) []clientapi.FactLine {
		out := []clientapi.FactLine{}
		for _, l := range list {
			out = append(out, clientapi.FactLine{Name: l.Name, Says: l.Says})
		}
		return out
	}
	return clientapi.PhoneLoanFacts{Terms: terms, Title: f.Title, InLanguage: f.InLanguage, Currency: t.Currency, Amount: shownLike(amount, t.Payout), Payout: t.Payout, Apart: t.Apart, Repaid: t.Repaid,
		Costs: lines(f.Cost), GoodToKnow: lines(f.GoodToKnow), Plan: planOf(t), Share: share}
}

// orSame: the second yes to the same thing is fine and changes nothing.
func orSame(err error) error {
	if errors.Is(err, record.Same) {
		return nil
	}
	return err
}

// shownLike writes an amount with as many places as another one.
func shownLike(amount, other string) string {
	d, err := decimal.NewFromString(amount)
	if err != nil {
		return amount
	}
	_, after, _ := strings.Cut(other, ".")
	return d.StringFixed(int32(len(after)))
}
