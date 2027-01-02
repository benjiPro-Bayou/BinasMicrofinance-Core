// Package program holds what every program of Binas Core does the same way:
// it opens the database of each institution, reads its keys, says whether it
// is ready, and runs the commands of the owner.
package program

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/vault"
)

// Program says which one it is.
type Program struct {
	Name string // also the start of its names in the Vault
	// Reads names the program whose database this one reads. It has none of
	// its own then, and no keys for personal data.
	Reads string
	// Sets are all database changes in their order.
	Sets []database.Set
	// BusinessDate is the date that a command on the server is recorded with.
	BusinessDate func(ctx context.Context, tx pgx.Tx) (day.Date, error)
}

// DataKey is the name of the key in the Vault that closes the data keys. The
// policies in deploy/vault allow these names and no others.
func (p Program) DataKey(institution string) string { return p.Name + "-" + institution + "-data" }

// Institution is one institution inside a running program.
type Institution struct {
	Code   string
	Pool   *pgxpool.Pool
	Config config.Institution
	Vault  *vault.Client
	// Main is a small pool to the database in charge, when Pool reads a copy
	// of it. Else it is empty.
	Main *pgxpool.Pool
	// Programs is how this program checks the certificates of the others.
	Programs *tls.Config

	program     Program
	environment string
	worked      atomic.Int64 // when the background work last succeeded

	keysMu sync.Mutex
	keys   *personal.Keys

	mu      sync.Mutex
	problem error
	checked time.Time
}

// Institutions are all institutions of a running program.
type Institutions struct {
	List  []*Institution
	Vault *vault.Client

	log    *slog.Logger
	byHost map[string]*Institution
}

// Open connects the institutions. The statement timeout is short for answers
// and long for the work in the background.
func (p Program) Open(ctx context.Context, cfg config.Config, log *slog.Logger, statement time.Duration) (*Institutions, error) {
	client, err := vault.Open(ctx, cfg.Vault, log)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}
	programs, err := cfg.Certificate.Client()
	if err != nil {
		return nil, err
	}
	all := &Institutions{log: log, Vault: client, byHost: map[string]*Institution{}}
	for _, i := range cfg.Institutions {
		in := &Institution{Code: i.Code, Config: i, Vault: client, Programs: programs, program: p, environment: cfg.Environment}
		all.List = append(all.List, in)
		enter := login(client, i)
		in.Pool, err = database.Open(ctx, i.Database.URL(), enter, database.Options{
			MaxConnections: cfg.MaxConnections, StatementTimeout: statement, LockTimeout: 5 * time.Second,
		})
		if err == nil && i.Database.Copy {
			in.Main, err = database.Open(ctx, i.Database.InCharge().URL(), enter, database.Options{
				MaxConnections: 2, StatementTimeout: 5 * time.Second, LockTimeout: 5 * time.Second,
			})
		}
		if err != nil {
			all.Close()
			return nil, fmt.Errorf("institution %s: %w", i.Code, err)
		}
		for _, h := range i.Hosts {
			all.byHost[h] = in
		}
		// A database that is down can come back. One that belongs to somebody
		// else is a mistake in the settings, and the program must not start.
		if err := in.Check(ctx); errors.Is(err, database.ErrWrongDatabase) {
			all.Close()
			return nil, fmt.Errorf("institution %s: %w", i.Code, err)
		}
	}
	return all, nil
}

// login asks the Vault for the user and password of each new connection.
func login(client *vault.Client, i config.Institution) database.Login {
	logins := client.DatabaseLogins(i.Database.VaultRole)
	return func(ctx context.Context) (string, string, error) {
		l, err := logins.Current(ctx)
		return l.User, l.Password, err
	}
}

func (all *Institutions) Close() {
	for _, i := range all.List {
		for _, pool := range []*pgxpool.Pool{i.Pool, i.Main} {
			if pool != nil {
				pool.Close()
			}
		}
	}
}

