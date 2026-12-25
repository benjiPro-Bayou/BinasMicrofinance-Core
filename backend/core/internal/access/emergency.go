package access

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// notInEmergency: with these somebody could make the few hours longer, or read
// what must stay secret.
func (m *Module) notInEmergency(name action.Name) bool {
	return m.catalogue.IsSecret(name) || name.Module() == "access" && !slices.Contains([]action.Name{"access.user.unlock", "access.user.sign_out", "access.session.end"}, name) && !strings.HasSuffix(string(name), ".view")
}

// waitsFor: an old request surprises everybody.
const waitsFor = 24 * time.Hour

type emergency struct {
	coreapi.Emergency
	askedBy uuid.UUID
	office  uuid.UUID
	agreed  []uuid.UUID
}

func emergencies(ctx context.Context, q database.Querier, m *Module, me uuid.UUID, where string, args ...any) ([]emergency, error) {
	rows, err := q.Query(ctx, `
		SELECT e.id, u.id, u.first_name || ' ' || u.last_name, u.office_id, e.action, e.hours, e.why, b.id, b.first_name || ' ' || b.last_name, e.asked_at,
			CASE WHEN e.refused_at IS NOT NULL THEN 'refused' WHEN e.ends_at <= clock_timestamp() THEN 'over' WHEN e.starts_at IS NOT NULL THEN 'active'
				WHEN e.asked_at < clock_timestamp() - $1::interval THEN 'too_late' ELSE 'waiting' END,
			e.starts_at, e.ends_at,
			ARRAY(SELECT w.user_id FROM access.emergency_answer w WHERE w.emergency_id = e.id ORDER BY w.at),
			ARRAY(SELECT x.first_name || ' ' || x.last_name FROM access.emergency_answer w JOIN access.user_account x ON x.id = w.user_id
				WHERE w.emergency_id = e.id AND w.agreed ORDER BY w.at),
			(SELECT count(*) FROM platform.audit_line l WHERE l.actor_id = e.user_id AND l.action = e.action AND l.kind <> 'refused'
				AND l.id >= platform.first_key_of(e.starts_at) AND l.id < platform.first_key_of(e.ends_at))
		FROM access.emergency e JOIN access.user_account u ON u.id = e.user_id JOIN access.user_account b ON b.id = e.asked_by WHERE `+where,
		append([]any{waitsFor}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e emergency, err error) {
		err = r.Scan(&e.Id, &e.User.Id, &e.User.Name, &e.office, &e.Action, &e.Hours, &e.Why, &e.askedBy, &e.AskedBy, &e.AskedAt, &e.State,
			&e.StartsAt, &e.EndsAt, &e.agreed, &e.AgreedBy, &e.Changes)
		e.ActionText = m.textOf(action.Name(e.Action))
		e.MayAnswer = e.State == coreapi.EmergencyStateWaiting && me != e.User.Id && me != e.askedBy && !slices.Contains(e.agreed, me)
		return e, err
	})
}

func (m *Module) Emergencies(ctx context.Context, i *program.Institution, cursor *string) (coreapi.EmergencyList, error) {
	out := coreapi.EmergencyList{Items: []coreapi.Emergency{}}
	me, err := Asks(ctx)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(cursor)
	if err != nil {
		return out, err
	}
	const page = 50
	list, err := emergencies(ctx, i.Pool, m, me.ID, `($2::uuid IS NULL OR e.id < $2) AND ($3::uuid[] IS NULL OR u.office_id = ANY($3)) ORDER BY e.id DESC LIMIT $4`,
		after, reach.List(ctx), page+1)
	if err != nil {
		return out, err
	}
	if len(list) > page {
		list = list[:page]
		out.Next = listing.Cursor{ID: list[page-1].Id}.Text()
	}
	for _, e := range list {
		out.Items = append(out.Items, e.Emergency)
	}
	return out, nil
}

