package loans

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// ConnectionRecord is how the audit trail calls a connection. Its lines are
// under the client.
const ConnectionRecord = "loans.connection"

// mostTogether keeps a circle of clients small enough to be looked at.
const mostTogether = 200

type connection struct {
	id, client uuid.UUID
	with       *uuid.UUID
	why        coreapi.ClientConnectionWhy
	note       *string
	since      day.Date
	until      *day.Date
	version    int
}

func (c connection) has(client uuid.UUID) bool {
	return c.client == client || c.with != nil && *c.with == client
}

func connections(ctx context.Context, q database.Querier, rest string, args ...any) ([]connection, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, with_id, why, note, since, until, version FROM loans.connection `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c connection, err error) {
		return c, r.Scan(&c.id, &c.client, &c.with, &c.why, &c.note, &c.since, &c.until, &c.version)
	})
}

// together gives everybody who counts as one borrower with a client, the
// client too: also who is connected with somebody who is connected.
func together(ctx context.Context, q database.Querier, client uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `
		WITH RECURSIVE circle AS (SELECT $1::uuid AS id UNION SELECT CASE c.client_id WHEN x.id THEN c.with_id ELSE c.client_id END
			FROM circle x JOIN loans.connection c ON (c.client_id = x.id OR c.with_id = x.id) AND c.with_id IS NOT NULL AND c.until IS NULL)
		SELECT id FROM circle LIMIT $2`, client, mostTogether+1)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// worksHere says whether a client is a member of staff or a director.
func worksHere(ctx context.Context, q database.Querier, c coreapi.ClientFull) (yes bool, err error) {
	if c.Details.Person != nil && c.Details.Person.EmployeeId != nil {
		return true, nil
	}
	return yes, q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM loans.connection WHERE client_id = $1 AND with_id IS NULL AND until IS NULL)`, c.Client.Id).Scan(&yes)
}

