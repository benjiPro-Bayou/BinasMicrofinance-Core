// Package app puts the modules of the report program together.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/report/internal/query"
)

// Program has no database of its own.
var Program = program.Program{Name: "report", Reads: "core"}

type App struct {
	cfg          config.Config
	institutions *program.Institutions
	inside       *inside.Door
	stopping     atomic.Bool
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	all, err := Program.Open(ctx, cfg, log, inside.ReportLimit)
	if err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, institutions: all, inside: inside.NewDoor(all, inside.CoreReport(), log)}
	line := query.NewLine(4, 10*time.Second)
	inside.Handle(a.inside, "POST /reports", func(ctx context.Context, i *program.Institution, _ *http.Request, o inside.ReportOrder) (inside.ReportTable, error) {
		return line.Run(ctx, i.Pool, o)
	})
	inside.Handle(a.inside, "GET /sources", func(ctx context.Context, i *program.Institution, _ *http.Request, _ struct{}) ([]inside.ReportSource, error) {
		return query.Sources(ctx, i.Pool)
	})
	return a, nil
}

func (a *App) Close() { a.institutions.Close() }

func (a *App) Watch(ctx context.Context) { a.institutions.Watch(ctx) }

// Stop makes the server say "not ready" while it finishes its work.
func (a *App) Stop() { a.stopping.Store(true) }

// Inside answers the core.
func (a *App) Inside() http.Handler { return a.inside }

// Handler only says how the program is doing.
func (a *App) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /v1/health/ready", func(w http.ResponseWriter, r *http.Request) {
		down := a.institutions.NotReady(r.Context())
		if a.stopping.Load() || len(down) == len(a.institutions.List) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"release": a.cfg.Release, "institutions": down})
	})
	return router
}
