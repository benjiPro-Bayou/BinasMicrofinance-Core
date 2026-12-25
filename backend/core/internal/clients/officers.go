package clients

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// mostTogether: so many clients at most go to somebody else in one request,
// with the members of their groups.
const mostTogether = 1000

// Officers counts the clients of one office for each member of staff: the loan
// officers of the office, everybody else who looks after clients there, and
// first the clients whom nobody looks after.
func Officers(ctx context.Context, q database.Querier, office uuid.UUID) ([]coreapi.Officer, error) {
	if err := reach.Check(ctx, office); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT staff_id, count(*) FILTER (WHERE kind IN ('person', 'company') AND status = 'active'), count(*) FILTER (WHERE kind = 'group'), count(*) FILTER (WHERE kind = 'center'),
			count(*) FILTER (WHERE status = 'pending')
		FROM clients.client WHERE office_id = $1 AND status IN ('pending', 'active') GROUP BY staff_id`, office)
	if err != nil {
		return nil, err
	}
	counted := map[uuid.UUID]coreapi.Officer{}
	var staff *uuid.UUID
	var o coreapi.Officer
	if _, err := pgx.ForEachRow(rows, []any{&staff, &o.Clients, &o.Groups, &o.Centers, &o.Pending}, func() error { counted[value(staff)] = o; return nil }); err != nil {
		return nil, err
	}
	names, err := organisation.LoanOfficers(ctx, q, office)
	if err != nil {
		return nil, err
	}
	var others []uuid.UUID
	for id := range counted {
		if id != uuid.Nil && !slices.ContainsFunc(names, func(n coreapi.Named) bool { return n.Id == id }) {
			others = append(others, id)
		}
	}
	more, err := organisation.EmployeesNamed(ctx, q, others)
	if err != nil {
		return nil, err
	}
	nobody := counted[uuid.Nil]
	out := []coreapi.Officer{nobody}
	for _, n := range append(names, more...) {
		o := counted[n.Id]
		o.Staff = &n
		out = append(out, o)
	}
	return out, nil
}

// AssignMany gives clients of one member of staff to another one. Groups take
// their members along, and applications and accounts go with their client.
func (m *Module) AssignMany(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, in coreapi.OfficerChange) error {
	if value(in.From) == in.To {
		return httpapi.Wrong("to", "same", "nothing would change")
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return err
	}
	all := slices.Clone(in.Clients)
	for _, id := range in.Clients {
		along, err := m.Together(ctx, tx, id)
		if err != nil {
			return err
		}
		all = append(all, along...)
	}
	slices.SortFunc(all, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	all = slices.Compact(all)
	if len(all) > mostTogether {
		return problem("too_many_clients", "too many clients would go along; choose fewer")
	}
	list, err := read(ctx, tx, `WHERE c.id = ANY($1) ORDER BY c.id FOR UPDATE`, all)
	if err != nil {
		return err
	}
	var offices, found []uuid.UUID
	for _, c := range list {
		chosen := slices.Contains(in.Clients, c.id)
		if chosen && reach.Check(ctx, c.office) == nil {
			found = append(found, c.id)
		}
		if value(c.staff) == value(in.From) {
			if !slices.Contains(offices, c.office) {
				offices = append(offices, c.office)
			}
			if c.open() {
				continue
			}
		}
		if chosen {
			return problem("officer_changed", c.name+", "+c.number+" is closed, or somebody else looks after this client by now")
		}
	}
	if len(found) != len(in.Clients) {
		return httpapi.Wrong("clients", "not_found", "one of these clients does not exist or is there twice")
	}
	for _, office := range offices {
		if err := errors.Join(reach.Check(ctx, office), organisation.OfficerFor(ctx, tx, "to", in.To, office)); err != nil {
			return err
		}
	}
	return m.assignAll(ctx, tx, k, r, all, in.From, &in.To, in.Reason)
}

// Totals are the clients of one office.
type Totals struct{ Clients, Pending, Groups int64 }

// TotalsOf gives the numbers of clients for offices.
func TotalsOf(ctx context.Context, q database.Querier, offices []uuid.UUID) (map[uuid.UUID]Totals, error) {
	rows, err := q.Query(ctx, `
		SELECT office_id, coalesce(sum(clients) FILTER (WHERE status = 'active' AND kind IN ('person', 'company')), 0)::bigint, coalesce(sum(clients) FILTER (WHERE status = 'pending'), 0)::bigint,
			coalesce(sum(clients) FILTER (WHERE status = 'active' AND kind = 'group'), 0)::bigint
		FROM clients.total WHERE office_id = ANY($1) GROUP BY office_id`, offices)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Totals{}
	var id uuid.UUID
	var t Totals
	_, err = pgx.ForEachRow(rows, []any{&id, &t.Clients, &t.Pending, &t.Groups}, func() error { out[id] = t; return nil })
	return out, err
}
