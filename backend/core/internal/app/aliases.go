package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

// runAliases tells the national list what changed, and compares it a few
// aliases at a time.
func (a *App) runAliases(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(5 * time.Second)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		told, err := a.payments.TellList(ctx, i)
		if err == nil && told == 0 {
			_, err = a.payments.CompareList(ctx, i)
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("the national list of aliases was not told", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
	}
}

func (a *App) GetAliasRule(ctx context.Context, _ coreapi.GetAliasRuleRequestObject) (coreapi.GetAliasRuleResponseObject, error) {
	out, err := aliases.Rule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetAliasRule200JSONResponse(out), nil
}

func (a *App) SaveAliasRule(ctx context.Context, r coreapi.SaveAliasRuleRequestObject) (coreapi.SaveAliasRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return aliases.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAliasRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetAliasList(ctx context.Context, _ coreapi.GetAliasListRequestObject) (coreapi.GetAliasListResponseObject, error) {
	out, err := aliases.ListState(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetAliasList200JSONResponse(out), nil
}

func (a *App) SearchAlias(ctx context.Context, r coreapi.SearchAliasRequestObject) (coreapi.SearchAliasResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.payments.FindAlias(ctx, i, keys, me.Actor(), *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.SearchAlias200JSONResponse(out), nil
}

func aliasesWait(ctx context.Context, q database.Querier, list []coreapi.Alias) error {
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, aliases.Record, ids)
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return err
}

func (a *App) ListAliases(ctx context.Context, r coreapi.ListAliasesRequestObject) (coreapi.ListAliasesResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := aliases.List(ctx, i.Pool, keys, r.Params)
	if err == nil {
		err = aliasesWait(ctx, i.Pool, out.Items)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListAliases200JSONResponse(out), nil
}

func (a *App) GetAlias(ctx context.Context, r coreapi.GetAliasRequestObject) (coreapi.GetAliasResponseObject, error) {
	q := current(ctx).Pool
	out, err := aliases.Get(ctx, q, r.Id)
	if err == nil {
		out.Alias.Waits, err = waitsFor(ctx, q, r.Id, aliases.Record)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetAlias200JSONResponse(out), nil
}

func (a *App) SaveAlias(ctx context.Context, r coreapi.SaveAliasRequestObject) (coreapi.SaveAliasResponseObject, error) {
	s, err := a.phoneSaved(ctx, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return aliases.Save(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAlias200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SetAliasState(ctx context.Context, r coreapi.SetAliasStateRequestObject) (coreapi.SetAliasStateResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return aliases.SetState(ctx, tx, c, r.Id, *r.Body, nil)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SetAliasState200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListAliasAgain(ctx context.Context, r coreapi.ListAliasAgainRequestObject) (coreapi.ListAliasAgainResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return aliases.Again(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ListAliasAgain200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SendAliasCode(ctx context.Context, r coreapi.SendAliasCodeRequestObject) (coreapi.SendAliasCodeResponseObject, error) {
	out, err := a.aliases.SendCode(ctx, current(ctx), r.Id, nil)
	if err != nil {
		return nil, err
	}
	return coreapi.SendAliasCode200JSONResponse(out), nil
}

func (a *App) ProveAlias(ctx context.Context, r coreapi.ProveAliasRequestObject) (coreapi.ProveAliasResponseObject, error) {
	if err := aliases.Prove(ctx, current(ctx), r.Id, nil, r.Body.Code); err != nil {
		return nil, err
	}
	return coreapi.ProveAlias200JSONResponse(isDone), nil
}

func (a *App) ListExtraNumbers(ctx context.Context, r coreapi.ListExtraNumbersRequestObject) (coreapi.ListExtraNumbersResponseObject, error) {
	out, err := aliases.Extras(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListExtraNumbers200JSONResponse(out), nil
}

func (a *App) AddExtraNumbers(ctx context.Context, r coreapi.AddExtraNumbersRequestObject) (coreapi.AddExtraNumbersResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return aliases.AddExtras(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddExtraNumbers200JSONResponse(d), nil
}

func (a *App) SaveExtraNumber(ctx context.Context, r coreapi.SaveExtraNumberRequestObject) (coreapi.SaveExtraNumberResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return aliases.SaveExtra(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveExtraNumber200JSONResponse{SavedJSONResponse: s}, nil
}

// aliasDoor is what clients do themselves with aliases and private names.
func (a *App) aliasDoor(d *inside.Door) {
	opens(d, "POST /phones/aliases", func(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out coreapi.AliasList, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		most := 200
		return aliases.List(reach.Without(ctx), i.Pool, nil, coreapi.ListAliasesParams{Client: &client, Limit: &most})
	})
	opens(d, "POST /phones/aliases/save", func(ctx context.Context, i *program.Institution, in inside.OwnAlias) (out inside.PhoneDone, err error) {
		err = a.devices.Changes(ctx, i, in.Token, &in.PIN, aliases.OwnSave, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
			x := coreapi.AliasInput{Version: in.Version, ClientId: c.Actor.ID, Kind: coreapi.AliasKind(in.Kind), Accounts: in.Accounts, Wide: in.Wide}
			if in.Value != "" {
				x.Value = &in.Value
			}
			if !x.Kind.Valid() || len(x.Accounts) == 0 {
				return inside.Refusal{Status: 400, Code: "field_missing", Message: "an alias needs a kind and an account"}
			}
			_, err := aliases.Save(ctx, tx, k, c, in.ID, x)
			return err
		})
		return inside.PhoneDone{Done: err == nil}, err
	})
	opens(d, "POST /phones/aliases/state", func(ctx context.Context, i *program.Institution, in inside.OwnAliasStep) (out inside.PhoneDone, err error) {
		pin := &in.PIN
		if in.State != string(coreapi.AliasToActive) { // to stop is easy
			pin = nil
		}
		err = a.devices.Changes(ctx, i, in.Token, pin, aliases.OwnSave, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record) error {
			to := coreapi.AliasStateInputState(in.State)
			if !to.Valid() {
				return inside.Refusal{Status: 400, Code: "field_wrong", Message: "there is no such state"}
			}
			_, err := aliases.SetState(ctx, tx, c, in.ID, coreapi.AliasStateInput{Version: in.Version, State: to, Reason: "the client asked for it"}, &c.Actor.ID)
			return err
		})
		return inside.PhoneDone{Done: err == nil}, err
	})
	opens(d, "POST /phones/aliases/code", func(ctx context.Context, i *program.Institution, in inside.OwnAliasStep) (out coreapi.AliasCodeSent, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		return a.aliases.SendCode(reach.Without(ctx), i, in.ID, &client)
	})
	opens(d, "POST /phones/aliases/proof", func(ctx context.Context, i *program.Institution, in inside.OwnAliasStep) (out inside.PhoneDone, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err == nil {
			err = aliases.Prove(reach.Without(ctx), i, in.ID, &client, in.Code)
		}
		return inside.PhoneDone{Done: err == nil}, err
	})
	opens(d, "POST /phones/aliases/search", func(ctx context.Context, i *program.Institution, in inside.OwnSearch) (out coreapi.AliasFound, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		keys, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		if len([]rune(in.Value)) < 3 || len(in.Value) > 200 {
			return out, aliases.ErrUnknown
		}
		return a.payments.FindAlias(ctx, i, keys, change.Actor{Kind: change.Client, ID: client}, coreapi.AliasSearch{Value: in.Value, Currency: in.Currency})
	})
	opens(d, "POST /phones/names", func(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.OwnNames, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		keys, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		return aliases.Own(ctx, i.Pool, keys, client)
	})
	opens(d, "POST /phones/names/account", func(ctx context.Context, i *program.Institution, in inside.OwnName) (out inside.PhoneDone, err error) {
		err = a.privately(ctx, i, in.Token, func(tx pgx.Tx, k *personal.Keys, client uuid.UUID) error {
			return aliases.NameAccount(ctx, tx, k, client, in.Account, in.Name)
		})
		return inside.PhoneDone{Done: err == nil}, err
	})
	opens(d, "POST /phones/names/receiver", func(ctx context.Context, i *program.Institution, in inside.OwnReceiver) (out inside.PhoneDone, err error) {
		err = a.privately(ctx, i, in.Token, func(tx pgx.Tx, k *personal.Keys, client uuid.UUID) error {
			if in.Remove {
				return aliases.RemoveReceiver(ctx, tx, client, in.Receiver.ID)
			}
			_, err := aliases.SaveReceiver(ctx, tx, k, client, in.Receiver)
			return err
		})
		return inside.PhoneDone{Done: err == nil}, err
	})
}

// privately saves what only the client sees. The trail has no line about it,
// because everybody who reads the trail would see that there is something.
func (a *App) privately(ctx context.Context, i *program.Institution, token string, work func(tx pgx.Tx, k *personal.Keys, client uuid.UUID) error) error {
	client, _, err := a.devices.Client(ctx, i, token)
	if err != nil {
		return err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return work(tx, keys, client) })
}
