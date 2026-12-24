// Package app puts the modules of the core program together.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/migrations"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/vault"
)

const Program = "core"

type institution struct {
	code   string
	pool   *pgxpool.Pool
	config config.Institution
	vault  *vault.Client

	worked atomic.Int64 // when the background work last succeeded

	keysMu sync.Mutex
	keys   *personal.Keys

	mu      sync.Mutex
	problem error
	checked time.Time
}

type App struct {
	cfg          config.Config
	vault        *vault.Client
	log          *slog.Logger
	institutions []*institution
	byHost       map[string]*institution
	handler      http.Handler
	stopping     atomic.Bool
}

// Catalogue holds every action of the core program.
func Catalogue() (*action.Catalogue, error) {
	return action.NewCatalogue(organisation.Actions())
}

// Names in the Vault. The policies in deploy/vault allow these and no others.
func DataKey(institution string) string  { return Program + "-" + institution + "-data" }
func auditKey(institution string) string { return Program + "-" + institution + "-audit" }

// open connects the institutions. The statement timeout is short for answers
// and long for the work in the background.
func open(ctx context.Context, cfg config.Config, log *slog.Logger, statement time.Duration) (*App, error) {
	client, err := vault.Open(ctx, cfg.Vault, log)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}
	a := &App{cfg: cfg, log: log, vault: client, byHost: map[string]*institution{}}
	for _, i := range cfg.Institutions {
		pool, err := database.Open(ctx, i.Database.URL(), Login(client, i), database.Options{
			MaxConnections: cfg.MaxConnections, StatementTimeout: statement, LockTimeout: 5 * time.Second,
		})
		if err != nil {
			a.Close()
			return nil, fmt.Errorf("institution %s: %w", i.Code, err)
		}
		in := &institution{code: i.Code, pool: pool, config: i, vault: client}
		a.institutions = append(a.institutions, in)
		for _, h := range i.Hosts {
			a.byHost[h] = in
		}
		// A database that is down can come back. One that belongs to somebody
		// else is a mistake in the settings, and the program must not start.
		if err := in.check(ctx, cfg.Environment); errors.Is(err, database.ErrWrongDatabase) {
			a.Close()
			return nil, fmt.Errorf("institution %s: %w", i.Code, err)
		}
	}
	return a, nil
}

// Login asks the Vault for the user and password of each new connection.
func Login(client *vault.Client, i config.Institution) database.Login {
	logins := client.DatabaseLogins(i.Database.VaultRole)
	return func(ctx context.Context) (string, string, error) {
		l, err := logins.Current(ctx)
		return l.User, l.Password, err
	}
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	return newApp(ctx, cfg, log, httpapi.NobodyYet)
}

func newApp(ctx context.Context, cfg config.Config, log *slog.Logger, authorise httpapi.Authorise) (*App, error) {
	a, err := open(ctx, cfg, log, 15*time.Second)
	if err != nil {
		return nil, err
	}
	catalogue, err := Catalogue()
	if err != nil {
		return nil, err
	}
	guard, err := httpapi.NewGuard(coreapi.Spec, "/v1", catalogue, authorise, log)
	if err != nil {
		return nil, err
	}
	notReadable := func(w http.ResponseWriter, r *http.Request, err error) {
		var header *coreapi.RequiredHeaderError
		if errors.As(err, &header) {
			err = change.ErrNumberMissing
		} else {
			err = httpapi.Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: err.Error()}
		}
		guard.Refuse(w, r, err)
	}
	server := coreapi.NewStrictHandlerWithOptions(a, nil, coreapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  notReadable,
		ResponseErrorHandlerFunc: guard.Refuse,
	})
	router := http.NewServeMux()
	coreapi.HandlerWithOptions(server, coreapi.StdHTTPServerOptions{
		BaseURL: "/v1", BaseRouter: router, ErrorHandlerFunc: notReadable,
		Middlewares: []coreapi.MiddlewareFunc{a.forInstitution(guard), guard.Wrap},
	})
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		guard.Refuse(w, r, httpapi.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this address does not exist"})
	})
	a.handler = guard.Log(router)
	return a, nil
}

func (a *App) Handler() http.Handler { return a.handler }

// Stop makes the server say "not ready", so that the entry sends new requests
// to the other server while this one finishes its work.
func (a *App) Stop() { a.stopping.Store(true) }

