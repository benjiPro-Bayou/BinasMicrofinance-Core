package access

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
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
)

// codeStep is how long somebody may take between the password and the code.
const codeStep = 10 * time.Minute

type session struct {
	ID        uuid.UUID
	User      uuid.UUID
	Step      coreapi.SessionStep
	CreatedAt time.Time
	Phone     *uuid.UUID // of the field app
	ByKey     bool       // that phone signed, nobody wrote a password
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}

func sessionHash(keys *personal.Keys, id uuid.UUID, secret string) []byte {
	return keys.SearchValue("access.session", id.String()+"\n"+secret)
}

// readSession finds the session of a token. The place in the browser is not
// trusted: the secret must fit, and all times come from the database.
// A session of the field app opens nothing in the portals, and the other way
// round.
func readSession(ctx context.Context, q database.Querier, keys *personal.Keys, r rules, v Visitor) (s session, err error) {
	number, secret, _ := strings.Cut(v.Token, ".")
	id, wrong := uuid.Parse(number)
	if wrong != nil || secret == "" {
		return s, httpapi.ErrNobody
	}
	var saved []byte
	err = q.QueryRow(ctx, `
		SELECT id, user_id, step, created_at, phone_id, by_key, hash FROM access.session
		WHERE id = $1 AND field = $4 AND ended_at IS NULL AND ends_at > clock_timestamp()
			AND last_at > clock_timestamp() - make_interval(mins => $2)
			AND created_at > clock_timestamp() - make_interval(hours => $3)`, id, r.IdleMinutes, r.LongestHours, v.Field).
		Scan(&s.ID, &s.User, &s.Step, &s.CreatedAt, &s.Phone, &s.ByKey, &saved)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && subtle.ConstantTimeCompare(saved, sessionHash(keys, id, secret)) != 1 {
		return session{}, httpapi.ErrNobody
	}
	return s, err
}

// startSession gives the token for the browser.
func startSession(ctx context.Context, tx pgx.Tx, keys *personal.Keys, user uuid.UUID, v Visitor) (string, uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", id, err
	}
	secret, err := newSecret()
	if err != nil {
		return "", id, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO access.session (id, user_id, hash, step, origin, device, ends_at, field)
		VALUES ($1, $2, $3, 'code', $4, $5, clock_timestamp() + $6::interval, $7)`,
		id, user, sessionHash(keys, id, secret), v.Origin, v.Device, codeStep, v.Field)
	return id.String() + "." + secret, id, err
}

// endSessions ends the sessions of a user, all or all but one, and tells the
// open pages.
func endSessions(ctx context.Context, tx pgx.Tx, user uuid.UUID, but uuid.UUID, why string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE access.session SET ended_at = clock_timestamp(), ended_why = $3
		WHERE user_id = $1 AND id <> $2 AND ended_at IS NULL`, user, but, why); err != nil {
		return err
	}
	return live.Tell(ctx, tx, user, "session")
}

// Me is who asks, for the modules behind the check.
type Me struct {
	account
	session session
	rules   rules
	visitor Visitor
	// later: the person asked before, so hours and network do not count now.
	later bool
}

func (me Me) actor() change.Actor {
	return change.Actor{Kind: change.User, ID: me.ID, Origin: me.visitor.Origin}
}

type meKey struct{}

// Asks gives who asks. Only a handler of a guest runs without one.
func Asks(ctx context.Context) (Me, error) {
	me, ok := ctx.Value(meKey{}).(Me)
	if !ok {
		return me, httpapi.ErrNobody
	}
	return me, nil
}

// To is the own phone and email address, for a test message.
func (me Me) To(ctx context.Context, i *program.Institution) (messages.To, error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return messages.To{}, err
	}
	phone, err := keys.Open(ctx, phonePlace, me.ID.String(), me.Phone)
	return messages.To{Phone: phone, Email: personal.New(me.Email), Language: me.Language}, err
}

