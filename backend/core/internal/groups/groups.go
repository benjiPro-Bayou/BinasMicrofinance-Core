// Package groups keeps who belongs to a group or a center, who leads it, when
// it meets and who came. Name, number, office and staff of a group are those
// of a client and are kept by the module clients.
package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view"}
	return []action.Definition{
		{Name: "groups.group.view", Kind: action.View, Text: "Find and see groups, centers and their meetings", Needs: see},
		{Name: "groups.group.save", Kind: action.Change, Text: "Make or rename a group or a center, and say when it meets", Needs: append(see, "groups.group.view", "organisation.office.view", "organisation.employee.view")},
		{Name: "groups.member.change", Kind: action.Change, Text: "Add, move and take out members, and say who leads a group", Needs: append(see, "groups.group.view")},
		{Name: "groups.meeting.save", Kind: action.Change, Text: "Record who came to a meeting", Needs: append(see, "groups.group.view")},
	}
}

const (
	// mostGroups in one center.
	mostGroups = 100
	// mostAtOnce: so many clients at most go along with a change of their
	// group, because all of it is one step.
	mostAtOnce = 1000
)

// Module changes groups together with the clients in them.
type Module struct {
	// Bound says why members cannot leave a group now, such as an open group
	// loan.
	Bound []func(ctx context.Context, q database.Querier, group uuid.UUID, members []uuid.UUID) error

	clients *clients.Module
}

