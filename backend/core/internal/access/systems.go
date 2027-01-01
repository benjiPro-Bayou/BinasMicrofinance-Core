package access

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// systemMark is the last name of every other system, so that people see in
// each list and in the audit trail that no person did it.
const systemMark = "(system)"

const (
	// With two keys the other system changes to the new one without a stop.
	mostKeys = 2
	// A key that nobody ever changes is known to too many people in the end.
	longestKey = 400
	// endsSoon is when the administrators hear that a key ends.
	endsSoon = 14
	// requestsWait is longer than any request waits for its answer.
	requestsWait = 60
)

// ownOfSystems are the actions without a place in the role matrix that
// another system may use: it asks what became of its requests.
var ownOfSystems = []action.Name{"approvals.request.view", "approvals.request.take_back"}

// otherSystem is what an account has when no person stands behind it.
type otherSystem struct {
	Responsible uuid.UUID `json:"responsible"`
	Networks    []string  `json:"networks"`
	Requests    int       `json:"requests"`
}

func (s otherSystem) reaches(origin string) bool {
	if len(s.Networks) == 0 {
		return true
	}
	r := rules{}
	for _, text := range s.Networks {
		if p, err := parseNetwork(text); err == nil {
			r.networks = append(r.networks, p)
		}
	}
	return r.known(origin)
}

// keyStart is what a key looks like: binas_<number>_<secret>. Tools that
// search files for secrets find it by its start.
const keyStart = "binas_"

func readKey(text string) (id uuid.UUID, print [32]byte, ok bool) {
	number, secret, _ := strings.Cut(strings.TrimPrefix(text, keyStart), "_")
	b, err := hex.DecodeString(number)
	if err != nil || len(b) != 16 || !strings.HasPrefix(text, keyStart) {
		return id, print, false
	}
	if raw, err := base64.RawURLEncoding.DecodeString(secret); err != nil || len(raw) != 32 {
		return id, print, false
	}
	return uuid.UUID(b), sha256.Sum256([]byte(secret)), true
}

// withKey finds the system of a key. Whether it may come from this network
// is asked later, so that a refusal is in the audit trail.
func withKey(ctx context.Context, i *program.Institution, r rules, v Visitor) (Me, error) {
	id, print, ok := readKey(v.Key)
	if !ok {
		return Me{}, errKey
	}
	var user uuid.UUID
	var saved []byte
	err := i.Pool.QueryRow(ctx, `SELECT user_id, hash FROM access.system_key WHERE id = $1 AND ended_at IS NULL AND ends_on >= $2::date`, id, r.today()).Scan(&user, &saved)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && subtle.ConstantTimeCompare(saved, print[:]) != 1 {
		return Me{}, errKey
	}
	if err != nil {
		return Me{}, err
	}
	a, known, err := one(ctx, i.Pool, r.today(), `u.id = $2`, user)
	if err != nil {
		return Me{}, err
	}
	if !known || !a.Works || !a.system() {
		return Me{}, errKey
	}
	r.RequestsAMinute = a.Other.Requests
	return Me{account: a, session: session{ID: id, User: user, Step: coreapi.SessionStepOpen}, rules: r, visitor: v}, nil
}

