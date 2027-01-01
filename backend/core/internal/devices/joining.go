package devices

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

const (
	challengeLives = 2 * time.Minute
	attemptLives   = 30 * time.Minute
	waitsFor       = 30 * 24 * time.Hour // for staff
	yesLives       = 5 * time.Minute
	wrongJoins     = 5 // in an hour, on one phone or for one client
)

// What the slow form of a secret is for.
const ofPassword, ofPIN = "devices.access.password", "devices.access.pin"

// secret makes something that nobody guesses. Only its hash is kept.
func secret() (text string, hash []byte) {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	text = base64.RawURLEncoding.EncodeToString(b)
	return text, hashed(text)
}

func hashed(text string) []byte { s := sha256.Sum256([]byte(text)); return s[:] }

// Challenge gives a phone something to sign.
func (m *Module) Challenge(ctx context.Context, i *program.Institution) (out inside.PhoneChallenge, err error) {
	text, hash := secret()
	out.Nonce = text
	return out, i.Pool.QueryRow(ctx, `INSERT INTO devices.challenge (hash, ends_at) VALUES ($1, clock_timestamp() + $2::interval) RETURNING ends_at`, hash, challengeLives).Scan(&out.EndsAt)
}

// proved uses a challenge up and looks at the signature.
func proved(ctx context.Context, i *program.Institution, key []byte, what string, p inside.PhoneProof, about ...string) error {
	done, err := i.Pool.Exec(ctx, `DELETE FROM devices.challenge WHERE hash = $1 AND ends_at > clock_timestamp()`, hashed(p.Nonce))
	if err != nil {
		return err
	}
	if done.RowsAffected() != 1 || !inside.Signed(key, inside.PhoneText(i.Code, what, p.Nonce, about...), p.Signature) {
		return noProof
	}
	return nil
}

func clean(f *inside.PhoneFacts) error {
	for _, t := range []struct {
		text *string
		most int
	}{{&f.Model, 80}, {&f.SystemVersion, 40}, {&f.AppVersion, 40}} {
		*t.text = strings.Join(strings.Fields(strings.ToValidUTF8(strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return ' '
			}
			return r
		}, *t.text), "")), " ")
		if r := []rune(*t.text); len(r) > t.most {
			*t.text = string(r[:t.most])
		}
		if *t.text == "" {
			return no("phone_facts", "the app did not say what phone this is")
		}
	}
	if f.System != "android" && f.System != "ios" && f.System != webSystem {
		return no("phone_facts", "the system must be android or ios")
	}
	return nil
}

func hint(k *personal.Keys, f inside.PhoneFacts) []byte {
	if f.Hint == "" {
		return nil
	}
	return k.SearchValue("devices.phone.hint", f.System+"\n"+f.Hint)
}

// newNumber is what people call a phone. It opens nothing.
func newNumber() string {
	const signs = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	b := make([]byte, 12)
	rand.Read(b)
	for n := range b {
		b[n] = signs[b[n]%32]
	}
	return "BC-" + string(b)
}

// known saves a phone that comes for the first time, or what is new of it.
func known(ctx context.Context, i *program.Institution, k *personal.Keys, key []byte, f inside.PhoneFacts) (id uuid.UUID, number string, err error) {
	if id, err = uuid.NewV7(); err != nil {
		return id, "", err
	}
	err = i.Pool.QueryRow(ctx, `
		INSERT INTO devices.phone (id, number, public_key, hint, model, system, system_version, app_version) VALUES ($1, $2, $3, $4, $5, $6, nullif($7, ''), nullif($8, ''))
		ON CONFLICT (public_key) DO UPDATE SET hint = coalesce(excluded.hint, phone.hint), model = excluded.model, system_version = excluded.system_version, app_version = excluded.app_version, last_at = clock_timestamp()
		RETURNING id, number`, id, newNumber(), key, hint(k, f), f.Model, f.System, f.SystemVersion, f.AppVersion).Scan(&id, &number)
	return id, number, err
}

