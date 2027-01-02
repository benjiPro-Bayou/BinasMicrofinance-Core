package field

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// mostVisits in one answer.
const mostVisits = 500

func visits(ctx context.Context, q database.Querier, rest string, args ...any) ([]coreapi.FieldVisit, error) {
	rows, err := q.Query(ctx, `SELECT id, user_id, client_id, day, purpose, state, note, version FROM field.visit `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (v coreapi.FieldVisit, err error) {
		return v, r.Scan(&v.Id, &v.User.Id, &v.Client.Id, &v.Day, &v.Purpose, &v.State, &v.Note, &v.Version)
	})
	if err != nil {
		return nil, err
	}
	var people, who []uuid.UUID
	for _, v := range list {
		people, who = append(people, v.User.Id), append(who, v.Client.Id)
	}
	users, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	for n := range list {
		list[n].User.Name, list[n].Client.Name = users[list[n].User.Id], names[list[n].Client.Id]
	}
	return list, nil
}

// Visits gives the visits of some days, of everybody in the own offices or of
// one person.
func Visits(ctx context.Context, q database.Querier, p coreapi.ListFieldVisitsParams) (out coreapi.FieldVisitList, err error) {
	from, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	if p.From != nil {
		from = *p.From
	}
	to := from.Add(31)
	if p.To != nil {
		to = *p.To
	}
	out.Items, err = visits(ctx, q, `WHERE ($1::uuid[] IS NULL OR office_id = ANY($1)) AND ($2::uuid IS NULL OR user_id = $2) AND day BETWEEN $3 AND $4 ORDER BY day, id LIMIT $5`, reach.List(ctx), p.User, from, to, mostVisits)
	return out, err
}

// SaveVisit plans a visit or writes down how it went. Only the officer whose
// visit it is changes it.
func SaveVisit(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FieldVisitInput) (int, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return 0, err
	}
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"purpose": &in.Purpose, "note": in.Note}); err != nil {
		return 0, err
	}
	if !in.State.Valid() {
		return 0, httpapi.Wrong("state", "not_in_list", "this is not one of the choices")
	}
	who, err := clients.Shorts(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	x, there := who[in.ClientId]
	if !there {
		return 0, httpapi.Wrong("client_id", "not_found", "there is no such client")
	}
	if err := reach.Check(ctx, x.Office); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: recordVisit, ID: id, Office: me.Office}, in.Version, map[string]error{"visit_pkey": record.Changed}, func() (*coreapi.FieldVisit, error) {
		list, err := visits(ctx, tx, `WHERE id = $1`, id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return &list[0], nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO field.visit (id, user_id, office_id, client_id, day, purpose, state, note, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10 + 1)`,
			`UPDATE field.visit SET client_id = $4, day = $5, purpose = $6, state = $7, note = $8, change_id = $9, version = version + 1 WHERE id = $1 AND user_id = $2 AND $3::uuid IS NOT NULL AND version = $10`,
			id, me.ID, me.Office, in.ClientId, in.Day, in.Purpose, in.State, in.Note, c.ID)
	})
}
