package clients

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// Permits is how a client gives a permission or takes it back.
const Permits action.Name = "clients.own.permission"

var permissions = []coreapi.ClientPermissionWhat{coreapi.PermissionOffers, coreapi.PermissionBureau, coreapi.PermissionPartners}

// Permissions says for what a client lets us use the own data. Who never said
// anything did not allow it.
func Permissions(ctx context.Context, q database.Querier, client uuid.UUID) ([]coreapi.ClientPermission, error) {
	out := make([]coreapi.ClientPermission, len(permissions))
	for n, what := range permissions {
		out[n].What = what
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (what) what, given, on_day FROM clients.permission WHERE client_id = $1 ORDER BY what, id DESC`, client)
	if err != nil {
		return nil, err
	}
	var p coreapi.ClientPermission
	_, err = pgx.ForEachRow(rows, []any{&p.What, &p.Given, &p.OnDay}, func() error {
		if n := slices.Index(permissions, p.What); n >= 0 {
			out[n] = p
			p.OnDay = nil
		}
		return nil
	})
	return out, err
}

// Permit keeps a yes or a no of a client.
func Permit(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID, what coreapi.ClientPermissionWhat, given bool) error {
	if !slices.Contains(permissions, what) {
		return httpapi.Wrong("what", "not_in_list", "this is not one of the choices")
	}
	office, err := Place(ctx, tx, client)
	if err != nil {
		return err
	}
	now, err := Permissions(ctx, tx, client)
	if err != nil {
		return err
	}
	if now[slices.Index(permissions, what)].Given == given {
		return record.Same
	}
	line := func() (*map[string]any, error) {
		list, err := Permissions(ctx, tx, client)
		if err != nil {
			return nil, err
		}
		return &map[string]any{"what": what, "given": list[slices.Index(permissions, what)].Given}, nil
	}
	_, err = record.Save(ctx, tx, c, audit.Line{Record: "clients.permission", ID: client, Office: office}, 0, nil, line, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO clients.permission (client_id, what, given, on_day, change_id) VALUES ($1, $2, $3, $4, $5)`, client, what, given, c.BusinessDate, c.ID)
		return err
	})
	return err
}
