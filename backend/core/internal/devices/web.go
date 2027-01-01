package devices

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Online banking. A browser keeps no key, so it cannot prove which one it is.
// In its place each sign in, each payment to somebody else and each change need
// a new code, from an authenticator app or by SMS as the client likes. It opens
// for the first time like a new phone: the phone in use says yes, or staff see
// the ID.

const (
	webKind   = "web"
	byApp     = "app"
	bySMS     = "sms"
	appPlace  = "devices.authenticator.app"
	webSystem = "web"
)

// notWeb and isWeb pick the phones or the online banking of a client.
const (
	notWeb = ` AND r.kind <> 'web'`
	isWeb  = ` AND r.kind = 'web'`
)

var (
	noneLinked = no("app_not_linked", "no authenticator app is set up")
	linkedNow  = no("app_linked", "an authenticator app is set up already")
	noAppCode  = no("app_code_wrong", "the code of the new app is wrong")
	noLocked   = no("code_locked", "too many wrong codes; wait 30 minutes")
	noForgot   = no("forgot_wrong", "the user name or the code is wrong")
	noOnWeb    = no("only_in_app", "this works only in the app on the phone")
)

func (r registration) web() bool { return r.Kind == coreapi.PhoneIsWeb }

// browser says which browser it is. People read it; nothing depends on it.
func browser(name string) inside.PhoneFacts {
	return inside.PhoneFacts{Model: name, System: webSystem, SystemVersion: "1", AppVersion: "1"}
}

// WebJoins begins for a client who has no access yet, or who lost everything.
func (m *Module) WebJoins(ctx context.Context, i *program.Institution, in inside.WebJoin) (out inside.PhoneTry, err error) {
	return m.comesWithBrowser(ctx, i, in.Browser, func(k *personal.Keys, a *attempt) error {
		err := m.joins(ctx, i, k, a, inside.PhoneJoin{Account: in.Account, FirstName: in.FirstName, LastName: in.LastName, Mobile: in.Mobile, Email: in.Email, Username: in.Username, Password: in.Password, Language: in.Language, Origin: in.Origin})
		a.kind = "web_join"
		return err
	})
}

// WebSignIn looks at user name and password. The code comes next: to sign in,
// or to open online banking when the client uses only the app so far.
func (m *Module) WebSignIn(ctx context.Context, i *program.Institution, in inside.WebSignIn) (out inside.PhoneTry, err error) {
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	var client uuid.UUID
	err = i.Pool.QueryRow(ctx, `SELECT client_id FROM devices.access WHERE username = $1`, strings.ToLower(strings.TrimSpace(in.Username))).Scan(&client)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	// Who is unknown waits as long as who is known.
	if err := m.fits(ctx, i.Pool, k, client, thePassword, in.Password); err != nil {
		if client == uuid.Nil {
			return out, err
		}
		return out, errors.Join(err, note(ctx, i.Pool, use{client: &client, what: coreapi.UseSignIn, result: coreapi.UseWrong, origin: in.Origin}))
	}
	if err := m.mayUse(ctx, i.Pool, client); err != nil {
		return out, err
	}
	list, err := read(ctx, i.Pool, `WHERE r.client_id = $1`+isWeb+` ORDER BY (r.state = 'active') DESC, r.id DESC LIMIT 1`, client)
	if err != nil {
		return out, err
	}
	if len(list) == 1 && list[0].State == coreapi.PhoneBlocked {
		return out, noBlocked
	}
	if len(list) == 1 && list[0].State == coreapi.PhoneActive {
		r := list[0]
		f := browser(in.Browser)
		if err := clean(&f); err != nil {
			return out, err
		}
		if _, err := i.Pool.Exec(ctx, `UPDATE devices.phone SET model = $2, last_at = clock_timestamp() WHERE id = $1`, r.PhoneId, f.Model); err != nil {
			return out, err
		}
		return m.start(ctx, i, k, attempt{kind: "web_in", client: client, phone: r.PhoneId, number: r.number, registration: &r.Id, language: in.Language})
	}
	return m.comesWithBrowser(ctx, i, in.Browser, func(_ *personal.Keys, a *attempt) error {
		a.kind, a.client, a.language = webKind, client, in.Language
		return nil
	})
}