// older compares two versions part by part.
func older(a, b string) bool {
	part := func(list []string, n int) int {
		v := 0
		if n < len(list) {
			for _, r := range list[n] {
				if r < '0' || r > '9' {
					break
				}
				v = v*10 + int(r-'0')
			}
		}
		return v
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for n := range 3 {
		if p, q := part(x, n), part(y, n); p != q {
			return p < q
		}
	}
	return false
}

// fitsRules refuses an app that is too old, and what the rules refuse.
func fitsRules(rule coreapi.PhoneRule, f inside.PhoneFacts) error {
	switch {
	case older(f.AppVersion, rule.OldestApp):
		return noOldApp
	case f.ChangedApp && rule.ChangedApp == coreapi.AppRefuse:
		return noApp
	case f.ChangedSystem && rule.ChangedSystem == coreapi.SystemRefuse:
		return noSystem
	}
	return nil
}

var username = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{3,39}$`)

// Joins begins for a client who has no access yet, or who lost everything. What
// it chooses counts only after staff saw the ID and the face.
func (m *Module) Joins(ctx context.Context, i *program.Institution, in inside.PhoneJoin) (out inside.PhoneTry, err error) {
	return m.begin(ctx, i, in.Key, in.Phone, in.Origin, inside.SignsJoin, in.Proof, []string{in.Account, in.Username}, func(k *personal.Keys, a *attempt) error { return m.joins(ctx, i, k, a, in) })
}

// joins looks whether the account, the names and the number fit together, and
// takes what the client chose.
func (m *Module) joins(ctx context.Context, i *program.Institution, k *personal.Keys, a *attempt, in inside.PhoneJoin) (err error) {
	a.language = in.Language
	if err := m.tries(ctx, i.Pool, a.phone, uuid.Nil, coreapi.UseJoin); err != nil {
		return err
	}
	a.username = strings.ToLower(strings.TrimSpace(in.Username))
	if !username.MatchString(a.username) {
		return noNameForm
	}
	found, err := accounts.WithNumbers(ctx, i.Pool, []string{in.Account})
	if err != nil {
		return err
	}
	account, there := found[in.Account]
	if !there {
		return m.wrongJoin(ctx, i.Pool, a, in.Origin)
	}
	all, err := accounts.Briefs(ctx, i.Pool, []uuid.UUID{account})
	if err != nil {
		return err
	}
	b := all[account]
	who, err := clients.Shorts(ctx, i.Pool, []uuid.UUID{b.Client})
	if err != nil {
		return err
	}
	if who[b.Client].Kind != coreapi.ClientPersonKind {
		return noCompany
	}
	if alone, _, err := accounts.OnlyOf(ctx, i.Pool, account, b.Client); err != nil {
		return err
	} else if !alone {
		return noJoint
	}
	a.client = b.Client
	if err := m.tries(ctx, i.Pool, uuid.Nil, a.client, coreapi.UseJoin); err != nil {
		return err
	}
	same, err := clients.Same(ctx, i.Pool, k, a.client, clients.Says{First: in.FirstName, Last: in.LastName, Mobile: in.Mobile, Email: in.Email})
	if err != nil {
		return err
	}
	if !same || b.Status != coreapi.AccountActive || who[b.Client].Status != coreapi.ClientActive {
		return m.wrongJoin(ctx, i.Pool, a, in.Origin)
	}
	taken := false
	if err := i.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM devices.access WHERE username = $1 AND client_id <> $2)`, a.username, a.client).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return noName
	}
	if err := access.PasswordOfClient(in.Password, a.username, in.FirstName, in.LastName); err != nil {
		return forApp(err)
	}
	a.kind, a.code = "join", access.JoinCode
	a.password, err = m.Access.Slow(ctx, k, ofPassword, in.Password)
	return err
}

// forApp turns what is wrong in a form into an answer for the app.
func forApp(err error) error {
	var p httpapi.Problem
	if errors.As(err, &p) {
		return no(p.Code, p.Message)
	}
	return err
}

