package app

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/storage"
)

const (
	fileStorage = "file_storage"
	// openFor: a new password for the storage counts after this time.
	openFor = 5 * time.Minute
)

type opened struct {
	places files.Places
	until  time.Time
}

// filePlaces opens the storages for photos and papers, or gives nothing when
// the settings have none.
func (a *App) filePlaces(ctx context.Context, i *program.Institution) (p files.Places, err error) {
	s := i.Config.FileStorage
	if s == nil {
		return p, nil
	}
	if o, there := a.filesAt.Load(i.Code); there && time.Now().Before(o.(opened).until) {
		return o.(opened).places, nil
	}
	if p.Near, err = a.openStorage(ctx, i, fileStorage, s, s.Endpoint); err == nil && s.Copy != "" {
		p.Far, err = a.openStorage(ctx, i, fileStorage, s, s.Copy)
	}
	if err == nil {
		a.filesAt.Store(i.Code, opened{p, time.Now().Add(openFor)})
	}
	return p, err
}

// makeFilePlaces makes the buckets for photos and papers of a new institution.
func (a *App) makeFilePlaces(ctx context.Context, i *program.Institution) error {
	p, err := a.filePlaces(ctx, i)
	for _, b := range []*storage.Bucket{p.Near, p.Far} {
		if err == nil && b != nil {
			err = b.Make(ctx)
		}
	}
	return err
}

// CopyFiles looks at all photos and papers again, after one of the two
// storages was lost. The work in the background does the copies.
func (a *App) CopyFiles(ctx context.Context, code string) (int64, error) {
	i, known := a.institutions.ByCode(code)
	if !known {
		return 0, errUnknown(code)
	}
	return files.CopyAgain(ctx, i)
}

func (a *App) UploadFile(ctx context.Context, r coreapi.UploadFileRequestObject) (coreapi.UploadFileResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	f, err := a.files.Upload(ctx, current(ctx), me.ID, r.Params.Name, r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.UploadFile200JSONResponse(f), nil
}

func (a *App) GetOwnFile(ctx context.Context, r coreapi.GetOwnFileRequestObject) (coreapi.GetOwnFileResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	content, size, err := a.files.Own(ctx, current(ctx), me.ID, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetOwnFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

// GetRequestFile shows a checker the photos and papers of a request. The
// trail keeps who looked.
func (a *App) GetRequestFile(ctx context.Context, r coreapi.GetRequestFileRequestObject) (coreapi.GetRequestFileResponseObject, error) {
	i := current(ctx)
	out, err := a.approvals.Read(ctx, i, r.Id)
	if err != nil {
		return nil, err
	}
	if out.Files == nil || !slices.ContainsFunc(*out.Files, func(f coreapi.File) bool { return f.Id == r.File }) {
		return nil, record.NotFound
	}
	office := uuid.Nil
	if out.Request.Office != nil {
		office = out.Request.Office.Id
	}
	if err := noted(ctx, i, "approvals.request.view", audit.Line{Record: "approvals.request", ID: r.Id, Office: office, New: map[string]any{"name": out.Request.Number, "action": out.Request.Action, "file": r.File}}); err != nil {
		return nil, err
	}
	content, size, err := a.files.Read(ctx, i, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetRequestFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

// noted keeps in the trail that the one who asks looked at something.
func noted(ctx context.Context, i *program.Institution, name action.Name, l audit.Line) error {
	me, err := access.Asks(ctx)
	if err != nil {
		return err
	}
	return audit.Noted(ctx, i.Pool, audit.Look, name, me.Actor(), l)
}

func (a *App) ListDrafts(ctx context.Context, r coreapi.ListDraftsRequestObject) (coreapi.ListDraftsResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := approvals.Drafts(ctx, current(ctx).Pool, me.ID, r.Params.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.ListDrafts200JSONResponse(out), nil
}

func (a *App) GetDraft(ctx context.Context, r coreapi.GetDraftRequestObject) (coreapi.GetDraftResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := approvals.Draft(ctx, current(ctx), me.ID, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetDraft200JSONResponse(out), nil
}

func (a *App) SaveDraft(ctx context.Context, r coreapi.SaveDraftRequestObject) (coreapi.SaveDraftResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := approvals.SaveDraft(ctx, current(ctx), me.ID, r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.SaveDraft200JSONResponse(out), nil
}

func (a *App) RemoveDraft(ctx context.Context, r coreapi.RemoveDraftRequestObject) (coreapi.RemoveDraftResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	if err := approvals.RemoveDraft(ctx, current(ctx).Pool, me.ID, r.Id); err != nil {
		return nil, err
	}
	return coreapi.RemoveDraft200JSONResponse(isDone), nil
}
