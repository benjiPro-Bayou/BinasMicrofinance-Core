package groups

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
)

// List gives a page of groups or centers.
func List(ctx context.Context, q database.Querier, today day.Date, p coreapi.ListGroupsParams) (out coreapi.GroupList, err error) {
	b := clients.Bases{Kind: coreapi.ClientKind(p.Kind), Below: p.Below, Status: p.Status, Staff: p.Staff, Search: p.Search}
	if p.Center != nil {
		center, err := uuid.Parse(*p.Center)
		if err != nil && *p.Center != "none" || p.Kind != coreapi.KindGroup {
			return out, httpapi.Wrong("center", "field_wrong", "this is not the number of a center")
		}
		b.Among = func(arg func(any) string) string {
			if *p.Center == "none" {
				return `NOT EXISTS (SELECT FROM groups.member m WHERE m.member_id = c.id AND m.until_on IS NULL)`
			}
			return `EXISTS (SELECT FROM groups.member m WHERE m.member_id = c.id AND m.until_on IS NULL AND m.group_id = ` + arg(center) + `)`
		}
	}
	list, next, n, err := b.Page(ctx, q, p.Cursor, listing.Limit(p.Limit))
	if err != nil {
		return out, err
	}
	out.Next, out.Count = next, n
	out.Items, _, err = show(ctx, q, today, list)
	return out, err
}

// show gives groups and centers as a list has them, with their plans.
func show(ctx context.Context, q database.Querier, today day.Date, list []clients.Base) ([]coreapi.Group, map[uuid.UUID]plan, error) {
	out := make([]coreapi.Group, len(list))
	keys, others := make([]uuid.UUID, len(list)), []uuid.UUID{}
	for n, b := range list {
		keys[n], others = b.ID, append(others, b.Office)
		if b.Staff != nil {
			others = append(others, *b.Staff)
		}
	}
	known, err := organisation.RecordNames(ctx, q, others)
	if err != nil {
		return nil, nil, err
	}
	in, err := placeOf(ctx, q, keys...)
	if err != nil {
		return nil, nil, err
	}
	centers := []uuid.UUID{}
	for _, p := range in {
		centers = append(centers, p.group)
	}
	called, err := clients.Names(ctx, q, centers)
	if err != nil {
		return nil, nil, err
	}
	own, below, err := count(ctx, q, keys)
	if err != nil {
		return nil, nil, err
	}
	meets, err := plans(ctx, q, keys...)
	if err != nil {
		return nil, nil, err
	}
	days := calendarsFrom(today)
	for n, b := range list {
		g := coreapi.Group{Id: b.ID, Kind: coreapi.GroupKind(b.Kind), Number: b.Number, Name: b.Name, Office: coreapi.Named{Id: b.Office, Name: known[b.Office]}, Status: b.Status, Members: own[b.ID]}
		if b.IsCenter() {
			g.Members, g.Groups = below[b.ID], ptr(own[b.ID])
		}
		if b.Staff != nil {
			g.Staff = &coreapi.Named{Id: *b.Staff, Name: known[*b.Staff]}
		}
		if p, there := in[b.ID]; there {
			g.Center = &coreapi.Named{Id: p.group, Name: called[p.group]}
		}
		if p := meets[b.ID]; len(p) > 0 {
			c, err := days.of(ctx, q, b.Office)
			if err != nil {
				return nil, nil, err
			}
			next, err := p.next(c, today, 1)
			if err != nil {
				return nil, nil, err
			}
			if len(next) > 0 {
				g.NextMeeting, g.Time = &next[0].Date, &next[0].line.Time
			}
		}
		out[n] = g
	}
	return out, meets, nil
}

// count gives the members of now, and for centers also those of their groups.
func count(ctx context.Context, q database.Querier, groups []uuid.UUID) (own, below map[uuid.UUID]int, err error) {
	own, below = map[uuid.UUID]int{}, map[uuid.UUID]int{}
	rows, err := q.Query(ctx, `
		SELECT m.group_id, count(DISTINCT m.member_id), count(b.member_id) FROM groups.member m LEFT JOIN groups.member b ON b.group_id = m.member_id AND b.until_on IS NULL
		WHERE m.group_id = ANY($1) AND m.until_on IS NULL GROUP BY m.group_id`, groups)
	if err != nil {
		return nil, nil, err
	}
	var id uuid.UUID
	var a, b int
	_, err = pgx.ForEachRow(rows, []any{&id, &a, &b}, func() error { own[id], below[id] = a, b; return nil })
	return own, below, err
}

// daysBack: older meetings without a list are not shown any more.
const daysBack = 60

