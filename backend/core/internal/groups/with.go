package groups

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/personal"
)

// What happens to a client goes along with the groups.

// belongs gives the name of the group of a person or a company, or of the
// center of a group.
func belongs(ctx context.Context, q database.Querier, client uuid.UUID) (string, error) {
	in, err := placeOf(ctx, q, client)
	if err != nil || len(in) == 0 {
		return "", err
	}
	names, err := clients.Names(ctx, q, []uuid.UUID{in[client].group})
	return names[in[client].group], err
}

func (m *Module) holds(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error) {
	who, err := clients.Shorts(ctx, q, []uuid.UUID{client})
	if err != nil || who[client].Kind == coreapi.ClientGroupKind {
		return nil, err // a group that ends leaves its center
	}
	group, err := belongs(ctx, q, client)
	if err != nil || group == "" {
		return nil, err
	}
	return []string{"the client is a member of " + group}, nil
}

// closed ends everything of a group that was closed. Its members stay clients.
func (m *Module) closed(ctx context.Context, tx pgx.Tx, r change.Record, client uuid.UUID) error {
	for _, sql := range []string{
		`UPDATE groups.member SET until_on = $2, reason = 'The group was closed' WHERE (group_id = $1 OR member_id = $1) AND until_on IS NULL`,
		`UPDATE groups.role SET until_on = $2 WHERE group_id = $1 AND until_on IS NULL`} {
		if _, err := tx.Exec(ctx, sql, client, r.BusinessDate); err != nil {
			return err
		}
	}
	_, err := end(ctx, tx, client, r.BusinessDate)
	return err
}

func (m *Module) stays(ctx context.Context, q database.Querier, client uuid.UUID, alone bool) error {
	if !alone {
		return nil
	}
	group, err := belongs(ctx, q, client)
	if err != nil {
		return err
	}
	if group != "" {
		return problem("in_group", "this client is a member of "+group+"; move all of it, or take the client out first")
	}
	_, err = everybody(ctx, q, client)
	return err
}

// everybody gives the members of a group, or the groups of a center with their
// members.
func everybody(ctx context.Context, q database.Querier, client uuid.UUID) ([]uuid.UUID, error) {
	members, err := Members(ctx, q, client)
	if err != nil || len(members) == 0 {
		return nil, err
	}
	below, err := Members(ctx, q, members...)
	if len(below) > mostAtOnce {
		return nil, problem("too_many", "too many clients would go along; do it with one group after the other")
	}
	return append(members, below...), err
}

func (m *Module) moved(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, client uuid.UUID, w clients.Way) error {
	members, err := Members(ctx, tx, client)
	if err != nil || len(members) == 0 {
		return err
	}
	return m.clients.MoveAll(ctx, tx, k, r, members, w)
}

func (m *Module) assigned(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, client uuid.UUID, from, to *uuid.UUID) error {
	members, err := everybody(ctx, tx, client)
	if err != nil || len(members) == 0 {
		return err
	}
	return clients.AssignAll(ctx, tx, k, r, members, from, to)
}

// joined gives the groups and meetings of a double record to the one that
// stays.
func (m *Module) joined(ctx context.Context, tx pgx.Tx, r change.Record, from, to uuid.UUID) error {
	in, err := placeOf(ctx, tx, from, to)
	if err != nil {
		return err
	}
	a, first := in[from]
	b, second := in[to]
	if first && second && a.group != b.group {
		return problem("in_two_groups", "both records are members of a group; take one of them out first")
	}
	if first && second {
		if _, err := tx.Exec(ctx, `UPDATE groups.member SET until_on = $2, reason = 'Joined with another record' WHERE member_id = $1 AND until_on IS NULL`, from, r.BusinessDate); err != nil {
			return err
		}
	}
	for _, sql := range []string{
		`UPDATE groups.role a SET until_on = $3 WHERE member_id = $1 AND until_on IS NULL
			AND EXISTS (SELECT FROM groups.role b WHERE b.member_id = $2 AND b.group_id = a.group_id AND b.role = a.role AND b.until_on IS NULL)`,
		`UPDATE groups.role SET member_id = $2 WHERE member_id = $1 AND $3::date IS NOT NULL`,
		`UPDATE groups.meeting m SET present = x.present, late = x.late, absent = x.absent, leave = x.leave FROM (
				SELECT group_id, held_on, CASE WHEN there THEN array_remove(present, $1) ELSE array_replace(present, $1, $2) END AS present,
					CASE WHEN there THEN array_remove(late, $1) ELSE array_replace(late, $1, $2) END AS late,
					CASE WHEN there THEN array_remove(absent, $1) ELSE array_replace(absent, $1, $2) END AS absent,
					CASE WHEN there THEN array_remove(leave, $1) ELSE array_replace(leave, $1, $2) END AS leave
				FROM (SELECT *, $2 = ANY(present || late || absent || leave) AS there FROM groups.meeting
					WHERE group_id IN (SELECT group_id FROM groups.member WHERE member_id = $1) AND $1 = ANY(present || late || absent || leave)) y) x
			WHERE m.group_id = x.group_id AND m.held_on = x.held_on AND $3::date IS NOT NULL`,
		`UPDATE groups.member SET member_id = $2 WHERE member_id = $1 AND $3::date IS NOT NULL`} {
		if _, err := tx.Exec(ctx, sql, from, to, r.BusinessDate); err != nil {
			return err
		}
	}
	return nil
}
