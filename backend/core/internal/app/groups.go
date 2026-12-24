package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
)

// aboutGroup are the changes that a group can wait for.
var aboutGroup = []string{clients.Record, groups.Record, "clients.note", "products.extra"}

func (a *App) ListGroups(ctx context.Context, r coreapi.ListGroupsRequestObject) (coreapi.ListGroupsResponseObject, error) {
	i := current(ctx)
	date, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	out, err := groups.List(ctx, i.Pool, date, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListGroups200JSONResponse(out), nil
}

func (a *App) GetGroup(ctx context.Context, r coreapi.GetGroupRequestObject) (coreapi.GetGroupResponseObject, error) {
	i := current(ctx)
	date, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	out, err := groups.Get(ctx, i.Pool, date, r.Id)
	if err != nil {
		return nil, err
	}
	for _, record := range aboutGroup {
		waits, err := approvals.Waiting(ctx, i.Pool, record, []uuid.UUID{r.Id})
		if err != nil {
			return nil, err
		}
		if w, there := waits[r.Id]; there {
			out.Waits = &w
			break
		}
	}
	return coreapi.GetGroup200JSONResponse(out), nil
}

func (a *App) ListGroupMeetings(ctx context.Context, r coreapi.ListGroupMeetingsRequestObject) (coreapi.ListGroupMeetingsResponseObject, error) {
	out, err := groups.ListMeetings(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListGroupMeetings200JSONResponse(out), nil
}

func (a *App) GetGroupMeeting(ctx context.Context, r coreapi.GetGroupMeetingRequestObject) (coreapi.GetGroupMeetingResponseObject, error) {
	out, err := groups.GetMeeting(ctx, current(ctx).Pool, r.Id, r.Day)
	if err != nil {
		return nil, err
	}
	return coreapi.GetGroupMeeting200JSONResponse(out), nil
}

func (a *App) ListMeetings(ctx context.Context, r coreapi.ListMeetingsRequestObject) (coreapi.ListMeetingsResponseObject, error) {
	i := current(ctx)
	date, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	out, err := groups.OnDay(ctx, i.Pool, date, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMeetings200JSONResponse(out), nil
}

func (a *App) SaveGroup(ctx context.Context, r coreapi.SaveGroupRequestObject) (coreapi.SaveGroupResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.groups.Save(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveGroup200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ChangeGroupMembers(ctx context.Context, r coreapi.ChangeGroupMembersRequestObject) (coreapi.ChangeGroupMembersResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.groups.Change(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeGroupMembers200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) MoveGroupMembers(ctx context.Context, r coreapi.MoveGroupMembersRequestObject) (coreapi.MoveGroupMembersResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.groups.Move(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MoveGroupMembers200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveGroupRoles(ctx context.Context, r coreapi.SaveGroupRolesRequestObject) (coreapi.SaveGroupRolesResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.groups.SaveRoles(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveGroupRoles200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveGroupSchedule(ctx context.Context, r coreapi.SaveGroupScheduleRequestObject) (coreapi.SaveGroupScheduleResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.groups.SaveSchedule(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveGroupSchedule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveGroupMeeting(ctx context.Context, r coreapi.SaveGroupMeetingRequestObject) (coreapi.SaveGroupMeetingResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.groups.SaveMeeting(ctx, tx, c, r.Id, r.Day, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveGroupMeeting200JSONResponse{SavedJSONResponse: s}, nil
}
