package access

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/program"
)

// First is one of the first two administrators.
type First struct {
	Username, FirstName, LastName, Email, Phone string
	// App: also give the key of an authenticator app, so that a new live
	// system can start before an SMS company is connected.
	App bool
}

// FirstAccess is shown once, on the server.
type FirstAccess struct{ Code, AppKey, AppAddress string }

// AddFirst adds an administrator from the server itself. It only helps to
// start: once two administrators have chosen a password, they do the rest.
// Until then, the same name gets a new code.
func (m *Module) AddFirst(ctx context.Context, i *program.Institution, f First) (out FirstAccess, err error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	name := cleanName(f.Username)
	institution, err := organisation.Institution(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if err := holdRights(ctx, tx); err != nil {
			return err
		}
		r, err := readRules(ctx, tx)
		if err != nil {
			return err
		}
		ready, err := administrators(ctx, tx, r.today())
		if err != nil {
			return err
		}
		if len(ready) >= fewestAdministrators {
			return errors.New("two administrators can sign in already; they add everybody else in the portal")
		}
		a, known, err := one(ctx, tx, r.today(), `u.username = $2`, name)
		if err != nil {
			return err
		}
		if known && (a.Password != "" || !a.Administrator) {
			return fmt.Errorf("%s has a user already", name)
		}
		if !known {
			top, err := organisation.TopOffice(ctx, tx)
			if err != nil {
				return err
			}
			date, err := organisation.HoldBusinessDate(ctx, tx)
			if err != nil {
				return err
			}
			c, err := change.OnServer(ctx, tx, "access.user.save", date, change.ServerWork)
			if err != nil {
				return err
			}
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := m.Save(ctx, tx, keys, c, id, coreapi.UserInput{Username: name, FirstName: f.FirstName, LastName: f.LastName, Email: &f.Email,
				Phone: &f.Phone, OfficeId: top, StartsOn: r.today(), Status: coreapi.UserInputStatusActive}); err != nil {
				return err
			}
			role, err := m.addStartingRoles(ctx, tx, c)
			if err != nil {
				return err
			}
			if _, err := m.withRights(ctx, tx, keys, r, func() error {
				_, err := m.giveRoles(ctx, tx, c, r, id, coreapi.UserRolesInput{Version: 1, Roles: []struct {
					EndsOn   *coreapi.Day        `json:"ends_on,omitempty"`
					OfficeId *openapi_types.UUID `json:"office_id,omitempty"`
					RoleId   openapi_types.UUID  `json:"role_id"`
					StartsOn coreapi.Day         `json:"starts_on"`
				}{{RoleId: role, StartsOn: r.today()}}})
				return err
			}); err != nil {
				return err
			}
			if a, _, err = one(ctx, tx, r.today(), `u.id = $2`, id); err != nil {
				return err
			}
		}
		if f.App {
			key, sealed, err := sealedAppKey(keys, a.ID)
			if err != nil {
				return err
			}
			out.AppKey, out.AppAddress = key, appAddress(institution.Name, name, key)
			if _, err := tx.Exec(ctx, `UPDATE access.proof SET app = $2, app_linked_at = clock_timestamp() WHERE user_id = $1`, a.ID, sealed); err != nil {
				return err
			}
		}
		who := Person{change.User, a.ID}
		if err := hold(ctx, tx, who); err != nil {
			return err
		}
		out.Code, _, _, err = add(ctx, tx, keys, who, FirstCode, uuid.Nil)
		return err
	})
	return out, err
}

// Watch tells the administrators about dangers that no request notices. It
// runs every few seconds on every worker; the table lets one of them tell.
func (m *Module) Watch(ctx context.Context, i *program.Institution) error {
	if contact := i.Vault.Contact(); time.Since(contact) > 45*time.Second {
		if err := m.onceAt(ctx, i, vaultAway, "vault "+contact.UTC().Format("2006-01-02 15"), contact); err != nil {
			return err
		}
	}
	if err := m.tellEndingKeys(ctx, i); err != nil {
		return err
	}
	var checked *time.Time
	if err := i.Pool.QueryRow(ctx, `
		SELECT max(checked_at) FROM platform.audit_check WHERE checked_at > clock_timestamp() - interval '7 days' AND jsonb_array_length(problems) > 0`).
		Scan(&checked); err != nil || checked == nil {
		return err
	}
	return m.onceAt(ctx, i, auditChanged, "audit "+checked.UTC().Format(time.RFC3339), *checked)
}

// JobFailed tells that a job stopped, once for each time that it did.
func (m *Module) JobFailed(ctx context.Context, i *program.Institution, about string, at time.Time) error {
	return m.onceAt(ctx, i, jobFailed, "job "+about, at)
}

// ReportFailed tells once that a report by time could not be made.
func (m *Module) ReportFailed(ctx context.Context, i *program.Institution, about, name string, at time.Time) error {
	r, err := m.rules(ctx, i)
	if err != nil {
		return err
	}
	return m.once(ctx, i, reportFailed, about, map[string]string{"report": name, "time": r.moment(at)})
}

// SecretDue reminds once that a password or key needs a change.
func (m *Module) SecretDue(ctx context.Context, i *program.Institution, about, name string, on time.Time) error {
	return m.once(ctx, i, secretDue, about, map[string]string{"secret": name, "time": on.Format("2 Jan 2006")})
}

// Exported tells who watches over exports about a large file.
func (m *Module) Exported(ctx context.Context, i *program.Institution, actor change.Actor, rows int) error {
	r, err := readRules(ctx, i.Pool)
	if err != nil || rows <= r.ExportToldRows {
		return err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		names, err := Names(ctx, tx, []uuid.UUID{actor.ID})
		if err != nil {
			return err
		}
		return m.tellThose(ctx, tx, keys, r, "reports.run.view", actor.ID, nil, largeExport,
			map[string]string{"user": names[actor.ID], "rows": strconv.Itoa(rows), "time": r.moment(time.Now())})
	})
}

func (m *Module) onceAt(ctx context.Context, i *program.Institution, kind, about string, at time.Time) error {
	r, err := m.rules(ctx, i)
	if err != nil {
		return err
	}
	return m.once(ctx, i, kind, about, map[string]string{"time": r.moment(at)})
}

func (m *Module) once(ctx context.Context, i *program.Institution, kind, about string, values map[string]string) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		added, err := tx.Exec(ctx, `INSERT INTO access.alert_sent (about) VALUES ($1) ON CONFLICT DO NOTHING`, about)
		if err != nil || added.RowsAffected() == 0 {
			return err
		}
		return m.alert(ctx, tx, keys, uuid.Nil, kind, values)
	})
}
