// The core program: all money and everything that decides about it.
//
//	core migrate   change the database to this release (as its owner)
//	core install   fill a new, empty database (as its owner)
//	core new-key   use a new key for personal data from now on (as its owner)
//	core make-storage   make the storage for the audit copy, photos and papers
//	core copy-files     look again if all photos and papers lie in both storages
//	core add-administrator   add one of the first two administrators
//	core serve     answer requests
//	core work      do the work in the background
//	core health    ask a running program whether it is ready
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/app"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

func main() {
	app.Program.Main(map[string]program.Command{
		"install": install, "make-storage": makeStorage, "copy-files": copyFiles, "add-administrator": addAdministrator, "serve": serve, "work": work,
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
	start, err := app.ReadStart(input)
	if err != nil {
		return err
	}
	start.Name = *name
	return app.Program.Install(ctx, cfg, log, *code, func(ctx context.Context, tx pgx.Tx) error {
		if err := app.Install(ctx, tx, first, start); err != nil || !cfg.TestSender {
			return err
		}
		return messages.InstallTestSenders(ctx, tx, first)
	})
}

func makeStorage(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	return forOne(ctx, cfg, log, "make-storage", args, (*app.App).MakeStorage)
}

// copyFiles is for the day when one of the two storages was lost and an empty
// one stands in its place.
func copyFiles(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	return forOne(ctx, cfg, log, "copy-files", args, func(a *app.App, ctx context.Context, code string) error {
		n, err := a.CopyFiles(ctx, code)
		if err == nil {
			fmt.Printf("%d photos and papers are looked at again in the background\n", n)
		}
		return err
	})
}

func forOne(ctx context.Context, cfg config.Config, log *slog.Logger, name string, args []string, do func(*app.App, context.Context, string) error) error {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	if err := flags.Parse(args); err != nil {
		return err
	}
	a, err := app.NewWorker(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	return do(a, ctx, *code)
}

// addAdministrator prints the code with which the first two administrators
// choose their passwords. They add everybody else in the portal.
func addAdministrator(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	var f access.First
	flags := flag.NewFlagSet("add-administrator", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	flags.StringVar(&f.Username, "username", "", "user name, for example abel.desta")
	flags.StringVar(&f.FirstName, "first-name", "", "first name")
	flags.StringVar(&f.LastName, "last-name", "", "last name")
	flags.StringVar(&f.Email, "email", "", "email address for alerts")
	flags.StringVar(&f.Phone, "phone", "", "phone number for the codes")
	flags.BoolVar(&f.App, "authenticator", false, "also print the key for an authenticator app; needed when no SMS company is connected yet")
	if err := flags.Parse(args); err != nil {
		return err
	}
	a, err := app.NewWorker(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	given, err := a.AddFirstAdministrator(ctx, *code, f)
	if err != nil {
		return err
	}
	fmt.Printf("user name: %s\ncode for the first password: %s\n", f.Username, given.Code)
	if given.AppKey != "" {
		fmt.Printf("key for the authenticator app: %s\n%s\n", given.AppKey, given.AppAddress)
	}
	return nil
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
	return program.Serve(ctx, cfg, log, a.Stop, program.Server{Listen: cfg.Listen, Handler: a.Handler(), Longest: inside.ReportLimit + 30*time.Second},
		program.Server{Listen: cfg.InsideListen, Handler: a.Inside()})
}
