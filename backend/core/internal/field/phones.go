package field

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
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
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	challengeLives = 2 * time.Minute
	storePlace     = "field.phone.store"
	// What a phone signs for.
	signsAdd   = "field-add"
	signsEnter = "field-enter"
)

func hashed(text string) []byte { s := sha256.Sum256([]byte(text)); return s[:] }

// Challenge gives a phone something to sign.
func Challenge(ctx context.Context, i *program.Institution) (out coreapi.FieldChallenge, err error) {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	out.Institution = i.Code
	out.Nonce = base64.RawURLEncoding.EncodeToString(b)
	if _, err = i.Pool.Exec(ctx, `DELETE FROM field.challenge WHERE ends_at < clock_timestamp()`); err != nil {
		return out, err
	}
	return out, i.Pool.QueryRow(ctx, `INSERT INTO field.challenge (hash, ends_at) VALUES ($1, clock_timestamp() + $2::interval) RETURNING ends_at`, hashed(out.Nonce), challengeLives).Scan(&out.EndsAt)
}

// signed uses a challenge up and looks at the signature.
func signed(ctx context.Context, q database.Querier, code string, key []byte, what, nonce string, signature []byte, about ...string) error {
	done, err := q.Exec(ctx, `DELETE FROM field.challenge WHERE hash = $1 AND ends_at > clock_timestamp()`, hashed(nonce))
	if err != nil {
		return err
	}
	if done.RowsAffected() != 1 || !inside.Signed(key, inside.PhoneText(code, what, nonce, about...), signature) {
		return errProof
	}
	return nil
}

type phone struct {
	id, user, office uuid.UUID
	number           int64
	key, store       []byte
	model, system    string
	app              string
	state            coreapi.FieldPhoneState
	reason           *string
	made, proved     time.Time
	seen             time.Time
	erased           *time.Time
	version          int
}

func readPhones(ctx context.Context, q database.Querier, rest string, args ...any) ([]phone, error) {
	rows, err := q.Query(ctx, `SELECT id, user_id, office_id, number, key, store, model, system, app, state, reason, made_at, proved_at, seen_at, erased_at, version FROM field.phone `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p phone, err error) {
		return p, r.Scan(&p.id, &p.user, &p.office, &p.number, &p.key, &p.store, &p.model, &p.system, &p.app, &p.state, &p.reason, &p.made, &p.proved, &p.seen, &p.erased, &p.version)
	})
}

