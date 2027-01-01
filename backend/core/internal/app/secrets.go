package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/secrets"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

const auditStorage = "audit_storage"

// secretsOf are all passwords and keys that this institution uses.
func (a *App) secretsOf(ctx context.Context, q database.Querier, i *program.Institution) ([]secrets.Secret, error) {
	list, err := a.messages.Secrets(ctx, q, i.Code)
	if err != nil {
		return nil, err
	}
	if s := i.Config.AuditStorage; s != nil {
		list = append(list, secrets.Secret{Name: auditStorage, Text: "Access to the storage of the audit trail", Base: s.Secret,
			Fields: []string{"access_key", "secret_key"}, UsedBy: []string{"core"}, Needed: true})
	}
	if s := i.Config.FileStorage; s != nil {
		list = append(list, secrets.Secret{Name: fileStorage, Text: "Access to the storage of photos and papers", Base: s.Secret,
			Fields: []string{"access_key", "secret_key"}, UsedBy: []string{"core"}, Needed: true})
	}
	all, err := partners.Secrets(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		for _, test := range []bool{true, false} {
			text := "Access to " + s.Name + " for real payments"
			if test {
				text = "Access to " + s.Name + " for tests"
			}
			list = append(list, secrets.Secret{Name: payments.SecretName(s.Code, test), Text: text, Base: payments.SecretBase(i.Code, s.Code, test), Fields: s.Fields, UsedBy: []string{"partner"}, Needed: !test && s.On})
		}
	}
	return append(list, secrets.Doors(i.Code)...), nil
}

func (a *App) secretWorker() secrets.Worker {
	return secrets.Worker{
		List: func(ctx context.Context, i *program.Institution) ([]secrets.Secret, error) {
			return a.secretsOf(ctx, i.Pool, i)
		},
		NewDataKey: func(ctx context.Context, i *program.Institution) error {
			_, err := inside.Ask[inside.NewDataKey](ctx, a.message, i, "POST", "/data-keys", struct{}{})
			return err
		},
		Due: a.access.SecretDue,
		Begin: func(ctx context.Context, tx pgx.Tx, name string) (change.Record, error) {
			date, err := organisation.HoldBusinessDate(ctx, tx)
			if err != nil {
				return change.Record{}, err
			}
			return change.OnServer(ctx, tx, action.Name(name), date, change.ServerWork)
		},
	}
}

// runSecrets does in the Vault what was approved, a few seconds later.
func (a *App) runSecrets(ctx context.Context, i *program.Institution) {
	w := a.secretWorker()
	var looked time.Time
	for {
		err := i.Check(ctx)
		if err == nil {
			err = w.Work(ctx, i)
		}
		if err == nil && time.Since(looked) > 10*time.Minute {
			err = w.LookAtDates(ctx, i)
			looked = time.Now()
		}
		wait := 5 * time.Second
		if err != nil && ctx.Err() == nil {
			a.log.Error("the work on passwords and keys did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
			wait = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (a *App) GetVault(ctx context.Context, _ coreapi.GetVaultRequestObject) (coreapi.GetVaultResponseObject, error) {
	v, err := secrets.State(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.GetVault200JSONResponse(v), nil
}

func (a *App) ListSecrets(ctx context.Context, _ coreapi.ListSecretsRequestObject) (coreapi.ListSecretsResponseObject, error) {
	i := current(ctx)
	list, err := a.secretsOf(ctx, i.Pool, i)
	if err != nil {
		return nil, err
	}
	items, err := secrets.List(ctx, i, list, access.Names)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSecrets200JSONResponse{Items: items}, nil
}

// PutSecretValue changes nothing yet, so it needs no second person. It still
// asks for the right to change.
func (a *App) PutSecretValue(ctx context.Context, r coreapi.PutSecretValueRequestObject) (coreapi.PutSecretValueResponseObject, error) {
	if _, err := a.access.ReachWith(ctx, current(ctx), secrets.Save, nil); err != nil {
		return nil, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	list, err := a.secretsOf(ctx, i.Pool, i)
	if err != nil {
		return nil, err
	}
	if err := secrets.Put(ctx, i, list, me.Actor(), r.Secret, r.Value, r.Body.Values); err != nil {
		return nil, err
	}
	return coreapi.PutSecretValue200JSONResponse(isDone), nil
}

func (a *App) SaveSecret(ctx context.Context, r coreapi.SaveSecretRequestObject) (coreapi.SaveSecretResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		list, err := a.secretsOf(ctx, tx, current(ctx))
		if err != nil {
			return 0, err
		}
		return secrets.Use(ctx, tx, current(ctx), list, c, r.Secret, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveSecret200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) TakeSecretBack(ctx context.Context, r coreapi.TakeSecretBackRequestObject) (coreapi.TakeSecretBackResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return secrets.Back(ctx, tx, c, r.Secret, r.Body.Version)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TakeSecretBack200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListVaultKeys(ctx context.Context, _ coreapi.ListVaultKeysRequestObject) (coreapi.ListVaultKeysResponseObject, error) {
	list, err := secrets.Keys(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListVaultKeys200JSONResponse{Items: list}, nil
}

func (a *App) RotateVaultKey(ctx context.Context, r coreapi.RotateVaultKeyRequestObject) (coreapi.RotateVaultKeyResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return secrets.Rotate(ctx, tx, c, r.VaultKey)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RotateVaultKey200JSONResponse(d), nil
}
