// Package committee keeps the meetings of the credit committee: when and where
// it meets and who comes. The votes belong to the requests (package approvals).
package committee

import (
	"context"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Record is the name of a meeting in the audit trail.
const Record = "committee.meeting"

// vote is the action whose checkers are the members of the committee.
const vote action.Name = "loans.committee.approve"

const invited = "committee.meeting"

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "committee.meeting.view", Kind: action.View, Text: "See the meetings of the credit committee", Needs: []action.Name{"organisation.office.view"}},
		{Name: "committee.meeting.save", Kind: action.Change, Text: "Plan a meeting of the credit committee and write what happened", Needs: []action.Name{"committee.meeting.view"}},
	}
}

func Messages() []messages.Kind {
	return []messages.Kind{{Kind: invited, Name: "Meeting of the credit committee", Group: "Loans", Class: inside.SecurityClass,
		Fields: []messages.Field{{Name: "what", Text: "New, changed or cancelled", Sample: "New meeting"}, {Name: "day", Text: "The day", Sample: "2026-12-28"},
			{Name: "time", Text: "When it starts", Sample: "10:00"}, {Name: "place", Text: "Where", Sample: "Bole branch"}},
		First: []string{inside.Email}, Title: "Credit committee: [what]", Body: "[what] of the credit committee: [day], [time], [place]. The applications are under Committee."}}
}

type Module struct{ access *access.Module }

func New(a *access.Module) *Module { return &Module{access: a} }

type meeting struct {
	coreapi.CommitteeMeeting
	office  uuid.UUID
	members []uuid.UUID
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]meeting, error) {
	rows, err := q.Query(ctx, `SELECT id, office_id, held_on, starts_at, place, members, note, state, version FROM committee.meeting `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m meeting, err error) {
		return m, r.Scan(&m.Id, &m.office, &m.HeldOn, &m.StartsAt, &m.Place, &m.members, &m.Note, &m.State, &m.Version)
	})
	if err != nil {
		return nil, err
	}
	var offices, people []uuid.UUID
	for _, m := range list {
		offices, people = append(offices, m.office), append(people, m.members...)
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	names, err := access.Names(ctx, q, people)
	for n := range list {
		m := &list[n]
		m.Office = coreapi.Named{Id: m.office, Name: places[m.office]}
		m.Members = []coreapi.Named{}
		for _, id := range m.members {
			m.Members = append(m.Members, coreapi.Named{Id: id, Name: names[id]})
		}
	}
	return list, err
}

// List gives the meetings, the last day first.
func List(ctx context.Context, q database.Querier, p coreapi.ListCommitteeMeetingsParams) (out coreapi.CommitteeMeetingList, err error) {
	out.Items = []coreapi.CommitteeMeeting{}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, `WHERE ($1::uuid[] IS NULL OR office_id = ANY($1)) AND ($2::uuid IS NULL OR (held_on, id) < (SELECT held_on, id FROM committee.meeting WHERE id = $2)) ORDER BY held_on DESC, id DESC LIMIT $3`,
		reach.List(ctx), before, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, m := range list {
		out.Items = append(out.Items, m.CommitteeMeeting)
	}
	return out, nil
}

// Members gives the users who may vote about the applications of an office.
func (m *Module) Members(ctx context.Context, q database.Querier, office uuid.UUID) ([]coreapi.Named, error) {
	if err := reach.Check(ctx, office); err != nil {
		return nil, err
	}
	users, err := m.access.WhoChecks(ctx, q, vote, []uuid.UUID{office}, false, decimal.Zero, uuid.Nil)
	if err != nil {
		return nil, err
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, err
	}
	out := []coreapi.Named{}
	for _, id := range users {
		out = append(out, coreapi.Named{Id: id, Name: names[id]})
	}
	slices.SortFunc(out, func(a, b coreapi.Named) int {
		return slices.Compare([]string{a.Name, a.Id.String()}, []string{b.Name, b.Id.String()})
	})
	return out, nil
}

