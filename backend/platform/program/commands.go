package program

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/certificate"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/logging"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/vault"
)

// Command does one thing of a program, such as "serve" or "install".
type Command func(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error

// Main runs a program with the first word after its name. Every program also
// has the commands "migrate", "new-key" and "health".
func (p Program) Main(commands map[string]Command) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := p.run(ctx, commands, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, p.Name+":", err)
		os.Exit(1)
	}
}

func (p Program) run(ctx context.Context, commands map[string]Command, args []string) error {
	if len(args) == 0 {
		return errors.New("say what to do, for example: serve")
	}
	if args[0] == "health" {
		return health(ctx)
	}
	command, known := commands[args[0]]
	switch args[0] {
	case "migrate":
		command, known = p.migrate, true
	case "new-key":
		command, known = p.newKey, true
	}
	if !known {
		return fmt.Errorf("%q is not known", args[0])
	}
	cfg, err := config.Load(os.Getenv, p.Name)
	if err != nil {
		return err
	}
	return command(ctx, cfg, logging.New(os.Stdout, p.Name, cfg.Release), args[1:])
}

// connect opens a database as its owner, with a login that the Vault makes for
// this one command.
func connect(ctx context.Context, client *vault.Client, i config.Institution) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(i.Database.URL())
	if err != nil {
		return nil, errors.New("the address of the database is not valid")
	}
	if cfg.User, cfg.Password, err = login(client, i)(ctx); err != nil {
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
	do func(tx pgx.Tx, client *vault.Client) error) error {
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
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return do(tx, client) })
	}
	return fmt.Errorf("institution %q is not in the settings", code)
}

func (p Program) migrate(ctx context.Context, cfg config.Config, log *slog.Logger, _ []string) error {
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
			ran, err := database.Migrate(ctx, conn, p.Sets...)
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

// Install fills a new, empty database: whose it is, its first data key, and
// what fill adds.
func (p Program) Install(ctx context.Context, cfg config.Config, log *slog.Logger, code string,
	fill func(ctx context.Context, tx pgx.Tx) error) error {
	err := asOwner(ctx, cfg, log, code, func(tx pgx.Tx, client *vault.Client) error {
		// The table takes one row only, so a second installation fails.
		if _, err := tx.Exec(ctx,
			`INSERT INTO platform.installation (program, institution, environment) VALUES ($1, $2, $3)`,
			p.Name, code, cfg.Environment); err != nil {
			return fmt.Errorf("is it installed already? %w", err)
		}
		if fill != nil {
			if err := fill(ctx, tx); err != nil {
				return err
			}
		}
		_, err := personal.AddKey(ctx, tx, client, p.DataKey(code))
		return err
	})
	if err != nil {
		return err
	}
	log.Info("installed", "institution", code, "environment", cfg.Environment)
	return nil
}

// newKey seals new values with a new key. Old values keep theirs and still
// open. The running servers take the new key over within a minute.
func (p Program) newKey(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("new-key", flag.ContinueOnError)
	code := flags.String("institution", "", "code of the institution")
	if err := flags.Parse(args); err != nil {
		return err
	}
	version := 0
	if err := asOwner(ctx, cfg, log, *code, func(tx pgx.Tx, client *vault.Client) error {
		if err := database.CheckInstallation(ctx, tx, p.installation(*code, cfg.Environment)); err != nil {
			return err
		}
		date, err := p.BusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		if version, err = personal.AddKey(ctx, tx, client, p.DataKey(*code)); err != nil {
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

// Server answers requests until the context ends.
type Server struct {
	Listen  string
	Handler http.Handler
	// Longest is how long one answer may take, a minute when it is empty.
	Longest time.Duration
}

// Serve runs all servers of a program. When the context ends it first calls
// stop, so the program says "not ready", waits until the entry has noticed,
// and then finishes what is still running. A payment in the middle is never
// cut off by a release.
func Serve(ctx context.Context, cfg config.Config, log *slog.Logger, stop func(), servers ...Server) error {
	var encrypted *tls.Config
	if cfg.Certificate.Certificate != "" {
		var err error
		if encrypted, err = cfg.Certificate.Server(); err != nil {
			return err
		}
	} else if cfg.Environment == "live" {
		return errors.New("live answers only with a certificate (BINAS_CERTIFICATE)")
	}
	failed := make(chan error, len(servers))
	var running []*http.Server
	for _, s := range servers {
		server := &http.Server{Addr: s.Listen, Handler: s.Handler, ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 30 * time.Second, WriteTimeout: cmp.Or(s.Longest, time.Minute), IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
		running = append(running, server)
		if encrypted != nil {
			server.TLSConfig = encrypted.Clone()
			go func() { failed <- server.ListenAndServeTLS("", "") }()
		} else {
			go func() { failed <- server.ListenAndServe() }()
		}
		log.Info("started", "listen", s.Listen, "encrypted", encrypted != nil, "environment", cfg.Environment, "institutions", len(cfg.Institutions))
	}
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stop()
	log.Info("stopping")
	time.Sleep(cfg.Drain)
	last, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var problems []error
	for _, s := range running {
		problems = append(problems, s.Shutdown(last))
	}
	return errors.Join(problems...)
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
	scheme, client := "http", http.DefaultClient
	// The worker has no certificate: it answers only this question, on its own machine.
	files := certificate.Files{Certificate: os.Getenv("BINAS_CERTIFICATE"), Key: os.Getenv("BINAS_CERTIFICATE_KEY"), Authority: os.Getenv("BINAS_AUTHORITY")}
	if files.Certificate != "" {
		check, err := files.Client()
		if err != nil {
			return err
		}
		if check.ServerName, err = files.Name(); err != nil {
			return err
		}
		scheme, client = "https", &http.Client{Transport: &http.Transport{TLSClientConfig: check}}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://127.0.0.1:"+port+"/v1/health/ready", nil)
	if err != nil {
		return err
	}
	answer, err := client.Do(request)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %d", answer.StatusCode)
	}
	return nil
}