// Authorise finds out who asks and whether they may do this. It is asked at
// every request, so an ended session or a disabled user stops at once.
func (m *Module) Authorise(ctx context.Context, i *program.Institution, v Visitor, d action.Definition) (context.Context, change.Actor, error) {
	me, err := m.who(ctx, i, v)
	if err != nil {
		return ctx, change.Actor{}, err
	}
	if m.tooMany(me.ID, me.rules.RequestsAMinute) {
		return ctx, change.Actor{}, errRequests
	}
	refused := func(why error) (context.Context, change.Actor, error) {
		if err := audit.Noted(ctx, i.Pool, audit.Refused, d.Name, me.actor(), audit.Line{Record: "access.user_account", ID: me.ID, Office: me.Office}); err != nil {
			return ctx, change.Actor{}, err
		}
		return ctx, change.Actor{}, why
	}
	if me.system() {
		if !me.Other.reaches(v.Origin) {
			return refused(errNetwork)
		}
		if d.Kind == action.Own && !slices.Contains(ownOfSystems, d.Name) {
			return refused(errNotAllowed)
		}
		if err := keyUsed(ctx, i, me); err != nil {
			return ctx, change.Actor{}, err
		}
	}
	// Reading who is signed in happens without the person, so it does not keep
	// a session alive.
	if d.Name != "access.own.view" && !me.system() {
		if _, err := i.Pool.Exec(ctx, `
			UPDATE access.session SET last_at = clock_timestamp()
			WHERE id = $1 AND ended_at IS NULL AND last_at < clock_timestamp() - interval '30 seconds'`, me.session.ID); err != nil {
			return ctx, change.Actor{}, err
		}
	}
	if d.Kind != action.Own {
		if me.session.Step != coreapi.SessionStepOpen {
			return ctx, change.Actor{}, problem(http.StatusForbidden, "setup_first", "finish the setup of your account first")
		}
		r, err := m.reachOf(ctx, i, me, d, nil)
		var p httpapi.Problem
		if errors.As(err, &p) {
			return refused(p)
		}
		if err != nil {
			return ctx, change.Actor{}, err
		}
		ctx = reach.With(ctx, r)
	}
	return context.WithValue(ctx, meKey{}, me), me.actor(), nil
}

func (m *Module) who(ctx context.Context, i *program.Institution, v Visitor) (me Me, err error) {
	r, err := m.rules(ctx, i)
	if err != nil {
		return me, err
	}
	if v.Key != "" {
		return withKey(ctx, i, r, v)
	}
	if !v.Field && r.NetworksFor == coreapi.SecurityRulesNetworksForEverybody && !r.allows(v.Origin) {
		return me, errNetwork
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return me, err
	}
	s, err := readSession(ctx, i.Pool, keys, r, v)
	if err != nil {
		return me, err
	}
	a, known, err := one(ctx, i.Pool, r.today(), `u.id = $2`, s.User)
	if err != nil {
		return me, err
	}
	if !known || !a.Works || s.Step == coreapi.SessionStepCode {
		return me, httpapi.ErrNobody
	}
	return Me{account: a, session: s, rules: r, visitor: v}, nil
}

// Live says who may listen, and a function that says whether that still
// holds. Listening does not keep a session alive.
func (m *Module) Live(ctx context.Context, i *program.Institution, v Visitor) (uuid.UUID, func(context.Context) bool, error) {
	if v.Key != "" { // it hears of events through hooks
		return uuid.Nil, nil, errNotAllowed
	}
	me, err := m.who(ctx, i, v)
	return me.ID, func(ctx context.Context) bool {
		_, err := m.who(ctx, i, v)
		// While the database is away nobody is signed out.
		var p httpapi.Problem
		return !errors.As(err, &p)
	}, err
}

