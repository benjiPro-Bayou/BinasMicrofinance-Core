// The core program: all money and everything that decides about it.
//
//	core migrate   change the database to this release (as its owner)
//	core install   fill a new, empty database (as its owner)
//	core serve     answer requests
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
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/logging"
	"binascore.local/backend/platform/money"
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
		return errors.New("say what to do: migrate, install, serve or health")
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
	case "serve":
		return serve(ctx, cfg, log)
	}
	return fmt.Errorf("%q is not known", args[0])
}

func connect(ctx context.Context, i config.Institution) (*pgx.Conn, error) {
	url, err := i.Database.URL()
	if err != nil {
		return nil, err
	}
	return pgx.Connect(ctx, url)
}

func migrate(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	for _, i := range cfg.Institutions {
		if err := func() error {
			conn, err := connect(ctx, i)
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
	for _, i := range cfg.Institutions {
		if i.Code != *code {
			continue
		}
		conn, err := connect(ctx, i)
		if err != nil {
			return err
		}
		defer conn.Close(context.WithoutCancel(ctx))
		if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// The table takes one row only, so a second installation fails.
			if _, err := tx.Exec(ctx,
				`INSERT INTO platform.installation (program, institution, environment) VALUES ($1, $2, $3)`,
				app.Program, i.Code, cfg.Environment); err != nil {
				return fmt.Errorf("is it installed already? %w", err)
			}
			return organisation.Install(ctx, tx, organisation.InstallationData{
				BusinessDate: first, BaseCurrency: base, CurrencyName: parts[3]})
		}); err != nil {
			return err
		}
		log.Info("installed", "institution", i.Code, "environment", cfg.Environment)
		return nil
	}
	return fmt.Errorf("institution %q is not in the settings", *code)
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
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
