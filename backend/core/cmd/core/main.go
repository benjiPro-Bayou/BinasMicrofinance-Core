// The core program: all money and everything that decides about it.
//
//	core migrate   change the database to this release (as its owner)
//	core install   fill a new, empty database (as its owner)
//	core new-key   use a new key for personal data from now on (as its owner)
//	core make-storage   make the locked storage for the audit copy
//	core serve     answer requests
//	core work      do the work in the background
//	core health    ask a running program whether it is ready
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/app"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/migrations"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/logging"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/vault"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "core:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("say what to do: migrate, install, new-key, make-storage, serve, work or health")
	}
	if args[0] == "health" {
		return health(ctx)
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, app.Program, cfg.Release)
	switch args[0] {
	case "migrate":
		return migrate(ctx, cfg, log)
	case "install":
		return install(ctx, cfg, log, args[1:])
	case "new-key":
		return newKey(ctx, cfg, log, args[1:])
	case "make-storage":
		return makeStorage(ctx, cfg, log, args[1:])
	case "serve":
		return serve(ctx, cfg, log)
	case "work":
		return work(ctx, cfg, log)
	}
	return fmt.Errorf("%q is not known", args[0])
}

// connect opens a database as its owner, with a login that the Vault makes for
// this one command.
func connect(ctx context.Context, client *vault.Client, i config.Institution) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(i.Database.URL())
	if err != nil {
		return nil, errors.New("the address of the database is not valid")
	}
	if cfg.User, cfg.Password, err = app.Login(client, i)(ctx); err != nil {
		return nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// What this login makes must belong to the lasting owner, because the login
	// itself ends within the hour.
	if _, err := conn.Exec(ctx, `SELECT set_config('role', $1, false)`, i.Database.Name+"_owner"); err != nil {
		_ = conn.Close(ctx)
		return nil, err
	}
	return conn, nil
}

// asOwner does something in the database of one institution, as its owner.
func asOwner(ctx context.Context, cfg config.Config, log *slog.Logger, code string,
	do func(tx pgx.Tx, client *vault.Client, i config.Institution) error) error {
	for _, i := range cfg.Institutions {
		if i.Code != code {
			continue
		}
		client, err := vault.Open(ctx, cfg.Vault, log)
		if err != nil {
			return err
		}
		conn, err := connect(ctx, client, i)
		if err != nil {
			return err
		}
		defer conn.Close(context.WithoutCancel(ctx))
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return do(tx, client, i) })
	}
	return fmt.Errorf("institution %q is not in the settings", code)
}

func migrate(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	client, err := vault.Open(ctx, cfg.Vault, log)
	if err != nil {
		return err
	}
	for _, i := range cfg.Institutions {
		if err := func() error {
			conn, err := connect(ctx, client, i)
			if err != nil {
				return err
			}
			defer conn.Close(context.WithoutCancel(ctx))
			ran, err := database.Migrate(ctx, conn, migrations.Sets()...)
			if err != nil {
				return err
			}
			var parts int
			if err := conn.QueryRow(ctx, `SELECT platform.add_parts(120)`).Scan(&parts); err != nil {
				return err
			}
			log.Info("database changed", "institution", i.Code, "steps", ran, "new_parts", parts)
			return nil
		}(); err != nil {
			return fmt.Errorf("institution %s: %w", i.Code, err)
		}
	}
	return nil
}

func install(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	date := flags.String("business-date", "", "first business date, YYYY-MM-DD")
	currency := flags.String("currency", "", "base currency as CODE:decimals:rounding:name, for example ETB:2:half_up:Ethiopian birr")
	if err := flags.Parse(args); err != nil {
		return err
	}
	first, err := day.Parse(*date)
	if err != nil {
		return err
	}
	parts := strings.SplitN(*currency, ":", 4)
	if len(parts) != 4 {
		return errors.New("currency: the form is CODE:decimals:rounding:name")
	}
	decimals, err := strconv.Atoi(parts[1])
	if err != nil {
		return errors.New("currency: the number of decimals is not a number")
	}
	base, err := money.NewCurrency(parts[0], decimals, money.Rounding(parts[2]))
	if err != nil {
		return err
	}
	err = asOwner(ctx, cfg, log, *code, func(tx pgx.Tx, client *vault.Client, i config.Institution) error {
		// The table takes one row only, so a second installation fails.
		if _, err := tx.Exec(ctx,
			`INSERT INTO platform.installation (program, institution, environment) VALUES ($1, $2, $3)`,
			app.Program, i.Code, cfg.Environment); err != nil {
			return fmt.Errorf("is it installed already? %w", err)
		}
		if err := organisation.Install(ctx, tx, organisation.InstallationData{
			BusinessDate: first, BaseCurrency: base, CurrencyName: parts[3]}); err != nil {
			return err
		}
		_, err := personal.AddKey(ctx, tx, client, app.DataKey(i.Code))
		return err
	})
	if err != nil {
		return err
	}
	log.Info("installed", "institution", *code, "environment", cfg.Environment)
	return nil
}

// newKey seals new values with a new key. Old values keep theirs and still
// open. The running servers take the new key over within a minute.
func newKey(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("new-key", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	if err := flags.Parse(args); err != nil {
		return err
	}
	version := 0
	if err := asOwner(ctx, cfg, log, *code, func(tx pgx.Tx, client *vault.Client, i config.Institution) error {
		if err := database.CheckInstallation(ctx, tx, database.Installation{
			Program: app.Program, Institution: i.Code, Environment: cfg.Environment}); err != nil {
			return err
		}
		date, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		if version, err = personal.AddKey(ctx, tx, client, app.DataKey(i.Code)); err != nil {
			return err
		}
		c, err := change.OnServer(ctx, tx, "platform.data_key.create", date, change.ServerWork)
		if err != nil {
			return err
		}
		return audit.Changed(ctx, tx, c, audit.Line{Record: "platform.data_key", New: map[string]int{"version": version}})
	}); err != nil {
		return err
	}
	log.Info("new data key", "institution", *code, "version", version)
	return nil
}

func makeStorage(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("make-storage", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	if err := flags.Parse(args); err != nil {
		return err
	}
	a, err := app.NewWorker(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	return a.MakeStorage(ctx, *code)
}

func work(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	a, err := app.NewWorker(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	log.Info("working", "environment", cfg.Environment, "institutions", len(cfg.Institutions))
	router := http.NewServeMux()
	router.HandleFunc("GET /v1/health/ready", a.Worked)
	server := &http.Server{Addr: cfg.Listen, Handler: router, ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	defer server.Close()
	done := make(chan struct{})
	go func() { a.Work(ctx); close(done) }()
	select {
	case err := <-failed:
		return err
	case <-done:
	}
	log.Info("stopped")
	return nil
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	go a.Watch(ctx)
	server := &http.Server{Addr: cfg.Listen, Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Info("started", "listen", cfg.Listen, "environment", cfg.Environment, "institutions", len(cfg.Institutions))
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// First say "not ready", wait until the entry has noticed, then finish what
	// is still running. A payment in the middle is never cut off by a release.
	a.Stop()
	log.Info("stopping")
	time.Sleep(cfg.Drain)
	last, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return server.Shutdown(last)
}

func health(ctx context.Context) error {
	listen := os.Getenv("BINAS_LISTEN")
	if listen == "" {
		listen = ":8080"
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/v1/health/ready", nil)
	if err != nil {
		return err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %d", answer.StatusCode)
	}
	return nil
}
