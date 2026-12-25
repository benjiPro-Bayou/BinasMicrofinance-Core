package watch

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type hit struct {
	coreapi.WatchHit
	part      *uuid.UUID
	office    uuid.UUID
	decidedBy *uuid.UUID
	decidedAt *time.Time
	reason    *string
}

// hits reads what was found. The name on the list is the newest one, also
// when the list changed since. The client is only its key; the caller names it.
func hits(ctx context.Context, q database.Querier, rest string, args ...any) ([]hit, error) {
	rows, err := q.Query(ctx, `
		SELECT h.id, h.state, h.record_id, h.part_id, h.office_id, h.name, h.born_on, h.country, h.percent, h.differs, h.found_at, h.decided_by, h.decided_at, h.reason,
			l.id, l.name, l.kind, CASE WHEN h.state = 'open' THEN coalesce((SELECT o.content FROM watch.name o WHERE o.list_id = n.list_id AND o.key = n.key AND o.until_id IS NULL), n.content) ELSE n.content END
		FROM watch.hit h JOIN watch.name n ON n.id = h.name_id JOIN watch.list l ON l.id = n.list_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (h hit, err error) {
		var text []byte
		if err = r.Scan(&h.Id, &h.State, &h.ClientId, &h.part, &h.office, &h.Name, &h.BornOn, &h.Country, &h.Alike.Percent, &h.Alike.Differs, &h.FoundAt, &h.decidedBy, &h.decidedAt, &h.reason,
			&h.Alike.List.Id, &h.Alike.List.Name, &h.Alike.ListKind, &text); err != nil {
			return h, err
		}
		h.Owner = h.part != nil
		return h, json.Unmarshal(text, &h.Alike.Name)
	})
	if err != nil {
		return nil, err
	}
	offices := make([]uuid.UUID, len(list))
	for n, h := range list {
		offices[n] = h.office
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	for n := range list {
		list[n].Office = &coreapi.Named{Id: list[n].office, Name: places[list[n].office]}
	}
	return list, err
}

// Hits gives what was found, the oldest open question first and otherwise the
// newest one.
func Hits(ctx context.Context, q database.Querier, p coreapi.ListWatchHitsParams) (out coreapi.WatchHitList, err error) {
	out.Items = []coreapi.WatchHit{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	state := coreapi.HitOpen
	if p.State != nil {
		state = *p.State
	}
	within := reach.List(ctx)
	if p.Below != nil {
		below, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		within = reach.Both(within, below)
	}
	words := []string{}
	if p.Search != nil {
		words = listing.Words(ptr(names.Normal(*p.Search)))
	}
	const chosen = `WHERE h.state = $1 AND ($2::uuid[] IS NULL OR h.office_id = ANY($2)) AND NOT EXISTS (SELECT FROM unnest($3::text[]) w WHERE position(w IN lower(h.name)) = 0)`
	order := ` AND ($4::uuid IS NULL OR h.id > $4) ORDER BY h.id LIMIT $5`
	if state != coreapi.HitOpen {
		order = ` AND ($4::uuid IS NULL OR h.id < $4) ORDER BY h.id DESC LIMIT $5`
	}
	limit := listing.Limit(p.Limit)
	list, err := hits(ctx, q, chosen+order, state, within, words, after, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, h := range list {
		out.Items = append(out.Items, h.WatchHit)
	}
	return out, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM watch.hit h `+chosen+` LIMIT $4) x`, state, within, words, listing.MostCounted).Scan(&out.Count)
}

func ptr[T any](v T) *T { return &v }

// Hit gives one of them with the others of the same client. DecidedBy holds
// the key of the user.
func Hit(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.WatchHitFull, err error) {
	h, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if err := reach.Check(ctx, h.office); err != nil {
		return out, err
	}
	out = coreapi.WatchHitFull{Hit: h.WatchHit, Others: []coreapi.WatchHit{}, DecidedAt: h.decidedAt, Reason: h.reason}
	if h.decidedBy != nil {
		out.DecidedBy = ptr(h.decidedBy.String())
	}
	others, err := hits(ctx, q, `WHERE h.record_id = $1 AND h.id <> $2 ORDER BY h.id DESC LIMIT 50`, h.ClientId, id)
	for _, o := range others {
		out.Others = append(out.Others, o.WatchHit)
	}
	return out, err
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (hit, error) {
	list, err := hits(ctx, q, `WHERE h.id = $1`, id)
	if err != nil {
		return hit{}, err
	}
	if len(list) == 0 {
		return hit{}, record.NotFound
	}
	return list[0], nil
}

// Decided writes the answer of the compliance office and gives the client. What
// it means for the client, the caller does.
func Decided(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.WatchDecision) (client uuid.UUID, err error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return client, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM watch.hit WHERE id = $1 FOR UPDATE`, id); err != nil {
		return client, err
	}
	h, err := one(ctx, tx, id)
	if err != nil {
		return client, err
	}
	if string(h.State) == string(in.Decision) { // another answer corrects a wrong one
		return client, problem("decided_already", "somebody has decided this already")
	}
	if _, err := tx.Exec(ctx, `UPDATE watch.hit SET state = $2, reason = $3, decided_by = $4, decided_at = clock_timestamp(), change_id = $5 WHERE id = $1`,
		id, in.Decision, in.Reason, c.Actor.ID, c.ID); err != nil {
		return client, err
	}
	about := map[string]any{"name": h.Name, "list": h.Alike.List.Name, "listed name": h.Alike.Name.Names[0], "percent": h.Alike.Percent}
	old, now := map[string]any{"decision": h.State}, map[string]any{"decision": in.Decision, "reason": in.Reason}
	for k, v := range about {
		old[k], now[k] = v, v
	}
	return h.ClientId, audit.Changed(ctx, tx, c, audit.Line{Record: "watch.hit", ID: id, Office: h.office, Old: old, New: now})
}

// Moved keeps the office next to the name, when a client goes to another one.
func Moved(ctx context.Context, tx pgx.Tx, client, office uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE watch.hit SET office_id = $2 WHERE record_id = $1`, client, office)
	return err
}

