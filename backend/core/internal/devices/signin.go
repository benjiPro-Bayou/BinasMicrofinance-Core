package devices

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

const (
	idleFor     = 5 * time.Minute
	sessionMost = 12 * time.Hour
	wrongTries  = 5
	lockedFor   = 30 * time.Minute
	locksMost   = 3 // one after the other, then only a new PIN helps
)

// kindOfSecret is the PIN or the password of a client.
type kindOfSecret string

const (
	thePIN      kindOfSecret = "pin"
	thePassword kindOfSecret = "password"
)

func (s kindOfSecret) what() string {
	if s == thePIN {
		return ofPIN
	}
	return ofPassword
}

// fits compares a secret. The try is counted before it is looked at, so many
// at the same moment do not get more chances.
func (m *Module) fits(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, s kindOfSecret, given string) error {
	wrong, locked, saved, n, locks := noSignIn, noSignIn, "", 0, 0
	sql := `UPDATE devices.access SET password_wrong = CASE WHEN password_until IS NULL THEN password_wrong + 1 ELSE 1 END,
			password_until = CASE WHEN password_until IS NULL AND password_wrong + 1 >= $2 THEN clock_timestamp() + $3::interval END
		WHERE client_id = $1 AND (password_until IS NULL OR password_until <= clock_timestamp()) RETURNING password, password_wrong, 0`
	if s == thePIN {
		wrong, locked = noPIN, noPINNow
		if err := q.QueryRow(ctx, `SELECT pin_locks FROM devices.access WHERE client_id = $1`, client).Scan(&locks); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if locks >= locksMost {
			return noPINMore
		}
		sql = `UPDATE devices.access SET pin_wrong = CASE WHEN pin_until IS NULL THEN pin_wrong + 1 ELSE 1 END,
				pin_until = CASE WHEN pin_until IS NULL AND pin_wrong + 1 >= $2 THEN clock_timestamp() + $3::interval END,
				pin_locks = pin_locks + CASE WHEN pin_until IS NULL AND pin_wrong + 1 >= $2 THEN 1 ELSE 0 END
			WHERE client_id = $1 AND (pin_until IS NULL OR pin_until <= clock_timestamp()) RETURNING coalesce(pin, ''), pin_wrong, pin_locks`
	}
	err := q.QueryRow(ctx, sql, client, wrongTries, lockedFor).Scan(&saved, &n, &locks)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	isLocked := errors.Is(err, pgx.ErrNoRows)
	right, err := m.Access.Fits(ctx, k, s.what(), given, saved)
	switch {
	case err != nil:
		return err
	case isLocked:
		return locked
	case !right && s == thePIN && locks >= locksMost:
		return noPINMore
	case !right && s == thePIN && n >= wrongTries:
		return noPINNow
	case !right:
		return wrong
	}
	if s == thePIN {
		_, err = q.Exec(ctx, `UPDATE devices.access SET pin_wrong = 0, pin_until = NULL, pin_locks = 0 WHERE client_id = $1`, client)
	} else {
		_, err = q.Exec(ctx, `UPDATE devices.access SET password_wrong = 0, password_until = NULL WHERE client_id = $1`, client)
	}
	return err
}

// pin looks at the PIN and writes a wrong one down. After the third lock the
// staff hear of it.
func (m *Module) pin(ctx context.Context, i *program.Institution, k *personal.Keys, client, phone uuid.UUID, registration *uuid.UUID, pin string) error {
	why := m.fits(ctx, i.Pool, k, client, thePIN, pin)
	var refused inside.Refusal
	if why == nil || !errors.As(why, &refused) {
		return why
	}
	result := coreapi.UseWrong
	if refused.Code != "pin_wrong" {
		result = coreapi.UseLocked
	}
	err := note(ctx, i.Pool, use{phone: phone, registration: registration, client: &client, what: coreapi.UseSignIn, result: result})
	if err == nil && refused.Code == "pin_must_change" {
		err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			list, err := read(ctx, tx, `WHERE r.client_id = $1 AND r.state = 'active'`+notWeb, client)
			if err != nil || len(list) == 0 {
				return err
			}
			return m.alert(ctx, tx, k, coreapi.AlertPinLocked, coreapi.HappenedLocked, list[0])
		})
	}
	return errors.Join(why, err)
}