// comesWithBrowser does what begin does for a phone. The browser is written
// down only when the rest was right.
func (m *Module) comesWithBrowser(ctx context.Context, i *program.Institution, name string, look func(*personal.Keys, *attempt) error) (out inside.PhoneTry, err error) {
	f := browser(name)
	if err := clean(&f); err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	a := attempt{}
	if err := look(k, &a); err != nil {
		return out, err
	}
	if a.phone, a.number, err = known(ctx, i, k, nil, f); err != nil {
		return out, err
	}
	return m.start(ctx, i, k, a)
}

// authenticator is what the client set up, if anything.
type authenticator struct {
	app, waiting []byte
	step         int64
	locked       bool
}

func appOf(ctx context.Context, q database.Querier, client uuid.UUID) (a authenticator, err error) {
	err = q.QueryRow(ctx, `SELECT app, waiting, step, coalesce(until > clock_timestamp(), false) FROM devices.authenticator WHERE client_id = $1`, client).Scan(&a.app, &a.waiting, &a.step, &a.locked)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return a, err
}

// fitsApp uses up a code of the authenticator app. Wrong ones lock it, like a
// PIN. The try is counted before it is looked at.
func (m *Module) fitsApp(ctx context.Context, i *program.Institution, k *personal.Keys, client uuid.UUID, a authenticator, code string) error {
	n := 0
	err := i.Pool.QueryRow(ctx, `UPDATE devices.authenticator SET wrong = CASE WHEN until IS NULL THEN wrong + 1 ELSE 1 END,
			until = CASE WHEN until IS NULL AND wrong + 1 >= $2 THEN clock_timestamp() + $3::interval END
		WHERE client_id = $1 AND (until IS NULL OR until <= clock_timestamp()) RETURNING wrong`, client, wrongTries, lockedFor).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return noLocked
	}
	if err != nil {
		return err
	}
	key, err := k.Open(ctx, appPlace, client.String(), a.app)
	if err != nil {
		return err
	}
	step, right, err := access.CheckAppCode(key.Reveal(), access.Typed(code), a.step)
	if err != nil {
		return err
	}
	if right {
		done, err := i.Pool.Exec(ctx, `UPDATE devices.authenticator SET step = $2, wrong = 0, until = NULL WHERE client_id = $1 AND step < $2`, client, step)
		if err != nil || done.RowsAffected() == 1 {
			return err
		}
	}
	if n >= wrongTries {
		return noLocked
	}
	return noCode
}

// recovers uses up a recovery code.
func recovers(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, code string) (bool, error) {
	done, err := q.Exec(ctx, `UPDATE devices.recovery_code SET used_at = clock_timestamp() WHERE client_id = $1 AND hash = $2 AND used_at IS NULL`, client, recoveryHash(k, client, code))
	return err == nil && done.RowsAffected() == 1, err
}

func recoveryHash(k *personal.Keys, client uuid.UUID, code string) []byte {
	return k.SearchValue("devices.recovery_code", client.String()+"\n"+access.Typed(code))
}

func isRecovery(code string) bool { return len(access.Typed(code)) == 10 }

// WebIn is the second half of a sign in.
func (m *Module) WebIn(ctx context.Context, i *program.Institution, in inside.PhoneStep) (out inside.PhoneUser, err error) {
	a, err := at(ctx, i.Pool, in.Token, "", inside.StepCode)
	if err != nil {
		return out, err
	}
	if a.kind != "web_in" {
		return out, noStep
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	token, hash := secret()
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	opens := func(tx pgx.Tx) error {
		if a, err = at(ctx, tx, in.Token, `FOR UPDATE OF a`, inside.StepCode); err != nil {
			return err
		}
		r, err := one(ctx, tx, *a.registration, `FOR SHARE OF r`)
		if err != nil {
			return err
		}
		if r.State != coreapi.PhoneActive {
			return noTry
		}
		if _, err := tx.Exec(ctx, `INSERT INTO devices.session (id, token, registration_id, ends_at) VALUES ($1, $2, $3, clock_timestamp() + $4::interval)`, id, hash, r.Id, sessionMost); err != nil {
			return err
		}
		if err := step(ctx, tx, &a, inside.StepDone); err != nil {
			return err
		}
		return note(ctx, tx, r.used(coreapi.UseSignIn, coreapi.UseDone, ""))
	}
	app, err := appOf(ctx, i.Pool, a.client)
	if err != nil {
		return out, err
	}
	switch {
	case isRecovery(in.Code):
		err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			if fits, err := recovers(ctx, tx, k, a.client, in.Code); err != nil || !fits {
				return errors.Join(err, noCode)
			}
			return opens(tx)
		})
	case app.app != nil:
		if err = m.fitsApp(ctx, i, k, a.client, app, in.Code); err == nil {
			err = pgx.BeginFunc(ctx, i.Pool, opens)
		}
	default:
		err = ofSMS(access.CheckCode(ctx, i, access.Person{Kind: change.Client, ID: a.client}, access.Typed(in.Code), opens, access.WebCode))
	}
	if err != nil {
		return out, errors.Join(err, wrongCode(ctx, i.Pool, a, err))
	}
	out, err = m.Who(ctx, i, inside.PhoneToken{Token: token})
	out.Token = token
	return out, err
}

