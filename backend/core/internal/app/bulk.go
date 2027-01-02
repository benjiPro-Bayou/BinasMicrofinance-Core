package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/bulk"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/program"
)

// runBulk hands messages to many clients over, a few each second, plans what
// goes out by itself and asks what became of them. It is apart from all other
// messages, so those never wait for it.
func (a *App) runBulk(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(time.Second)
	defer every.Stop()
	var planned, counted time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		var err error
		if time.Since(planned) > 20*time.Second {
			if err = bulk.Plan(ctx, i, time.Now()); err == nil {
				planned = time.Now()
			}
		}
		if err == nil {
			_, err = a.bulk.HandOver(ctx, i)
		}
		if err == nil && time.Since(counted) > 5*time.Second {
			if err = a.bulk.CountResults(ctx, i); err == nil {
				counted = time.Now()
			}
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("messages to many clients do not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Second):
			}
		}
	}
}

func (a *App) ListBulkMessages(ctx context.Context, _ coreapi.ListBulkMessagesRequestObject) (coreapi.ListBulkMessagesResponseObject, error) {
	q := current(ctx).Pool
	list, err := bulk.List(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, bulk.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	languages, err := messages.Choices(ctx, q)
	if err != nil {
		return nil, err
	}
	return coreapi.ListBulkMessages200JSONResponse{Items: list, Languages: languages}, nil
}

func (a *App) CountBulkMessage(ctx context.Context, r coreapi.CountBulkMessageRequestObject) (coreapi.CountBulkMessageResponseObject, error) {
	out, err := bulk.Count(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CountBulkMessage200JSONResponse(out), nil
}

// TestBulkMessage sends the text to who asks, so a false one is never tried
// on a client.
func (a *App) TestBulkMessage(ctx context.Context, r coreapi.TestBulkMessageRequestObject) (coreapi.TestBulkMessageResponseObject, error) {
	in := current(ctx)
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	own, err := me.To(ctx, in)
	if err != nil {
		return nil, err
	}
	name, test, err := bulk.Test(*r.Body)
	if err != nil {
		return nil, err
	}
	tested, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.ConnectionTested, error) {
		return a.messages.Test(ctx, tx, in, c, name, own, test)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TestBulkMessage200JSONResponse(tested), nil
}

func (a *App) SendBulkMessage(ctx context.Context, r coreapi.SendBulkMessageRequestObject) (coreapi.SendBulkMessageResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return bulk.Send(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SendBulkMessage200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) HoldBulkMessage(ctx context.Context, r coreapi.HoldBulkMessageRequestObject) (coreapi.HoldBulkMessageResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return bulk.Hold(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.HoldBulkMessage200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) ResumeBulkMessage(ctx context.Context, r coreapi.ResumeBulkMessageRequestObject) (coreapi.ResumeBulkMessageResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return bulk.Resume(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ResumeBulkMessage200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) ListAutomaticMessages(ctx context.Context, _ coreapi.ListAutomaticMessagesRequestObject) (coreapi.ListAutomaticMessagesResponseObject, error) {
	q := current(ctx).Pool
	list, err := bulk.Automatic(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, bulk.RecordAutomatic, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	languages, err := messages.Choices(ctx, q)
	if err != nil {
		return nil, err
	}
	return coreapi.ListAutomaticMessages200JSONResponse{Items: list, Languages: languages}, nil
}

func (a *App) SaveAutomaticMessage(ctx context.Context, r coreapi.SaveAutomaticMessageRequestObject) (coreapi.SaveAutomaticMessageResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return bulk.SaveAutomatic(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAutomaticMessage200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) StopAutomaticMessage(ctx context.Context, r coreapi.StopAutomaticMessageRequestObject) (coreapi.StopAutomaticMessageResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return bulk.StopAutomatic(ctx, tx, c, r.Id, r.Body.Reason)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StopAutomaticMessage200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) GetBulkRule(ctx context.Context, _ coreapi.GetBulkRuleRequestObject) (coreapi.GetBulkRuleResponseObject, error) {
	rule, err := bulk.Rule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetBulkRule200JSONResponse(rule), nil
}

func (a *App) SaveBulkRule(ctx context.Context, r coreapi.SaveBulkRuleRequestObject) (coreapi.SaveBulkRuleResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return bulk.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveBulkRule200JSONResponse{SavedJSONResponse: done}, nil
}