// Joined gives what was found about one record to another one. A question that
// is open for both is asked once.
func Joined(ctx context.Context, tx pgx.Tx, c change.Record, from, to, office uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		UPDATE watch.hit h SET state = 'cleared', reason = 'the record was joined with another one', decided_at = clock_timestamp(), change_id = $3
		WHERE record_id = $1 AND state = 'open' AND EXISTS (
			SELECT FROM watch.hit o WHERE o.record_id = $2 AND o.state = 'open' AND o.name_id = h.name_id AND o.part_id IS NOT DISTINCT FROM h.part_id)`, from, to, c.ID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE watch.hit SET record_id = $2, office_id = $3 WHERE record_id = $1`, from, to, office)
	return err
}

// again begins to compare all clients with the fresh names.
func again(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `UPDATE watch.round SET ended_at = clock_timestamp() WHERE ended_at IS NULL`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO watch.round DEFAULT VALUES`)
	return err
}

// Everybody gives the clients after a key, with their owners, and the last key.
type Everybody func(ctx context.Context, q database.Querier, after *uuid.UUID, limit int) ([]Subject, *uuid.UUID, error)

// atOnce is how many clients one short transaction compares.
const atOnce = 500

// Compare goes on with the comparison of all clients for some seconds. It says
// whether there is more to do.
func Compare(ctx context.Context, i *program.Institution, everybody Everybody, until time.Time) (more bool, err error) {
	var m *near
	for more = true; more && time.Now().Before(until); {
		err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			if err := lockNames(ctx, tx, false); err != nil {
				return err
			}
			var round uuid.UUID
			var after *uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id, after_id FROM watch.round WHERE ended_at IS NULL FOR UPDATE SKIP LOCKED`).Scan(&round, &after)
			if errors.Is(err, pgx.ErrNoRows) { // or another worker does it
				more = false
				return nil
			}
			if err != nil {
				return err
			}
			if m == nil || m.round != round {
				if m, err = remember(ctx, tx, true); err != nil {
					return err
				}
				m.round = round
			}
			subjects, last, err := everybody(ctx, tx, after, atOnce)
			if err != nil {
				return err
			}
			if last == nil {
				more = false
				if _, err := tx.Exec(ctx, `UPDATE watch.spelling SET fresh = false WHERE fresh`); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE watch.round SET ended_at = clock_timestamp(), complete = true WHERE id = $1`, round)
				return err
			}
			r, err := rules(ctx, tx)
			if err != nil {
				return err
			}
			if _, err := keep(ctx, tx, subjects, m, r.Least); err != nil {
				return err
			}
			clients := map[uuid.UUID]bool{}
			for _, s := range subjects {
				clients[s.Record] = true
			}
			_, err = tx.Exec(ctx, `UPDATE watch.round SET after_id = $2, checked = checked + $3 WHERE id = $1`, round, last, len(clients))
			return err
		})
		if err != nil {
			return more, err
		}
	}
	return more, nil
}

// Tell sends the compliance office one message for all that is new, at most
// once an hour.
func Tell(ctx context.Context, i *program.Institution, send func(ctx context.Context, tx pgx.Tx, values map[string]string) error) error {
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var due bool
		if err := tx.QueryRow(ctx, `
			SELECT pg_try_advisory_xact_lock(7310041) AND EXISTS (SELECT FROM watch.hit WHERE told_at IS NULL)
				AND NOT EXISTS (SELECT FROM watch.hit WHERE told_at > clock_timestamp() - interval '1 hour')`).Scan(&due); err != nil || !due {
			return err
		}
		done, err := tx.Exec(ctx, `UPDATE watch.hit SET told_at = clock_timestamp() WHERE told_at IS NULL`)
		if err != nil {
			return err
		}
		return send(ctx, tx, map[string]string{"count": strconv.FormatInt(done.RowsAffected(), 10)})
	})
}
