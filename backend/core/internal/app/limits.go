package app

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/limits"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/monitoring"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// joinLimits gives the limits what they need of other modules, and puts them
// in front of every payment.
func (a *App) joinLimits() {
	a.limits.Who, a.limits.Works = approvals.Made, access.OpenNow
	a.limits.Texts = func(ctx context.Context, q database.Querier, kind string) ([]coreapi.BlockText, error) {
		list, err := a.messages.Texts(ctx, q, kind)
		out := make([]coreapi.BlockText, len(list))
		for n, t := range list {
			out[n] = coreapi.BlockText{Language: t.Language, Text: t.Body}
		}
		return out, err
	}
	a.limits.TellClient = a.tellClient
	a.limits.TellStaff = a.access.TellAt
	a.limits.Join(&a.clients, &a.accounts)
}

// tellClient sends a message to a client in the own language and keeps it in the
// inbox of the app. Who has no phone hears it at the branch.
func (a *App) tellClient(ctx context.Context, tx pgx.Tx, keys *personal.Keys, client uuid.UUID, kind string, values func(string) map[string]string) (bool, error) {
	phone, email, language, err := clients.Contact(ctx, tx, keys, client)
	if err != nil {
		return false, err
	}
	words := values(language)
	if !a.messages.Code(kind) {
		if err := a.messages.Keep(ctx, tx, keys, client, language, kind, words); err != nil {
			return false, err
		}
	}
	if phone.Reveal() == "" {
		return false, nil
	}
	to := messages.To{Phone: phone, Email: email, Language: language}
	if !a.messages.MustGo(kind) {
		ways, err := messages.WaysOf(ctx, tx, client)
		if err != nil {
			return false, err
		}
		if !ways.SMS {
			to.Phone = personal.New("")
		}
		if !ways.Email {
			to.Email = personal.New("")
		}
		if to.Phone.Reveal() == "" && to.Email.Reveal() == "" {
			return true, nil // it is in the app
		}
	}
	_, err = a.messages.Send(ctx, tx, keys, kind, to, words)
	return true, err
}

// stopped keeps a payment that a limit or a block stopped. Its own transaction
// is undone, so it is written on its own.
func (a *App) stopped(ctx context.Context, i *program.Institution, why error) error {
	me, err := access.Asks(ctx)
	if err != nil {
		return why
	}
	if _, err := limits.Keep(ctx, i.Pool, why, &me.ID); err != nil {
		return errors.Join(err, why)
	}
	if _, err := monitoring.KeepHold(ctx, i.Pool, why, &me.ID); err != nil {
		return errors.Join(err, why)
	}
	return why
}

// runLimits sends what clients and branches hear about limits and blocks, and
// reminds of late complaints.
func (a *App) runLimits(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(3 * time.Second)
	defer every.Stop()
	var reminded time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		err := a.tellLimits(ctx, i, time.Now().Add(10*time.Second))
		if err == nil && time.Since(reminded) > time.Minute {
			if err = errors.Join(a.remindLimits(ctx, i), a.tellComplaints(ctx, i, time.Now().Add(10*time.Second))); err == nil {
				reminded = time.Now()
			}
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("the messages about limits and complaints did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Second):
			}
		}
	}
}

func (a *App) tellLimits(ctx context.Context, i *program.Institution, until time.Time) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	for more := true; more && err == nil && time.Now().Before(until); {
		err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
			more, err = a.limits.Tell(ctx, tx, keys)
			return err
		})
	}
	return err
}

func (a *App) remindLimits(ctx context.Context, i *program.Institution) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return a.limits.Remind(ctx, tx, keys) })
}

// aLimitFile gives a paper. The trail keeps who opened it.
func (a *App) aLimitFile(ctx context.Context, may action.Name, kind string, id, file uuid.UUID) (content io.Reader, size int64, err error) {
	i := current(ctx)
	name, office, err := limits.HasFile(ctx, i.Pool, kind, id, file)
	if err != nil {
		return nil, 0, err
	}
	l := audit.Line{Record: kind, ID: id, Office: office, New: map[string]any{"name": name, "file": file}}
	if err := noted(ctx, i, may, l); err != nil {
		return nil, 0, err
	}
	return a.files.Read(ctx, i, file)
}