// tries says no after many wrong ones within an hour.
func (m *Module) tries(ctx context.Context, q database.Querier, phone, client uuid.UUID, what coreapi.PhoneUseWhat) error {
	n := 0
	if err := q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM devices.use WHERE (phone_id = $1 OR client_id = $2) AND what = $3 AND result = 'wrong' AND at > clock_timestamp() - interval '1 hour' LIMIT $4) x`, phone, client, what, wrongJoins).Scan(&n); err != nil {
		return err
	}
	if n >= wrongJoins {
		return noTries
	}
	return nil
}

func (m *Module) wrongJoin(ctx context.Context, q database.Querier, a *attempt, origin string) error {
	u := use{phone: a.phone, what: coreapi.UseJoin, result: coreapi.UseWrong, origin: origin}
	if a.client != uuid.Nil {
		u.client = &a.client
	}
	return errors.Join(note(ctx, q, u), noFit)
}

// NewPhone begins for a client who knows user name and password.
func (m *Module) NewPhone(ctx context.Context, i *program.Institution, in inside.PhoneNew) (out inside.PhoneTry, err error) {
	return m.begin(ctx, i, in.Key, in.Phone, in.Origin, inside.SignsNewPhone, in.Proof, []string{in.Username}, func(k *personal.Keys, a *attempt) error {
		a.language = in.Language
		if err := m.tries(ctx, i.Pool, a.phone, uuid.Nil, coreapi.UseNewPhone); err != nil {
			return err
		}
		a.kind, a.code = "new_phone", access.NewPhoneCode
		err := i.Pool.QueryRow(ctx, `SELECT client_id FROM devices.access WHERE username = $1`, strings.ToLower(strings.TrimSpace(in.Username))).Scan(&a.client)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := m.fits(ctx, i.Pool, k, a.client, thePassword, in.Password); err != nil {
			u := use{phone: a.phone, what: coreapi.UseNewPhone, result: coreapi.UseWrong, origin: in.Origin}
			if a.client != uuid.Nil {
				u.client = &a.client
			}
			return errors.Join(note(ctx, i.Pool, u), err)
		}
		return m.mayUse(ctx, i.Pool, a.client)
	})
}

func (m *Module) mayUse(ctx context.Context, q database.Querier, client uuid.UUID) error {
	all, err := clients.Shorts(ctx, q, []uuid.UUID{client})
	if err == nil && all[client].Status != coreapi.ClientActive {
		err = noClosed
	}
	return err
}

// attempt is somebody on the way in.
type attempt struct {
	id           uuid.UUID
	kind, step   string
	client       uuid.UUID
	phone        uuid.UUID
	registration *uuid.UUID
	username     string
	password     string
	code         string // the kind of the SMS
	number       string
	language     string // as the phone is set; empty: as the client is
}

// begin does what every way in has in common, and sends the code.
func (m *Module) begin(ctx context.Context, i *program.Institution, key []byte, f inside.PhoneFacts, origin, what string, p inside.PhoneProof, about []string, look func(*personal.Keys, *attempt) error) (out inside.PhoneTry, err error) {
	if _, err := inside.PhoneKey(key); err != nil {
		return out, noKey
	}
	if err := clean(&f); err != nil {
		return out, err
	}
	if err := proved(ctx, i, key, what, p, about...); err != nil {
		return out, err
	}
	rule, err := Rule(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	if err := fitsRules(rule, f); err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	a := attempt{}
	if a.phone, a.number, err = known(ctx, i, k, key, f); err != nil {
		return out, err
	}
	if _, err := i.Pool.Exec(ctx, `UPDATE devices.phone SET changed_system = $2, changed_app = $3 WHERE id = $1`, a.phone, f.ChangedSystem, f.ChangedApp); err != nil {
		return out, err
	}
	if err := look(k, &a); err != nil {
		return out, err
	}
	return m.start(ctx, i, k, a)
}

func (m *Module) start(ctx context.Context, i *program.Institution, k *personal.Keys, a attempt) (out inside.PhoneTry, err error) {
	if speaks, err := ofApp(ctx, i.Pool, a.language); err != nil {
		return out, err
	} else if !speaks {
		a.language = ""
	}
	if a.id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	token, hash := secret()
	a.step = inside.StepCode
	if _, err = i.Pool.Exec(ctx, `
		INSERT INTO devices.attempt (id, token, kind, step, client_id, phone_id, registration_id, username, password, language, ends_at) VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, ''), nullif($9, ''), nullif($10, ''), clock_timestamp() + $11::interval)`,
		a.id, hash, a.kind, a.step, a.client, a.phone, a.registration, a.username, a.password, a.language, attemptLives); err != nil {
		return out, err
	}
	if out, err = m.sends(ctx, i, k, a); err != nil {
		return out, err
	}
	out.Token = token
	return out, nil
}

var codeOf = map[string]string{"join": access.JoinCode, "new_phone": access.NewPhoneCode, "web_join": access.JoinCode, webKind: access.NewPhoneCode, "web_in": access.WebCode, "pin": access.ForgotCode, "password": access.ForgotCode}

func (m *Module) sends(ctx context.Context, i *program.Institution, k *personal.Keys, a attempt) (out inside.PhoneTry, err error) {
	if app, err := asksApp(ctx, i.Pool, a); err != nil {
		return out, err
	} else if app {
		out.By = byApp
	} else if out, err = m.sendsCode(ctx, i, k, a.client, codeOf[a.kind], a.language); err != nil {
		return out, err
	}
	out.Kind, out.Step, out.Number, out.Client = a.kind, inside.StepCode, a.number, a.client
	return out, nil
}

// sendsCode sends an SMS to the phone that the branch knows.
func (m *Module) sendsCode(ctx context.Context, i *program.Institution, k *personal.Keys, client uuid.UUID, kind, speaks string) (out inside.PhoneTry, err error) {
	mobile, _, language, err := clients.Contact(ctx, i.Pool, k, client)
	if err != nil {
		return out, err
	}
	if mobile.Reveal() == "" {
		return out, noMobile
	}
	if speaks != "" {
		language = speaks
	}
	sent, err := access.SendCode(ctx, m.Messages, i, access.Person{Kind: change.Client, ID: client}, kind, mobile, language)
	switch {
	case errors.Is(err, access.ErrTooManyCodes):
		return out, noCodes
	case err != nil:
		return out, errors.Join(err, noSMS)
	}
	return inside.PhoneTry{By: bySMS, End: mobile.String(), Until: &sent.EndsAt, TestCode: sent.TestCode}, nil
}

func attempts(ctx context.Context, q database.Querier, token, lock string) (a attempt, err error) {
	err = q.QueryRow(ctx, `SELECT a.id, a.kind, a.step, a.client_id, a.phone_id, a.registration_id, coalesce(a.username, ''), p.number, coalesce(a.language, '')
		FROM devices.attempt a JOIN devices.phone p ON p.id = a.phone_id WHERE a.token = $1 AND a.ends_at > clock_timestamp() `+lock, hashed(token)).
		Scan(&a.id, &a.kind, &a.step, &a.client, &a.phone, &a.registration, &a.username, &a.number, &a.language)
	if errors.Is(err, pgx.ErrNoRows) {
		err = noTry
	}
	return a, err
}

func step(ctx context.Context, tx pgx.Tx, a *attempt, to string) error {
	a.step = to
	_, err := tx.Exec(ctx, `UPDATE devices.attempt SET step = $2, registration_id = $3 WHERE id = $1`, a.id, to, a.registration)
	return err
}

// at reads a try that must be at this step.
func at(ctx context.Context, q database.Querier, token, lock string, steps ...string) (attempt, error) {
	a, err := attempts(ctx, q, token, lock)
	if err == nil && !slices.Contains(steps, a.step) {
		err = noStep
	}
	return a, err
}

// CodeAgain sends a new code.
func (m *Module) CodeAgain(ctx context.Context, i *program.Institution, in inside.PhoneStep) (out inside.PhoneTry, err error) {
	a, err := at(ctx, i.Pool, in.Token, "", inside.StepCode)
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	return m.sends(ctx, i, k, a)
}

// Code looks at the code of the SMS.
func (m *Module) Code(ctx context.Context, i *program.Institution, in inside.PhoneStep) (out inside.PhoneTry, err error) {
	a, err := at(ctx, i.Pool, in.Token, "", inside.StepCode)
	if err != nil {
		return out, err
	}
	if a.kind == "web_in" { // opens a session and not a next step
		return out, noStep
	}
	next := inside.StepPIN
	if a.kind == "password" {
		next = inside.StepPassword
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	err = access.CheckCode(ctx, i, access.Person{Kind: change.Client, ID: a.client}, strings.ReplaceAll(strings.TrimSpace(in.Code), " ", ""), func(tx pgx.Tx) error {
		if a, err = at(ctx, tx, in.Token, `FOR UPDATE OF a`, inside.StepCode); err != nil {
			return err
		}
		if a.kind == "web_join" || a.kind == webKind { // online banking has no PIN
			return m.register(ctx, tx, k, &a)
		}
		return step(ctx, tx, &a, next)
	}, codeOf[a.kind])
	if errors.Is(err, access.ErrCodeWrong) || errors.Is(err, access.ErrCodeStopped) {
		return out, noCode
	}
	if err != nil {
		return out, err
	}
	return m.Look(ctx, i, inside.PhoneToken{Token: in.Token})
}

// checkPIN refuses a PIN that others guess: one sign again and again, signs
// that follow each other, a pair or three signs again, and the birth date.
func checkPIN(pin string, born *day.Date) error {
	if len(pin) != 6 || strings.Trim(pin, "0123456789") != "" {
		return noPINForm
	}
	up, down := true, true
	for n := 1; n < 6; n++ {
		up = up && pin[n] == '0'+(pin[n-1]-'0'+1)%10
		down = down && pin[n] == '0'+(pin[n-1]-'0'+9)%10
	}
	if up || down || pin == strings.Repeat(pin[:1], 6) || pin == strings.Repeat(pin[:2], 3) || pin == strings.Repeat(pin[:3], 2) {
		return noEasyPIN
	}
	if born != nil {
		d := born.String() // 1995-02-07
		y, mm, dd := d[:4], d[5:7], d[8:]
		if slices.Contains([]string{dd + mm + y[2:], mm + dd + y[2:], y[2:] + mm + dd, y[2:] + dd + mm, y + mm, mm + y, y + dd, dd + y}, pin) {
			return noEasyPIN
		}
	}
	return nil
}

func born(ctx context.Context, q database.Querier, client uuid.UUID) (*day.Date, error) {
	all, err := clients.Holders(ctx, q, []uuid.UUID{client})
	return all[client].BornOn, err
}

// PIN is chosen by who joins or forgot it, and proved by who comes with a new
// phone.
func (m *Module) PIN(ctx context.Context, i *program.Institution, in inside.PhoneStep) (out inside.PhoneTry, err error) {
	a, err := at(ctx, i.Pool, in.Token, "", inside.StepPIN)
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	has := false // who used only online banking chooses the first PIN now
	if err := i.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM devices.access WHERE client_id = $1 AND pin IS NOT NULL)`, a.client).Scan(&has); err != nil {
		return out, err
	}
	slow := ""
	if a.kind == "new_phone" && has {
		if err := m.pin(ctx, i, k, a.client, a.phone, a.registration, in.PIN); err != nil {
			return out, err
		}
	} else {
		date, err := born(ctx, i.Pool, a.client)
		if err != nil {
			return out, err
		}
		if err := checkPIN(in.PIN, date); err != nil {
			return out, err
		}
		if slow, err = m.Access.Slow(ctx, k, ofPIN, in.PIN); err != nil {
			return out, err
		}
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if a, err = at(ctx, tx, in.Token, `FOR UPDATE OF a`, inside.StepPIN); err != nil {
			return err
		}
		if a.kind == "pin" {
			return m.renew(ctx, tx, k, &a, thePIN, slow)
		}
		if slow != "" {
			if _, err := tx.Exec(ctx, `UPDATE devices.attempt SET pin = $2 WHERE id = $1`, a.id, slow); err != nil {
				return err
			}
		}
		return m.register(ctx, tx, k, &a)
	})
	if err != nil {
		return out, err
	}
	return m.Look(ctx, i, inside.PhoneToken{Token: in.Token})
}

