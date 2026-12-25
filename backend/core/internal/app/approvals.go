package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
)

// waits is the answer "a second person looks at this first". It travels as an
// error, so nothing that belongs after the change runs yet.
type waits struct{ coreapi.Waits }

func (waits) Error() string { return "this waits for a second person" }

func waitsOr(refuse func(http.ResponseWriter, *http.Request, error)) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		var s waits
		if !errors.As(err, &s) {
			refuse(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(s.Waits)
	}
}

type replayKey struct{}

func replayed(ctx context.Context) (approvals.Replay, bool) {
	r, is := ctx.Value(replayKey{}).(approvals.Replay)
	return r, is
}

// changed runs one change through the runner: once for each request number,
// with its audit line, on the held business date. This is the only way to
// change data from a request, and here the second person is asked: what the
// catalogue does not name otherwise waits for an approval.
func changed[T any](ctx context.Context, a *App, work func(ctx context.Context, tx pgx.Tx, c change.Record) (T, error)) (T, error) {
	var done T
	in := current(ctx)
	q, err := httpapi.Request(ctx)
	if err != nil {
		return done, err
	}
	keys, err := in.Keys(ctx)
	if err != nil {
		return done, err
	}
	d, _ := a.catalogue.Find(q.Action)
	runner := change.Runner{BusinessDate: organisation.HoldBusinessDate, Fingerprint: keys.Fingerprint, MoneyAllowed: in.Vault.MoneyAllowed}
	run := func(q change.Request, first, last func(context.Context, pgx.Tx, change.Record) error) (T, error) {
		answer, _, err := runner.Do(ctx, in.Pool, q, func(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
			if first != nil {
				if err := first(ctx, tx, c); err != nil {
					return change.Answer{}, err
				}
			}
			v, err := work(ctx, tx, c)
			if err != nil {
				return change.Answer{}, err
			}
			if last != nil {
				if err := last(ctx, tx, c); err != nil {
					return change.Answer{}, err
				}
			}
			return answerOf(v)
		})
		if err != nil {
			return done, a.stopped(ctx, in, err)
		}
		return done, json.Unmarshal(answer.Body, &done)
	}
	if r, is := replayed(ctx); is {
		q.Approval = change.Approval{ID: r.Request}
		return run(q, r.Approve, nil)
	}
	switch {
	case d.Kind == action.Own: // to take the own request back
		q.Kind, q.Approval = action.Change, change.Approval{NoReason: change.ApprovalStep}
		return run(q, nil, nil)
	case d.Check == action.Apart:
		q.Approval = change.Approval{NoReason: change.ApprovalStep}
		return run(q, nil, nil)
	case d.Check == action.Small && q.Actor.Kind == change.User && q.Corrects == uuid.Nil:
		alone := q
		alone.Approval = change.Approval{NoReason: change.SmallAmount}
		v, err := run(alone, nil, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
			return a.access.MayMove(ctx, tx, q.Actor.ID, q.Action, []uuid.UUID{c.Served()}, c.Amount())
		})
		// The number was used already when this request waits for somebody.
		if !errors.Is(err, change.ErrNotSmall) && !errors.Is(err, change.ErrNumberReused) {
			return v, err
		}
	case d.Check == action.Afterwards:
		q.Approval = change.Approval{NoReason: change.StopFirst}
		return run(q, nil, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
			return a.approvals.Afterwards(ctx, tx, c, q)
		})
	}
	answer, _, err := runner.Do(ctx, in.Pool, approvals.Asking(q), func(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
		sent, err := a.approvals.Send(ctx, tx, keys, c, q, func(ctx context.Context, tx pgx.Tx, trial change.Record) error {
			_, err := work(ctx, tx, trial)
			return err
		})
		if err != nil {
			return change.Answer{}, err
		}
		body, err := json.Marshal(sent)
		return change.Answer{Status: http.StatusAccepted, Body: body}, err
	})
	if err != nil {
		return done, a.stopped(ctx, in, err)
	}
	var w waits
	if err := json.Unmarshal(answer.Body, &w.Waits); err != nil {
		return done, err
	}
	return done, w
}