// Connections gives with whom a client counts as one borrower. employee says
// whether the client works here.
func Connections(ctx context.Context, q database.Querier, client uuid.UUID, employee bool) (out coreapi.ClientConnectionList, err error) {
	out.Items, out.Together, out.WorksHere = []coreapi.ClientConnection{}, []coreapi.Named{}, employee
	if _, err := clients.Place(ctx, q, client); err != nil {
		return out, err
	}
	list, err := connections(ctx, q, `WHERE (client_id = $1 OR with_id = $1) AND until IS NULL ORDER BY id`, client)
	if err != nil {
		return out, err
	}
	all, err := together(ctx, q, client)
	if err != nil {
		return out, err
	}
	names, err := clients.Names(ctx, q, all)
	if err != nil {
		return out, err
	}
	for _, id := range all {
		if id != client {
			out.Together = append(out.Together, coreapi.Named{Id: id, Name: names[id]})
		}
	}
	for _, c := range list {
		x := coreapi.ClientConnection{Id: c.id, Version: c.version, Why: c.why, Note: c.note, Since: c.since}
		if c.with == nil {
			out.WorksHere = true
		} else {
			id := *c.with
			if id == client {
				id = c.client
			}
			x.With = &coreapi.Named{Id: id, Name: names[id]}
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// SaveConnection connects two clients, makes a client a director, or ends it.
func SaveConnection(ctx context.Context, tx pgx.Tx, r change.Record, client, id uuid.UUID, in coreapi.ClientConnectionInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	in.Note = text(in.Note)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	who, err := clients.Open(ctx, tx, client)
	if err != nil {
		return 0, err
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	c := connection{id: id, client: client, with: in.WithId, why: in.Why, note: in.Note, since: r.BusinessDate}
	if in.Version > 0 {
		list, err := connections(ctx, tx, `WHERE id = $1`, id)
		if err != nil {
			return 0, err
		}
		if len(list) == 0 || !list[0].has(client) || list[0].until != nil {
			return 0, record.NotFound
		}
		was := list[0]
		c.client, c.with, c.since = was.client, was.with, was.since
		if (c.with == nil) != (in.Why == coreapi.WhyDirector) {
			return 0, httpapi.Wrong("why", "field_wrong", "end this one and add another one")
		}
	} else {
		switch {
		case in.Ended:
			return 0, httpapi.Wrong("ended", "field_wrong", "there is nothing to end")
		case who.Kind == coreapi.ClientCenterKind || who.Kind == coreapi.ClientGroupKind:
			return 0, httpapi.Wrong("client_id", "kind_wrong", "only persons and companies are connected")
		case in.Why == coreapi.WhyDirector && who.Kind != coreapi.ClientPersonKind:
			return 0, httpapi.Wrong("why", "kind_wrong", "a director is a person")
		case in.Why == coreapi.WhyDirector && in.WithId != nil:
			return 0, httpapi.Wrong("with_id", "field_wrong", "a director has no other client here")
		case in.Why != coreapi.WhyDirector && in.WithId == nil:
			return 0, httpapi.Wrong("with_id", "field_missing", "choose the other client")
		case in.WithId != nil && *in.WithId == client:
			return 0, httpapi.Wrong("with_id", "same_client", "choose another client")
		}
		if in.WithId != nil {
			// The other one can be in any office: what counts is that they pay together.
			all, err := together(ctx, tx, *in.WithId)
			if err != nil {
				return 0, err
			}
			mine, err := together(ctx, tx, client)
			if err != nil {
				return 0, err
			}
			if len(all)+len(mine) > mostTogether {
				return 0, httpapi.Wrong("with_id", "too_many", "too many clients would count as one borrower")
			}
			known, err := clients.Shorts(ctx, tx, []uuid.UUID{*in.WithId})
			if err != nil {
				return 0, err
			}
			other, there := known[*in.WithId]
			if !there || other.Status != coreapi.ClientActive && other.Status != coreapi.ClientPending {
				return 0, httpapi.Wrong("with_id", "not_found", "this client does not exist or is closed")
			}
			if other.Kind != coreapi.ClientPersonKind && other.Kind != coreapi.ClientCompanyKind {
				return 0, httpapi.Wrong("with_id", "kind_wrong", "only persons and companies are connected")
			}
		}
	}
	if in.Ended {
		c.until = &r.BusinessDate
	}
	return c.save(ctx, tx, r, client, who.Office, in.Version)
}

func (c connection) save(ctx context.Context, tx pgx.Tx, r change.Record, client, office uuid.UUID, version int) (int, error) {
	twice := httpapi.Wrong("with_id", "connected_already", "this is known already")
	return record.Save(ctx, tx, r, audit.Line{Record: ConnectionRecord, ID: client, Office: office}, version, map[string]error{"connection_pkey": record.Changed, "connection_once": twice, "director_once": twice}, func() (*map[string]any, error) {
		list, err := connections(ctx, tx, `WHERE id = $1`, c.id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		x := list[0]
		names, err := clients.Names(ctx, tx, []uuid.UUID{x.client})
		out := map[string]any{"name": names[x.client], "why": x.why, "since": x.since}
		if x.with != nil {
			out["with"] = *x.with
		}
		if x.note != nil {
			out["note"] = *x.note
		}
		if x.until != nil {
			out["until"] = *x.until
		}
		return &out, err
	}, func() error {
		return record.Write(ctx, tx, version, `
			INSERT INTO loans.connection (id, client_id, with_id, why, note, since, until, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::integer + 1)`, `
			UPDATE loans.connection SET client_id = $2, with_id = $3, why = $4, note = $5, until = $7, change_id = $8, version = version + 1 WHERE id = $1 AND since = $6 AND version = $9`,
			c.id, c.client, c.with, c.why, c.note, c.since, c.until, r.ID)
	})
}

// joinConnections gives the connections of a record that is joined to the one
// that stays. What the other one has already, or what would connect it with
// itself, ends.
func joinConnections(ctx context.Context, tx pgx.Tx, r change.Record, from, to uuid.UUID) error {
	list, err := connections(ctx, tx, `WHERE (client_id IN ($1, $2) OR with_id IN ($1, $2)) AND until IS NULL ORDER BY id FOR UPDATE`, from, to)
	if err != nil {
		return err
	}
	office, err := clients.Place(ctx, tx, to)
	if err != nil {
		return err
	}
	for _, c := range list {
		if !c.has(from) {
			continue
		}
		other := c.with
		if c.with != nil && *c.with == from {
			other = &c.client
		}
		there := slices.ContainsFunc(list, func(o connection) bool {
			return o.has(to) && (other == nil && o.with == nil || other != nil && o.with != nil && (*other == to || o.has(*other)))
		})
		if there {
			c.until = &r.BusinessDate
		} else if c.client == from {
			c.client = to
		} else {
			c.with = &to
		}
		if _, err := c.save(ctx, tx, r, to, office, c.version); err != nil {
			return err
		}
	}
	return nil
}