// keyUsed keeps when a key was used, once in a minute.
func keyUsed(ctx context.Context, i *program.Institution, me Me) error {
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		now, err := tx.Exec(ctx, `
			UPDATE access.system_key SET last_at = clock_timestamp()
			WHERE id = $1 AND ended_at IS NULL AND coalesce(last_at, '-infinity') < clock_timestamp() - interval '1 minute'`, me.session.ID)
		if err != nil || now.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE access.proof SET signed_in_at = clock_timestamp() WHERE user_id = $1`, me.ID)
		return err
	})
}

// whoKnows are those who can ask in the name of a system: who answers for it,
// and who made one of its keys, as long as a request made with it can wait.
func whoKnows(ctx context.Context, q database.Querier, a account) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `
		SELECT DISTINCT made_by FROM access.system_key WHERE user_id = $1
			AND least(ended_at, ends_on + 1) > clock_timestamp() - make_interval(days => $2)`, a.ID, requestsWait)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return append(list, a.Other.Responsible), err
}

func works(k coreapi.SystemKey) bool { return k.State == coreapi.SystemKeyStateWorks }

func keysOf(ctx context.Context, q database.Querier, today day.Date, system uuid.UUID) ([]coreapi.SystemKey, error) {
	rows, err := q.Query(ctx, `
		SELECT k.id, k.made_at, m.id, m.first_name || ' ' || m.last_name, k.ends_on, k.last_at, k.ended_at, e.first_name || ' ' || e.last_name,
			CASE WHEN k.ended_at IS NOT NULL THEN 'stopped' WHEN k.ends_on < $2::date THEN 'over' ELSE 'works' END, k.hash
		FROM access.system_key k JOIN access.user_account m ON m.id = k.made_by LEFT JOIN access.user_account e ON e.id = k.ended_by
		WHERE k.user_id = $1 ORDER BY k.made_at DESC LIMIT 50`, system, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (k coreapi.SystemKey, err error) {
		var print []byte
		err = r.Scan(&k.Id, &k.MadeAt, &k.MadeBy.Id, &k.MadeBy.Name, &k.EndsOn, &k.LastAt, &k.StoppedAt, &k.StoppedBy, &k.State, &print)
		k.Fingerprint = shortPrint(print)
		return k, err
	})
}

// shortPrint is enough to compare two keys and useless for anything else.
func shortPrint(hash []byte) string { return hex.EncodeToString(hash[:min(4, len(hash))]) }

const systemState = `CASE WHEN u.status = 'disabled' OR $1::date NOT BETWEEN u.starts_on AND coalesce(u.ends_on, 'infinity') THEN 'disabled'
	WHEN NOT EXISTS (SELECT FROM access.system_key k WHERE k.user_id = u.id AND k.ended_at IS NULL AND k.ends_on >= $1::date) THEN 'new' ELSE 'active' END`

// Systems gives every other system. An institution has some dozens, so they
// come in one list.
func Systems(ctx context.Context, q database.Querier) (coreapi.OtherSystemList, error) {
	out := coreapi.OtherSystemList{Items: []coreapi.OtherSystem{}}
	r, err := readRules(ctx, q)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `
		SELECT u.id, u.first_name, u.username, s.purpose, u.office_id, w.id, w.first_name || ' ' || w.last_name, `+systemState+`, p.signed_in_at,
			(SELECT min(k.ends_on) FROM access.system_key k WHERE k.user_id = u.id AND k.ended_at IS NULL AND k.ends_on >= $1::date)
		FROM access.system s JOIN access.user_account u ON u.id = s.user_id JOIN access.proof p ON p.user_id = u.id JOIN access.user_account w ON w.id = s.responsible_id
		WHERE $2::uuid[] IS NULL OR u.office_id = ANY($2) ORDER BY lower(u.first_name), u.id LIMIT 1000`, r.today(), reach.List(ctx))
	if err != nil {
		return out, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.OtherSystem, err error) {
		return s, r.Scan(&s.Id, &s.Name, &s.Username, &s.Purpose, &s.Office.Id, &s.Responsible.Id, &s.Responsible.Name, &s.State, &s.LastUsed, &s.KeyEndsOn)
	})
	if err != nil {
		return out, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, s := range list {
		ids[n] = s.Id
	}
	names, err := roleNames(ctx, q, r.today(), ids)
	if err != nil {
		return out, err
	}
	for n := range list {
		list[n].Roles = append([]string{}, names[list[n].Id]...)
	}
	out.Items = append(out.Items, list...)
	return out, nameOffices(ctx, q, out.Items, func(s *coreapi.OtherSystem) *coreapi.Named { return &s.Office })
}

// savedSystem is what the form and the audit trail know.
type savedSystem struct {
	Version     int      `json:"version"`
	Username    string   `json:"username"`
	Name        string   `json:"name"`
	Purpose     string   `json:"purpose"`
	Office      string   `json:"office_id"`
	Responsible string   `json:"responsible_id"`
	Networks    []string `json:"networks"`
	Requests    int      `json:"requests_a_minute"`
	StartsOn    string   `json:"starts_on"`
	EndsOn      *string  `json:"ends_on,omitempty"`
	Status      string   `json:"status"`
}

func readSystem(ctx context.Context, q database.Querier, id uuid.UUID) (*savedSystem, error) {
	var s savedSystem
	err := q.QueryRow(ctx, `
		SELECT u.version, u.username, u.first_name, s.purpose, u.office_id::text, s.responsible_id::text, s.networks, s.requests_a_minute, u.starts_on::text, u.ends_on::text, u.status
		FROM access.user_account u JOIN access.system s ON s.user_id = u.id WHERE u.id = $1`, id).
		Scan(&s.Version, &s.Username, &s.Name, &s.Purpose, &s.Office, &s.Responsible, &s.Networks, &s.Requests, &s.StartsOn, &s.EndsOn, &s.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &s, err
}

func System(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.OtherSystemFull, error) {
	var out coreapi.OtherSystemFull
	r, err := readRules(ctx, q)
	if err != nil {
		return out, err
	}
	err = q.QueryRow(ctx, `
		SELECT u.id, u.version, u.username, u.first_name, s.purpose, u.office_id, w.id, w.first_name || ' ' || w.last_name, s.networks, s.requests_a_minute,
			u.starts_on, u.ends_on, u.status, `+systemState+`, p.signed_in_at
		FROM access.system s JOIN access.user_account u ON u.id = s.user_id JOIN access.proof p ON p.user_id = u.id JOIN access.user_account w ON w.id = s.responsible_id
		WHERE u.id = $2`, r.today(), id).
		Scan(&out.Id, &out.Version, &out.Username, &out.Name, &out.Purpose, &out.Office.Id, &out.Responsible.Id, &out.Responsible.Name, &out.Networks, &out.RequestsAMinute,
			&out.StartsOn, &out.EndsOn, &out.Status, &out.State, &out.LastUsed)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, record.NotFound
	}
	if err != nil {
		return out, err
	}
	if err := reach.Check(ctx, out.Office.Id); err != nil {
		return coreapi.OtherSystemFull{}, err
	}
	names, err := organisation.OfficeNames(ctx, q, []uuid.UUID{out.Office.Id})
	if err != nil {
		return out, err
	}
	out.Office.Name = names[out.Office.Id]
	roles, err := userRoles(ctx, q, r.today(), []uuid.UUID{id})
	if err != nil {
		return out, err
	}
	out.Roles = append([]coreapi.UserRole{}, roles[id]...)
	keys, err := keysOf(ctx, q, r.today(), id)
	out.Keys = append([]coreapi.SystemKey{}, keys...)
	return out, err
}

// SystemActions gives what another system may use today. Hours and networks
// of a role count when it asks.
func (m *Module) SystemActions(ctx context.Context, q database.Querier, id uuid.UUID) (func(action.Name) bool, error) {
	r, err := readRules(ctx, q)
	if err != nil {
		return nil, err
	}
	a, known, err := one(ctx, q, r.today(), `u.id = $2`, id)
	if err != nil {
		return nil, err
	}
	if !known || !a.system() {
		return nil, record.NotFound
	}
	if err := reach.Check(ctx, a.Office); err != nil {
		return nil, err
	}
	list, err := rightsOf(ctx, q, r.today(), id, nil)
	if err != nil {
		return nil, err
	}
	return func(name action.Name) bool {
		d, known := m.catalogue.Find(name)
		return known && (slices.Contains(ownOfSystems, name) || slices.ContainsFunc(list, func(h held) bool {
			return slices.Contains(m.givers[name], h.Action) && (d.Kind == action.View || levelOf(h.Level)&makes != 0)
		}))
	}, nil
}

// SaveSystem adds or changes another system. Its roles and keys come apart.
func (m *Module) SaveSystem(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.OtherSystemInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	in.Username = cleanName(in.Username)
	if !userName.MatchString(in.Username) {
		return 0, httpapi.Wrong("username", "username_form", "3 to 40 small letters, digits, points or lines")
	}
	if err := record.Texts(map[string]*string{"name": &in.Name, "purpose": &in.Purpose}); err != nil {
		return 0, err
	}
	if in.EndsOn != nil && in.EndsOn.Before(in.StartsOn) {
		return 0, httpapi.Wrong("ends_on", "date_order", "the last day is before the first")
	}
	networks := []string{}
	for n, text := range in.Networks {
		p, err := parseNetwork(strings.TrimSpace(text))
		if err != nil {
			return 0, httpapi.Wrong("networks."+strconv.Itoa(n), "network_wrong", "write a network such as 10.1.0.0/16")
		}
		if p.Bits() == 0 {
			return 0, httpapi.Wrong("networks."+strconv.Itoa(n), "network_all", "this is every address; leave the list empty if you mean that")
		}
		if text := addressOf(p); !slices.Contains(networks, text) {
			networks = append(networks, text)
		}
	}
	before, err := readSystem(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if before == nil {
		if u, err := readUser(ctx, tx, id); err != nil {
			return 0, err
		} else if u != nil {
			return 0, record.NotFound // a person
		}
	} else {
		if before.Username != in.Username {
			return 0, httpapi.Wrong("username", "username_stays", "a user name stays as it is")
		}
		home, err := uuid.Parse(before.Office)
		if err != nil {
			return 0, err
		}
		if err := reach.Check(ctx, home); err != nil {
			return 0, err
		}
	}
	if before == nil || before.Office != in.OfficeId.String() {
		if err := organisation.OpenOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
			return 0, err
		}
	}
	if before == nil || before.Responsible != in.ResponsibleId.String() {
		if _, works, err := Works(ctx, tx, in.ResponsibleId); err != nil {
			return 0, err
		} else if !works {
			return 0, httpapi.Wrong("responsible_id", "user_not_active", "this user cannot sign in")
		}
	}
	_, language, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "access.system", ID: id, Office: in.OfficeId}, in.Version, map[string]error{
		"user_account_pkey":         record.Changed,
		"user_account_username_key": httpapi.Wrong("username", "username_taken", "somebody has this user name"),
	}, func() (*savedSystem, error) { return readSystem(ctx, tx, id) }, func() error {
		args := []any{id, in.Name, in.OfficeId, in.StartsOn, in.EndsOn, in.Status, c.ID}
		if in.Version > 0 {
			if err := record.Write(ctx, tx, in.Version, "", `
				UPDATE access.user_account SET first_name = $2, office_id = $3, starts_on = $4, ends_on = $5, status = $6, change_id = $7, version = version + 1
				WHERE id = $1 AND version = $8 AND kind = 'system'`, args...); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				INSERT INTO access.user_account (id, first_name, office_id, starts_on, ends_on, status, change_id, username, last_name, language, kind, email, needs_app)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'system', '', false)`, append(args, in.Username, systemMark, language)...); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO access.proof (user_id) VALUES ($1)`, id); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO access.system (user_id, purpose, responsible_id, networks, requests_a_minute) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (user_id) DO UPDATE SET purpose = excluded.purpose, responsible_id = excluded.responsible_id, networks = excluded.networks, requests_a_minute = excluded.requests_a_minute`,
			id, in.Purpose, in.ResponsibleId, networks, in.RequestsAMinute)
		return err
	})
}