func Sessions(ctx context.Context, q database.Querier, r rules, own uuid.UUID, p coreapi.ListSessionsParams) (coreapi.SessionList, error) {
	none := coreapi.SessionList{}
	name, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return none, err
	}
	below, err := officesBelow(ctx, q, p.Below)
	if err != nil {
		return none, err
	}
	const from = `
		FROM access.session s JOIN access.user_account u ON u.id = s.user_id
		WHERE s.ended_at IS NULL AND s.step <> 'code' AND s.ends_at > clock_timestamp()
			AND s.last_at > clock_timestamp() - make_interval(mins => $1)
			AND s.created_at > clock_timestamp() - make_interval(hours => $2)
			AND NOT EXISTS (SELECT FROM unnest($3::text[]) w WHERE position(w IN lower(u.first_name || ' ' || u.last_name || ' ' || u.username)) = 0)
			AND ($4::uuid[] IS NULL OR u.office_id = ANY($4)) AND ($5::uuid[] IS NULL OR u.office_id = ANY($5))`
	args := []any{r.IdleMinutes, r.LongestHours, listing.Words(p.Search), below, reach.List(ctx)}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT s.id, u.id, u.first_name || ' ' || u.last_name, u.username, u.office_id, s.origin, s.device, s.created_at, s.last_at`+from+`
			AND ($6::uuid IS NULL OR (lower(u.first_name || ' ' || u.last_name), s.id) > ($7, $6))
		ORDER BY lower(u.first_name || ' ' || u.last_name), s.id LIMIT $8`, append(args, after, name, limit+1)...)
	if err != nil {
		return none, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.Session, err error) {
		err = r.Scan(&s.Id, &s.User.Id, &s.User.Name, &s.Username, &s.Office.Id, &s.Origin, &s.Device, &s.Since, &s.LastAt)
		s.Own = s.Id == own
		return s, err
	})
	if err != nil {
		return none, err
	}
	answer := coreapi.SessionList{Items: list}
	if len(list) > limit {
		answer.Items = list[:limit]
		last := list[limit-1]
		answer.Next = listing.Cursor{Sort: strings.ToLower(last.User.Name), ID: last.Id}.Text()
	}
	if err := nameOffices(ctx, q, answer.Items, func(s *coreapi.Session) *coreapi.Named { return &s.Office }); err != nil {
		return none, err
	}
	return answer, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT`+from+` LIMIT $6) x`, append(args, listing.MostCounted)...).Scan(&answer.Count)
}

// Sessions gives who is signed in.
func (m *Module) Sessions(ctx context.Context, i *program.Institution, p coreapi.ListSessionsParams) (coreapi.SessionList, error) {
	me, err := Asks(ctx)
	if err != nil {
		return coreapi.SessionList{}, err
	}
	return Sessions(ctx, i.Pool, me.rules, me.session.ID, p)
}

func EndSession(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	var user, office uuid.UUID
	err := tx.QueryRow(ctx, `
		UPDATE access.session s SET ended_at = clock_timestamp(), ended_why = 'administrator'
		FROM access.user_account u WHERE s.id = $1 AND s.ended_at IS NULL AND u.id = s.user_id RETURNING u.id, u.office_id`, id).Scan(&user, &office)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(http.StatusConflict, "session_over", "this session is over already")
	}
	if err != nil {
		return err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "access.user_account", ID: user, Office: office, New: map[string]any{"session_ended": id}}); err != nil {
		return err
	}
	return live.Tell(ctx, tx, user, "session")
}

func officesBelow(ctx context.Context, q database.Querier, top *uuid.UUID) ([]uuid.UUID, error) {
	if top == nil {
		return nil, nil
	}
	list, err := organisation.OfficesBelow(ctx, q, *top)
	if list == nil {
		list = []uuid.UUID{}
	}
	return list, err
}

// nameOffices fills in the names, which belong to another module.
func nameOffices[T any](ctx context.Context, q database.Querier, list []T, office func(*T) *coreapi.Named) error {
	ids := make([]uuid.UUID, len(list))
	for n := range list {
		ids[n] = office(&list[n]).Id
	}
	names, err := organisation.OfficeNames(ctx, q, ids)
	for n := range list {
		o := office(&list[n])
		o.Name = names[o.Id]
	}
	return err
}