// here finds the registration of a client on a phone that signs, and says why
// it cannot be used.
func (m *Module) here(ctx context.Context, i *program.Institution, number string, client uuid.UUID, what string, p inside.PhoneProof, about ...string) (*registration, error) {
	phone, err := m.signed(ctx, i, number, what, p, about...)
	if err != nil {
		return nil, err
	}
	list, err := read(ctx, i.Pool, `WHERE r.phone_id = $1 AND r.client_id = $2 ORDER BY (r.state = 'active') DESC, r.id DESC LIMIT 1`, phone, client)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, noPhone
	}
	r := list[0]
	switch r.State {
	case coreapi.PhoneActive:
		return &r, m.mayUse(ctx, i.Pool, client)
	case coreapi.PhoneBlocked:
		return nil, noBlocked
	case coreapi.PhoneRemoved:
		return nil, noReplaced
	case coreapi.PhoneStarted, coreapi.PhoneWaiting:
		return nil, noWaiting
	}
	return nil, noPhone
}

// SignIn opens the app with the key of the phone and the PIN.
func (m *Module) SignIn(ctx context.Context, i *program.Institution, in inside.PhoneSignIn) (out inside.PhoneUser, err error) {
	if err := clean(&in.Phone); err != nil {
		return out, err
	}
	r, err := m.here(ctx, i, in.Number, in.Client, inside.SignsIn, in.Proof, in.Number, in.Client.String())
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	// What the app says about the phone counts before the PIN, and it is kept
	// also when the phone is refused for it.
	if err := answered(ctx, i.Pool, func(tx pgx.Tx) (error, error) { return m.safety(ctx, tx, k, r, in.Phone, in.Origin) }); err != nil {
		return out, err
	}
	if err := m.pin(ctx, i, k, r.client, r.PhoneId, &r.Id, in.PIN); err != nil {
		return out, err
	}
	token, hash := secret()
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		// The registration may have ended while the PIN was looked at.
		done, err := tx.Exec(ctx, `
			INSERT INTO devices.session (id, token, registration_id, ends_at)
			SELECT $1, $2, id, clock_timestamp() + $4::interval FROM devices.registration WHERE id = $3 AND state = 'active' FOR SHARE`, id, hash, r.Id, sessionMost)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			return noReplaced
		}
		return note(ctx, tx, r.used(coreapi.UseSignIn, coreapi.UseDone, in.Origin))
	})
	if err != nil {
		return out, err
	}
	out, err = m.Who(ctx, i, inside.PhoneToken{Token: token})
	out.Token = token
	return out, err
}

// safety keeps what the app says about the phone, tells the staff what is
// wrong with it, and refuses what the rules refuse.
func (m *Module) safety(ctx context.Context, tx pgx.Tx, k *personal.Keys, r *registration, f inside.PhoneFacts, origin string) (refused, err error) {
	rule, err := Rule(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices.phone SET model = $2, system_version = $3, app_version = $4, changed_system = $5, changed_app = $6, hint = coalesce($7, hint), last_at = clock_timestamp() WHERE id = $1`,
		r.PhoneId, f.Model, f.SystemVersion, f.AppVersion, f.ChangedSystem, f.ChangedApp, hint(k, f)); err != nil {
		return nil, err
	}
	if f.ChangedSystem {
		happened := map[coreapi.PhoneRuleChangedSystem]coreapi.PhoneAlertHappened{coreapi.SystemRefuse: coreapi.HappenedRefused, coreapi.SystemLower: coreapi.HappenedLowerLimit, coreapi.SystemAlert: coreapi.HappenedNothing}[rule.ChangedSystem]
		if err := m.alert(ctx, tx, k, coreapi.AlertChangedSystem, happened, *r); err != nil {
			return nil, err
		}
	}
	if f.ChangedApp {
		happened := coreapi.HappenedNothing
		if rule.ChangedApp == coreapi.AppRefuse {
			happened = coreapi.HappenedRefused
		}
		if err := m.alert(ctx, tx, k, coreapi.AlertChangedApp, happened, *r); err != nil {
			return nil, err
		}
	}
	if refused = fitsRules(rule, f); refused != nil {
		return refused, note(ctx, tx, r.used(coreapi.UseSignIn, coreapi.UseRefused, origin))
	}
	return nil, nil
}

// session finds who is signed in. A phone that was blocked or replaced is out
// at once, because the registration is looked at each time.
func session(ctx context.Context, q database.Querier, token string) (*registration, error) {
	var id, which uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT s.id, s.registration_id FROM devices.session s JOIN devices.registration r ON r.id = s.registration_id
		WHERE s.token = $1 AND s.ended_at IS NULL AND s.ends_at > clock_timestamp() AND s.last_at > clock_timestamp() - $2::interval AND r.state = 'active'`, hashed(token), idleFor).Scan(&id, &which)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, noSession
	}
	if err != nil {
		return nil, err
	}
	// Not for each request: a few seconds do not count.
	if _, err := q.Exec(ctx, `UPDATE devices.session SET last_at = clock_timestamp() WHERE id = $1 AND last_at < clock_timestamp() - interval '10 seconds'`, id); err != nil {
		return nil, err
	}
	return one(ctx, q, which, "")
}