// Password is chosen by who forgot it.
func (m *Module) Password(ctx context.Context, i *program.Institution, in inside.PhoneStep) (out inside.PhoneTry, err error) {
	a, err := at(ctx, i.Pool, in.Token, "", inside.StepPassword)
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	slow, err := m.goodPassword(ctx, i.Pool, k, a.client, in.Password)
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if a, err = at(ctx, tx, in.Token, `FOR UPDATE OF a`, inside.StepPassword); err != nil {
			return err
		}
		return m.renew(ctx, tx, k, &a, thePassword, slow)
	})
	if err != nil {
		return out, err
	}
	return m.Look(ctx, i, inside.PhoneToken{Token: in.Token})
}

func (m *Module) goodPassword(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, password string) (string, error) {
	name := ""
	if err := q.QueryRow(ctx, `SELECT username FROM devices.access WHERE client_id = $1`, client).Scan(&name); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	all, err := clients.Names(ctx, q, []uuid.UUID{client})
	if err != nil {
		return "", err
	}
	if err := access.PasswordOfClient(password, name, all[client]); err != nil {
		return "", forApp(err)
	}
	return m.Access.Slow(ctx, k, ofPassword, password)
}

// register writes down that a client wants to use a phone, and asks the phone
// in use. The client gets an SMS as well.
func (m *Module) register(ctx context.Context, tx pgx.Tx, k *personal.Keys, a *attempt) error {
	if err := hold(ctx, tx, a.client); err != nil {
		return err
	}
	all, err := clients.Shorts(ctx, tx, []uuid.UUID{a.client})
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	r := registration{client: a.client, office: all[a.client].Office, number: a.number}
	r.Id, r.PhoneId, r.Last4 = id, a.phone, last4(a.number)
	what, kind := coreapi.UseJoin, a.kind
	if a.kind == "new_phone" || a.kind == webKind {
		what = coreapi.UseNewPhone
	}
	if a.kind == "web_join" {
		kind = webKind
	}
	active, err := read(ctx, tx, `WHERE r.client_id = $1 AND r.state = 'active'`+notWeb, a.client)
	if err != nil {
		return err
	}
	if a.kind == "new_phone" && len(active) == 1 && active[0].PhoneId == a.phone {
		return no("phone_same", "this phone is in use already; sign in with the PIN")
	}
	c, err := clientChange(ctx, tx, r, "devices.own.register")
	if err != nil {
		return err
	}
	if _, err := record.Save(ctx, tx, c, audit.Line{Record: Registration, ID: id, Office: r.office}, 0, nil, func() (*map[string]any, error) { return line(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO devices.registration (id, phone_id, client_id, office_id, kind, state, version, change_id) VALUES ($1, $2, $3, $4, $5, 'started', 1, $6)`, id, a.phone, a.client, r.office, kind, c.ID)
		return err
	}); err != nil {
		return err
	}
	u := r.used(what, coreapi.UseDone, "")
	u.change = &c.ID
	if err := note(ctx, tx, u); err != nil {
		return err
	}
	a.registration = &id
	if err := step(ctx, tx, a, inside.StepProof); err != nil || len(active) == 0 {
		return err
	}
	shown, err := rand.Int(rand.Reader, big.NewInt(90))
	if err != nil {
		return err
	}
	question, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO devices.question (id, registration_id, asked_id, number, yes_until) VALUES ($1, $2, $3, $4, clock_timestamp())`, question, id, active[0].Id, shown.Int64()+10); err != nil {
		return err
	}
	saved, err := one(ctx, tx, id, "")
	if err != nil {
		return err
	}
	_, err = m.Tell(ctx, tx, k, a.client, newPhone, func(string) map[string]string { return map[string]string{"model": saved.Model} })
	return err
}

// Look says where a try stands.
func (m *Module) Look(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.PhoneTry, err error) {
	a, err := attempts(ctx, i.Pool, in.Token, "")
	if err != nil {
		return out, err
	}
	out = inside.PhoneTry{Kind: a.kind, Step: a.step, Number: a.number, Client: a.client}
	if a.registration == nil || a.step != inside.StepProof && a.step != inside.StepWaiting {
		return out, nil
	}
	r, err := one(ctx, i.Pool, *a.registration, "")
	if err != nil {
		return out, err
	}
	if out.Visit = r.Visit; r.Proof != nil {
		out.Proof = string(*r.Proof)
	}
	if r.Crowded {
		return out, nil // only staff go on
	}
	rule, err := Rule(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	var until time.Time
	var shown int
	err = i.Pool.QueryRow(ctx, `SELECT q.number, q.yes_until FROM devices.question q JOIN devices.registration o ON o.id = q.asked_id WHERE q.registration_id = $1 AND q.answer IS NULL AND o.state = 'active'`, r.Id).Scan(&shown, &until)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if out.Proof == string(coreapi.ProofOldPhone) {
		out.Shown, out.Until = shown, &until
	}
	if !rule.BranchOnly {
		if shown > 0 && (a.kind == "new_phone" || a.kind == webKind) {
			out.Proofs = append(out.Proofs, string(coreapi.ProofOldPhone))
		}
		out.Proofs = append(out.Proofs, string(coreapi.ProofPapers))
	}
	out.Proofs = append(out.Proofs, string(coreapi.ProofBranch))
	return out, nil
}

// Proof is what the client chose to show who it is. Another one can be chosen
// while the first one waits.
func (m *Module) Proof(ctx context.Context, i *program.Institution, in inside.PhoneStep) (out inside.PhoneTry, err error) {
	now, err := m.Look(ctx, i, inside.PhoneToken{Token: in.Token})
	if err != nil {
		return out, err
	}
	if now.Step != inside.StepProof && now.Step != inside.StepWaiting {
		return out, noStep
	}
	if !slices.Contains(now.Proofs, in.Proof) {
		return out, noChoice
	}
	proof := coreapi.PhoneProofKind(in.Proof)
	var papers []uuid.UUID
	if proof == coreapi.ProofPapers {
		if len(in.Papers) != 3 {
			return out, noPictures
		}
		for _, p := range in.Papers {
			f, err := m.Files.Upload(ctx, i, now.Client, p.Name, bytes.NewReader(p.Content))
			if err != nil {
				return out, forApp(err)
			}
			if f.Type == coreapi.FilePDF {
				return out, noPictures
			}
			papers = append(papers, f.Id)
		}
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		a, err := at(ctx, tx, in.Token, `FOR UPDATE OF a`, inside.StepProof, inside.StepWaiting)
		if err != nil {
			return err
		}
		if err := hold(ctx, tx, a.client); err != nil {
			return err
		}
		r, err := one(ctx, tx, *a.registration, `FOR UPDATE OF r`)
		if err != nil {
			return err
		}
		if r.State != coreapi.PhoneStarted && r.State != coreapi.PhoneWaiting {
			return noTry
		}
		c, err := byClient(ctx, tx, *r, "devices.own.register", coreapi.UseNewPhone, "proof: "+in.Proof)
		if err != nil {
			return err
		}
		if err := files.Attach(ctx, tx, c, "files", Registration, r.Id, papers); err != nil {
			return err
		}
		if _, err := save(ctx, tx, c, *r, `state = 'waiting', proof = $4, files = files || $5, visit = $6`, proof, append([]uuid.UUID{}, papers...), proof == coreapi.ProofBranch); err != nil {
			return err
		}
		if proof == coreapi.ProofOldPhone {
			if _, err := tx.Exec(ctx, `UPDATE devices.question SET yes_until = clock_timestamp() + $2::interval WHERE registration_id = $1 AND answer IS NULL`, r.Id, yesLives); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE devices.attempt SET ends_at = clock_timestamp() + $2::interval WHERE id = $1`, a.id, waitsFor); err != nil {
			return err
		}
		return step(ctx, tx, &a, inside.StepWaiting)
	})
	if err != nil {
		return out, err
	}
	return m.Look(ctx, i, inside.PhoneToken{Token: in.Token})
}

// Questions are what the phone in use is asked.
func (m *Module) Questions(ctx context.Context, i *program.Institution, in inside.PhoneLook) (out inside.PhoneQuestions, err error) {
	out.Items = []inside.PhoneQuestion{}
	phone, err := m.signed(ctx, i, in.Number, inside.SignsLook, in.Proof, in.Number)
	if err != nil {
		return out, err
	}
	rows, err := i.Pool.Query(ctx, `
		SELECT q.id, n.client_id, q.number, p.model, q.asked_at, q.yes_until, n.state = 'waiting' AND n.proof = 'old_phone' AND NOT n.crowded AND q.yes_until > clock_timestamp(), n.kind = 'web'
		FROM devices.question q JOIN devices.registration o ON o.id = q.asked_id JOIN devices.registration n ON n.id = q.registration_id JOIN devices.phone p ON p.id = n.phone_id
		WHERE o.phone_id = $1 AND o.state = 'active' AND q.answer IS NULL AND n.state IN ('started', 'waiting') ORDER BY q.id DESC LIMIT 20`, phone)
	if err != nil {
		return out, err
	}
	var q inside.PhoneQuestion
	_, err = pgx.ForEachRow(rows, []any{&q.ID, &q.Client, &q.Shown, &q.Model, &q.AskedAt, &q.YesUntil, &q.MayYes, &q.Web}, func() error { out.Items = append(out.Items, q); return nil })
	return out, err
}

// Answer lets the new phone in, or stops it with one tap.
func (m *Module) Answer(ctx context.Context, i *program.Institution, in inside.PhoneAnswer) (out inside.PhoneDone, err error) {
	said := "no"
	if in.Yes {
		said = "yes"
	}
	phone, err := m.signed(ctx, i, in.Number, inside.SignsAnswer, in.Proof, in.Number, in.Question.String(), said)
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	return out, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var fresh, asked, client uuid.UUID
		err := tx.QueryRow(ctx, `SELECT q.registration_id, q.asked_id, o.client_id FROM devices.question q JOIN devices.registration o ON o.id = q.asked_id WHERE q.id = $1 AND o.phone_id = $2`, in.Question, phone).Scan(&fresh, &asked, &client)
		if errors.Is(err, pgx.ErrNoRows) {
			return noQuestion
		}
		if err != nil {
			return err
		}
		if err := hold(ctx, tx, client); err != nil {
			return err
		}
		old, err := one(ctx, tx, asked, `FOR UPDATE OF r`)
		if err != nil {
			return err
		}
		r, err := one(ctx, tx, fresh, `FOR UPDATE OF r`)
		if err != nil {
			return err
		}
		if old.State != coreapi.PhoneActive || r.State != coreapi.PhoneStarted && r.State != coreapi.PhoneWaiting {
			return noQuestion
		}
		c, err := byClient(ctx, tx, *old, "devices.own.answer", coreapi.UseAnswer, said+" to the phone "+r.Last4)
		if err != nil {
			return err
		}
		done, err := tx.Exec(ctx, `UPDATE devices.question SET answer = $2, answered_at = clock_timestamp() WHERE id = $1 AND answer IS NULL AND ($2 = 'no' OR yes_until > clock_timestamp())`, in.Question, said)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			return noQuestion
		}
		out.Done = true
		if !in.Yes {
			if err := end(ctx, tx, c, *r, coreapi.PhoneRefused, coreapi.EndOldPhoneSaidNo, nil); err != nil {
				return err
			}
			return m.alert(ctx, tx, k, coreapi.AlertStoppedByClient, coreapi.HappenedRefused, *r)
		}
		if r.Crowded || r.Proof == nil || *r.Proof != coreapi.ProofOldPhone {
			return noQuestion
		}
		_, err = m.letIn(ctx, tx, k, c, *r, nil, nil, nil)
		return err
	})
}

// signed finds a phone by its number and looks at its signature.
func (m *Module) signed(ctx context.Context, i *program.Institution, number, what string, p inside.PhoneProof, about ...string) (id uuid.UUID, err error) {
	var key []byte
	err = i.Pool.QueryRow(ctx, `SELECT id, public_key FROM devices.phone WHERE number = $1 AND erased_at IS NULL`, number).Scan(&id, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, noPhone
	}
	if err != nil {
		return id, err
	}
	return id, proved(ctx, i, key, what, p, about...)
}