func ofSMS(err error) error {
	if errors.Is(err, access.ErrCodeWrong) || errors.Is(err, access.ErrCodeStopped) {
		return noCode
	}
	return err
}

// wrongCode writes a wrong code down.
func wrongCode(ctx context.Context, q database.Querier, a attempt, err error) error {
	var refused inside.Refusal
	if !errors.As(err, &refused) || refused.Code != "code_wrong" && refused.Code != "code_locked" {
		return nil
	}
	result := coreapi.UseWrong
	if refused.Code != "code_wrong" {
		result = coreapi.UseLocked
	}
	return note(ctx, q, use{phone: a.phone, registration: a.registration, client: &a.client, what: coreapi.UseSignIn, result: result})
}

// asksApp says whether the code of a sign in comes from the app, so that no
// SMS has to be sent.
func asksApp(ctx context.Context, q database.Querier, a attempt) (bool, error) {
	if a.kind != "web_in" {
		return false, nil
	}
	app, err := appOf(ctx, q, a.client)
	return app.app != nil, err
}

// proves asks who is signed in once more: for the PIN in the app, for a new
// code in online banking.
func (m *Module) proves(ctx context.Context, i *program.Institution, k *personal.Keys, me registration, given string) error {
	if !me.web() {
		return m.pin(ctx, i, k, me.client, me.PhoneId, &me.Id, given)
	}
	app, err := appOf(ctx, i.Pool, me.client)
	if err != nil {
		return err
	}
	if app.app != nil {
		err = m.fitsApp(ctx, i, k, me.client, app, given)
	} else {
		err = ofSMS(access.CheckCode(ctx, i, access.Person{Kind: change.Client, ID: me.client}, access.Typed(given), nil, access.WebPayCode))
	}
	return errors.Join(err, wrongCode(ctx, i.Pool, attempt{client: me.client, phone: me.PhoneId, registration: &me.Id}, err))
}

func (m *Module) onWeb(ctx context.Context, i *program.Institution, token string) (*registration, *personal.Keys, error) {
	me, err := session(ctx, i.Pool, token)
	if err != nil {
		return nil, nil, err
	}
	if !me.web() {
		return nil, nil, noChoice
	}
	k, err := i.Keys(ctx)
	return me, k, err
}

// WebCode gives who is signed in a new code for a payment or a change, or says
// that the app has one.
func (m *Module) WebCode(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.WebCode, err error) {
	me, k, err := m.onWeb(ctx, i, in.Token)
	if err != nil {
		return out, err
	}
	app, err := appOf(ctx, i.Pool, me.client)
	if err != nil {
		return out, err
	}
	if app.app != nil {
		return inside.WebCode{By: byApp}, nil
	}
	t, err := m.sendsCode(ctx, i, k, me.client, access.WebPayCode, "")
	return inside.WebCode{By: bySMS, End: t.End, Until: t.Until, TestCode: t.TestCode}, err
}

