package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/program"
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
	for _, i := range a.institutions.List {
		go a.watchDangers(ctx, i)
		go a.countLedger(ctx, i)
		go a.runJobs(ctx, i)
		for range filesAtOnce {
			go a.runImports(ctx, i)
		}
		go a.runSecrets(ctx, i)
		go a.runClients(ctx, i)
		go a.runMessages(ctx, i)
		go a.runBulk(ctx, i)
		go a.runLimits(ctx, i)
		go a.runReports(ctx, i)
		go a.runMonitoring(ctx, i)
		go a.runPayments(ctx, i)
		go a.runAliases(ctx, i)
	}
	a.institutions.Each(ctx, time.Minute, func(ctx context.Context, i *program.Institution) error {
		return errors.Join(a.keeper(i).Work(ctx), a.access.KeepReviews(ctx, i), a.approvals.Keep(ctx, i))
	})
}

// watchDangers tells the administrators what no request notices. It is apart
// from the work on the audit trail, whose trouble it may have to tell.
func (a *App) watchDangers(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(15 * time.Second)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		err := i.Check(ctx)
		if err == nil {
			err = errors.Join(a.access.Watch(ctx, i), a.tellFailures(ctx, i))
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("alerts to the administrators failed", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
	}
}

// countLedger adds what waits for busy accounts and counts the totals, a few
// seconds behind. It is apart, so that slow other work does not hold it up.
func (a *App) countLedger(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(3 * time.Second)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		if err := ledger.Count(ctx, i); err != nil && ctx.Err() == nil {
			a.log.Error("the totals of the ledger were not counted", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
	}
}

// Worked says yes while the background work of every institution succeeds.
func (a *App) Worked(w http.ResponseWriter, _ *http.Request) {
	if !a.institutions.Worked() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// MakeStorage makes the storage of a new institution: for the audit copy, and
// for photos and papers.
func (a *App) MakeStorage(ctx context.Context, code string) error {
	if i, known := a.institutions.ByCode(code); known && i.Config.AuditStorage != nil {
		bucket, err := a.auditStorage(ctx, i)
		if err == nil {
			err = bucket.MakeLocked(ctx)
		}
		if err == nil {
			err = a.makeFilePlaces(ctx, i)
		}
		return err
	}
	return fmt.Errorf("institution %q has no audit_storage in the settings", code)
}

func errUnknown(code string) error { return fmt.Errorf("institution %q is not in the settings", code) }

// auditStorage reads the access each time, so it can change without a stop.
func (a *App) auditStorage(ctx context.Context, i *program.Institution) (*storage.Bucket, error) {
	return a.openStorage(ctx, i, auditStorage, i.Config.AuditStorage, i.Config.AuditStorage.Endpoint)
}

func (a *App) openStorage(ctx context.Context, i *program.Institution, name string, s *config.Storage, endpoint string) (*storage.Bucket, error) {
	place, err := secrets.Places(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	access, err := i.Vault.Secret(ctx, place(name, s.Secret))
	if err != nil {
		return nil, err
	}
	return storage.Open(storage.Config{Endpoint: endpoint, Bucket: s.Bucket, Plain: s.Plain, Tries: 3,
		AccessKey: access["access_key"], SecretKey: access["secret_key"]})
}

func (a *App) keeper(i *program.Institution) audit.Keeper {
	k := audit.Keeper{Pool: i.Pool, Log: a.log.With("institution", i.Code),
		Sign: func(ctx context.Context, content []byte) (string, error) {
			return i.Vault.Sign(ctx, auditKey(i.Code), content)
		},
		Keys: func(ctx context.Context) (audit.Verifier, error) { return i.Vault.PublicKeys(ctx, auditKey(i.Code)) }}
	if s := i.Config.AuditStorage; s != nil {
		k.KeepDays = s.KeepDays
		k.Storage = func(ctx context.Context) (*storage.Bucket, error) { return a.auditStorage(ctx, i) }
	}
	return k
}
