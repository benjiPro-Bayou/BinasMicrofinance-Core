package devices

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// show gives registrations the way lists show them.
func show(ctx context.Context, q database.Querier, list []registration) ([]coreapi.PhoneRegistration, error) {
	var who, offices []uuid.UUID
	for _, r := range list {
		who, offices = append(who, r.client), append(offices, r.office)
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.PhoneRegistration, len(list))
	for n, r := range list {
		out[n] = r.PhoneRegistration
		out[n].Client, out[n].Office = coreapi.Named{Id: r.client, Name: names[r.client]}, coreapi.Named{Id: r.office, Name: places[r.office]}
	}
	return out, nil
}

// Of gives the phones of one client, and how the client signs in.
func Of(ctx context.Context, q database.Querier, client uuid.UUID) (out coreapi.ClientPhones, err error) {
	if _, err := clients.Place(ctx, q, client); err != nil {
		return out, err
	}
	list, err := read(ctx, q, `WHERE r.client_id = $1 ORDER BY (r.state = 'active') DESC, r.id DESC LIMIT 100`, client)
	if err != nil {
		return out, err
	}
	if out.Items, err = show(ctx, q, list); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT username, set_at, coalesce(pin_until > clock_timestamp(), false), pin_locks >= $2, coalesce(password_until > clock_timestamp(), false) FROM devices.access WHERE client_id = $1`, client, locksMost)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		a := struct {
			PasswordLocked bool      `json:"password_locked"`
			PinLocked      bool      `json:"pin_locked"`
			PinMustChange  bool      `json:"pin_must_change"`
			SetAt          time.Time `json:"set_at"`
			Username       string    `json:"username"`
		}{}
		if err := rows.Scan(&a.Username, &a.SetAt, &a.PinLocked, &a.PinMustChange, &a.PasswordLocked); err != nil {
			rows.Close()
			return out, err
		}
		out.Access = &a
	}
	return out, rows.Err()
}

// List gives the phones of all clients of the own offices.
func List(ctx context.Context, q database.Querier, p coreapi.ListClientPhoneRegistrationsParams) (out coreapi.PhoneRegistrationList, err error) {
	where, args := `WHERE ($1::uuid[] IS NULL OR r.office_id = ANY($1))`, []any{reach.List(ctx)}
	and := func(sql string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args)))
	}
	if p.State != nil {
		and(`r.state = ?`, *p.State)
	} else {
		where += ` AND r.state NOT IN ('started', 'refused')`
	}
	if p.Office != nil {
		below, err := organisation.OfficesBelow(ctx, q, *p.Office)
		if err != nil {
			return out, err
		}
		and(`r.office_id = ANY(?)`, below)
	}
	if text := strings.TrimSpace(value(p.Search)); text != "" {
		who, err := clients.Named(ctx, q, text, 200)
		if err != nil {
			return out, err
		}
		args = append(args, who, strings.ToUpper(text))
		where += " AND (r.client_id = ANY($" + strconv.Itoa(len(args)-1) + ") OR right(p.number, 4) = $" + strconv.Itoa(len(args)) + ")"
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		and(`r.id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+` ORDER BY r.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	out.Items, err = show(ctx, q, list)
	return out, err
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func Numbers(ctx context.Context, q database.Querier) (out coreapi.PhoneNumbers, err error) {
	err = q.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE state = 'active'), count(*) FILTER (WHERE active_at > now() - interval '7 days'), count(*) FILTER (WHERE state = 'waiting'), count(*) FILTER (WHERE state = 'blocked')
		FROM devices.registration WHERE ($1::uuid[] IS NULL OR office_id = ANY($1))`, reach.List(ctx)).Scan(&out.Active, &out.NewThisWeek, &out.Waiting, &out.Blocked)
	if err == nil {
		err = q.QueryRow(ctx, `SELECT count(*) FROM devices.alert WHERE looked_at IS NULL AND ($1::uuid[] IS NULL OR office_id = ANY($1))`, reach.List(ctx)).Scan(&out.Alerts)
	}
	return out, err
}

