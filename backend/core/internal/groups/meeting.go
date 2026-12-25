package groups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/record"
)

// Record is the name of a list of who came, in the audit trail. Its key is
// the one of the group.
const Record = "groups.meeting"

// lists are the clients of a meeting by how they came.
type lists struct {
	present, late, absent, leave []uuid.UUID
	note                         *string
	version                      int
}

func (l *lists) of(came coreapi.Attendance) *[]uuid.UUID {
	switch came {
	case coreapi.CameLate:
		return &l.late
	case coreapi.CameAbsent:
		return &l.absent
	case coreapi.CameLeave:
		return &l.leave
	}
	return &l.present
}

var ways = []coreapi.Attendance{coreapi.CamePresent, coreapi.CameLate, coreapi.CameAbsent, coreapi.CameLeave}

// came gives how each client came.
func (l *lists) came() map[uuid.UUID]coreapi.Attendance {
	out := map[uuid.UUID]coreapi.Attendance{}
	for _, way := range ways {
		for _, id := range *l.of(way) {
			out[id] = way
		}
	}
	return out
}

func readList(ctx context.Context, q database.Querier, group uuid.UUID, d day.Date) (l lists, err error) {
	err = q.QueryRow(ctx, `SELECT present, late, absent, leave, note, version FROM groups.meeting WHERE group_id = $1 AND held_on = $2`, group, d).Scan(&l.present, &l.late, &l.absent, &l.leave, &l.note, &l.version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return l, err
}

// heldOn gives the days from one on for which there is a list.
func heldOn(ctx context.Context, q database.Querier, group uuid.UUID, from day.Date) ([]day.Date, error) {
	rows, err := q.Query(ctx, `SELECT held_on FROM groups.meeting WHERE group_id = $1 AND held_on >= $2`, group, from)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[day.Date])
}

// MembersOn gives those who were members of a group on a day, or the groups of
// a center.
func MembersOn(ctx context.Context, q database.Querier, group uuid.UUID, d day.Date) ([]uuid.UUID, error) {
	return ids(ctx, q, `SELECT member_id FROM groups.member WHERE group_id = $1 AND from_on <= $2 AND (until_on IS NULL OR until_on > $2)`, group, d)
}

// Came gives who came to the meeting of a group on a day, if there is a list.
func Came(ctx context.Context, q database.Querier, group uuid.UUID, d day.Date) (map[uuid.UUID]coreapi.Attendance, bool, error) {
	l, err := readList(ctx, q, group, d)
	return l.came(), l.version > 0, err
}

// ListMeetings gives the meetings of a group, the newest first. Those of a
// center are the sum of its groups.
func ListMeetings(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListGroupMeetingsParams) (out coreapi.GroupMeetingList, err error) {
	b, err := clients.GetBase(ctx, q, id)
	if err != nil {
		return out, err
	}
	var before *day.Date
	if sort, _, err := listing.ReadCursor(p.Cursor); err != nil {
		return out, err
	} else if sort != "" {
		d, err := day.Parse(sort)
		if err != nil {
			return out, listing.ErrCursor
		}
		before = &d
	}
	sql := `SELECT held_on, cardinality(present), cardinality(late), cardinality(absent), cardinality(leave), note, NULL::integer FROM groups.meeting WHERE group_id = $1`
	if b.IsCenter() {
		sql = `SELECT held_on, sum(cardinality(present))::integer, sum(cardinality(late))::integer, sum(cardinality(absent))::integer, sum(cardinality(leave))::integer, NULL::text, count(*)::integer FROM groups.meeting WHERE center_id = $1`
	}
	sql += ` AND ($2::date IS NULL OR held_on < $2)`
	if b.IsCenter() {
		sql += ` GROUP BY held_on`
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, sql+` ORDER BY held_on DESC LIMIT $3`, id, before, limit+1)
	if err != nil {
		return out, err
	}
	if out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (m coreapi.GroupMeeting, err error) {
		return m, r.Scan(&m.Day, &m.Present, &m.Late, &m.Absent, &m.Leave, &m.Note, &m.Groups)
	}); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{Sort: out.Items[limit-1].Day.String(), ID: id}.Text()
	}
	return out, nil
}