// Fresh says whether the phone of who is signed in is new, also when it is the
// first one of the client, or has the lower limit for another reason.
func (m *Module) Fresh(ctx context.Context, i *program.Institution, token string) (bool, error) {
	r, err := session(ctx, i.Pool, token)
	if err != nil {
		return false, err
	}
	rule, err := Rule(ctx, i.Pool)
	if err != nil {
		return false, err
	}
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return false, err
	}
	yes, _ := lower(*r, rule, today)
	return yes || r.ActiveAt == nil || time.Since(*r.ActiveAt) < time.Duration(rule.LowerDays)*24*time.Hour, nil
}

// Client gives the client who is signed in, and the version of the app.
func (m *Module) Client(ctx context.Context, i *program.Institution, token string) (uuid.UUID, string, error) {
	r, err := session(ctx, i.Pool, token)
	if err != nil {
		return uuid.Nil, "", err
	}
	return r.client, r.appVersion, nil
}

// Who says who is signed in and what limit counts.
func (m *Module) Who(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.PhoneUser, err error) {
	r, err := session(ctx, i.Pool, in.Token)
	if err != nil {
		return out, err
	}
	all, err := clients.Shorts(ctx, i.Pool, []uuid.UUID{r.client})
	if err != nil {
		return out, err
	}
	if all[r.client].Status != coreapi.ClientActive {
		return out, noClosed
	}
	out = inside.PhoneUser{Client: r.client, Registration: r.Id, Name: all[r.client].Name, Number: r.number, Web: r.web(), IdleSeconds: int(idleFor / time.Second)}
	if out.Currency, err = organisation.OfficeCurrency(ctx, i.Pool, all[r.client].Office); err != nil {
		return out, err
	}
	rule, err := Rule(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	if yes, until := lower(*r, rule, today); yes {
		out.LowerMost, out.LowerCurrency = rule.DayMost, *rule.Currency
		if until != nil {
			out.LowerUntil = until.String()
		}
	}
	return out, nil
}

func (m *Module) SignOut(ctx context.Context, i *program.Institution, in inside.PhoneToken) (inside.PhoneDone, error) {
	return inside.PhoneDone{Done: true}, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		r, err := session(ctx, tx, in.Token)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE devices.session SET ended_at = clock_timestamp() WHERE token = $1`, hashed(in.Token)); err != nil {
			return err
		}
		return note(ctx, tx, r.used(coreapi.UseSignOut, coreapi.UseDone, ""))
	})
}

// Forgot begins for a PIN or a password that somebody forgot. The other one of
// the two is the first proof, the code the second. Who knows none joins again.
func (m *Module) Forgot(ctx context.Context, i *program.Institution, in inside.PhoneForgot) (out inside.PhoneTry, err error) {
	if in.What != string(thePIN) && in.What != string(thePassword) {
		return out, noStep
	}
	r, err := m.here(ctx, i, in.Number, in.Client, inside.SignsForgot, in.Proof, in.Number, in.Client.String(), in.What)
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	if in.What == string(thePIN) {
		err = m.fits(ctx, i.Pool, k, r.client, thePassword, in.Other)
	} else {
		err = m.pin(ctx, i, k, r.client, r.PhoneId, &r.Id, in.Other)
	}
	if err != nil {
		return out, errors.Join(err, note(ctx, i.Pool, r.used(coreapi.UseForgot, coreapi.UseWrong, in.Origin)))
	}
	return m.start(ctx, i, k, attempt{kind: in.What, client: r.client, phone: r.PhoneId, number: r.number, registration: &r.Id, language: in.Language})
}

// renew saves a new PIN or password after two proofs. The limits are lower for
// a while, as with a new phone, and whoever is signed in is out.
func (m *Module) renew(ctx context.Context, tx pgx.Tx, k *personal.Keys, a *attempt, s kindOfSecret, slow string) error {
	if err := hold(ctx, tx, a.client); err != nil {
		return err
	}
	r, err := one(ctx, tx, *a.registration, `FOR UPDATE OF r`)
	if err != nil {
		return err
	}
	if r.State != coreapi.PhoneActive {
		return noTry
	}
	c, err := m.sets(ctx, tx, k, *r, s, slow, "forgotten, set new after two proofs")
	if err != nil {
		return err
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return err
	}
	if rule.LowerDays > 0 {
		if _, err := save(ctx, tx, c, *r, `lower_until = greatest(lower_until, $4)`, c.BusinessDate.Add(rule.LowerDays-1)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE devices.session SET ended_at = clock_timestamp() WHERE registration_id = $1 AND ended_at IS NULL`, r.Id); err != nil {
		return err
	}
	if s == thePassword {
		if err := outOfWeb(ctx, tx, r.client, ""); err != nil {
			return err
		}
	}
	return step(ctx, tx, a, inside.StepDone)
}

