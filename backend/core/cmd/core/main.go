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
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/app"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/program"
)

func main() {
	app.Program.Main(map[string]program.Command{
		"install": install, "make-storage": makeStorage, "serve": serve, "work": work,
	})
}

func install(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	date := flags.String("business-date", "", "first business date, YYYY-MM-DD")
	name := flags.String("name", "", "name of the institution")
	file := flags.String("start", "-", "file with the country, currency and office levels, like deploy/start/ethiopia.json; - reads the input")
	if err := flags.Parse(args); err != nil {
		return err
	}
	first, err := day.Parse(*date)
	if err != nil {
		return err
	}
	input := os.Stdin
	if *file != "-" {
		if input, err = os.Open(*file); err != nil {
			return err
		}
		defer input.Close()
	}
	start, err := organisation.ReadStart(input)
	if err != nil {
		return err
	}
	start.Name = *name
	return app.Program.Install(ctx, cfg, log, *code, func(ctx context.Context, tx pgx.Tx) error {
		return organisation.Install(ctx, tx, first, start)
	})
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

func work(ctx context.Context, cfg config.Config, log *slog.Logger, _ []string) error {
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

func serve(ctx context.Context, cfg config.Config, log *slog.Logger, _ []string) error {
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	go a.Watch(ctx)
	return program.Serve(ctx, cfg, log, a.Stop, program.Server{Listen: cfg.Listen, Handler: a.Handler()},
		program.Server{Listen: cfg.InsideListen, Handler: a.Inside()})
}