// ByHost finds the institution by the address of a request, with or without
// its port.
func (all *Institutions) ByHost(host string) (*Institution, bool) {
	host = strings.ToLower(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	i, ok := all.byHost[host]
	return i, ok
}

func (all *Institutions) ByCode(code string) (*Institution, bool) {
	for _, i := range all.List {
		if i.Code == code {
			return i, true
		}
	}
	return nil, false
}

// NotReady gives the institutions that cannot be served at this moment.
func (all *Institutions) NotReady(ctx context.Context) []string {
	var list []string
	for _, i := range all.List {
		if err := i.Check(ctx); err != nil {
			all.log.Warn("institution not ready", "institution", i.Code, "error", err.Error())
			list = append(list, i.Code)
		}
	}
	return list
}

// Watch keeps the session with the Vault and takes over new data keys. It
// ends with the context.
func (all *Institutions) Watch(ctx context.Context) {
	go all.Vault.Run(ctx)
	every := time.NewTicker(time.Minute)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		for _, i := range all.List {
			if i.program.Reads != "" {
				continue
			}
			keys, err := i.Keys(ctx)
			if err == nil {
				err = keys.Refresh(ctx)
			}
			if err != nil && ctx.Err() == nil {
				all.log.Warn("data keys not read", "institution", i.Code, "error", err.Error())
			}
		}
	}
}

// Each does one piece of background work for every institution again and again
// until the context ends. One institution never waits for another.
func (all *Institutions) Each(ctx context.Context, every time.Duration, work func(context.Context, *Institution) error) {
	var running sync.WaitGroup
	for _, i := range all.List {
		running.Go(func() {
			for {
				wait := every
				// Never write into a database that belongs to somebody else.
				err := i.Check(ctx)
				if err == nil {
					err = work(ctx, i)
				}
				if err == nil {
					i.worked.Store(time.Now().Unix())
				} else if ctx.Err() == nil {
					wait = max(every, 5*time.Second) // no flood while a database is down
					all.log.Error("background work failed", "alert", "work_failed", "institution", i.Code, "error", err.Error())
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		})
	}
	running.Wait()
}

// Worked says yes while the background work of every institution succeeds. It
// is only for a program with work of at least each minute: where the only work is
// to tidy up now and then, it says no five minutes after the start.
func (all *Institutions) Worked() bool {
	for _, i := range all.List {
		if time.Since(time.Unix(i.worked.Load(), 0)) > 5*time.Minute {
			return false
		}
	}
	return true
}

// Check asks the database at most once in two seconds, however often the
// servers ask for the health of the program.
func (i *Institution) Check(ctx context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if time.Since(i.checked) < 2*time.Second {
		return i.problem
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	i.problem = i.ask(ctx)
	i.checked = time.Now()
	return i.problem
}

func (i *Institution) ask(ctx context.Context) error {
	missing, err := database.Missing(ctx, i.Pool, i.program.Sets...)
	if err != nil {
		return err
	}
	if missing > 0 {
		return fmt.Errorf("%d database changes of this release are missing", missing)
	}
	if err := database.CheckInstallation(ctx, i.Pool, i.program.installation(i.Code, i.environment)); err != nil {
		return err
	}
	if i.program.Reads != "" {
		return nil
	}
	_, err = i.Keys(ctx)
	return err
}

func (p Program) installation(institution, environment string) database.Installation {
	return database.Installation{Program: cmp.Or(p.Reads, p.Name), Institution: institution, Environment: environment}
}

// Keys opens the keys for personal data the first time and then keeps them in
// memory. An institution without its keys is not ready.
func (i *Institution) Keys(ctx context.Context) (*personal.Keys, error) {
	i.keysMu.Lock()
	defer i.keysMu.Unlock()
	if i.keys == nil {
		k, err := personal.Load(ctx, i.Pool, i.Vault, i.program.DataKey(i.Code))
		if err != nil {
			return nil, err
		}
		i.keys = k
	}
	return i.keys, nil
}
