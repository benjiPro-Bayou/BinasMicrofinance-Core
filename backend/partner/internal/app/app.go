// Package app puts the modules of the partner program together.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/partner/internal/line"
	"binascore.local/backend/partner/internal/outside"
	"binascore.local/backend/partner/internal/traffic"
	"binascore.local/backend/partner/migrations"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// Program has no books and so no business date: a command is recorded with
// the date of today.
var Program = program.Program{Name: "partner", Sets: migrations.Sets(),
	BusinessDate: func(context.Context, pgx.Tx) (day.Date, error) {
		return day.Parse(time.Now().UTC().Format(time.DateOnly))
	}}

type App struct {
	cfg          config.Config
	log          *slog.Logger
	institutions *program.Institutions
	traffic      map[string]*traffic.Service
	inside       *inside.Door
	outside      *outside.Door
	stopping     atomic.Bool
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	all, err := Program.Open(ctx, cfg, log, 15*time.Second)
	if err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, log: log, institutions: all, traffic: map[string]*traffic.Service{}, inside: inside.NewDoor(all, inside.CorePartner(), log)}
	for _, i := range all.List {
		a.traffic[i.Code] = traffic.New(i, line.New(cfg.Reachable, func(ctx context.Context, l inside.PartnerLine) (line.Secret, error) {
			return i.Vault.Secret(ctx, l.Secret)
		}))
	}
	inside.Handle(a.inside, "POST /calls", func(ctx context.Context, i *program.Institution, _ *http.Request, c inside.PartnerCall) (inside.PartnerResult, error) {
		r, err := a.traffic[i.Code].Call(ctx, c)
		if errors.Is(err, traffic.ErrNotKept) {
			log.Error("an answer of a partner is not in the record", "alert", "partner_not_kept", "institution", i.Code, "message", c.ID, "error", err.Error())
			err = nil
		}
		return r, err
	})
	inside.Handle(a.inside, "POST /files", func(ctx context.Context, i *program.Institution, _ *http.Request, f inside.PartnerFetch) (inside.PartnerFile, error) {
		return a.traffic[i.Code].Fetch(ctx, f), nil
	})
	inside.Handle(a.inside, "POST /previews", func(_ context.Context, _ *program.Institution, _ *http.Request, p inside.PartnerPreview) (inside.PartnerPreviewed, error) {
		return traffic.Preview(p)
	})
	inside.Handle(a.inside, "GET /partners/{id}/messages", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.PartnerMessages, error) {
		id, err := uuid.Parse(r.PathValue("id"))
		q := r.URL.Query()
		before := uuid.Nil
		if text := q.Get("before"); err == nil && text != "" {
			before, err = uuid.Parse(text)
		}
		if err != nil {
			return inside.PartnerMessages{}, inside.Refusal{Status: http.StatusBadRequest, Code: "cursor_wrong", Message: "start again at the first page"}
		}
		return a.traffic[i.Code].Messages(ctx, id, before, q.Get("reference"), q.Get("result"))
	})
	inside.Handle(a.inside, "GET /partners/{id}/health", func(ctx context.Context, i *program.Institution, r *http.Request, _ struct{}) (inside.PartnerHealth, error) {
		id, err := uuid.Parse(r.PathValue("id"))
		since, wrong := time.Parse(time.RFC3339, r.URL.Query().Get("since"))
		if err != nil || wrong != nil {
			return inside.PartnerHealth{}, inside.Refusal{Status: http.StatusBadRequest, Code: "not_readable", Message: "which partner, and since when?"}
		}
		return a.traffic[i.Code].Health(ctx, id, since)
	})
	a.outside = outside.New(all, inside.NewOther(cfg.Core, inside.CorePartner()), a.traffic, log)
	return a, nil
}

func (a *App) Close() { a.institutions.Close() }

// Stop makes the server say "not ready" while it finishes its work.
func (a *App) Stop() { a.stopping.Store(true) }

// Inside answers the core.
func (a *App) Inside() http.Handler { return a.inside }

// Handler is the door for partners, and says how the program is doing.
func (a *App) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /v1/health/ready", func(w http.ResponseWriter, r *http.Request) {
		down := a.institutions.NotReady(r.Context())
		if a.stopping.Load() || len(down) == len(a.institutions.List) || !a.institutions.Worked() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"release": a.cfg.Release, "institutions": down})
	})
	router.Handle("/partner/", a.outside)
	return router
}

// Work does what nobody waits for, until the context ends.
func (a *App) Work(ctx context.Context) {
	var running sync.WaitGroup
	running.Go(func() { a.institutions.Watch(ctx) })
	running.Go(func() {
		a.institutions.Each(ctx, 6*time.Hour, func(ctx context.Context, i *program.Institution) error { return a.traffic[i.Code].Parts(ctx) })
	})
	running.Wait()
}
