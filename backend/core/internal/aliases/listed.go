package aliases

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/personal"
)

// wanted says whether the national list may have an alias now: the client
// agrees, and it works.
func (a alias) wanted(r coreapi.AliasRule) bool {
	return r.PartnerId != nil && a.Wide && a.State == coreapi.AliasActive && ofKind(r, a.Kind).Wide && ofKind(r, a.Kind).Allowed
}

// tellsList notes that the list should hear of a change. The background work
// tells it.
func (a alias) tellsList(ctx context.Context, tx pgx.Tx) error {
	r, err := Rule(ctx, tx)
	if err != nil {
		return err
	}
	if a.wanted(r) {
		_, err = tx.Exec(ctx, `
			INSERT INTO aliases.listed AS l (alias_id, partner_id, state, next_at) VALUES ($1, $2, 'waiting', now())
			ON CONFLICT (alias_id) DO UPDATE SET state = 'waiting', next_at = now(), tries = 0, why = NULL, move = false, partner_id = $2
			WHERE l.state <> 'listed' OR l.account_id IS DISTINCT FROM (SELECT account_id FROM aliases.target WHERE alias_id = $1 ORDER BY place LIMIT 1)`, a.ID, *r.PartnerId)
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE aliases.listed SET state = CASE WHEN account_id IS NULL THEN 'off' ELSE 'waiting' END, next_at = CASE WHEN account_id IS NOT NULL THEN now() END, tries = 0, why = NULL, move = false WHERE alias_id = $1 AND (state <> 'off')`, a.ID)
	return err
}

// Again asks the list once more, and can take an alias over from another
// institution when the client wants that.
func Again(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AliasListing) (int, error) {
	a, err := held(ctx, tx, id, in.Version, nil)
	if err != nil {
		return 0, err
	}
	if a.Listed == nil || *a.Listed != coreapi.ListedProblem {
		return 0, problem("alias_no_problem", "the national list has no problem with this alias")
	}
	return in.Version + 1, changes(ctx, tx, c, id, a, func() error {
		_, err := tx.Exec(ctx, `UPDATE aliases.alias SET version = version + 1, change_id = $2 WHERE id = $1`, id, c.ID)
		return err
	}, func() error { // after the list was told to wait
		_, err := tx.Exec(ctx, `UPDATE aliases.listed SET move = $2 WHERE alias_id = $1`, id, in.Move)
		return err
	})
}

// Errand is one thing to tell the list.
type Errand struct {
	Alias                  uuid.UUID
	Service                coreapi.PartnerServiceName // empty when nothing is to be told
	Partner                uuid.UUID
	Kind, Value            string
	Account                uuid.UUID // what the list has afterwards
	Number, Currency, Name string
	Tries                  int
	version                int
}

// Due gives the aliases that the list should hear of now. Each is held for some
// minutes, so that no second server tells the same.
func Due(ctx context.Context, q database.Querier, most int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `UPDATE aliases.listed SET next_at = now() + interval '5 minutes', tries = tries + 1 WHERE alias_id IN
		(SELECT alias_id FROM aliases.listed WHERE next_at <= now() ORDER BY next_at LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING alias_id`, most)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ToCompare gives aliases that the list has and that were not compared today.
func ToCompare(ctx context.Context, q database.Querier, most int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `UPDATE aliases.listed SET compared_at = now() WHERE alias_id IN
		(SELECT alias_id FROM aliases.listed WHERE state = 'listed' AND next_at IS NULL AND (compared_at IS NULL OR compared_at < now() - interval '23 hours') AND told_at < now() - interval '1 hour' ORDER BY compared_at NULLS FIRST LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING alias_id`, most)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ErrandOf says what the list should be told about an alias, or with what it is
// compared.
func ErrandOf(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (e Errand, err error) {
	r, err := Rule(ctx, q)
	if err != nil {
		return e, err
	}
	a, err := one(ctx, q, id, "")
	if err != nil || a == nil {
		return e, err
	}
	var has *uuid.UUID
	var move bool
	if err := q.QueryRow(ctx, `SELECT partner_id, account_id, move, tries FROM aliases.listed WHERE alias_id = $1`, id).Scan(&e.Partner, &has, &move, &e.Tries); err != nil {
		return e, err
	}
	e.Alias, e.Kind, e.Value, e.version = id, string(a.Kind), a.Shown, a.Version
	if a.Sealed != nil {
		t, err := k.Open(ctx, place, id.String(), a.Sealed)
		if err != nil {
			return e, err
		}
		e.Value = t.Reveal()
	}
	to, err := targets(ctx, q, []uuid.UUID{id})
	if err != nil {
		return e, err
	}
	names, err := clients.Names(ctx, q, []uuid.UUID{a.Client})
	if err != nil {
		return e, err
	}
	e.Name = names[a.Client]
	if len(to[id]) > 0 {
		e.Account, e.Number, e.Currency = to[id][0].Account.Id, to[id][0].Account.Number, to[id][0].Currency
	}
	switch want := a.wanted(r) && len(to[id]) > 0; {
	case want && has == nil && move:
		e.Service = coreapi.ServiceAliasMove
	case want && has == nil:
		e.Service = coreapi.ServiceAliasAdd
	case want && *has != e.Account:
		e.Service = coreapi.ServiceAliasChange
	case !want && has != nil:
		e.Service = coreapi.ServiceAliasRemove
	}
	return e, nil
}

// waitsFor gives the pause before the next try: one minute, then longer, a day
// at most.
func waitsFor(tries int) time.Duration {
	return min(time.Minute<<min(max(tries-1, 0), 11), 24*time.Hour)
}

// Told writes down what the list answered. good is nothing when there was no
// answer: then it is told again.
func Told(ctx context.Context, tx pgx.Tx, c change.Record, e Errand, good *bool, why string) error {
	a, err := one(ctx, tx, e.Alias, locked)
	if err != nil || a == nil {
		return err
	}
	if len([]rune(why)) > 300 {
		why = string([]rune(why)[:300])
	}
	// The trail says what another institution was told, and what it said.
	told := map[string]any{"name": a.Shown, "national list": map[coreapi.PartnerServiceName]string{"": "knows it already", coreapi.ServiceAliasAdd: "add", coreapi.ServiceAliasChange: "change", coreapi.ServiceAliasRemove: "remove", coreapi.ServiceAliasMove: "move here"}[e.Service]}
	if told["answer"] = "done"; good == nil {
		told["answer"] = "none"
	} else if !*good {
		told["answer"] = "refused"
	}
	if why != "" {
		told["reason"] = why
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: a.ID, Office: a.Office, New: told}); err != nil {
		return err
	}
	if good == nil {
		_, err := tx.Exec(ctx, `UPDATE aliases.listed SET next_at = now() + $2::interval, why = nullif($3, '') WHERE alias_id = $1`, e.Alias, waitsFor(e.Tries), why)
		return err
	}
	if !*good {
		_, err := tx.Exec(ctx, `UPDATE aliases.listed SET state = 'problem', next_at = NULL, move = false, why = $2 WHERE alias_id = $1`, e.Alias, orText(why, "the national list said no"))
		return errors.Join(err, step(ctx, tx, c, e.Alias, coreapi.AliasNotListed, why))
	}
	state, what, has := "listed", coreapi.AliasListedNow, &e.Account
	if e.Service == coreapi.ServiceAliasRemove {
		state, what, has = "off", coreapi.AliasTakenOff, nil
	}
	// When something changed while the list was told, it hears of it next.
	if _, err := tx.Exec(ctx, `UPDATE aliases.listed SET state = CASE WHEN $4 THEN 'waiting' ELSE $2 END, account_id = $3, next_at = CASE WHEN $4 THEN now() END, move = false, why = NULL, tries = 0, told_at = now() WHERE alias_id = $1`,
		e.Alias, state, has, a.Version != e.version); err != nil {
		return err
	}
	return step(ctx, tx, c, e.Alias, what, "")
}

func orText(text, other string) string {
	if text == "" {
		return other
	}
	return text
}

// Elsewhere notes that the list has another account for an alias of ours: the
// client took it to another institution. Here it goes on working for payments
// between our clients, and the list is left alone.
func Elsewhere(ctx context.Context, tx pgx.Tx, c change.Record, e Errand) error {
	a, err := one(ctx, tx, e.Alias, locked)
	if err != nil || a == nil || a.Version != e.version || !a.Wide {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE aliases.listed SET state = 'off', account_id = NULL, next_at = NULL, why = NULL WHERE alias_id = $1`, e.Alias); err != nil {
		return err
	}
	return changes(ctx, tx, c, e.Alias, a, func() error {
		if _, err := tx.Exec(ctx, `UPDATE aliases.alias SET wide = false, wide_at = NULL, version = version + 1, change_id = $2 WHERE id = $1`, e.Alias, c.ID); err != nil {
			return err
		}
		return step(ctx, tx, c, e.Alias, coreapi.AliasElsewhere, "")
	})
}

// ListState counts what the national list knows.
func ListState(ctx context.Context, q database.Querier) (out coreapi.AliasListState, err error) {
	r, err := Rule(ctx, q)
	if err != nil {
		return out, err
	}
	if r.PartnerId != nil {
		names, err := partners.Names(ctx, q, []uuid.UUID{*r.PartnerId})
		if err != nil {
			return out, err
		}
		out.Partner = &coreapi.Named{Id: *r.PartnerId, Name: names[*r.PartnerId]}
	}
	err = q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state = 'listed'), count(*) FILTER (WHERE state = 'waiting'), count(*) FILTER (WHERE state = 'problem'), max(compared_at) FROM aliases.listed`).Scan(&out.Listed, &out.Waiting, &out.Problems, &out.ComparedAt)
	return out, err
}