func (m *Module) AskEmergency(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.EmergencyInput) error {
	if err := record.NewID(id, 0); err != nil {
		return err
	}
	if err := record.Texts(map[string]*string{"why": &in.Why}); err != nil {
		return err
	}
	name := action.Name(in.Action)
	if !slices.ContainsFunc(m.catalogue.Rows(), func(d action.Definition) bool { return d.Name == name }) || m.notInEmergency(name) {
		return httpapi.Wrong("action", "action_not_here", "this right is not given for an emergency")
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	a, known, err := one(ctx, tx, r.today(), `u.id = $2`, in.UserId)
	if err != nil {
		return err
	}
	if !known || !a.Works || a.system() {
		return httpapi.Wrong("user_id", "user_not_active", "this user cannot sign in")
	}
	added, err := tx.Exec(ctx, `INSERT INTO access.emergency (id, user_id, action, hours, why, asked_by, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
		id, a.ID, name, in.Hours, in.Why, c.Actor.ID, c.ID)
	if err != nil {
		return err
	}
	if added.RowsAffected() == 0 {
		return record.Changed
	}
	if err := m.tellThose(ctx, tx, keys, r, "access.emergency.agree", c.Actor.ID, nil, emergencyAsked, map[string]string{"user": a.Username, "time": r.moment(time.Now())}); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.emergency", ID: id, Office: a.Office,
		New: map[string]any{"username": a.Username, "action": name, "hours": in.Hours, "why": in.Why}})
}

func (m *Module) heldEmergency(ctx context.Context, tx pgx.Tx, me, id uuid.UUID) (e emergency, err error) {
	if _, err := tx.Exec(ctx, `SELECT FROM access.emergency WHERE id = $1 FOR UPDATE`, id); err != nil {
		return e, err
	}
	list, err := emergencies(ctx, tx, m, me, `e.id = $2`, id)
	if err != nil {
		return e, err
	}
	if len(list) == 0 {
		return e, record.NotFound
	}
	return list[0], nil
}

// AnswerEmergency: the second yes starts it.
func (m *Module) AnswerEmergency(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, agree bool) error {
	e, err := m.heldEmergency(ctx, tx, c.Actor.ID, id)
	if err != nil {
		return err
	}
	if c.Actor.ID == e.User.Id || c.Actor.ID == e.askedBy {
		return errSelf
	}
	if !e.MayAnswer {
		return problem(http.StatusConflict, "answered_already", "this is answered or too old")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO access.emergency_answer (emergency_id, user_id, agreed) VALUES ($1, $2, $3)`, id, c.Actor.ID, agree); err != nil {
		return err
	}
	what := map[string]any{"agreed": agree}
	switch {
	case !agree:
		if _, err := tx.Exec(ctx, `UPDATE access.emergency SET refused_at = clock_timestamp() WHERE id = $1`, id); err != nil {
			return err
		}
	case len(e.AgreedBy) == 1:
		what["started_for_hours"] = e.Hours
		if _, err := tx.Exec(ctx, `
			UPDATE access.emergency e SET starts_at = n.t, ends_at = n.t + make_interval(hours => e.hours)
			FROM (SELECT clock_timestamp() AS t) n WHERE e.id = $1`, id); err != nil {
			return err
		}
		r, err := readRules(ctx, tx)
		if err != nil {
			return err
		}
		a, _, err := one(ctx, tx, r.today(), `u.id = $2`, e.User.Id)
		if err != nil {
			return err
		}
		if err := m.tellThose(ctx, tx, keys, r, "audit.line.view", uuid.Nil, nil, emergencyStarted, map[string]string{"user": a.Username, "time": r.moment(time.Now())}); err != nil {
			return err
		}
		if err := live.Tell(ctx, tx, a.ID, "session"); err != nil {
			return err
		}
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.emergency", ID: id, Office: e.office, New: what})
}

func (m *Module) EndEmergency(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	e, err := m.heldEmergency(ctx, tx, c.Actor.ID, id)
	if err != nil {
		return err
	}
	switch e.State {
	case coreapi.EmergencyStateActive:
		_, err = tx.Exec(ctx, `UPDATE access.emergency SET ends_at = clock_timestamp() WHERE id = $1`, id)
	case coreapi.EmergencyStateWaiting:
		_, err = tx.Exec(ctx, `UPDATE access.emergency SET refused_at = clock_timestamp() WHERE id = $1`, id)
	default:
		return problem(http.StatusConflict, "emergency_over", "this is over already")
	}
	if err != nil {
		return err
	}
	if err := live.Tell(ctx, tx, e.User.Id, "session"); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.emergency", ID: id, Office: e.office, New: map[string]any{"ended_early": true}})
}