func (a *App) ListOfficeLimits(ctx context.Context, r coreapi.ListOfficeLimitsRequestObject) (coreapi.ListOfficeLimitsResponseObject, error) {
	out, err := a.limits.Limits(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListOfficeLimits200JSONResponse(out), nil
}

func (a *App) CountLimits(ctx context.Context, r coreapi.CountLimitsRequestObject) (coreapi.CountLimitsResponseObject, error) {
	out, err := a.limits.Numbers(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CountLimits200JSONResponse(out), nil
}

func (a *App) CheckOfficeLimit(ctx context.Context, r coreapi.CheckOfficeLimitRequestObject) (coreapi.CheckOfficeLimitResponseObject, error) {
	var out coreapi.CheckOfficeLimit200JSONResponse
	err := pgx.BeginTxFunc(ctx, current(ctx).Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		got, err := a.limits.CheckLimit(ctx, tx, *r.Body)
		out = coreapi.CheckOfficeLimit200JSONResponse(got)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) GetOfficeLimit(ctx context.Context, r coreapi.GetOfficeLimitRequestObject) (coreapi.GetOfficeLimitResponseObject, error) {
	out, err := a.limits.Limit(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetOfficeLimit200JSONResponse(out), nil
}

func (a *App) SaveOfficeLimit(ctx context.Context, r coreapi.SaveOfficeLimitRequestObject) (coreapi.SaveOfficeLimitResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.limits.SaveLimit(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveOfficeLimit200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndOfficeLimit(ctx context.Context, r coreapi.EndOfficeLimitRequestObject) (coreapi.EndOfficeLimitResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.limits.EndLimit(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndOfficeLimit200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListNationalLimits(ctx context.Context, r coreapi.ListNationalLimitsRequestObject) (coreapi.ListNationalLimitsResponseObject, error) {
	out, err := a.limits.Nationals(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListNationalLimits200JSONResponse(out), nil
}

func (a *App) SaveNationalLimit(ctx context.Context, r coreapi.SaveNationalLimitRequestObject) (coreapi.SaveNationalLimitResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.limits.SaveNational(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveNationalLimit200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetNationalLimitFile(ctx context.Context, r coreapi.GetNationalLimitFileRequestObject) (coreapi.GetNationalLimitFileResponseObject, error) {
	content, size, err := a.aLimitFile(ctx, "limits.national.view", limits.NationalRecord, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetNationalLimitFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) ListSpecialLimits(ctx context.Context, r coreapi.ListSpecialLimitsRequestObject) (coreapi.ListSpecialLimitsResponseObject, error) {
	out, err := a.limits.Specials(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSpecialLimits200JSONResponse(out), nil
}

func (a *App) SaveSpecialLimit(ctx context.Context, r coreapi.SaveSpecialLimitRequestObject) (coreapi.SaveSpecialLimitResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.limits.SaveSpecial(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveSpecialLimit200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) StopSpecialLimit(ctx context.Context, r coreapi.StopSpecialLimitRequestObject) (coreapi.StopSpecialLimitResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.limits.StopSpecial(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StopSpecialLimit200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetSpecialLimitFile(ctx context.Context, r coreapi.GetSpecialLimitFileRequestObject) (coreapi.GetSpecialLimitFileResponseObject, error) {
	content, size, err := a.aLimitFile(ctx, "limits.special.view", limits.SpecialRecord, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSpecialLimitFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) ListLimitExceptions(ctx context.Context, r coreapi.ListLimitExceptionsRequestObject) (coreapi.ListLimitExceptionsResponseObject, error) {
	out, err := a.limits.Onces(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLimitExceptions200JSONResponse(out), nil
}

func (a *App) SaveLimitException(ctx context.Context, r coreapi.SaveLimitExceptionRequestObject) (coreapi.SaveLimitExceptionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.limits.SaveOnce(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLimitException200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLimitExceptionFile(ctx context.Context, r coreapi.GetLimitExceptionFileRequestObject) (coreapi.GetLimitExceptionFileResponseObject, error) {
	content, size, err := a.aLimitFile(ctx, "limits.exception.view", limits.ExceptionRecord, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLimitExceptionFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) ListClientBlocks(ctx context.Context, r coreapi.ListClientBlocksRequestObject) (coreapi.ListClientBlocksResponseObject, error) {
	out, err := a.limits.Blocks(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListClientBlocks200JSONResponse(out), nil
}

func (a *App) CheckClientBlock(ctx context.Context, r coreapi.CheckClientBlockRequestObject) (coreapi.CheckClientBlockResponseObject, error) {
	var out coreapi.CheckClientBlock200JSONResponse
	err := pgx.BeginTxFunc(ctx, current(ctx).Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		got, err := a.limits.CheckBlock(ctx, tx, *r.Body)
		out = coreapi.CheckClientBlock200JSONResponse(got)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) GetClientBlock(ctx context.Context, r coreapi.GetClientBlockRequestObject) (coreapi.GetClientBlockResponseObject, error) {
	out, err := a.limits.Block(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientBlock200JSONResponse(out), nil
}

func (a *App) SaveClientBlock(ctx context.Context, r coreapi.SaveClientBlockRequestObject) (coreapi.SaveClientBlockResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.limits.SaveBlock(ctx, tx, k, c, r.Id, *r.Body, false)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) StartUrgentBlock(ctx context.Context, r coreapi.StartUrgentBlockRequestObject) (coreapi.StartUrgentBlockResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.limits.SaveBlock(ctx, tx, k, c, r.Id, *r.Body, true)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StartUrgentBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ChangeClientBlock(ctx context.Context, r coreapi.ChangeClientBlockRequestObject) (coreapi.ChangeClientBlockResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.limits.ChangeBlock(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeClientBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetBlockRules(ctx context.Context, r coreapi.GetBlockRulesRequestObject) (coreapi.GetBlockRulesResponseObject, error) {
	out, err := limits.Rules(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetBlockRules200JSONResponse(out), nil
}

func (a *App) SaveBlockRules(ctx context.Context, r coreapi.SaveBlockRulesRequestObject) (coreapi.SaveBlockRulesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return limits.SaveRules(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveBlockRules200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListStoppedPayments(ctx context.Context, r coreapi.ListStoppedPaymentsRequestObject) (coreapi.ListStoppedPaymentsResponseObject, error) {
	out, err := a.limits.Stopped(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListStoppedPayments200JSONResponse(out), nil
}

func (a *App) GetClientLimits(ctx context.Context, r coreapi.GetClientLimitsRequestObject) (coreapi.GetClientLimitsResponseObject, error) {
	out, err := a.limits.Of(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientLimits200JSONResponse(out), nil
}

func (a *App) TryLimits(ctx context.Context, r coreapi.TryLimitsRequestObject) (coreapi.TryLimitsResponseObject, error) {
	out, err := a.limits.Try(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryLimits200JSONResponse(out), nil
}
