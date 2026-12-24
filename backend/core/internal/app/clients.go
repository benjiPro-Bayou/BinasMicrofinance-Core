package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// sealedSave is save for a record with sealed values.
func sealedSave(ctx context.Context, a *App, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error)) (coreapi.SavedJSONResponse, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return coreapi.SavedJSONResponse{}, err
	}
	return save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) { return work(ctx, tx, keys, c) })
}

// today gives the keys and the business date, for a look at clients.
func today(ctx context.Context) (*program.Institution, *personal.Keys, day.Date, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return i, nil, day.Date{}, err
	}
	date, err := organisation.BusinessDate(ctx, i.Pool)
	return i, keys, date, err
}

func (a *App) ListClients(ctx context.Context, r coreapi.ListClientsRequestObject) (coreapi.ListClientsResponseObject, error) {
	i, keys, date, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, err := clients.List(ctx, i.Pool, keys, date, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListClients200JSONResponse(out), nil
}

func (a *App) GetClientSummary(ctx context.Context, r coreapi.GetClientSummaryRequestObject) (coreapi.GetClientSummaryResponseObject, error) {
	i, _, date, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, err := clients.Summary(ctx, i.Pool, date, r.Params.Below)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientSummary200JSONResponse(out), nil
}

func (a *App) CheckClient(ctx context.Context, r coreapi.CheckClientRequestObject) (coreapi.CheckClientResponseObject, error) {
	i, keys, date, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, err := clients.Check(ctx, i.Pool, keys, date, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CheckClient200JSONResponse(out), nil
}

func (a *App) GetClientForm(ctx context.Context, r coreapi.GetClientFormRequestObject) (coreapi.GetClientFormResponseObject, error) {
	i, keys, date, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, err := clients.Form(ctx, i.Pool, keys, date, r.Params.Office)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientForm200JSONResponse(out), nil
}

// aboutClient are the changes that a client can wait for.
var aboutClient = []string{clients.Record, "clients.paper", "clients.note", "products.extra"}

func (a *App) GetClient(ctx context.Context, r coreapi.GetClientRequestObject) (coreapi.GetClientResponseObject, error) {
	i, keys, date, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, err := clients.Get(ctx, i.Pool, keys, date, r.Id)
	if err != nil {
		return nil, err
	}
	in, err := groups.Of(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if len(in) > 0 {
		out.Groups = &in
	}
	for _, record := range aboutClient {
		waits, err := approvals.Waiting(ctx, i.Pool, record, []uuid.UUID{r.Id})
		if err != nil {
			return nil, err
		}
		if w, there := waits[r.Id]; there {
			out.Waits = &w
			break
		}
	}
	return coreapi.GetClient200JSONResponse(out), nil
}

// ListClientHistory shows what happened to a client. That the compliance
// office looked at a name stays its own matter (rule R35).
func (a *App) ListClientHistory(ctx context.Context, r coreapi.ListClientHistoryRequestObject) (coreapi.ListClientHistoryResponseObject, error) {
	i := current(ctx)
	if _, err := clients.Place(ctx, i.Pool, r.Id); err != nil {
		return nil, err
	}
	lines, next, err := a.access.History(ctx, i, r.Id, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	out, values := coreapi.ClientHistory{Items: []coreapi.ClientEvent{}, Next: next}, make([][]coreapi.AuditValue, len(lines))
	for n, l := range lines {
		e := coreapi.ClientEvent{Id: l.Line.Id, At: l.Line.At, By: l.Line.By, ActionText: l.Line.ActionText, Values: l.Values}
		if action.Name(l.Line.Action).Module() == "watch" {
			e.By, e.ActionText = "Compliance office", "Check by the compliance office"
		}
		out.Items, values[n] = append(out.Items, e), l.Values
	}
	if err := nameKeys(ctx, i.Pool, values...); err != nil {
		return nil, err
	}
	return coreapi.ListClientHistory200JSONResponse(out), nil
}

func (a *App) GetClientNumbers(ctx context.Context, r coreapi.GetClientNumbersRequestObject) (coreapi.GetClientNumbersResponseObject, error) {
	i, keys, _, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, name, office, err := clients.Numbers(ctx, i.Pool, keys, r.Id)
	if err != nil {
		return nil, err
	}
	if err := noted(ctx, i, "clients.number.view", audit.Line{Record: clients.Record, ID: r.Id, Office: office, New: map[string]any{"name": name}}); err != nil {
		return nil, err
	}
	return coreapi.GetClientNumbers200JSONResponse(out), nil
}

func (a *App) GetClientFile(ctx context.Context, r coreapi.GetClientFileRequestObject) (coreapi.GetClientFileResponseObject, error) {
	i := current(ctx)
	note, name, office, err := clients.HasFile(ctx, i.Pool, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	if note {
		if err := noted(ctx, i, "clients.client.view", audit.Line{Record: clients.Record, ID: r.Id, Office: office, New: map[string]any{"name": name, "file": r.File}}); err != nil {
			return nil, err
		}
	}
	content, size, err := a.files.Read(ctx, i, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) ListClientNotes(ctx context.Context, r coreapi.ListClientNotesRequestObject) (coreapi.ListClientNotesResponseObject, error) {
	i := current(ctx)
	out, err := clients.Notes(ctx, i.Pool, r.Id, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	by := make([]*string, len(out.Items))
	for n := range out.Items {
		by[n] = &out.Items[n].By
	}
	if err := nameUser(ctx, i.Pool, by...); err != nil {
		return nil, err
	}
	return coreapi.ListClientNotes200JSONResponse(out), nil
}

func (a *App) GetClientExtra(ctx context.Context, r coreapi.GetClientExtraRequestObject) (coreapi.GetClientExtraResponseObject, error) {
	out, err := clients.Extra(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientExtra200JSONResponse(out), nil
}

func (a *App) Search(ctx context.Context, r coreapi.SearchRequestObject) (coreapi.SearchResponseObject, error) {
	i, keys, _, err := today(ctx)
	if err != nil {
		return nil, err
	}
	out, err := clients.Search(ctx, i.Pool, keys, r.Params.Search)
	if err != nil {
		return nil, err
	}
	return coreapi.Search200JSONResponse(out), nil
}

func (a *App) RegisterClient(ctx context.Context, r coreapi.RegisterClientRequestObject) (coreapi.RegisterClientResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return clients.Register(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RegisterClient200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveClient(ctx context.Context, r coreapi.SaveClientRequestObject) (coreapi.SaveClientResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return clients.Save(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClient200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveClientExtra(ctx context.Context, r coreapi.SaveClientExtraRequestObject) (coreapi.SaveClientExtraResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return clients.SaveExtra(ctx, tx, c, r.Id, r.Table, r.Row, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientExtra200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveClientPaper(ctx context.Context, r coreapi.SaveClientPaperRequestObject) (coreapi.SaveClientPaperResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return clients.SavePaper(ctx, tx, k, c, r.Id, r.Paper, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientPaper200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AddClientNote(ctx context.Context, r coreapi.AddClientNoteRequestObject) (coreapi.AddClientNoteResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return clients.AddNote(ctx, tx, c, r.Id, r.Body.Text)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddClientNote200JSONResponse(d), nil
}

func (a *App) ChangeClientStatus(ctx context.Context, r coreapi.ChangeClientStatusRequestObject) (coreapi.ChangeClientStatusResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.clients.ChangeStatus(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeClientStatus200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AssignClient(ctx context.Context, r coreapi.AssignClientRequestObject) (coreapi.AssignClientResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.clients.Assign(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AssignClient200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) MoveClient(ctx context.Context, r coreapi.MoveClientRequestObject) (coreapi.MoveClientResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.clients.Move(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MoveClient200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) MergeClient(ctx context.Context, r coreapi.MergeClientRequestObject) (coreapi.MergeClientResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.clients.Merge(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MergeClient200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) LookAtClient(ctx context.Context, r coreapi.LookAtClientRequestObject) (coreapi.LookAtClientResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return clients.Look(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.LookAtClient200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SetClientRisk(ctx context.Context, r coreapi.SetClientRiskRequestObject) (coreapi.SetClientRiskResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return clients.SetRisk(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SetClientRisk200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetClientRules(ctx context.Context, _ coreapi.GetClientRulesRequestObject) (coreapi.GetClientRulesResponseObject, error) {
	out, err := clients.Rules(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientRules200JSONResponse(out), nil
}

func (a *App) SaveClientRules(ctx context.Context, r coreapi.SaveClientRulesRequestObject) (coreapi.SaveClientRulesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return clients.SaveRules(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientRules200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetClientRiskRules(ctx context.Context, _ coreapi.GetClientRiskRulesRequestObject) (coreapi.GetClientRiskRulesResponseObject, error) {
	out, err := clients.RiskRules(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientRiskRules200JSONResponse(out), nil
}

func (a *App) SaveClientRiskRules(ctx context.Context, r coreapi.SaveClientRiskRulesRequestObject) (coreapi.SaveClientRiskRulesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return clients.SaveRiskRules(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientRiskRules200JSONResponse{SavedJSONResponse: s}, nil
}

// runClients does what follows from a new watch list or new rules: every
// client is looked at again. It is apart, because that can take hours.
func (a *App) runClients(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(3 * time.Second)
	defer every.Stop()
	var forgot time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		err := errors.Join(a.workOnClients(ctx, i, time.Now().Add(10*time.Second)), a.files.Copy(ctx, i, time.Now().Add(5*time.Second)))
		if err == nil && time.Since(forgot) > time.Hour {
			err, forgot = a.files.Forget(ctx, i), time.Now()
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("the work on clients did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Second):
			}
		}
	}
}

func (a *App) workOnClients(ctx context.Context, i *program.Institution, until time.Time) error {
	_, err := watch.Compare(ctx, i, clients.Everybody, until)
	for _, work := range []func(context.Context, *program.Institution, change.BusinessDate) (bool, error){clients.Rework, clients.EndOldLevels} {
		for more := true; err == nil && more && time.Now().Before(until); {
			more, err = work(ctx, i, organisation.HoldBusinessDate)
		}
	}
	return errors.Join(err, watch.Tell(ctx, i, func(ctx context.Context, tx pgx.Tx, values map[string]string) error {
		keys, err := i.Keys(ctx)
		if err != nil {
			return err
		}
		return a.access.TellThose(ctx, tx, keys, watch.Decide, watch.Found, values)
	}))
}