// WebForgot begins for a new password. Who has no authenticator app and no
// recovery codes joins again, where staff see the ID, or uses the app.
func (m *Module) WebForgot(ctx context.Context, i *program.Institution, in inside.WebForgot) (out inside.PhoneTry, err error) {
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	var client uuid.UUID
	err = i.Pool.QueryRow(ctx, `SELECT client_id FROM devices.access WHERE username = $1`, strings.ToLower(strings.TrimSpace(in.Username))).Scan(&client)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, noForgot
	}
	if err != nil {
		return out, err
	}
	list, err := read(ctx, i.Pool, `WHERE r.client_id = $1 AND r.state = 'active'`+isWeb, client)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, noForgot
	}
	r := list[0]
	if err := m.tries(ctx, i.Pool, r.PhoneId, client, coreapi.UseForgot); err != nil {
		return out, err
	}
	app, err := appOf(ctx, i.Pool, client)
	if err != nil {
		return out, err
	}
	fits := false
	switch {
	case isRecovery(in.Code):
		fits, err = recovers(ctx, i.Pool, k, client, in.Code)
	case app.app != nil:
		err = m.fitsApp(ctx, i, k, client, app, in.Code)
		fits = err == nil
		if errors.As(err, new(inside.Refusal)) {
			err = nil
		}
	}
	if err != nil {
		return out, err
	}
	if !fits {
		return out, errors.Join(noForgot, note(ctx, i.Pool, r.used(coreapi.UseForgot, coreapi.UseWrong, in.Origin)))
	}
	return m.start(ctx, i, k, attempt{kind: string(thePassword), client: client, phone: r.PhoneId, number: r.number, registration: &r.Id, language: in.Language})
}

// WebApp says whether an authenticator app is set up.
func (m *Module) WebApp(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.WebApp, err error) {
	me, _, err := m.onWeb(ctx, i, in.Token)
	if err != nil {
		return out, err
	}
	app, err := appOf(ctx, i.Pool, me.client)
	if err != nil {
		return out, err
	}
	out.Linked = app.app != nil
	return out, i.Pool.QueryRow(ctx, `SELECT count(*) FROM devices.recovery_code WHERE client_id = $1 AND used_at IS NULL`, me.client).Scan(&out.Recovery)
}

// WebAppStart makes the key of a new app. It counts when a code of it was
// right.
func (m *Module) WebAppStart(ctx context.Context, i *program.Institution, in inside.PhoneToken) (out inside.WebApp, err error) {
	me, k, err := m.onWeb(ctx, i, in.Token)
	if err != nil {
		return out, err
	}
	app, err := appOf(ctx, i.Pool, me.client)
	if err != nil {
		return out, err
	}
	if app.app != nil {
		return out, linkedNow
	}
	name := ""
	if err := i.Pool.QueryRow(ctx, `SELECT username FROM devices.access WHERE client_id = $1`, me.client).Scan(&name); err != nil {
		return out, err
	}
	house, err := organisation.Institution(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	if out.Key, err = access.NewAppKey(); err != nil {
		return out, err
	}
	out.Address = access.AppAddress(house.Name, name, out.Key)
	sealed, err := k.Seal(appPlace, me.client.String(), personal.New(out.Key))
	if err != nil {
		return out, err
	}
	_, err = i.Pool.Exec(ctx, `INSERT INTO devices.authenticator (client_id, waiting) VALUES ($1, $2) ON CONFLICT (client_id) DO UPDATE SET waiting = excluded.waiting`, me.client, sealed)
	return out, err
}

// WebAppLink takes the new app and gives the recovery codes, which are shown
// once.
func (m *Module) WebAppLink(ctx context.Context, i *program.Institution, in inside.WebAppStep) (out inside.WebRecovery, err error) {
	me, k, err := m.onWeb(ctx, i, in.Token)
	if err != nil {
		return out, err
	}
	app, err := appOf(ctx, i.Pool, me.client)
	if err != nil {
		return out, err
	}
	switch {
	case app.app != nil:
		return out, linkedNow
	case app.waiting == nil:
		return out, noneLinked
	}
	key, err := k.Open(ctx, appPlace, me.client.String(), app.waiting)
	if err != nil {
		return out, err
	}
	at, right, err := access.CheckAppCode(key.Reveal(), access.Typed(in.Fresh), 0)
	if err != nil {
		return out, err
	}
	if !right {
		return out, noAppCode
	}
	if err := m.proves(ctx, i, k, *me, in.Code); err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, `UPDATE devices.authenticator SET app = waiting, waiting = NULL, step = $2, linked_at = clock_timestamp(), wrong = 0, until = NULL WHERE client_id = $1 AND waiting = $3`, me.client, at, app.waiting)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			return noneLinked
		}
		if out, err = recoveryCodes(ctx, tx, k, me.client); err != nil {
			return err
		}
		return m.appChanged(ctx, tx, k, *me, in.Token, "authenticator app set up")
	})
	return out, err
}

