// The program for clients: what the client app asks. It decides nothing and keeps
// no books. When it stops, the app waits and the branches go on.
//
//	client migrate   change the database to this release (as its owner)
//	client install   prepare a new, empty database (as its owner)
//	client new-key   use a new key for personal data from now on (as its owner)
//	client serve     answer the client app
//	client health    ask a running program whether it is ready
package main

import (
	"context"
	"flag"
	"log/slog"

	"binascore.local/backend/client/internal/app"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/program"
)

func main() {
	app.Program.Main(map[string]program.Command{"install": install, "serve": serve})
}

func install(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	if err := flags.Parse(args); err != nil {
		return err
	}
	return app.Program.Install(ctx, cfg, log, *code, nil)
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger, _ []string) error {
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	done := make(chan struct{})
	go func() { a.Work(ctx); close(done) }()
	err = program.Serve(ctx, cfg, log, a.Stop, program.Server{Listen: cfg.Listen, Handler: a.Handler()})
	if ctx.Err() != nil {
		<-done
	}
	return err
}
