package groups

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

// Bring adds a group or a center from another system, with its number there.
// Its members come after it, so it can begin without any.
func (m *Module) Bring(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, number string, since day.Date, in coreapi.GroupInput) error {
	if r.BusinessDate.Before(since) || since.Before(r.BusinessDate.AddMonths(-12*150)) {
		return httpapi.Wrong("since", "date_wrong", "this day cannot be right")
	}
	b := clients.Base{ID: id, Kind: coreapi.ClientKind(in.Kind), Name: in.Name, ExternalID: &number, Office: in.OfficeId, Staff: in.StaffId, RegisteredOn: since}
	if _, err := m.start(ctx, tx, k, r, b, nil, in); err != nil {
		return err
	}
	return clients.KeepOldNumber(ctx, tx, r, b, number)
}

// CountSince says how many members came into some groups after a change.
func CountSince(ctx context.Context, q database.Querier, list []uuid.UUID, after uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(*) FROM groups.member WHERE group_id = ANY($1) AND change_id > $2`, list, after).Scan(&n)
}

// Member is somebody who was in a group in another system.
type Member struct {
	Client uuid.UUID
	Since  day.Date
	Role   *string
}

// BringMembers adds the members that a group had in another system.
func (m *Module) BringMembers(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, group uuid.UUID, list []Member) error {
	b, err := clients.HoldBase(ctx, tx, group, nil)
	if err != nil {
		return err
	}
	members, from, roles := make([]uuid.UUID, len(list)), make([]day.Date, len(list)), []coreapi.GroupRole{}
	for n, x := range list {
		if members[n], from[n] = x.Client, x.Since; r.BusinessDate.Before(x.Since) || x.Since.Before(r.BusinessDate.AddMonths(-12*150)) {
			return wrongAt("since", n, "date_wrong", "this day cannot be right")
		}
		if x.Role != nil {
			roles = append(roles, coreapi.GroupRole{MemberId: x.Client, Role: *x.Role})
		}
	}
	names, err := m.come(ctx, tx, b, "members", members)
	if err != nil {
		return err
	}
	words, err := lead(ctx, tx, b, roles, nil, members)
	if err != nil {
		return err
	}
	if err := errors.Join(m.addSince(ctx, tx, r, group, members, from), giveRoles(ctx, tx, r, group, roles)); err != nil {
		return err
	}
	is := map[string]any{"members added": names}
	if len(words) > 0 {
		is["roles"] = words
	}
	_, err = clients.Touch(ctx, tx, k, r, group, nil, is)
	return err
}
