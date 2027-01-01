// Package app puts the modules of the program for clients together.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/client/internal/door"
	"binascore.local/backend/client/internal/guard"
	"binascore.local/backend/client/migrations"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// Program has no books and so no business date: a command is recorded with
// the date of today.
var Program = program.Program{Name: "client", Sets: migrations.Sets(),
	BusinessDate: func(context.Context, pgx.Tx) (day.Date, error) {
		return day.Parse(time.Now().UTC().Format(time.DateOnly))
	}}

type App struct {
	cfg          config.Config
	institutions *program.Institutions
	door         *door.Door
	stopping     atomic.Bool
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	all, err := Program.Open(ctx, cfg, log, 15*time.Second)
	if err != nil {
		return nil, err
	}
	d, err := door.New(all, inside.NewOther(cfg.Core, inside.CoreClient()), log)
	if err != nil {
		all.Close()
		return nil, err
	}
	return &App{cfg: cfg, institutions: all, door: d}, nil
}

func (a *App) Close() { a.institutions.Close() }

// Stop makes the server say "not ready" while it finishes its work.
func (a *App) Stop() { a.stopping.Store(true) }

// Handler is the door for the app, and says how the program is doing.
func (a *App) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /v1/health/ready", func(w http.ResponseWriter, r *http.Request) {
		down := a.institutions.NotReady(r.Context())
		if a.stopping.Load() || len(down) == len(a.institutions.List) || !a.institutions.Worked() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"release": a.cfg.Release, "institutions": down})
	})
	router.Handle("/app/", a.door)
	return router
}

// Work does what nobody waits for, until the context ends.
func (a *App) Work(ctx context.Context) {
	var running sync.WaitGroup
	running.Go(func() { a.institutions.Watch(ctx) })
	running.Go(func() {
		a.institutions.Each(ctx, time.Hour, func(ctx context.Context, i *program.Institution) error { return guard.Forget(ctx, i.Pool) })
	})
	running.Wait()
}