// Secret changes the PIN or the password of who is signed in and knows the old
// one.
func (m *Module) Secret(ctx context.Context, i *program.Institution, in inside.PhoneSecret) (out inside.PhoneDone, err error) {
	s := kindOfSecret(in.What)
	if s != thePIN && s != thePassword {
		return out, noStep
	}
	r, err := session(ctx, i.Pool, in.Token)
	if err != nil {
		return out, err
	}
	if s == thePIN && r.web() {
		return out, noOnWeb
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	slow := ""
	if s == thePIN {
		if err := m.pin(ctx, i, k, r.client, r.PhoneId, &r.Id, in.Old); err != nil {
			return out, err
		}
		date, err := born(ctx, i.Pool, r.client)
		if err != nil {
			return out, err
		}
		if err := checkPIN(in.New, date); err != nil {
			return out, err
		}
		if slow, err = m.Access.Slow(ctx, k, ofPIN, in.New); err != nil {
			return out, err
		}
	} else {
		if err := m.fits(ctx, i.Pool, k, r.client, thePassword, in.Old); err != nil {
			return out, err
		}
		if slow, err = m.goodPassword(ctx, i.Pool, k, r.client, in.New); err != nil {
			return out, err
		}
	}
	out.Done = true
	return out, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		_, err := m.sets(ctx, tx, k, *r, s, slow, "changed")
		if err == nil && s == thePassword {
			err = outOfWeb(ctx, tx, r.client, in.Token)
		}
		return err
	})
}

// sets writes a new PIN or password down. The trail keeps that it was done and
// never what it is.
func (m *Module) sets(ctx context.Context, tx pgx.Tx, k *personal.Keys, r registration, s kindOfSecret, slow, how string) (change.Record, error) {
	c, err := byClient(ctx, tx, r, "devices.own.secret", coreapi.UseChange, string(s)+" "+how)
	if err != nil {
		return c, err
	}
	sql := `UPDATE devices.access SET pin = $2, pin_wrong = 0, pin_until = NULL, pin_locks = 0, set_at = now() WHERE client_id = $1`
	if s == thePassword {
		sql = `UPDATE devices.access SET password = $2, password_wrong = 0, password_until = NULL, set_at = now() WHERE client_id = $1`
	}
	if _, err := tx.Exec(ctx, sql, r.client, slow); err != nil {
		return c, err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: accessRecord, ID: r.client, Office: r.office, New: map[string]any{"what": string(s) + " " + how, "phone": r.PhoneId}}); err != nil {
		return c, err
	}
	_, err = m.Tell(ctx, tx, k, r.client, secretNew, func(string) map[string]string { return map[string]string{"model": r.Model} })
	return c, err
}

// AskPIN asks for the PIN of who is signed in once more, before a payment.
func (m *Module) AskPIN(ctx context.Context, i *program.Institution, registration uuid.UUID, pin string) error {
	r, err := one(ctx, i.Pool, registration, "")
	if err != nil {
		return err
	}
	if r == nil || r.State != coreapi.PhoneActive {
		return noSession
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return m.proves(ctx, i, k, *r, pin)
}

// Changes runs a change that whoever is signed in makes in another part of the
// program. With a PIN it asks for that first.
func (m *Module) Changes(ctx context.Context, i *program.Institution, token string, pin *string, name action.Name, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error) error {
	me, err := session(ctx, i.Pool, token)
	if err != nil {
		return err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	if pin != nil {
		if err := m.proves(ctx, i, k, *me, *pin); err != nil {
			return err
		}
	}
	ctx = reach.Without(ctx) // the work looks only at what is the client's own
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		c, err := clientChange(ctx, tx, *me, name)
		if err != nil {
			return err
		}
		return work(ctx, tx, k, c)
	})
}

