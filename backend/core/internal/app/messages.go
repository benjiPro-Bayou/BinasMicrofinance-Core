package app

import (
	"binascore.local/backend/core/internal/bulk"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// eventTypes are what a hook can listen to: every record that is saved.
func eventTypes() []messages.EventType {
	var list []messages.EventType
	for record, text := range organisation.Records() {
		list = append(list, messages.EventType{Type: "organisation." + record + ".saved", Text: text})
	}
	return append(list, messages.EventType{Type: clients.Record + ".saved", Text: "Client"})
}

// door is what the message program may ask.
func (a *App) door(keys *inside.Keys) *inside.Door {
	d := inside.NewDoor(a.institutions, keys, a.log)
	inside.Handle(d, "GET /message-settings", func(ctx context.Context, i *program.Institution, _ *http.Request, _ struct{}) (inside.MessageSettings, error) {
		s, err := a.messages.Settings(ctx, i.Pool)
		if err == nil {
			s.Held, s.Stopped, err = bulk.Held(ctx, i.Pool)
		}
		return s, err
	})
	wrongPlace := inside.Refusal{Status: http.StatusBadRequest, Code: "place_wrong", Message: "this place is not readable"}
	inside.Handle(d, "GET /messages", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) ([]inside.Message, error) {
		after, err := inside.ReadPlace(r.URL.Query().Get("after"))
		if err != nil {
			return nil, wrongPlace
		}
		keys, err := i.Keys(ctx)
		if err != nil {
			return nil, err
		}
		return messages.Outgoing(ctx, i.Pool, keys, after, 200)
	})
	inside.Handle(d, "GET /events", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.Events, error) {
		q := r.URL.Query()
		if q.Get("from") == "now" {
			now, err := events.Now(ctx, i.Pool)
			return inside.Events{Now: inside.PlaceOf(now)}, err
		}
		after, err := inside.ReadPlace(q.Get("after"))
		if err != nil {
			return inside.Events{}, wrongPlace
		}
		types := map[string]bool{}
		for t := range strings.SplitSeq(q.Get("types"), ",") {
			types[t] = true
		}
		list, now, err := events.Page(ctx, i.Pool, after.Cursor(), types, 200)
		page := inside.Events{Now: inside.PlaceOf(now)}
		for _, e := range list {
			page.Items = append(page.Items, inside.PlacedEvent{Place: inside.PlaceOf(e.Cursor), Event: e})
		}
		return page, err
	})
	inside.Handle(d, "POST /codes/{message}/again", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.NewCode, error) {
		id, err := uuid.Parse(r.PathValue("message"))
		if err != nil {
			return inside.NewCode{}, wrongPlace
		}
		return access.CodeAgain(ctx, i, id)
	})
	return d
}

func (a *App) ListMessageKinds(ctx context.Context, _ coreapi.ListMessageKindsRequestObject) (coreapi.ListMessageKindsResponseObject, error) {
	list, err := a.messages.Kinds(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMessageKinds200JSONResponse{Items: list}, nil
}

func (a *App) GetMessageKind(ctx context.Context, r coreapi.GetMessageKindRequestObject) (coreapi.GetMessageKindResponseObject, error) {
	found, err := a.messages.KindFull(ctx, current(ctx).Pool, r.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.GetMessageKind200JSONResponse(found), nil
}

func (a *App) SaveMessageKind(ctx context.Context, r coreapi.SaveMessageKindRequestObject) (coreapi.SaveMessageKindResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.messages.SaveKind(ctx, tx, c, r.Kind, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMessageKind200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetQuietHours(ctx context.Context, _ coreapi.GetQuietHoursRequestObject) (coreapi.GetQuietHoursResponseObject, error) {
	h, err := messages.QuietHours(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetQuietHours200JSONResponse(h), nil
}

func (a *App) SaveQuietHours(ctx context.Context, r coreapi.SaveQuietHoursRequestObject) (coreapi.SaveQuietHoursResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return messages.SaveQuietHours(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveQuietHours200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListDeliveries(ctx context.Context, r coreapi.ListDeliveriesRequestObject) (coreapi.ListDeliveriesResponseObject, error) {
	list, err := a.messages.Deliveries(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListDeliveries200JSONResponse(list), nil
}

func (a *App) CountDeliveries(ctx context.Context, _ coreapi.CountDeliveriesRequestObject) (coreapi.CountDeliveriesResponseObject, error) {
	c, err := a.messages.Today(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.CountDeliveries200JSONResponse(c), nil
}

func (a *App) ListConnections(ctx context.Context, _ coreapi.ListConnectionsRequestObject) (coreapi.ListConnectionsResponseObject, error) {
	list, err := a.messages.Connections(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListConnections200JSONResponse{Items: list}, nil
}

func (a *App) SaveConnection(ctx context.Context, r coreapi.SaveConnectionRequestObject) (coreapi.SaveConnectionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.messages.SaveConnection(ctx, tx, c, r.Connection, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveConnection200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) TestConnection(ctx context.Context, r coreapi.TestConnectionRequestObject) (coreapi.TestConnectionResponseObject, error) {
	in := current(ctx)
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	own, err := me.To(ctx, in)
	if err != nil {
		return nil, err
	}
	tested, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.ConnectionTested, error) {
		return a.messages.Test(ctx, tx, in, c, r.Connection, own, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TestConnection200JSONResponse(tested), nil
}

func (a *App) ListHooks(ctx context.Context, _ coreapi.ListHooksRequestObject) (coreapi.ListHooksResponseObject, error) {
	list, err := a.messages.Hooks(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListHooks200JSONResponse(list), nil
}

func (a *App) SaveHook(ctx context.Context, r coreapi.SaveHookRequestObject) (coreapi.SaveHookResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.messages.SaveHook(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveHook200JSONResponse{SavedJSONResponse: s}, nil
}

func answerOf(v any) (change.Answer, error) {
	body, err := json.Marshal(v)
	return change.Answer{Status: http.StatusOK, Body: body}, err
}