// Get gives everything that the page of a group or a center shows.
func Get(ctx context.Context, q database.Querier, today day.Date, id uuid.UUID) (out coreapi.GroupFull, err error) {
	b, err := clients.GetBase(ctx, q, id)
	if err != nil {
		return out, err
	}
	list, meets, err := show(ctx, q, today, []clients.Base{b})
	if err != nil {
		return out, err
	}
	out = coreapi.GroupFull{Group: list[0], Version: b.Version, MayChange: b.Status == coreapi.ClientActive, ExternalId: b.ExternalID, RegisteredOn: b.RegisteredOn, ClosedOn: b.ClosedOn, Reason: b.Reason,
		Members: []coreapi.GroupMember{}, MissingLists: []day.Date{}, NextMeetings: []day.Date{}}
	if out.StaffHistory, err = clients.Periods(ctx, q, id); err != nil {
		return out, err
	}
	if out.Members, err = membersOf(ctx, q, id); err != nil {
		return out, err
	}
	if !b.IsCenter() && out.MayChange {
		rules, err := clients.Rules(ctx, q)
		if err != nil {
			return out, err
		}
		out.FewMembers = len(out.Members) < rules.GroupLeast
	}
	p := meets[id]
	if now := p.at(today); now != nil && !now.center {
		out.Schedule, out.GoesOn = &now.GroupSchedule, now.goesOn(today)
	}
	if later := p.later(today); later != nil {
		out.LaterSchedule = &later.GroupSchedule
	}
	if len(p) == 0 {
		return out, nil
	}
	if out.Schedule == nil && out.LaterSchedule == nil {
		out.WithCenter = ptr(true)
	}
	first := today.Add(-daysBack)
	if first.Before(b.RegisteredOn) {
		first = b.RegisteredOn
	}
	c, err := organisation.ReadCalendar(ctx, q, b.Office, first.Add(-around))
	if err != nil {
		return out, err
	}
	next, err := p.next(c, today, 5)
	if out.NextMeetings = dates(next); err != nil || b.IsCenter() {
		return out, err
	}
	until, err := p.days(c, first, today)
	if err != nil {
		return out, err
	}
	held, err := heldOn(ctx, q, id, first)
	if err != nil {
		return out, err
	}
	out.MissingLists = slices.DeleteFunc(dates(until), func(d day.Date) bool { return slices.Contains(held, d) })
	return out, nil
}

// membersOf gives the members of now in the order of their names.
func membersOf(ctx context.Context, q database.Querier, group uuid.UUID) ([]coreapi.GroupMember, error) {
	rows, err := q.Query(ctx, `SELECT member_id, from_on FROM groups.member WHERE group_id = $1 AND until_on IS NULL`, group)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m coreapi.GroupMember, err error) {
		m.Roles = []string{}
		return m, r.Scan(&m.Id, &m.Since)
	})
	if err != nil {
		return nil, err
	}
	keys := make([]uuid.UUID, len(out))
	for n, m := range out {
		keys[n] = m.Id
	}
	who, err := clients.Shorts(ctx, q, keys)
	if err != nil {
		return nil, err
	}
	roles, err := rolesOf(ctx, q, group)
	if err != nil {
		return nil, err
	}
	below, _, err := count(ctx, q, keys)
	if err != nil {
		return nil, err
	}
	for n := range out {
		m := &out[n]
		s := who[m.Id]
		m.Name, m.Number, m.Status = s.Name, s.Number, s.Status
		if s.Kind == coreapi.ClientGroupKind {
			m.Members = ptr(below[m.Id])
		}
		for _, r := range roles {
			if r.MemberId == m.Id {
				m.Roles = append(m.Roles, r.Role)
			}
		}
	}
	slices.SortFunc(out, func(a, b coreapi.GroupMember) int { return strings.Compare(a.Name+a.Number, b.Name+b.Number) })
	return out, nil
}

// Of gives the groups of a client, or the centers of a group: the one of now
// first, then those before.
func Of(ctx context.Context, q database.Querier, client uuid.UUID) ([]coreapi.ClientGroup, error) {
	rows, err := q.Query(ctx, `
		SELECT m.group_id, m.from_on, m.until_on, ARRAY(SELECT r.role FROM groups.role r WHERE r.group_id = m.group_id AND r.member_id = m.member_id AND r.until_on IS NULL AND m.until_on IS NULL ORDER BY r.from_on, r.id)
		FROM groups.member m WHERE m.member_id = $1 ORDER BY m.until_on DESC NULLS FIRST, m.from_on DESC, m.id DESC LIMIT 50`, client)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (g coreapi.ClientGroup, err error) {
		return g, r.Scan(&g.Id, &g.Since, &g.Until, &g.Roles)
	})
	if err != nil || len(out) == 0 {
		return nil, err
	}
	keys := make([]uuid.UUID, len(out))
	for n, g := range out {
		keys[n] = g.Id
	}
	who, err := clients.Shorts(ctx, q, keys)
	for n := range out {
		out[n].Name, out[n].Number = who[out[n].Id].Name, who[out[n].Id].Number
	}
	return out, err
}

func ptr[T any](v T) *T { return &v }