// found reads a registration that the person who asks may see.
func found(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*registration, error) {
	r, err := one(ctx, q, id, lock)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, record.NotFound
	}
	return r, reach.Check(ctx, r.office)
}

func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PhoneRegistrationFull, err error) {
	r, err := found(ctx, q, id, "")
	if err != nil {
		return out, err
	}
	shown, err := show(ctx, q, []registration{*r})
	if err != nil {
		return out, err
	}
	out = coreapi.PhoneRegistrationFull{Registration: shown[0], System: r.system, SystemVersion: r.systemVersion, AppVersion: r.appVersion, FirstAt: r.firstAt, LowerUntil: r.lowerUntil, CheckedBy: r.checkedBy, Note: r.note,
		Files: []coreapi.File{}, Uses: []coreapi.PhoneUse{}}
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT client_id) FROM devices.registration WHERE phone_id = $1 AND state = 'active'`, r.PhoneId).Scan(&out.Clients); err != nil {
		return out, err
	}
	if r.hint != nil {
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM devices.registration o JOIN devices.phone p ON p.id = o.phone_id WHERE o.client_id = $1 AND o.phone_id <> $2 AND p.hint = $3)`, r.client, r.PhoneId, r.hint).Scan(&out.PerhapsSame); err != nil {
			return out, err
		}
	}
	if r.decidedBy != nil {
		names, err := access.Names(ctx, q, []uuid.UUID{*r.decidedBy})
		if err != nil {
			return out, err
		}
		out.DecidedBy = &coreapi.Named{Id: *r.decidedBy, Name: names[*r.decidedBy]}
	}
	all, err := files.Facts(ctx, q, r.files)
	if err != nil {
		return out, err
	}
	for _, id := range r.files {
		if f, there := all[id]; there {
			out.Files = append(out.Files, f)
		}
	}
	rows, err := q.Query(ctx, `SELECT id, at, what, result, text, amount::text, currency FROM devices.use WHERE registration_id = $1 ORDER BY id DESC LIMIT 100`, id)
	if err != nil {
		return out, err
	}
	var u coreapi.PhoneUse
	_, err = pgx.ForEachRow(rows, []any{&u.Id, &u.At, &u.What, &u.Result, &u.Text, &u.Amount, &u.Currency}, func() error { out.Uses = append(out.Uses, u); return nil })
	return out, err
}

// HasFile says whether a picture belongs to a registration, and gives what
// the trail keeps about who looked.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (audit.Line, error) {
	r, err := found(ctx, q, id, "")
	if err != nil {
		return audit.Line{}, err
	}
	if !slices.Contains(r.files, file) {
		return audit.Line{}, record.NotFound
	}
	return audit.Line{Record: Registration, ID: id, Office: r.office, New: map[string]any{"client": r.client, "file": file}}, nil
}

// PhoneOf gives one phone with all its clients of the own offices.
func PhoneOf(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PhoneFull, err error) {
	list, err := read(ctx, q, `WHERE r.phone_id = $1 AND ($2::uuid[] IS NULL OR r.office_id = ANY($2)) AND r.state <> 'started' ORDER BY r.id DESC LIMIT 200`, id, reach.List(ctx))
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	rule, err := Rule(ctx, q)
	if err != nil {
		return out, err
	}
	r := list[0]
	out = coreapi.PhoneFull{Id: id, Last4: r.Last4, Model: r.Model, System: r.system, SystemVersion: r.systemVersion, AppVersion: r.appVersion, FirstAt: r.firstAt, LastAt: r.LastAt, ChangedSystem: r.ChangedSystem, ChangedApp: r.ChangedApp, Erased: r.erased, Most: rule.Clients}
	out.Items, err = show(ctx, q, list)
	return out, err
}