// GetMeeting gives who came on a day, or who will be asked. For a center it
// says which of its groups have a list.
func GetMeeting(ctx context.Context, q database.Querier, id uuid.UUID, d day.Date) (out coreapi.GroupMeetingFull, err error) {
	b, err := clients.GetBase(ctx, q, id)
	if err != nil {
		return out, err
	}
	out.Day = d
	out.Members = out.Members[:0:0]
	l, err := readList(ctx, q, id, d)
	if err != nil {
		return out, err
	}
	out.Note, out.Version = l.note, l.version
	members, err := MembersOn(ctx, q, id, d)
	if err != nil {
		return out, err
	}
	came := l.came()
	for client := range came { // also somebody who left on the same day
		if !slices.Contains(members, client) {
			members = append(members, client)
		}
	}
	who, err := clients.Shorts(ctx, q, members)
	if err != nil {
		return out, err
	}
	slices.SortFunc(members, func(a, b uuid.UUID) int { return strings.Compare(called(who[a]), called(who[b])) })
	have := []uuid.UUID{}
	if b.IsCenter() {
		if have, err = ids(ctx, q, `SELECT group_id FROM groups.meeting WHERE group_id = ANY($1) AND held_on = $2`, members, d); err != nil {
			return out, err
		}
	}
	for _, client := range members {
		line := struct {
			Came    *coreapi.Attendance `json:"came,omitempty"`
			HasList *bool               `json:"has_list,omitempty"`
			Id      uuid.UUID           `json:"id"`
			Name    string              `json:"name"`
			Number  string              `json:"number"`
		}{Id: client, Name: who[client].Name, Number: who[client].Number}
		if way, there := came[client]; there {
			line.Came = &way
		}
		if b.IsCenter() {
			line.HasList = ptr(slices.Contains(have, client))
		}
		out.Members = append(out.Members, line)
	}
	p, err := plans(ctx, q, id)
	if err != nil {
		return out, err
	}
	c, err := calendarsFrom(d).of(ctx, q, b.Office)
	if err != nil {
		return out, err
	}
	days, err := p[id].days(c, d, d)
	out.Planned = len(days) > 0
	return out, err
}

// kept is what the audit trail and the checker see of a list.
type kept struct {
	Name    string   `json:"name"`
	Day     day.Date `json:"day"`
	Present int      `json:"present"`
	Late    []string `json:"late"`
	Absent  []string `json:"absent"`
	Leave   []string `json:"on leave"`
	Note    *string  `json:"note,omitempty"`
	Version int      `json:"version"`
}

// SaveMeeting records who came. Everybody who was a member on that day has an
// answer.
func (m *Module) SaveMeeting(ctx context.Context, tx pgx.Tx, r change.Record, id uuid.UUID, d day.Date, in coreapi.GroupMeetingInput) (int, error) {
	b, err := clients.HoldBase(ctx, tx, id, nil)
	switch {
	case err != nil:
		return 0, err
	case b.IsCenter():
		return 0, problem("only_groups", "each group of a center has its own list")
	case r.BusinessDate.Before(d):
		return 0, httpapi.Wrong("day", "date_future", "this day has not come yet")
	}
	if in.Note != nil && strings.TrimSpace(*in.Note) == "" {
		in.Note = nil
	}
	if in.Note != nil {
		if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
			return 0, err
		}
	}
	was, err := readList(ctx, tx, id, d)
	if err != nil {
		return 0, err
	}
	members, err := MembersOn(ctx, tx, id, d)
	if err != nil {
		return 0, err
	}
	had := was.came()
	if len(members)+len(had) == 0 {
		return 0, httpapi.Wrong("day", "no_members", "the group had no members on this day")
	}
	now := lists{present: []uuid.UUID{}, late: []uuid.UUID{}, absent: []uuid.UUID{}, leave: []uuid.UUID{}, note: in.Note}
	all := []uuid.UUID{}
	for n, line := range in.Members {
		_, there := had[line.Id]
		switch {
		case !line.Came.Valid():
			return 0, httpapi.Wrong(fmt.Sprintf("members.%d.came", n), "field_wrong", "choose how this member came")
		case !there && !slices.Contains(members, line.Id):
			return 0, wrongAt("members", n, "not_member", "this client was not a member on this day")
		case slices.Contains(all, line.Id):
			return 0, wrongAt("members", n, "twice", "this member stands here twice")
		}
		all = append(all, line.Id)
		list := now.of(line.Came)
		*list = append(*list, line.Id)
	}
	who, err := clients.Shorts(ctx, tx, slices.Concat(members, all))
	if err != nil {
		return 0, err
	}
	for _, id := range members {
		if !slices.Contains(all, id) {
			return 0, httpapi.Wrong("members", "member_missing", "say how "+who[id].Name+" came")
		}
	}
	centers, err := ids(ctx, tx, `SELECT group_id FROM groups.member WHERE member_id = $1 AND from_on <= $2 AND (until_on IS NULL OR until_on > $2)`, id, d)
	if err != nil {
		return 0, err
	}
	var center *uuid.UUID
	if len(centers) > 0 {
		center = &centers[0]
	}
	read := func() (*kept, error) {
		l, err := readList(ctx, tx, id, d)
		if err != nil || l.version == 0 {
			return nil, err
		}
		names := func(list []uuid.UUID) []string {
			out := make([]string, len(list))
			for n, id := range list {
				out[n] = called(who[id])
			}
			return out
		}
		return &kept{b.Name, d, len(l.present), names(l.late), names(l.absent), names(l.leave), l.note, l.version}, nil
	}
	return record.Save(ctx, tx, r, audit.Line{Record: Record, ID: id, Office: b.Office}, in.Version, map[string]error{"meeting_pkey": record.Changed}, read, func() error {
		return record.Write(ctx, tx, in.Version, `
			INSERT INTO groups.meeting (group_id, held_on, present, late, absent, leave, note, change_id, center_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::integer + 1)`, `
			UPDATE groups.meeting SET present = $3, late = $4, absent = $5, leave = $6, note = $7, change_id = $8, center_id = $9, version = version + 1
			WHERE group_id = $1 AND held_on = $2 AND version = $10`, id, d, now.present, now.late, now.absent, now.leave, now.note, r.ID, center)
	})
}

