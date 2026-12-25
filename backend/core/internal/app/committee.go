package app

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/committee"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
)

func (a *App) ListCommitteeMeetings(ctx context.Context, r coreapi.ListCommitteeMeetingsRequestObject) (coreapi.ListCommitteeMeetingsResponseObject, error) {
	out, err := committee.List(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCommitteeMeetings200JSONResponse(out), nil
}

func (a *App) SaveCommitteeMeeting(ctx context.Context, r coreapi.SaveCommitteeMeetingRequestObject) (coreapi.SaveCommitteeMeetingResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.committee.Save(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCommitteeMeeting200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListCommitteeMembers(ctx context.Context, r coreapi.ListCommitteeMembersRequestObject) (coreapi.ListCommitteeMembersResponseObject, error) {
	list, err := a.committee.Members(ctx, current(ctx).Pool, r.Params.Office)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCommitteeMembers200JSONResponse{Items: list}, nil
}