// WholeNumber gives the number of a phone, and what the trail keeps about who
// looked.
func WholeNumber(ctx context.Context, q database.Querier, id uuid.UUID) (string, audit.Line, error) {
	list, err := read(ctx, q, `WHERE r.phone_id = $1 AND ($2::uuid[] IS NULL OR r.office_id = ANY($2)) ORDER BY r.id DESC LIMIT 1`, id, reach.List(ctx))
	if err != nil {
		return "", audit.Line{}, err
	}
	if len(list) == 0 {
		return "", audit.Line{}, record.NotFound
	}
	return list[0].number, audit.Line{Record: Phone, ID: id, Office: list[0].office, New: map[string]any{"name": list[0].Last4}}, nil
}

// held reads a registration that somebody wants to change.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int, states ...coreapi.PhoneState) (*registration, error) {
	r, err := found(ctx, tx, id, "")
	if err != nil {
		return nil, err
	}
	if err := hold(ctx, tx, r.client); err != nil {
		return nil, err
	}
	if r, err = found(ctx, tx, id, `FOR UPDATE OF r`); err != nil {
		return nil, err
	}
	if r.Version != version {
		return nil, record.Changed
	}
	if !slices.Contains(states, r.State) {
		return nil, errState
	}
	return r, nil
}

// Block stops a phone at once, because it protects the client.
func (m *Module) Block(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PhoneBlock) (int, error) {
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	if !in.Reason.Valid() || !in.CheckedBy.Valid() {
		return 0, httpapi.Wrong("reason", "not_in_list", "this is not one of the choices")
	}
	r, err := held(ctx, tx, id, in.Version, coreapi.PhoneActive, coreapi.PhoneWaiting, coreapi.PhoneStarted, coreapi.PhoneRemoved)
	if err != nil {
		return 0, err
	}
	if err := end(ctx, tx, c, *r, coreapi.PhoneBlocked, coreapi.PhoneEnd(in.Reason), in.Note); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices.registration SET checked_by = $2 WHERE id = $1`, id, in.CheckedBy); err != nil {
		return 0, err
	}
	return r.Version + 1, m.blocked(ctx, tx, k, *r)
}

// Open lets a blocked phone in again, after somebody saw the ID and the face.
func (m *Module) Open(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PhoneOpen) (int, error) {
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	r, err := held(ctx, tx, id, in.Version, coreapi.PhoneBlocked)
	if err != nil {
		return 0, err
	}
	var access bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM devices.access WHERE client_id = $1)`, r.client).Scan(&access); err != nil {
		return 0, err
	}
	if !access {
		return 0, errNoAccess
	}
	if r.erased {
		return 0, errState
	}
	if len(in.Files) < 2 {
		return 0, errPapers
	}
	if err := files.Attach(ctx, tx, c, "files", Registration, id, in.Files); err != nil {
		return 0, err
	}
	if _, err := m.letIn(ctx, tx, k, c, *r, &c.Actor.ID, in.Note, in.Files); err != nil {
		return 0, err
	}
	return r.Version + 1, nil
}

// Decide answers a phone that waits.
func (m *Module) Decide(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.PhoneDecision) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	r, err := held(ctx, tx, id, in.Version, coreapi.PhoneWaiting)
	if err != nil {
		return 0, err
	}
	words := func(string) map[string]string { return map[string]string{"model": r.Model} }
	switch in.Decision {
	case coreapi.PhoneVisit:
		version, err := save(ctx, tx, c, *r, `proof = 'branch', visit = true, note = $4`, in.Note)
		if err == nil {
			_, err = m.Tell(ctx, tx, k, r.client, visitAsked, words)
		}
		return version, err
	case coreapi.PhoneRefuse:
		if err := end(ctx, tx, c, *r, coreapi.PhoneRefused, coreapi.EndDecided, &in.Note); err != nil {
			return 0, err
		}
		_, err := m.Tell(ctx, tx, k, r.client, refusedNow, words)
		return r.Version + 1, err
	case coreapi.PhoneAllow:
	default:
		return 0, httpapi.Wrong("decision", "not_in_list", "this is not one of the choices")
	}
	var papers []uuid.UUID
	if in.Files != nil {
		papers = *in.Files
	}
	// The old phone is a proof of its own. Every other way in needs the ID and
	// the face, from the app or taken at the branch.
	if (r.Proof == nil || *r.Proof != coreapi.ProofOldPhone) && len(r.files)+len(papers) < 2 {
		return 0, errPapers
	}
	if err := files.Attach(ctx, tx, c, "files", Registration, id, papers); err != nil {
		return 0, err
	}
	if _, err := m.letIn(ctx, tx, k, c, *r, &c.Actor.ID, &in.Note, papers); err != nil {
		return 0, err
	}
	return r.Version + 1, nil
}