var clock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Save plans a meeting, changes it, or writes what happened. The members hear
// of a new one and when day, time, place or state change.
func (m *Module) Save(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.CommitteeMeetingInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"place": &in.Place, "note": in.Note}); err != nil {
		return 0, err
	}
	if err := reach.Check(ctx, in.OfficeId); err != nil {
		return 0, err
	}
	if !clock.MatchString(in.StartsAt) {
		return 0, httpapi.Wrong("starts_at", "field_wrong", "hours and minutes, such as 09:30")
	}
	if !in.State.Valid() {
		return 0, httpapi.Wrong("state", "not_in_list", "planned, held or cancelled")
	}
	list, err := read(ctx, tx, `WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return 0, err
	}
	var old *meeting
	if len(list) > 0 {
		old = &list[0]
	}
	switch {
	case old == nil && in.Version > 0:
		return 0, record.NotFound
	case old != nil && old.office != in.OfficeId:
		return 0, httpapi.Wrong("office_id", "meeting_office", "the office of a meeting stays; plan a new one")
	case old != nil && old.State != coreapi.MeetingPlanned:
		return 0, httpapi.Wrong("state", "meeting_over", "this meeting is over")
	case in.State == coreapi.MeetingPlanned && in.HeldOn.Before(c.BusinessDate):
		return 0, httpapi.Wrong("held_on", "date_wrong", "this day is over")
	case in.State == coreapi.MeetingHeld && c.BusinessDate.Before(in.HeldOn):
		return 0, httpapi.Wrong("held_on", "date_wrong", "this day has not come yet")
	case in.State == coreapi.MeetingHeld && in.Note == nil:
		return 0, httpapi.Wrong("note", "field_missing", "write what was decided")
	}
	may, err := m.Members(ctx, tx, in.OfficeId)
	if err != nil {
		return 0, err
	}
	members := slices.Clone(in.Members)
	slices.SortFunc(members, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if members = slices.Compact(members); len(members) < 2 {
		return 0, httpapi.Wrong("members", "people_missing", "at least two members")
	}
	for _, u := range members {
		// Who was already there stays, also without the right by now.
		if !slices.ContainsFunc(may, func(n coreapi.Named) bool { return n.Id == u }) && (old == nil || !slices.Contains(old.members, u)) {
			return 0, httpapi.Wrong("members", "not_in_list", "this person does not vote in the committee")
		}
	}
	version, err := record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: in.OfficeId}, in.Version, map[string]error{"meeting_pkey": record.Changed}, func() (*map[string]any, error) {
		list, err := read(ctx, tx, `WHERE id = $1`, id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		x := list[0]
		values := map[string]any{"name": "Credit committee " + x.HeldOn.String(), "office": x.office, "held_on": x.HeldOn, "starts_at": x.StartsAt, "place": x.Place, "members": x.members, "state": x.State}
		if x.Note != nil {
			values["note"] = *x.Note
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO committee.meeting (id, office_id, held_on, starts_at, place, members, note, state, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10 + 1)`,
			`UPDATE committee.meeting SET held_on = $3, starts_at = $4, place = $5, members = $6, note = $7, state = $8, change_id = $9, version = version + 1 WHERE id = $1 AND office_id = $2 AND version = $10`,
			id, in.OfficeId, in.HeldOn, in.StartsAt, in.Place, members, in.Note, in.State, c.ID)
	})
	if err != nil || c.Trial() {
		return version, err
	}
	what := "New meeting"
	switch {
	case in.State == coreapi.MeetingCancelled:
		what = "Cancelled meeting"
	case in.State == coreapi.MeetingHeld:
		return version, nil
	case old != nil && old.HeldOn == in.HeldOn && old.StartsAt == in.StartsAt && old.Place == in.Place && slices.Equal(old.members, members):
		return version, nil
	case old != nil:
		what = "Changed meeting"
		for _, u := range old.members {
			if !slices.Contains(members, u) {
				members = append(members, u)
			}
		}
	}
	return version, m.access.TellUsers(ctx, tx, k, members, invited, map[string]string{"what": what, "day": in.HeldOn.String(), "time": in.StartsAt, "place": in.Place})
}