// replay sends an approved request through its operation again, for its
// maker: the same checks, the same work.
func (a *App) replay(ctx context.Context, host, number string) approvals.Run {
	return func(_ context.Context, r approvals.Replay) ([]byte, error) {
		head, body, _ := strings.Cut(r.Content, "\n")
		method, address, _ := strings.Cut(head, " ")
		again, err := http.NewRequestWithContext(context.WithValue(ctx, replayKey{}, r), method, address, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		again.Host = host
		again.Header.Set("Request-Number", number)
		again.Header.Set("X-Forwarded-For", r.Origin)
		w := &answerKept{header: http.Header{}}
		a.handler.ServeHTTP(w, again)
		if w.status == http.StatusOK {
			return w.body.Bytes(), nil
		}
		var p struct{ Code, Message, Field string }
		if err := json.Unmarshal(w.body.Bytes(), &p); err != nil || p.Code == "" {
			return nil, errors.New("app: an approved request got no readable answer")
		}
		return nil, httpapi.Problem{Status: w.status, Code: p.Code, Message: p.Message, Field: p.Field}
	}
}

type answerKept struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *answerKept) Header() http.Header { return w.header }

func (w *answerKept) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *answerKept) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(b)
}

func (a *App) ListRequests(ctx context.Context, r coreapi.ListRequestsRequestObject) (coreapi.ListRequestsResponseObject, error) {
	out, err := a.approvals.List(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	list := make([]*coreapi.Approval, len(out.Items))
	for n := range out.Items {
		list[n] = &out.Items[n]
	}
	if err := nameUsers(ctx, current(ctx).Pool, list...); err != nil {
		return nil, err
	}
	return coreapi.ListRequests200JSONResponse(out), nil
}

func (a *App) CountRequests(ctx context.Context, _ coreapi.CountRequestsRequestObject) (coreapi.CountRequestsResponseObject, error) {
	out, err := a.approvals.Numbers(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.CountRequests200JSONResponse(out), nil
}

func (a *App) GetRequest(ctx context.Context, r coreapi.GetRequestRequestObject) (coreapi.GetRequestResponseObject, error) {
	out, err := a.approvals.Read(ctx, current(ctx), r.Id)
	if err != nil {
		return nil, err
	}
	if err := nameUsers(ctx, current(ctx).Pool, &out.Request); err != nil {
		return nil, err
	}
	lists := make([][]coreapi.AuditValue, len(out.Lines))
	for n, l := range out.Lines {
		lists[n] = l.Values
	}
	if err := nameKeys(ctx, current(ctx).Pool, lists...); err != nil {
		return nil, err
	}
	return coreapi.GetRequest200JSONResponse(out), nil
}

func (a *App) AnswerRequest(ctx context.Context, r coreapi.AnswerRequestRequestObject) (coreapi.AnswerRequestResponseObject, error) {
	in := current(ctx)
	out, err := a.approvals.Answer(ctx, in, r.Id, *r.Body, a.replay(ctx, in.Config.Hosts[0], r.Params.RequestNumber.String()))
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerRequest200JSONResponse(out), nil
}

func (a *App) TakeBackRequest(ctx context.Context, r coreapi.TakeBackRequestRequestObject) (coreapi.TakeBackRequestResponseObject, error) {
	out, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return a.approvals.TakeBack(ctx, tx, c, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TakeBackRequest200JSONResponse(out), nil
}

func (a *App) ListApprovalRules(ctx context.Context, _ coreapi.ListApprovalRulesRequestObject) (coreapi.ListApprovalRulesResponseObject, error) {
	out, err := a.approvals.Rules(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListApprovalRules200JSONResponse(out), nil
}

func (a *App) SaveApprovalRule(ctx context.Context, r coreapi.SaveApprovalRuleRequestObject) (coreapi.SaveApprovalRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.approvals.SaveRule(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveApprovalRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetApprovalTimes(ctx context.Context, _ coreapi.GetApprovalTimesRequestObject) (coreapi.GetApprovalTimesResponseObject, error) {
	out, err := approvals.Times(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetApprovalTimes200JSONResponse(out), nil
}

func (a *App) SaveApprovalTimes(ctx context.Context, r coreapi.SaveApprovalTimesRequestObject) (coreapi.SaveApprovalTimesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return approvals.SaveTimes(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveApprovalTimes200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListStandIns(ctx context.Context, r coreapi.ListStandInsRequestObject) (coreapi.ListStandInsResponseObject, error) {
	out, err := approvals.StandIns(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListStandIns200JSONResponse(out), nil
}

func (a *App) SaveStandIn(ctx context.Context, r coreapi.SaveStandInRequestObject) (coreapi.SaveStandInResponseObject, error) {
	in := current(ctx)
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.approvals.SaveStandIn(ctx, tx, in, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveStandIn200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetApprovalReport(ctx context.Context, r coreapi.GetApprovalReportRequestObject) (coreapi.GetApprovalReportResponseObject, error) {
	out, err := a.approvals.Report(ctx, current(ctx), r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetApprovalReport200JSONResponse(out), nil
}