// Join lets everything that happens to a client go along with the groups.
func (m *Module) Join(c *clients.Module) {
	m.clients = c
	c.Holds = append(c.Holds, m.holds)
	c.Closed = append(c.Closed, m.closed)
	c.Stays = append(c.Stays, m.stays)
	c.Moved = append(c.Moved, m.moved)
	c.Assigned = append(c.Assigned, m.assigned)
	c.Joined = append(c.Joined, m.joined)
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

func wrongAt(field string, n int, code, message string) error {
	return httpapi.Wrong(fmt.Sprintf("%s.%d", field, n), code, message)
}

// place is where a client is a member, or a group in its center.
type place struct {
	group uuid.UUID
	from  day.Date
}

// placeOf gives the place of now of each client who has one.
func placeOf(ctx context.Context, q database.Querier, ids ...uuid.UUID) (map[uuid.UUID]place, error) {
	rows, err := q.Query(ctx, `SELECT member_id, group_id, from_on FROM groups.member WHERE member_id = ANY($1) AND until_on IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]place{}
	var id uuid.UUID
	var p place
	_, err = pgx.ForEachRow(rows, []any{&id, &p.group, &p.from}, func() error { out[id] = p; return nil })
	return out, err
}

func ids(ctx context.Context, q database.Querier, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Members gives the members of now of some groups, or the groups of centers.
func Members(ctx context.Context, q database.Querier, groups ...uuid.UUID) ([]uuid.UUID, error) {
	return ids(ctx, q, `SELECT member_id FROM groups.member WHERE group_id = ANY($1) AND until_on IS NULL ORDER BY member_id`, groups)
}

// called gives a client for a person who decides: the name and the number.
func called(s clients.Short) string { return s.Name + ", " + s.Number }

// Save makes a group or a center, or changes its name.
func (m *Module) Save(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.GroupInput) (int, error) {
	if !in.Kind.Valid() {
		return 0, httpapi.Wrong("kind", "field_wrong", "this is neither a group nor a center")
	}
	b := clients.Base{ID: id, Kind: coreapi.ClientKind(in.Kind), Name: in.Name, ExternalID: in.ExternalId, Office: in.OfficeId, Staff: in.StaffId, Version: in.Version}
	if in.Version > 0 {
		b, err := clients.SaveBase(ctx, tx, k, r, b, nil)
		return b.Version, err
	}
	if _, err := clients.GetBase(ctx, tx, id); !errors.Is(err, record.NotFound) {
		if err == nil {
			err = record.Changed
		}
		return 0, err
	}
	rules, err := clients.Rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	members := value(in.Members)
	if !b.IsCenter() && len(members) < rules.GroupLeast {
		return 0, httpapi.Wrong("members", "group_small", fmt.Sprintf("a new group needs at least %d members", rules.GroupLeast))
	}
	return m.start(ctx, tx, k, r, b, members, in)
}

// start makes a new group with everything that it begins with.
func (m *Module) start(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, b clients.Base, members []uuid.UUID, in coreapi.GroupInput) (int, error) {
	more := map[string]any{}
	if in.CenterId != nil {
		if b.IsCenter() {
			return 0, httpapi.Wrong("center_id", "other_kind", "a center does not belong to a center")
		}
		center, err := m.target(ctx, tx, "center_id", *in.CenterId, b)
		if err != nil {
			return 0, err
		}
		if !center.IsCenter() {
			return 0, httpapi.Wrong("center_id", "other_kind", center.Name+" is not a center")
		}
		there, err := Members(ctx, tx, center.ID)
		if err != nil {
			return 0, err
		}
		if err := room(ctx, tx, center, "center_id", len(there)+1); err != nil {
			return 0, err
		}
		more["center"] = center.Name + ", " + center.Number
	}
	names, err := m.fit(ctx, tx, b, "members", members)
	if err != nil {
		return 0, err
	}
	if err := room(ctx, tx, b, "members", len(members)); err != nil {
		return 0, err
	}
	if len(names) > 0 {
		more["members"] = names
	}
	roles, err := lead(ctx, tx, b, value(in.Roles), nil, members)
	if err != nil {
		return 0, err
	}
	if len(roles) > 0 {
		more["roles"] = roles
	}
	if in.Schedule != nil {
		if err := check(ctx, tx, r, b, true, in.Schedule); err != nil {
			return 0, err
		}
		more["meets"] = inWords(*in.Schedule)
	}
	if b, err = clients.SaveBase(ctx, tx, k, r, b, more); err != nil {
		return 0, err
	}
	if in.CenterId != nil {
		err = m.add(ctx, tx, r, *in.CenterId, []uuid.UUID{b.ID})
	}
	if err := errors.Join(err, m.add(ctx, tx, r, b.ID, members), giveRoles(ctx, tx, r, b.ID, value(in.Roles))); err != nil {
		return 0, err
	}
	if in.Schedule != nil {
		if err := begin(ctx, tx, r, b.ID, *in.Schedule); err != nil {
			return 0, err
		}
	}
	return b.Version, nil
}

// target reads the group or center to which members go.
func (m *Module) target(ctx context.Context, tx pgx.Tx, field string, id uuid.UUID, from clients.Base) (clients.Base, error) {
	to, err := clients.HoldBase(ctx, tx, id, nil)
	var p httpapi.Problem
	switch {
	case errors.Is(err, record.NotFound) || errors.Is(err, reach.ErrOutside):
		return to, httpapi.Wrong(field, "not_found", "this one does not exist")
	case errors.As(err, &p):
		return to, httpapi.Wrong(field, p.Code, p.Message)
	case err != nil:
		return to, err
	case to.Office != from.Office:
		return to, httpapi.Wrong(field, "other_office", to.Name+" belongs to another office")
	}
	return to, nil
}

// room refuses more members than a group or a center can have.
func room(ctx context.Context, q database.Querier, b clients.Base, field string, members int) error {
	if b.IsCenter() {
		if members > mostGroups {
			return httpapi.Wrong(field, "group_full", fmt.Sprintf("a center has at most %d groups", mostGroups))
		}
		return nil
	}
	rules, err := clients.Rules(ctx, q)
	if err == nil && members > rules.GroupMost {
		err = httpapi.Wrong(field, "group_full", fmt.Sprintf("a group has at most %d members", rules.GroupMost))
	}
	return err
}

// fit looks whether clients can become members, and gives their names. Nobody
// else changes them until the end of this change.
func (m *Module) fit(ctx context.Context, tx pgx.Tx, b clients.Base, field string, members []uuid.UUID) ([]string, error) {
	who, err := clients.HoldAll(ctx, tx, members)
	if err != nil {
		return nil, err
	}
	places, err := placeOf(ctx, tx, members...)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for n, id := range members {
		s, there := who[id]
		p, member := places[id]
		isGroup := s.Kind == coreapi.ClientGroupKind
		switch {
		case !there || reach.Check(ctx, s.Office) != nil:
			return nil, wrongAt(field, n, "not_found", "this client does not exist")
		case slices.Contains(members[:n], id):
			return nil, wrongAt(field, n, "twice", s.Name+" stands here twice")
		case b.IsCenter() && !isGroup:
			return nil, wrongAt(field, n, "other_kind", s.Name+" is not a group; only groups belong to a center")
		case !b.IsCenter() && s.Kind != coreapi.ClientPersonKind && s.Kind != coreapi.ClientCompanyKind:
			return nil, wrongAt(field, n, "other_kind", s.Name+" is not a person or a company")
		case s.Status != coreapi.ClientActive:
			return nil, wrongAt(field, n, "client_not_active", s.Name+" is not an active client")
		case s.Office != b.Office:
			return nil, wrongAt(field, n, "other_office", s.Name+" belongs to another office")
		case member && p.group == b.ID:
			return nil, wrongAt(field, n, "member_already", s.Name+" is a member already")
		case member:
			in, err := clients.Names(ctx, tx, []uuid.UUID{p.group})
			if err != nil {
				return nil, err
			}
			return nil, wrongAt(field, n, "in_group", s.Name+" already belongs to "+in[p.group])
		}
		names = append(names, called(s))
	}
	return names, nil
}

func (m *Module) add(ctx context.Context, tx pgx.Tx, r change.Record, group uuid.UUID, members []uuid.UUID) error {
	return m.addSince(ctx, tx, r, group, members, slices.Repeat([]day.Date{r.BusinessDate}, len(members)))
}

func (m *Module) addSince(ctx context.Context, tx pgx.Tx, r change.Record, group uuid.UUID, members []uuid.UUID, from []day.Date) error {
	_, err := tx.Exec(ctx, `INSERT INTO groups.member (group_id, member_id, from_on, change_id) SELECT $1, m, d, $4 FROM unnest($2::uuid[], $3::date[]) x(m, d)`, group, members, from, r.ID)
	return err
}

// leave ends the time of members in a group, and gives their names.
func (m *Module) leave(ctx context.Context, tx pgx.Tx, r change.Record, group uuid.UUID, field string, members []uuid.UUID, reason string) ([]string, error) {
	who, err := clients.Shorts(ctx, tx, members)
	if err != nil {
		return nil, err
	}
	now, err := Members(ctx, tx, group)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for n, id := range members {
		if !slices.Contains(now, id) || slices.Contains(members[:n], id) {
			return nil, wrongAt(field, n, "not_member", "this client is not a member")
		}
		names = append(names, called(who[id]))
	}
	for _, bound := range m.Bound {
		if err := bound(ctx, tx, group, members); err != nil {
			return nil, err
		}
	}
	for _, sql := range []string{
		`UPDATE groups.member SET until_on = $3, reason = $4 WHERE group_id = $1 AND member_id = ANY($2) AND until_on IS NULL`,
		`UPDATE groups.role SET until_on = $3 WHERE group_id = $1 AND member_id = ANY($2) AND until_on IS NULL AND $4 <> ''`} {
		if _, err := tx.Exec(ctx, sql, group, members, r.BusinessDate, reason); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// Change adds members and takes members out.
func (m *Module) Change(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.GroupMembersInput) (int, error) {
	b, err := clients.HoldBase(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	is := map[string]any{}
	if len(in.Remove) > 0 {
		reason := value(in.Reason)
		if err := record.Texts(map[string]*string{"reason": &reason}); err != nil {
			return 0, err
		}
		names, err := m.leave(ctx, tx, r, id, "remove", in.Remove, reason)
		if err != nil {
			return 0, err
		}
		is["members taken out"], is["why they leave"] = names, reason
	} else if len(in.Add) == 0 {
		return 0, httpapi.Wrong("add", "same", "nothing would change")
	}
	if len(in.Add) > 0 {
		names, err := m.come(ctx, tx, b, "add", in.Add)
		if err != nil {
			return 0, err
		}
		if err := m.add(ctx, tx, r, id, in.Add); err != nil {
			return 0, err
		}
		is["members added"] = names
	}
	return clients.Touch(ctx, tx, k, r, id, nil, is)
}

// come looks whether members can come into a group that is there already, and
// gives their names.
func (m *Module) come(ctx context.Context, tx pgx.Tx, b clients.Base, field string, members []uuid.UUID) ([]string, error) {
	names, err := m.fit(ctx, tx, b, field, members)
	if err != nil {
		return nil, err
	}
	now, err := Members(ctx, tx, b.ID)
	if err != nil {
		return nil, err
	}
	return names, room(ctx, tx, b, field, len(now)+len(members))
}

// Move takes members to another group, or groups to another center.
func (m *Module) Move(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.GroupMembersMove) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	if in.To == id {
		return 0, httpapi.Wrong("to", "same", "nothing would change")
	}
	// Both in one order, so that two moves the other way round do not wait for
	// each other.
	if _, err := clients.HoldAll(ctx, tx, []uuid.UUID{id, in.To}); err != nil {
		return 0, err
	}
	from, err := clients.HoldBase(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	to, err := m.target(ctx, tx, "to", in.To, from)
	if err != nil {
		return 0, err
	}
	if to.Kind != from.Kind {
		return 0, httpapi.Wrong("to", "other_kind", "members go to another group, and groups to another center")
	}
	if _, err := m.leave(ctx, tx, r, id, "members", in.Members, in.Reason); err != nil {
		return 0, err
	}
	names, err := m.come(ctx, tx, to, "members", in.Members)
	if err != nil {
		return 0, err
	}
	if err := m.add(ctx, tx, r, to.ID, in.Members); err != nil {
		return 0, err
	}
	version, err := clients.Touch(ctx, tx, k, r, id, nil, map[string]any{"members moved away": names, "moved to": to.Name + ", " + to.Number, "why they leave": in.Reason})
	if err != nil {
		return 0, err
	}
	_, err = clients.Touch(ctx, tx, k, r, to.ID, nil, map[string]any{"members added": names, "they come from": from.Name + ", " + from.Number})
	return version, err
}

const roleList = "group_role"

// lead checks who leads a group, and gives it in words. What a member had
// before stays allowed.
func lead(ctx context.Context, q database.Querier, b clients.Base, roles, had []coreapi.GroupRole, members []uuid.UUID) ([]string, error) {
	if len(roles) > 0 && b.IsCenter() {
		return nil, httpapi.Wrong("roles", "only_groups", "a center has no roles; its groups have them")
	}
	lists, err := products.Choices(ctx, q)
	if err != nil {
		return nil, err
	}
	for n := range roles {
		role := &roles[n]
		if err := record.Texts(map[string]*string{fmt.Sprintf("roles.%d.role", n): &role.Role}); err != nil {
			return nil, err
		}
		values, known := lists[roleList]
		switch {
		case !slices.Contains(members, role.MemberId):
			return nil, wrongAt("roles", n, "not_member", "only a member can have a role")
		case known && !slices.Contains(values, role.Role) && !slices.Contains(had, *role):
			return nil, wrongAt("roles", n, "not_in_list", "this is not one of the choices")
		case slices.Contains(roles[:n], *role):
			return nil, wrongAt("roles", n, "twice", "this stands here twice")
		}
	}
	return inRoles(ctx, q, roles)
}

func inRoles(ctx context.Context, q database.Querier, roles []coreapi.GroupRole) ([]string, error) {
	members := make([]uuid.UUID, len(roles))
	for n, role := range roles {
		members[n] = role.MemberId
	}
	who, err := clients.Shorts(ctx, q, members)
	names := make([]string, len(roles))
	for n, role := range roles {
		names[n] = role.Role + ": " + called(who[role.MemberId])
	}
	return names, err
}

func giveRoles(ctx context.Context, tx pgx.Tx, r change.Record, group uuid.UUID, roles []coreapi.GroupRole) error {
	for _, role := range roles {
		if _, err := tx.Exec(ctx, `INSERT INTO groups.role (group_id, member_id, role, from_on, change_id) VALUES ($1, $2, $3, $4, $5)`, group, role.MemberId, role.Role, r.BusinessDate, r.ID); err != nil {
			return err
		}
	}
	return nil
}

func rolesOf(ctx context.Context, q database.Querier, groups ...uuid.UUID) ([]coreapi.GroupRole, error) {
	rows, err := q.Query(ctx, `SELECT member_id, role FROM groups.role WHERE group_id = ANY($1) AND until_on IS NULL ORDER BY from_on, id`, groups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g coreapi.GroupRole, err error) { return g, r.Scan(&g.MemberId, &g.Role) })
}

// SaveRoles says who leads a group from now on.
func (m *Module) SaveRoles(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.GroupRolesInput) (int, error) {
	b, err := clients.HoldBase(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	members, err := Members(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	was, err := rolesOf(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	before, err := inRoles(ctx, tx, was)
	if err != nil {
		return 0, err
	}
	names, err := lead(ctx, tx, b, in.Roles, was, members)
	if err != nil {
		return 0, err
	}
	fresh := []coreapi.GroupRole{}
	for _, role := range in.Roles {
		if !slices.Contains(was, role) {
			fresh = append(fresh, role)
		}
	}
	gone := 0
	for _, role := range was {
		if slices.Contains(in.Roles, role) {
			continue
		}
		gone++
		if _, err := tx.Exec(ctx, `UPDATE groups.role SET until_on = $4 WHERE group_id = $1 AND member_id = $2 AND role = $3 AND until_on IS NULL`, id, role.MemberId, role.Role, r.BusinessDate); err != nil {
			return 0, err
		}
	}
	if len(fresh) == 0 && gone == 0 {
		return 0, httpapi.Wrong("roles", "same", "nothing would change")
	}
	if err := giveRoles(ctx, tx, r, id, fresh); err != nil {
		return 0, err
	}
	return clients.Touch(ctx, tx, k, r, id, map[string]any{"roles": before}, map[string]any{"roles": names})
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}