// addressOf writes one address without its length.
func addressOf(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

// heldSystem reads a system and keeps other changes of its keys waiting.
func heldSystem(ctx context.Context, tx pgx.Tx, id uuid.UUID) (account, day.Date, error) {
	r, err := readRules(ctx, tx)
	if err != nil {
		return account{}, day.Date{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM access.system WHERE user_id = $1 FOR UPDATE`, id); err != nil {
		return account{}, day.Date{}, err
	}
	a, known, err := one(ctx, tx, r.today(), `u.id = $2`, id)
	if err != nil {
		return a, day.Date{}, err
	}
	if !known || !a.system() {
		return a, day.Date{}, record.NotFound
	}
	return a, r.today(), reach.Check(ctx, a.Office)
}

// AddKey takes the fingerprint of a key that the maker has made. The key
// itself never comes here.
func AddKey(ctx context.Context, tx pgx.Tx, c change.Record, system, id uuid.UUID, in coreapi.SystemKeyInput) error {
	if err := record.NewID(id, 0); err != nil {
		return err
	}
	hash, err := hex.DecodeString(in.Fingerprint)
	if err != nil || len(hash) != 32 {
		return httpapi.Wrong("fingerprint", "field_wrong", "this is not a SHA-256 fingerprint")
	}
	if empty := sha256.Sum256(nil); bytes.Equal(hash, empty[:]) {
		return httpapi.Wrong("fingerprint", "field_wrong", "this is the fingerprint of nothing")
	}
	a, today, err := heldSystem(ctx, tx, system)
	if err != nil {
		return err
	}
	if in.EndsOn.Before(today) {
		return httpapi.Wrong("ends_on", "date_past", "this day is over")
	}
	if today.Add(longestKey).Before(in.EndsOn) {
		return httpapi.Wrong("ends_on", "key_long", "a key works 400 days at most")
	}
	keys, err := keysOf(ctx, tx, today, system)
	if err != nil {
		return err
	}
	if n := len(slices.DeleteFunc(keys, func(k coreapi.SystemKey) bool { return !works(k) })); n >= mostKeys {
		return problem(http.StatusConflict, "keys_enough", "two keys work already; stop one of them first")
	}
	added, err := tx.Exec(ctx, `INSERT INTO access.system_key (id, user_id, hash, ends_on, made_by, change_id) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`,
		id, system, hash, in.EndsOn, c.Actor.ID, c.ID)
	if err != nil {
		return err
	}
	if added.RowsAffected() == 0 {
		return record.Changed
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.system", ID: system, Office: a.Office,
		New: map[string]any{"name": a.FirstName, "key_added": shortPrint(hash), "key_ends_on": in.EndsOn}})
}

// StopKey ends a key at once.
func StopKey(ctx context.Context, tx pgx.Tx, c change.Record, system, id uuid.UUID) error {
	a, _, err := heldSystem(ctx, tx, system)
	if err != nil {
		return err
	}
	var hash []byte
	err = tx.QueryRow(ctx, `UPDATE access.system_key SET ended_at = clock_timestamp(), ended_by = $3 WHERE id = $1 AND user_id = $2 AND ended_at IS NULL RETURNING hash`,
		id, system, c.Actor.ID).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(http.StatusConflict, "key_stopped", "this key was stopped already")
	}
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.system", ID: system, Office: a.Office,
		New: map[string]any{"name": a.FirstName, "key_stopped": shortPrint(hash)}})
}

// tellEndingKeys tells once that a key ends soon and the system has no other
// one that works longer.
func (m *Module) tellEndingKeys(ctx context.Context, i *program.Institution) error {
	r, err := m.rules(ctx, i)
	if err != nil {
		return err
	}
	rows, err := i.Pool.Query(ctx, `
		SELECT k.id, max(k.ends_on), u.first_name || ' ' || u.last_name FROM access.system_key k JOIN access.user_account u ON u.id = k.user_id
		WHERE k.ended_at IS NULL AND k.ends_on BETWEEN $1::date AND $2::date AND u.status = 'active'
			AND NOT EXISTS (SELECT FROM access.system_key o WHERE o.user_id = k.user_id AND o.ended_at IS NULL AND o.ends_on > $2::date)
			AND NOT EXISTS (SELECT FROM access.alert_sent t WHERE t.about = 'key ' || k.id)
		GROUP BY k.id, u.first_name, u.last_name`, r.today(), r.today().Add(endsSoon))
	if err != nil {
		return err
	}
	type ending struct {
		ID     uuid.UUID
		Day    day.Date
		System string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ending])
	if err != nil {
		return err
	}
	for _, k := range list {
		last, err := time.Parse(time.DateOnly, k.Day.String())
		if err != nil {
			return err
		}
		if err := m.once(ctx, i, keyEnds, "key "+k.ID.String(), map[string]string{"system": k.System, "time": last.Format("2 Jan 2006")}); err != nil {
			return err
		}
	}
	return nil
}
