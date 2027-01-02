// Package app puts the modules of the message program together.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/message/internal/delivery"
	"binascore.local/backend/message/internal/hooks"
	"binascore.local/backend/message/migrations"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Program has no books and so no business date: a command is recorded with
// the date of today.
var Program = program.Program{Name: "message", Sets: migrations.Sets(),
	BusinessDate: func(context.Context, pgx.Tx) (day.Date, error) {
		return day.Parse(time.Now().UTC().Format(time.DateOnly))
	}}

type App struct {
	cfg          config.Config
	log          *slog.Logger
	institutions *program.Institutions
	delivery     map[string]*delivery.Service
	hooks        map[string]*hooks.Service
	inside       *inside.Door
	stopping     atomic.Bool
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	all, err := Program.Open(ctx, cfg, log, 15*time.Second)
	if err != nil {
		return nil, err
	}
	keys := inside.CoreMessage()
	core := inside.NewOther(cfg.Core, keys)
	a := &App{cfg: cfg, log: log, institutions: all, delivery: map[string]*delivery.Service{}, hooks: map[string]*hooks.Service{},
		inside: inside.NewDoor(all, keys, log)}
	for _, i := range all.List {
		d := delivery.New(i, core, cfg, log)
		a.delivery[i.Code] = d
		a.hooks[i.Code] = hooks.New(i, core, cfg, log, d.Settings)
	}
	inside.Handle(a.inside, "POST /codes", func(ctx context.Context, i *program.Institution, _ *http.Request, c inside.Code) (inside.Sent, error) {
		return a.delivery[i.Code].SendCode(ctx, c)
	})
	inside.Handle(a.inside, "POST /tests", func(ctx context.Context, i *program.Institution, _ *http.Request, t inside.TestMessage) (inside.Sent, error) {
		return a.delivery[i.Code].Try(ctx, t)
	})
	inside.Handle(a.inside, "GET /deliveries", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.Deliveries, error) {
		q := r.URL.Query()
		f := delivery.Filter{Kind: q.Get("kind"), Connection: q.Get("connection"), State: q.Get("state")}
		if text := q.Get("before"); text != "" {
			var err error
			if f.Before, err = uuid.Parse(text); err != nil {
				return inside.Deliveries{}, inside.Refusal{Status: http.StatusBadRequest, Code: "cursor_wrong", Message: "start again at the first page"}
			}
		}
		return a.delivery[i.Code].Report(ctx, f)
	})
	inside.Handle(a.inside, "GET /deliveries/today", func(ctx context.Context, i *program.Institution, _ *http.Request, _ struct{}) (inside.DayCount, error) {
		return a.delivery[i.Code].Count(ctx)
	})
	inside.Handle(a.inside, "POST /bulk-counts", func(ctx context.Context, i *program.Institution, _ *http.Request, ids []uuid.UUID) ([]inside.BulkCount, error) {
		return a.delivery[i.Code].CountBulk(ctx, ids)
	})
	inside.Handle(a.inside, "GET /hooks", func(ctx context.Context, i *program.Institution, _ *http.Request, _ struct{}) ([]inside.HookState, error) {
		return a.hooks[i.Code].States(ctx)
	})
	inside.Handle(a.inside, "POST /data-keys", newDataKey)
	return a, nil
}

// newDataKey closes new texts with a new key. Old ones keep theirs.
func newDataKey(ctx context.Context, i *program.Institution, _ *http.Request, _ struct{}) (inside.NewDataKey, error) {
	var made inside.NewDataKey
	return made, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		date, err := Program.BusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		if made.Version, err = personal.AddKey(ctx, tx, i.Vault, Program.DataKey(i.Code)); err != nil {
			return err
		}
		c, err := change.OnServer(ctx, tx, "platform.data_key.create", date, change.ServerWork)
		if err != nil {
			return err
		}
		return audit.Changed(ctx, tx, c, audit.Line{Record: "platform.data_key", New: made})
	})
}

func (a *App) Close() { a.institutions.Close() }

// Stop makes the server say "not ready" while it finishes its work.
func (a *App) Stop() { a.stopping.Store(true) }

// Inside answers the core.
func (a *App) Inside() http.Handler { return a.inside }

// Handler only says how the program is doing.
func (a *App) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /v1/health/ready", func(w http.ResponseWriter, r *http.Request) {
		down := a.institutions.NotReady(r.Context())
		if a.stopping.Load() || len(down) == len(a.institutions.List) || !a.institutions.Worked() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"release": a.cfg.Release, "institutions": down})
	})
	return router
}

// Work does everything that nobody waits for, until the context ends. Each
// line has its own workers, so a full one never holds up another.
func (a *App) Work(ctx context.Context) {
	jobs := []struct {
		every time.Duration
		do    func(context.Context, *delivery.Service, *hooks.Service) error
	}{
		{3 * time.Second, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.Refresh(ctx) }},
		{time.Second, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.Take(ctx) }},
		{250 * time.Millisecond, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.SendLine(ctx, 1, 8) }},
		{500 * time.Millisecond, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.SendLine(ctx, 2, 16) }},
		{time.Second, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.SendLine(ctx, 3, 4) }},
		{time.Second, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.AskArrived(ctx) }},
		{time.Second, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.UseSecond(ctx) }},
		{2 * time.Second, func(ctx context.Context, _ *delivery.Service, h *hooks.Service) error { return h.Send(ctx) }},
		{6 * time.Hour, func(ctx context.Context, d *delivery.Service, _ *hooks.Service) error { return d.Parts(ctx) }},
	}
	var running sync.WaitGroup
	running.Go(func() { a.institutions.Watch(ctx) })
	for _, j := range jobs {
		running.Go(func() {
			a.institutions.Each(ctx, j.every, func(ctx context.Context, i *program.Institution) error {
				return j.do(ctx, a.delivery[i.Code], a.hooks[i.Code])
			})
		})
	}
	running.Wait()
}