func onePhone(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*phone, error) {
	list, err := readPhones(ctx, q, `WHERE id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Enter opens the app again: the phone signs, and nobody writes a password.
// A blocked phone hears it here, and erases what it has.
func (m *Module) Enter(ctx context.Context, i *program.Institution, v access.Visitor, in coreapi.FieldEnter) (access.Opened, error) {
	p, err := onePhone(ctx, i.Pool, in.PhoneId, "")
	if err != nil {
		return access.Opened{}, err
	}
	if p == nil || !v.Field {
		return access.Opened{}, errUnknown
	}
	if err := signed(ctx, i.Pool, i.Code, p.key, signsEnter, in.Nonce, in.Signature, p.id.String()); err != nil {
		return access.Opened{}, err
	}
	switch p.state {
	case coreapi.FieldBlocked:
		_, err := i.Pool.Exec(ctx, `UPDATE field.phone SET erased_at = coalesce(erased_at, clock_timestamp()) WHERE id = $1`, p.id)
		return access.Opened{}, errors.Join(err, errBlocked)
	case coreapi.FieldWaiting:
		return access.Opened{}, errWaits
	}
	rule, err := Rule(ctx, i.Pool)
	if err != nil {
		return access.Opened{}, err
	}
	if time.Since(p.proved) > time.Duration(rule.PasswordDays)*24*time.Hour {
		return access.Opened{}, errAgain
	}
	return m.Access.EnterPhone(ctx, i, v, p.user, p.id)
}

// Allowed says whether the phone of who asks may do this. Before the office
// let it in, it can only ask for that.
func Allowed(ctx context.Context, q database.Querier, d action.Definition) error {
	me, err := access.Asks(ctx)
	if err != nil {
		return err
	}
	if d.Kind == action.Own && (d.Name.Module() == "access" || d.Name.Module() == "field") {
		return nil
	}
	id, _ := me.OnPhone()
	if id == nil {
		return errUnknown
	}
	var state coreapi.FieldPhoneState
	if err := q.QueryRow(ctx, `SELECT state FROM field.phone WHERE id = $1`, *id).Scan(&state); err != nil {
		return err
	}
	switch state {
	case coreapi.FieldBlocked:
		return errBlocked
	case coreapi.FieldWaiting:
		return errWaits
	}
	return nil
}

// Own is what the app needs of its own phone. What opens the data on the phone
// is given only after the password and a code, and never to a blocked one.
func Own(ctx context.Context, i *program.Institution) (out coreapi.FieldOwn, err error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	if out.Rule, err = Rule(ctx, i.Pool); err != nil {
		return out, err
	}
	if out.Day, err = organisation.BusinessDate(ctx, i.Pool); err != nil {
		return out, err
	}
	if out.Cash, err = held(ctx, i.Pool, `user_id = $1`, me.ID); err != nil {
		return out, err
	}
	employee, err := access.Employee(ctx, i.Pool, me.ID)
	if err != nil {
		return out, err
	}
	if employee != uuid.Nil {
		out.EmployeeId = &employee
	}
	id, proved := me.OnPhone()
	if id == nil {
		return out, nil
	}
	p, err := onePhone(ctx, i.Pool, *id, "")
	if err != nil || p == nil {
		return out, err
	}
	if p.state == coreapi.FieldBlocked {
		return out, errBlocked
	}
	if _, err := i.Pool.Exec(ctx, `UPDATE field.phone SET seen_at = clock_timestamp(), proved_at = CASE WHEN $2 THEN $3 ELSE proved_at END WHERE id = $1`, p.id, proved, me.Since()); err != nil {
		return out, err
	}
	list, err := showPhones(ctx, i.Pool, []phone{*p})
	if err != nil {
		return out, err
	}
	out.Phone = &list[0]
	if proved && p.state == coreapi.FieldActive {
		k, err := i.Keys(ctx)
		if err != nil {
			return out, err
		}
		b, err := k.OpenFile(ctx, storePlace, p.id.String(), p.store)
		if err != nil {
			return out, err
		}
		out.StoreKey = &b
	}
	return out, nil
}

// Add asks for the app on a phone, or goes on with one that is known. The
// session was opened with the password and a code.
func Add(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, code string, in coreapi.FieldPhoneInput) error {
	me, _, err := officer(ctx, tx)
	if err != nil {
		return err
	}
	if _, proved := me.OnPhone(); !proved {
		return errAgain
	}
	if err := record.Texts(map[string]*string{"model": &in.Model, "system": &in.System, "app": &in.App}); err != nil {
		return err
	}
	if _, err := inside.PhoneKey(in.Key); err != nil {
		return httpapi.Wrong("key", "key_wrong", "the key of a phone must be P-256")
	}
	if err := signed(ctx, tx, code, in.Key, signsAdd, in.Nonce, in.Signature, me.Username); err != nil {
		return err
	}
	known, err := readPhones(ctx, tx, `WHERE key = $1 FOR UPDATE`, in.Key)
	if err != nil {
		return err
	}
	if len(known) > 0 {
		switch {
		case known[0].state == coreapi.FieldBlocked:
			return errBlocked
		case known[0].user != me.ID:
			return problem("phone_taken", "somebody else uses this phone; erase the app and install it again")
		}
		if err := audit.Changed(ctx, tx, c, audit.Line{Record: recordPhone, ID: known[0].id, Office: known[0].office, New: map[string]any{"user_id": me.ID, "proved": "password and code"}}); err != nil {
			return err
		}
		return access.SessionOn(ctx, tx, known[0].id)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	b := make([]byte, 32)
	rand.Read(b)
	store, err := k.SealFile(storePlace, id.String(), b)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO field.phone (id, user_id, office_id, key, store, model, system, app, state, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'waiting', 1, $9)`,
		id, me.ID, me.Office, in.Key, store, in.Model, in.System, in.App, c.ID); err != nil {
		return err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: recordPhone, ID: id, Office: me.Office, New: map[string]any{"user_id": me.ID, "model": in.Model, "system": in.System, "state": "waiting"}}); err != nil {
		return err
	}
	return access.SessionOn(ctx, tx, id)
}