// Reset takes user name, password and PIN away. Every phone is out, and the
// client joins again with the ID.
func (m *Module) Reset(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID, in coreapi.ClientAccessReset) error {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return err
	}
	office, err := clients.Place(ctx, tx, client)
	if err != nil {
		return err
	}
	if err := hold(ctx, tx, client); err != nil {
		return err
	}
	name := ""
	rows, err := tx.Query(ctx, `DELETE FROM devices.access WHERE client_id = $1 RETURNING username`, client)
	if err != nil {
		return err
	}
	if name, err = pgx.CollectOneRow(rows, pgx.RowTo[string]); err != nil {
		if err == pgx.ErrNoRows {
			return errNoAccess
		}
		return err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: accessRecord, ID: client, Office: office, Old: map[string]any{"client": client, "username": name}, New: map[string]any{"client": client, "note": in.Note}}); err != nil {
		return err
	}
	if err := forgetApp(ctx, tx, client); err != nil {
		return err
	}
	list, err := read(ctx, tx, `WHERE r.client_id = $1 AND r.state IN ('started', 'waiting', 'active') FOR UPDATE OF r`, client)
	if err != nil {
		return err
	}
	for _, r := range list {
		state := coreapi.PhoneRefused
		if r.State == coreapi.PhoneActive {
			state = coreapi.PhoneRemoved
		}
		if err := end(ctx, tx, c, r, state, coreapi.EndReset, &in.Note); err != nil {
			return err
		}
	}
	return nil
}

// BlockAll blocks a phone for everybody who uses it or wants to.
func (m *Module) BlockAll(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, phone uuid.UUID, in coreapi.PhoneBlockAll) error {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return err
	}
	if !in.Reason.Valid() {
		return httpapi.Wrong("reason", "not_in_list", "this is not one of the choices")
	}
	all, err := read(ctx, tx, `WHERE r.phone_id = $1 ORDER BY r.client_id, r.id`, phone)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return record.NotFound
	}
	stops := func(r registration) bool {
		return r.State == coreapi.PhoneActive || r.State == coreapi.PhoneWaiting || r.State == coreapi.PhoneStarted
	}
	if !slices.ContainsFunc(all, stops) {
		return errState
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: Phone, ID: phone, New: map[string]any{"name": strings.TrimSpace(all[0].Model + " " + all[0].Last4), "reason": in.Reason, "note": in.Note}}); err != nil {
		return err
	}
	for _, r := range all {
		if !stops(r) {
			continue
		}
		if err := hold(ctx, tx, r.client); err != nil {
			return err
		}
		now, err := one(ctx, tx, r.Id, `FOR UPDATE OF r`)
		if err != nil {
			return err
		}
		if !stops(*now) {
			continue
		}
		if err := end(ctx, tx, c, *now, coreapi.PhoneBlocked, coreapi.PhoneEnd(in.Reason), &in.Note); err != nil {
			return err
		}
		if err := m.blocked(ctx, tx, k, *now); err != nil {
			return err
		}
	}
	return nil
}

