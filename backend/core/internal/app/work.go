package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/storage"
)

// NewWorker is the program without the web part: it does the work in the
// background. Several may run; for each kind of work only one does it.
func NewWorker(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	return open(ctx, cfg, log, 30*time.Minute)
}

// Work runs until the context ends.
func (a *App) Work(ctx context.Context) {
	go a.Watch(ctx)
	var all sync.WaitGroup
	for _, i := range a.institutions {
		all.Go(func() {
			every := time.NewTicker(time.Minute)
			defer every.Stop()
			for {
				if err := a.minute(ctx, i); err == nil {
					i.worked.Store(time.Now().Unix())
				} else if ctx.Err() == nil {
					a.log.Error("background work failed", "alert", "work_failed", "institution", i.code, "error", err.Error())
				}
				select {
				case <-ctx.Done():
					return
				case <-every.C:
				}
			}
		})
	}
	all.Wait()
}

// Worked says yes while the background work of every institution succeeds.
func (a *App) Worked(w http.ResponseWriter, _ *http.Request) {
	for _, i := range a.institutions {
		if time.Since(time.Unix(i.worked.Load(), 0)) > 5*time.Minute {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (a *App) minute(ctx context.Context, i *institution) error {
	// Never write into a database that belongs to somebody else.
	if err := i.check(ctx, a.cfg.Environment); err != nil {
		return err
	}
	return a.keeper(i).Work(ctx)
}

// MakeStorage makes the storage for the audit copy of a new institution.
func (a *App) MakeStorage(ctx context.Context, code string) error {
	for _, i := range a.institutions {
		if i.code == code && i.config.AuditStorage != nil {
			bucket, err := a.auditStorage(ctx, i)
			if err != nil {
				return err
			}
			return bucket.MakeLocked(ctx)
		}
	}
	return fmt.Errorf("institution %q has no audit_storage in the settings", code)
}

// auditStorage reads the access each time, so it can change without a stop.
func (a *App) auditStorage(ctx context.Context, i *institution) (*storage.Bucket, error) {
	s := i.config.AuditStorage
	access, err := a.vault.Secret(ctx, s.Secret)
	if err != nil {
		return nil, err
	}
	return storage.Open(storage.Config{Endpoint: s.Endpoint, Bucket: s.Bucket, Plain: s.Plain,
		AccessKey: access["access_key"], SecretKey: access["secret_key"]})
}

func (a *App) keeper(i *institution) audit.Keeper {
	k := audit.Keeper{Pool: i.pool, Log: a.log.With("institution", i.code),
		Sign: func(ctx context.Context, content []byte) (string, error) {
			return a.vault.Sign(ctx, auditKey(i.code), content)
		},
		Keys: func(ctx context.Context) (audit.Verifier, error) { return a.vault.PublicKeys(ctx, auditKey(i.code)) }}
	if s := i.config.AuditStorage; s != nil {
		k.KeepDays = s.KeepDays
		k.Storage = func(ctx context.Context) (*storage.Bucket, error) { return a.auditStorage(ctx, i) }
	}
	return k
}