const (
	// mostPlans: so many groups are looked at for one day. With more an office
	// or a member of staff must be chosen.
	mostPlans = 5000
	mostShown = 500
)

// OnDay gives the groups that meet on a day, in the order of the time.
func OnDay(ctx context.Context, q database.Querier, today day.Date, p coreapi.ListMeetingsParams) (out coreapi.MeetingList, err error) {
	out = coreapi.MeetingList{Day: today, Items: []coreapi.Meeting{}}
	if p.Day != nil {
		out.Day = *p.Day
	}
	list, all, err := clients.Bases{Kind: coreapi.ClientGroupKind, Below: p.Below, Staff: p.Staff}.All(ctx, q, mostPlans)
	if err != nil || !all {
		out.More = !all
		return out, err
	}
	keys := make([]uuid.UUID, len(list))
	for n, b := range list {
		keys[n] = b.ID
	}
	meets, err := plans(ctx, q, keys...)
	if err != nil {
		return out, err
	}
	calendars := calendarsFrom(out.Day)
	type meeting struct {
		clients.Base
		schedule
	}
	var found []meeting
	for _, b := range list {
		plan := meets[b.ID]
		if len(plan) == 0 {
			continue
		}
		c, err := calendars.of(ctx, q, b.Office)
		if err != nil {
			return out, err
		}
		days, err := plan.days(c, out.Day, out.Day)
		if err != nil {
			return out, err
		}
		if len(days) == 0 {
			continue
		}
		found = append(found, meeting{b, *days[0].line})
	}
	slices.SortStableFunc(found, func(a, b meeting) int { return strings.Compare(a.Time, b.Time) })
	if out.More = len(found) > mostShown; out.More {
		found = found[:mostShown]
	}
	shown := make([]clients.Base, len(found))
	keys = keys[:0]
	for n, f := range found {
		shown[n], keys = f.Base, append(keys, f.ID)
	}
	groups, _, err := show(ctx, q, today, shown)
	if err != nil {
		return out, err
	}
	have, err := ids(ctx, q, `SELECT group_id FROM groups.meeting WHERE group_id = ANY($1) AND held_on = $2`, keys, out.Day)
	if err != nil {
		return out, err
	}
	for n, f := range found {
		item := coreapi.Meeting{Group: groups[n], Time: f.Time, Place: f.Place, HasList: slices.Contains(have, f.ID)}
		if f.center {
			item.WithCenter = ptr(true)
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