func Alerts(ctx context.Context, q database.Querier, p coreapi.ListPhoneAlertsParams) (out coreapi.PhoneAlertList, err error) {
	out.Items = []coreapi.PhoneAlert{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT a.id, a.kind, a.phone_id, a.registration_id, a.client_id, a.happened, a.at, a.looked_at IS NOT NULL, a.looked_by, a.note, p.number, coalesce(p.model, ''),
			(SELECT count(DISTINCT r.client_id) FROM devices.registration r WHERE r.phone_id = a.phone_id AND r.state IN ('active', 'waiting'))
		FROM devices.alert a JOIN devices.phone p ON p.id = a.phone_id
		WHERE (a.looked_at IS NOT NULL) = $1 AND ($2::uuid IS NULL OR a.id < $2) AND ($3::uuid[] IS NULL OR a.office_id = ANY($3)) ORDER BY a.id DESC LIMIT $4`, p.Looked != nil && *p.Looked, after, reach.List(ctx), limit+1)
	if err != nil {
		return out, err
	}
	var who, users []uuid.UUID
	of, by := map[uuid.UUID]uuid.UUID{}, map[uuid.UUID]uuid.UUID{}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (a coreapi.PhoneAlert, err error) {
		var client, user *uuid.UUID
		var number string
		if err = r.Scan(&a.Id, &a.Kind, &a.PhoneId, &a.RegistrationId, &client, &a.Happened, &a.At, &a.Looked, &user, &a.Note, &number, &a.Model, &a.Clients); err != nil {
			return a, err
		}
		a.Last4 = last4(number)
		if client != nil {
			who, of[a.Id] = append(who, *client), *client
		}
		if user != nil {
			users, by[a.Id] = append(users, *user), *user
		}
		return a, nil
	})
	if err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return out, err
	}
	staff, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	for n := range out.Items {
		a := &out.Items[n]
		if id, there := of[a.Id]; there {
			a.Client = &coreapi.Named{Id: id, Name: names[id]}
		}
		if id, there := by[a.Id]; there {
			a.LookedBy = &coreapi.Named{Id: id, Name: staff[id]}
		}
	}
	return out, nil
}

// LookAt says that somebody looked at an alert, and what was found.
func LookAt(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PhoneAlertLook) error {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return err
	}
	var office *uuid.UUID
	var kind coreapi.PhoneAlertKind
	rows, err := tx.Query(ctx, `UPDATE devices.alert SET looked_at = clock_timestamp(), looked_by = $2, note = $3 WHERE id = $1 AND looked_at IS NULL RETURNING office_id, kind`, id, c.Actor.ID, in.Note)
	if err != nil {
		return err
	}
	n := 0
	if _, err := pgx.ForEachRow(rows, []any{&office, &kind}, func() error { n++; return nil }); err != nil {
		return err
	}
	if n == 0 {
		var there bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM devices.alert WHERE id = $1)`, id).Scan(&there); err != nil {
			return err
		}
		if there {
			return problem("alert_looked", "somebody looked at this alert already")
		}
		return record.NotFound
	}
	l := audit.Line{Record: Alert, ID: id, New: map[string]any{"name": alertWords[kind], "note": in.Note}}
	if office != nil {
		l.Office = *office
	}
	return audit.Changed(ctx, tx, c, l)
}

// Forget ends what nobody finished, and deletes what is known of phones that
// nobody used for the set time. Their number stays beside what was done.
func Forget(ctx context.Context, tx pgx.Tx) error {
	rule, err := Rule(ctx, tx)
	if err != nil {
		return err
	}
	for _, sql := range []string{
		`DELETE FROM devices.challenge WHERE ends_at < now()`,
		`DELETE FROM devices.session WHERE ends_at < now() - interval '30 days'`,
		`UPDATE devices.registration SET state = 'refused', reason = 'not_finished', ended_at = now(), version = version + 1 WHERE state = 'started' AND started_at < now() - interval '1 day'`,
		`UPDATE devices.registration SET state = 'refused', reason = 'not_finished', ended_at = now(), version = version + 1 WHERE state = 'waiting' AND started_at < now() - interval '60 days'`,
		`DELETE FROM devices.attempt WHERE ends_at < now() - interval '1 day'`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE devices.phone p SET public_key = NULL, hint = NULL, model = NULL, system = NULL, system_version = NULL, app_version = NULL, erased_at = now()
		WHERE p.erased_at IS NULL AND p.last_at < now() - make_interval(months => $1)
			AND NOT EXISTS (SELECT FROM devices.registration r WHERE r.phone_id = p.id AND (r.state IN ('started', 'waiting', 'active') OR r.ended_at > now() - make_interval(months => $1)))`, rule.KeepMonths)
	return err
}