// WebAppUnlink goes back to codes by SMS.
func (m *Module) WebAppUnlink(ctx context.Context, i *program.Institution, in inside.WebAppStep) (out inside.PhoneDone, err error) {
	me, k, err := m.onWeb(ctx, i, in.Token)
	if err != nil {
		return out, err
	}
	app, err := appOf(ctx, i.Pool, me.client)
	if err != nil {
		return out, err
	}
	if app.app == nil {
		return out, noneLinked
	}
	if err := m.proves(ctx, i, k, *me, in.Code); err != nil {
		return out, err
	}
	out.Done = true
	return out, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if err := forgetApp(ctx, tx, me.client); err != nil {
			return err
		}
		return m.appChanged(ctx, tx, k, *me, in.Token, "authenticator app taken away")
	})
}

// WebRecovery makes new recovery codes in place of the old ones.
func (m *Module) WebRecovery(ctx context.Context, i *program.Institution, in inside.WebAppStep) (out inside.WebRecovery, err error) {
	me, k, err := m.onWeb(ctx, i, in.Token)
	if err != nil {
		return out, err
	}
	if err := m.proves(ctx, i, k, *me, in.Code); err != nil {
		return out, err
	}
	return out, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
		if out, err = recoveryCodes(ctx, tx, k, me.client); err != nil {
			return err
		}
		return m.appChanged(ctx, tx, k, *me, in.Token, "new recovery codes")
	})
}

func recoveryCodes(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID) (out inside.WebRecovery, err error) {
	if _, err := tx.Exec(ctx, `DELETE FROM devices.recovery_code WHERE client_id = $1`, client); err != nil {
		return out, err
	}
	for len(out.Codes) < access.RecoveryCodes {
		code, err := access.NewRecoveryCode()
		if err != nil {
			return out, err
		}
		if slices.Contains(out.Codes, code) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO devices.recovery_code (client_id, hash) VALUES ($1, $2)`, client, recoveryHash(k, client, code)); err != nil {
			return out, err
		}
		out.Codes = append(out.Codes, code)
	}
	return out, nil
}

func forgetApp(ctx context.Context, tx pgx.Tx, client uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM devices.authenticator WHERE client_id = $1`, client)
	if err == nil {
		_, err = tx.Exec(ctx, `DELETE FROM devices.recovery_code WHERE client_id = $1`, client)
	}
	return err
}

// appChanged writes the change down, tells the client, and ends every other
// session in online banking.
func (m *Module) appChanged(ctx context.Context, tx pgx.Tx, k *personal.Keys, me registration, token, what string) error {
	c, err := byClient(ctx, tx, me, "devices.own.secret", coreapi.UseChange, what)
	if err != nil {
		return err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: accessRecord, ID: me.client, Office: me.office, New: map[string]any{"what": what, "phone": me.PhoneId}}); err != nil {
		return err
	}
	if err := outOfWeb(ctx, tx, me.client, token); err != nil {
		return err
	}
	_, err = m.Tell(ctx, tx, k, me.client, webChanged, func(string) map[string]string { return map[string]string{} })
	return err
}

// outOfWeb ends the sessions of a client in online banking, but for one.
func outOfWeb(ctx context.Context, tx pgx.Tx, client uuid.UUID, but string) error {
	_, err := tx.Exec(ctx, `UPDATE devices.session s SET ended_at = clock_timestamp() FROM devices.registration r
		WHERE r.id = s.registration_id AND r.client_id = $1 AND s.ended_at IS NULL AND s.token <> $2`+isWeb, client, hashed(but))
	return err
}

// IsWeb says whether who is signed in came with a browser.
func (m *Module) IsWeb(ctx context.Context, i *program.Institution, token string) (bool, error) {
	r, err := session(ctx, i.Pool, token)
	return err == nil && r.web(), err
}
