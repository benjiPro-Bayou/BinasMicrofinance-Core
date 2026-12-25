package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

func (a *App) ListComplaints(ctx context.Context, r coreapi.ListComplaintsRequestObject) (coreapi.ListComplaintsResponseObject, error) {
	q := current(ctx).Pool
	out, err := complaints.List(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, complaints.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListComplaints200JSONResponse(out), nil
}

func (a *App) CountComplaints(ctx context.Context, _ coreapi.CountComplaintsRequestObject) (coreapi.CountComplaintsResponseObject, error) {
	out, err := complaints.Numbers(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CountComplaints200JSONResponse(out), nil
}

func (a *App) ListComplaintPeople(ctx context.Context, r coreapi.ListComplaintPeopleRequestObject) (coreapi.ListComplaintPeopleResponseObject, error) {
	list, err := complaints.People(ctx, current(ctx).Pool, r.Params.Office, r.Params.About)
	if err != nil {
		return nil, err
	}
	return coreapi.ListComplaintPeople200JSONResponse{Items: list}, nil
}

func (a *App) GetComplaintRule(ctx context.Context, _ coreapi.GetComplaintRuleRequestObject) (coreapi.GetComplaintRuleResponseObject, error) {
	out, err := complaints.Rule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetComplaintRule200JSONResponse(out), nil
}

func (a *App) SaveComplaintRule(ctx context.Context, r coreapi.SaveComplaintRuleRequestObject) (coreapi.SaveComplaintRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return complaints.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveComplaintRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetComplaint(ctx context.Context, r coreapi.GetComplaintRequestObject) (coreapi.GetComplaintResponseObject, error) {
	q := current(ctx).Pool
	out, err := complaints.Get(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, q, complaints.Record, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Complaint.Waits = &w
	}
	return coreapi.GetComplaint200JSONResponse(out), nil
}

func (a *App) GetComplaintFile(ctx context.Context, r coreapi.GetComplaintFileRequestObject) (coreapi.GetComplaintFileResponseObject, error) {
	i := current(ctx)
	has, err := complaints.HasFile(ctx, i.Pool, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, record.NotFound
	}
	content, size, err := a.files.Read(ctx, i, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetComplaintFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) TakeComplaint(ctx context.Context, r coreapi.TakeComplaintRequestObject) (coreapi.TakeComplaintResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.complaints.Take(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TakeComplaint200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) PassComplaint(ctx context.Context, r coreapi.PassComplaintRequestObject) (coreapi.PassComplaintResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.complaints.Pass(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PassComplaint200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AnswerComplaint(ctx context.Context, r coreapi.AnswerComplaintRequestObject) (coreapi.AnswerComplaintResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.complaints.Answer(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerComplaint200JSONResponse{SavedJSONResponse: s}, nil
}

// tellComplaints reminds of complaints that nobody answered in time.
func (a *App) tellComplaints(ctx context.Context, i *program.Institution, until time.Time) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	for more := true; more && err == nil && time.Now().Before(until); {
		err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
			more, err = a.complaints.Late(ctx, tx, keys)
			return err
		})
	}
	return err
}