func (a *App) Close() {
	for _, i := range a.institutions {
		i.pool.Close()
	}
}

type institutionKey struct{}

// forInstitution finds the institution by the address of the request. From
// here on, only the database of that institution can be reached.
func (a *App) forInstitution(guard *httpapi.Guard) coreapi.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.Pattern, "/health/") {
				next.ServeHTTP(w, r)
				return
			}
			host := strings.ToLower(r.Host)
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			in, ok := a.byHost[host]
			if !ok {
				guard.Refuse(w, r, httpapi.Problem{Status: http.StatusMisdirectedRequest, Code: "unknown_institution",
					Message: "no institution uses this address"})
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), institutionKey{}, in)))
		})
	}
}

func current(ctx context.Context) *institution { return ctx.Value(institutionKey{}).(*institution) }

// check asks the database at most once in two seconds, however often the
// servers ask for the health of the program.
func (i *institution) check(ctx context.Context, environment string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if time.Since(i.checked) < 2*time.Second {
		return i.problem
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	i.problem = i.ask(ctx, environment)
	i.checked = time.Now()
	return i.problem
}

func (i *institution) ask(ctx context.Context, environment string) error {
	missing, err := database.Missing(ctx, i.pool, migrations.Sets()...)
	if err != nil {
		return err
	}
	if missing > 0 {
		return fmt.Errorf("%d database changes of this release are missing", missing)
	}
	if err := database.CheckInstallation(ctx, i.pool,
		database.Installation{Program: Program, Institution: i.code, Environment: environment}); err != nil {
		return err
	}
	_, err = i.dataKeys(ctx)
	return err
}

// dataKeys opens the keys for personal data the first time and then keeps
// them in memory. An institution without its keys is not ready.
func (i *institution) dataKeys(ctx context.Context) (*personal.Keys, error) {
	i.keysMu.Lock()
	defer i.keysMu.Unlock()
	if i.keys == nil {
		k, err := personal.Load(ctx, i.pool, i.vault, DataKey(i.code))
		if err != nil {
			return nil, err
		}
		i.keys = k
	}
	return i.keys, nil
}

// Watch keeps the session with the Vault and takes over new data keys. It
// ends with the context.
func (a *App) Watch(ctx context.Context) {
	go a.vault.Run(ctx)
	every := time.NewTicker(time.Minute)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		for _, i := range a.institutions {
			keys, err := i.dataKeys(ctx)
			if err == nil {
				err = keys.Refresh(ctx)
			}
			if err != nil && ctx.Err() == nil {
				a.log.Warn("data keys not read", "institution", i.code, "error", err.Error())
			}
		}
	}
}

func (a *App) GetLive(context.Context, coreapi.GetLiveRequestObject) (coreapi.GetLiveResponseObject, error) {
	return coreapi.GetLive200JSONResponse{Release: a.cfg.Release}, nil
}

// GetReady says no only when no institution can be served. One institution
// whose database is down must not stop the others.
func (a *App) GetReady(ctx context.Context, _ coreapi.GetReadyRequestObject) (coreapi.GetReadyResponseObject, error) {
	type down = struct {
		Institution string `json:"institution"`
		Reason      string `json:"reason"`
	}
	var list []down
	for _, i := range a.institutions {
		if err := i.check(ctx, a.cfg.Environment); err != nil {
			a.log.Warn("institution not ready", "institution", i.code, "error", err.Error())
			list = append(list, down{i.code, "database not ready"})
		}
	}
	answer := coreapi.Ready{Ready: !a.stopping.Load() && len(list) < len(a.institutions), Release: a.cfg.Release, Institutions: &list}
	if !answer.Ready {
		return coreapi.GetReady503JSONResponse(answer), nil
	}
	return coreapi.GetReady200JSONResponse(answer), nil
}

func (a *App) GetSystem(ctx context.Context, _ coreapi.GetSystemRequestObject) (coreapi.GetSystemResponseObject, error) {
	in := current(ctx)
	date, err := organisation.BusinessDate(ctx, in.pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSystem200JSONResponse{Institution: in.code, BusinessDate: date,
		Environment: coreapi.SystemEnvironment(a.cfg.Environment), ServerTime: time.Now().UTC()}, nil
}