// Pays runs a payment of whoever is signed in. The key of the phone signed what
// is paid, and then comes the PIN. In online banking a new code takes the place
// of both, and money that stays with the client needs none. The work gets the
// number of the phone.
func (m *Module) Pays(ctx context.Context, i *program.Institution, token, pin string, stays bool, proof inside.PhoneProof, about []string, name action.Name, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, phone string) (amount decimal.Decimal, currency string, err error)) error {
	me, err := session(ctx, i.Pool, token)
	if err != nil {
		return err
	}
	asked := &pin
	if me.web() {
		if stays {
			asked = nil
		}
	} else if _, err := m.signed(ctx, i, me.number, inside.SignsPay, proof, about...); err != nil {
		return err
	}
	return m.Changes(ctx, i, token, asked, name, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
		amount, currency, err := work(ctx, tx, k, c, me.number)
		if err != nil {
			return err
		}
		return Made(ctx, tx, c, me.Id, "Payment", &amount, &currency)
	})
}

// Mine are the phones of who is signed in.
func (m *Module) Mine(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.PhoneList, err error) {
	out.Items = []inside.PhoneOfClient{}
	me, err := session(ctx, i.Pool, in.Token)
	if err != nil {
		return out, err
	}
	list, err := read(ctx, i.Pool, `WHERE r.client_id = $1 AND r.active_at IS NOT NULL ORDER BY (r.state = 'active') DESC, r.active_at DESC LIMIT 50`, me.client)
	for _, r := range list {
		p := inside.PhoneOfClient{Registration: r.Id, This: r.Id == me.Id, Model: r.Model, Number: r.Last4, State: string(r.State), Web: r.web(), Since: r.ActiveAt, Until: r.EndedAt}
		if p.This {
			p.Number = r.number
		}
		out.Items = append(out.Items, p)
	}
	return out, err
}

var byClientReasons = map[string]coreapi.PhoneEnd{"lost": coreapi.EndLost, "stolen": coreapi.EndStolen, "sold": coreapi.EndSold}

// Stop blocks a phone of who is signed in, such as the one before this one, or
// takes this phone out.
func (m *Module) Stop(ctx context.Context, i *program.Institution, in inside.PhoneStop) (out inside.PhoneDone, err error) {
	me, err := session(ctx, i.Pool, in.Token)
	if err != nil {
		return out, err
	}
	why, blocks := byClientReasons[in.Reason]
	if !blocks {
		// Online banking can be taken away from the app as well.
		r, err := one(ctx, i.Pool, in.Registration, "")
		if err != nil {
			return out, err
		}
		if in.Reason != string(coreapi.EndByClient) || r == nil || r.Id != me.Id && !r.web() {
			return out, noChoice
		}
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	if err := m.proves(ctx, i, k, *me, in.PIN); err != nil {
		return out, err
	}
	out.Done = true
	return out, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if err := hold(ctx, tx, me.client); err != nil {
			return err
		}
		r, err := one(ctx, tx, in.Registration, `FOR UPDATE OF r`)
		if err != nil {
			return err
		}
		if r == nil || r.client != me.client || r.State != coreapi.PhoneActive && r.State != coreapi.PhoneRemoved {
			return noPhone
		}
		c, err := byClient(ctx, tx, *me, "devices.own.end", coreapi.UseChange, fmt.Sprintf("phone %s: %s", r.Last4, in.Reason))
		if err != nil {
			return err
		}
		if !blocks {
			return end(ctx, tx, c, *r, coreapi.PhoneRemoved, coreapi.EndByClient, nil)
		}
		if err := end(ctx, tx, c, *r, coreapi.PhoneBlocked, why, nil); err != nil {
			return err
		}
		return m.blocked(ctx, tx, k, *r)
	})
}

func (m *Module) blocked(ctx context.Context, tx pgx.Tx, k *personal.Keys, r registration) error {
	_, err := m.Tell(ctx, tx, k, r.client, blockedNow, func(string) map[string]string { return map[string]string{"model": r.Model, "last4": r.Last4} })
	return err
}