// decided brings a phone into another state.
func decided(ctx context.Context, tx pgx.Tx, c change.Record, p phone, to coreapi.FieldPhoneState, reason *string) error {
	if _, err := tx.Exec(ctx, `UPDATE field.phone SET state = $2, reason = $3, decided_by = $4, version = version + 1, change_id = $5 WHERE id = $1`, p.id, to, reason, c.Actor.ID, c.ID); err != nil {
		return err
	}
	if to == coreapi.FieldBlocked {
		if err := access.EndPhone(ctx, tx, p.id, "administrator"); err != nil {
			return err
		}
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: recordPhone, ID: p.id, Office: p.office, Old: map[string]any{"state": p.state}, New: map[string]any{"state": to, "reason": reason, "user_id": p.user}})
}

func heldPhone(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*phone, error) {
	p, err := onePhone(ctx, tx, id, `FOR UPDATE`)
	switch {
	case err != nil:
		return nil, err
	case p == nil:
		return nil, record.NotFound
	case p.version != version:
		return nil, record.Changed
	}
	return p, reach.Check(ctx, p.office)
}

// Approve lets a phone in. An officer has one phone, so the one before stops.
func Approve(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FieldPhoneApprove) (int, error) {
	p, err := heldPhone(ctx, tx, id, in.Version)
	switch {
	case err != nil:
		return 0, err
	case p.state != coreapi.FieldWaiting:
		return 0, errOver
	case p.user == c.Actor.ID:
		return 0, errOwn
	}
	before, err := readPhones(ctx, tx, `WHERE user_id = $1 AND state = 'active' FOR UPDATE`, p.user)
	if err != nil {
		return 0, err
	}
	for _, old := range before {
		reason := "Another phone is used now"
		if err := decided(ctx, tx, c, old, coreapi.FieldBlocked, &reason); err != nil {
			return 0, err
		}
	}
	return p.version + 1, decided(ctx, tx, c, *p, coreapi.FieldActive, nil)
}

func Block(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FieldPhoneBlock) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	p, err := heldPhone(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if p.state == coreapi.FieldBlocked {
		return 0, errOver
	}
	return p.version + 1, decided(ctx, tx, c, *p, coreapi.FieldBlocked, &in.Reason)
}

func showPhones(ctx context.Context, q database.Querier, list []phone) ([]coreapi.FieldPhone, error) {
	var people, offices []uuid.UUID
	for _, p := range list {
		people, offices = append(people, p.user), append(offices, p.office)
	}
	names, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.FieldPhone, len(list))
	for n, p := range list {
		out[n] = coreapi.FieldPhone{Id: p.id, Number: int(p.number), User: coreapi.Named{Id: p.user, Name: names[p.user]}, Office: coreapi.Named{Id: p.office, Name: at[p.office]}, Model: p.model, System: p.system, App: p.app,
			State: p.state, Reason: p.reason, MadeAt: p.made, SeenAt: p.seen, ErasedAt: p.erased, Version: p.version}
	}
	return out, nil
}

// Phones gives the phones of the own offices, the newest first.
func Phones(ctx context.Context, q database.Querier, p coreapi.ListFieldPhonesParams) (out coreapi.FieldPhoneList, err error) {
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := readPhones(ctx, q, `WHERE ($1::uuid[] IS NULL OR office_id = ANY($1)) AND ($2::text IS NULL OR state = $2) AND ($3::uuid IS NULL OR id < $3) ORDER BY id DESC LIMIT `+strconv.Itoa(limit+1), reach.List(ctx), p.State, after)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = showPhones(ctx, q, list)
	return out, err
}
