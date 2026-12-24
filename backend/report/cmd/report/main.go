// The report program: it works out the reports. It reads the database of the
// core through a few views, changes nothing and keeps nothing. When it stops,
// everything else goes on.
//
//	report serve    answer the core
//	report health   ask a running program whether it is ready
package main

import (
	"context"
	"log/slog"
	"time"

	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/report/internal/app"
)

func main() {
	app.Program.Main(map[string]program.Command{"serve": serve})
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger, _ []string) error {
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()
	go a.Watch(ctx)
	return program.Serve(ctx, cfg, log, a.Stop, program.Server{Listen: cfg.Listen, Handler: a.Handler()},
		program.Server{Listen: cfg.InsideListen, Handler: a.Inside(), Longest: inside.ReportLimit + 30*time.Second})
}
