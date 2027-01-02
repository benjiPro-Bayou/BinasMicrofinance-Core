package access

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

type result string

const (
	signedIn      result = "signed_in"
	wrongPassword result = "wrong_password"
	wrongCode     result = "wrong_code"
	lockedOut     result = "locked"
	refused       result = "refused"
	askedCode     result = "asked_code"
)

// guest is one step of somebody who is not signed in.
type guest struct {
	m    *Module
	i    *program.Institution
	keys *personal.Keys
	r    rules
	v    Visitor
}

// guest checks what counts before anybody says who they are: the network, and
// the wrong tries of the last minute from the same address.
func (m *Module) guest(ctx context.Context, i *program.Institution, v Visitor) (g guest, err error) {
	g = guest{m: m, i: i, v: v}
	if g.r, err = m.rules(ctx, i); err != nil {
		return g, err
	}
	// Field officers are outside. There, only a phone that the office let in
	// gets further than its own registration.
	if !v.Field && !g.r.allows(v.Origin) {
		return g, errNetwork
	}
	if g.keys, err = i.Keys(ctx); err != nil {
		return g, err
	}
	wrong := 0
	// The key starts with the time, so old parts of the table are not read.
	err = i.Pool.QueryRow(ctx, `
		SELECT count(*) FROM (SELECT FROM access.sign_in_try WHERE origin = $1 AND result <> 'signed_in' AND id >= $2 LIMIT $3) x`,
		v.Origin, since(time.Minute), g.r.WrongAMinute).Scan(&wrong)
	if err == nil && wrong >= g.r.WrongAMinute {
		err = errTries
	}
	return g, err
}

// since is the smallest key of that time ago.
func since(ago time.Duration) (id uuid.UUID) {
	ms := time.Now().Add(-ago).UnixMilli()
	for n := range 6 {
		id[n] = byte(ms >> (40 - 8*n))
	}
	id[6], id[8] = 0x70, 0x80
	return id
}

func cleanName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func (g guest) note(ctx context.Context, q database.Querier, user uuid.UUID, r result) error {
	_, err := q.Exec(ctx, `INSERT INTO access.sign_in_try (user_id, origin, device, result) VALUES ($1, $2, $3, $4)`, user, g.v.Origin, g.v.Device, r)
	return err
}

// stranger is a user name that does not exist. It gets the same answers as
// one that does: wrong, and locked after as many tries.
func (g guest) stranger(ctx context.Context, name string, r result, answer error) error {
	hidden := g.keys.SearchValue("access.username", name)
	tries := 0
	if err := g.i.Pool.QueryRow(ctx, `
		SELECT count(*) FROM (SELECT FROM access.sign_in_try
			WHERE unknown = $1 AND id >= $2 AND result IN ('wrong_password', 'wrong_code') LIMIT $3) x`,
		hidden, since(time.Duration(g.r.LockedMinutes)*time.Minute), g.r.Tries).Scan(&tries); err != nil {
		return err
	}
	if tries >= g.r.Tries {
		r, answer = lockedOut, errLocked
	}
	_, err := g.i.Pool.Exec(ctx, `INSERT INTO access.sign_in_try (unknown, origin, device, result) VALUES ($1, $2, $3, $4)`,
		hidden, g.v.Origin, g.v.Device, r)
	return errors.Join(err, answer)
}

// try is one use of a password or code. It is counted before it is looked at,
// so many tries at the same moment do not get more chances.
type try struct{ number, most int }

func countTry(ctx context.Context, q database.Querier, user uuid.UUID, r rules) (try, error) {
	t := try{most: r.Tries}
	err := q.QueryRow(ctx, `
		UPDATE access.proof SET wrong = CASE WHEN locked_until IS NULL THEN wrong + 1 ELSE 1 END,
			locked_until = CASE WHEN locked_until IS NULL AND wrong + 1 >= $2 THEN clock_timestamp() + make_interval(mins => $3) END
		WHERE user_id = $1 AND (locked_until IS NULL OR locked_until <= clock_timestamp()) RETURNING wrong`,
		user, r.Tries, r.LockedMinutes).Scan(&t.number)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errLocked
	}
	return t, err
}

// right takes the try back. After the last step of a sign in all are gone.
func (t try) right(ctx context.Context, q database.Querier, user uuid.UUID, all bool) error {
	_, err := q.Exec(ctx, `
		UPDATE access.proof SET wrong = CASE WHEN $2 THEN 0 ELSE greatest(wrong - 1, 0) END,
			locked_until = CASE WHEN $3 THEN NULL ELSE locked_until END WHERE user_id = $1`, user, all, t.number >= t.most)
	return err
}

// wrong keeps the try, and tells the administrators when it was the last.
func (m *Module) wrong(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r rules, a account, t try) error {
	if t.number < t.most {
		return nil
	}
	return m.alert(ctx, tx, keys, a.ID, userLocked, map[string]string{"user": a.Username, "time": r.moment(time.Now())})
}

func (g guest) wrong(ctx context.Context, a account, t try, r result) error {
	return pgx.BeginFunc(ctx, g.i.Pool, func(tx pgx.Tx) error {
		return errors.Join(g.note(ctx, tx, a.ID, r), g.m.wrong(ctx, tx, g.keys, g.r, a, t))
	})
}

// Opened is what the browser keeps: the token of the session and, once signed
// in, the secret by which this browser is known again.
type Opened struct{ Token, Known string }

// Start checks the password. The answer for a wrong name, a wrong password
// and somebody who has not chosen a password yet is the same and takes the
// same time.
func (m *Module) Start(ctx context.Context, i *program.Institution, v Visitor, in coreapi.PasswordProof) (coreapi.SignInStep, Opened, error) {
	var step coreapi.SignInStep
	g, err := m.guest(ctx, i, v)
	if err != nil {
		return step, Opened{}, err
	}
	name := cleanName(in.Username)
	a, known, err := one(ctx, i.Pool, g.r.today(), `u.username = $2 AND u.kind = 'person'`, name)
	if err != nil {
		return step, Opened{}, err
	}
	if !known {
		if _, err := m.hashing.fits(ctx, g.keys, in.Password, ""); err != nil {
			return step, Opened{}, err
		}
		return step, Opened{}, g.stranger(ctx, name, wrongPassword, errSignIn)
	}
	t, err := countTry(ctx, i.Pool, a.ID, g.r)
	if errors.Is(err, errLocked) {
		err = errors.Join(g.note(ctx, i.Pool, a.ID, lockedOut), err)
	}
	if err != nil {
		return step, Opened{}, err
	}
	fits, err := m.hashing.fits(ctx, g.keys, in.Password, a.Password)
	if err != nil {
		return step, Opened{}, err
	}
	if !fits {
		return step, Opened{}, errors.Join(g.wrong(ctx, a, t, wrongPassword), errSignIn)
	}
	var opened Opened
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
		if err = t.right(ctx, tx, a.ID, false); err != nil {
			return err
		}
		if !a.Works {
			return g.note(ctx, tx, a.ID, refused)
		}
		opened.Token, _, err = startSession(ctx, tx, g.keys, a.ID, v)
		return err
	})
	if err != nil {
		return step, Opened{}, err
	}
	if opened.Token == "" {
		return step, Opened{}, errEnded
	}
	sent, err := m.sendCode(ctx, i, g.keys, a, SignInCode)
	var p httpapi.Problem
	if err != nil && !errors.As(err, &p) {
		return step, Opened{}, err
	}
	// Without an SMS there is still the recovery code.
	return stepOf(coreapi.SessionStepCode, sent), opened, nil
}

func stepOf(s coreapi.SessionStep, sent coreapi.CodeAsked) coreapi.SignInStep {
	by := coreapi.SignInStepBy(sent.By)
	return coreapi.SignInStep{Step: s, By: &by, Phone: sent.Phone, EndsAt: sent.EndsAt, TestCode: sent.TestCode}
}

// sendCode sends a code by SMS, or says that the authenticator app has one.
func (m *Module) sendCode(ctx context.Context, i *program.Institution, keys *personal.Keys, a account, kind string) (coreapi.CodeAsked, error) {
	if a.App != nil && (kind == SignInCode || kind == ConfirmCode) {
		return coreapi.CodeAsked{By: coreapi.CodeAskedByApp}, nil
	}
	asked := coreapi.CodeAsked{By: coreapi.CodeAskedBySms}
	phone, err := keys.Open(ctx, phonePlace, a.ID.String(), a.Phone)
	if err != nil {
		return asked, err
	}
	end := phone.String()
	asked.Phone = &end
	sent, err := SendCode(ctx, m.messages, i, Person{change.User, a.ID}, kind, phone, a.Language)
	switch {
	case errors.Is(err, ErrTooManyCodes):
		return asked, errManyCodes
	case errors.Is(err, messages.ErrNoCode):
		return asked, errNotSent
	case err != nil:
		return asked, err
	}
	asked.EndsAt = &sent.EndsAt
	if sent.TestCode != "" {
		asked.TestCode = &sent.TestCode
	}
	return asked, nil
}

// proved checks a code from any of the three ways and uses it up. then runs
// in the same transaction.
func (m *Module) proved(ctx context.Context, i *program.Institution, keys *personal.Keys, a account, kind, code string, then func(pgx.Tx) error) (bool, error) {
	code = typed(code)
	used := func(sql string, args ...any) (bool, error) {
		fits := false
		err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			done, err := tx.Exec(ctx, sql, args...)
			if fits = err == nil && done.RowsAffected() == 1; !fits {
				return err
			}
			return then(tx)
		})
		return fits, err
	}
	switch {
	case len(code) == 10:
		return used(`UPDATE access.recovery_code SET used_at = clock_timestamp() WHERE user_id = $1 AND hash = $2 AND used_at IS NULL`,
			a.ID, recoveryHash(keys, a.ID, code))
	case len(code) != 6:
		return false, nil
	case a.App != nil:
		key, err := keys.Open(ctx, appPlace, a.ID.String(), a.App)
		if err != nil {
			return false, err
		}
		step, fits, err := checkAppCode(key.Reveal(), code, a.AppStep, time.Now())
		if err != nil || !fits {
			return false, err
		}
		return used(`UPDATE access.proof SET app_step = $2 WHERE user_id = $1 AND app_step < $2`, a.ID, step)
	}
	err := CheckCode(ctx, i, Person{change.User, a.ID}, code, then, kind)
	if errors.Is(err, ErrCodeWrong) || errors.Is(err, ErrCodeStopped) {
		return false, nil
	}
	return err == nil, err
}

func recoveryHash(keys *personal.Keys, user uuid.UUID, code string) []byte {
	return keys.SearchValue("access.recovery_code", user.String()+"\n"+code)
}

// half gives the session and the user between password and code.
func (g guest) half(ctx context.Context) (session, account, error) {
	s, err := readSession(ctx, g.i.Pool, g.keys, g.r, g.v)
	if err != nil {
		return s, account{}, err
	}
	a, known, err := one(ctx, g.i.Pool, g.r.today(), `u.id = $2`, s.User)
	if err == nil && (!known || !a.Works || s.Step != coreapi.SessionStepCode) {
		err = httpapi.ErrNobody
	}
	return s, a, err
}

// CodeAgain sends the code of a sign in once more.
func (m *Module) CodeAgain(ctx context.Context, i *program.Institution, v Visitor) (coreapi.SignInStep, error) {
	g, err := m.guest(ctx, i, v)
	if err != nil {
		return coreapi.SignInStep{}, err
	}
	_, a, err := g.half(ctx)
	if err != nil {
		return coreapi.SignInStep{}, err
	}
	sent, err := m.sendCode(ctx, i, g.keys, a, SignInCode)
	return stepOf(coreapi.SessionStepCode, sent), err
}

// Prove is the second half of the sign in.
func (m *Module) Prove(ctx context.Context, i *program.Institution, v Visitor, code string) (coreapi.SignInStep, Opened, error) {
	var none coreapi.SignInStep
	g, err := m.guest(ctx, i, v)
	if err != nil {
		return none, Opened{}, err
	}
	s, a, err := g.half(ctx)
	if err != nil {
		return none, Opened{}, err
	}
	t, err := countTry(ctx, i.Pool, a.ID, g.r)
	if errors.Is(err, errLocked) {
		err = errors.Join(g.note(ctx, i.Pool, a.ID, lockedOut), err)
	}
	if err != nil {
		return none, Opened{}, err
	}
	opened := Opened{Known: v.Known}
	step := coreapi.SessionStepOpen
	if len(needs(a, g.r)) > 0 {
		step = coreapi.SessionStepSetup
	}
	fits, err := m.proved(ctx, i, g.keys, a, SignInCode, code, func(tx pgx.Tx) error { return g.open(ctx, tx, a, s, t, step, &opened) })
	if err != nil {
		return none, Opened{}, err
	}
	if !fits {
		return none, Opened{}, errors.Join(g.wrong(ctx, a, t, wrongCode), errCode)
	}
	return coreapi.SignInStep{Step: step}, opened, nil
}

func (g guest) open(ctx context.Context, tx pgx.Tx, a account, s session, t try, step coreapi.SessionStep, opened *Opened) error {
	if err := t.right(ctx, tx, a.ID, true); err != nil {
		return err
	}
	if err := g.note(ctx, tx, a.ID, signedIn); err != nil {
		return err
	}
	// The row of the proof is held now, so two sign ins of one user follow
	// each other and the number of sessions is right.
	if _, err := tx.Exec(ctx, `UPDATE access.proof SET signed_in_at = clock_timestamp() WHERE user_id = $1`, a.ID); err != nil {
		return err
	}
	// A new secret: whoever saw the first one has nothing.
	secret, err := newSecret()
	if err != nil {
		return err
	}
	opened.Token = s.ID.String() + "." + secret
	done, err := tx.Exec(ctx, `
		UPDATE access.session SET step = $2, hash = $3, last_at = clock_timestamp(), ends_at = created_at + make_interval(hours => $4)
		WHERE id = $1 AND step = 'code' AND ended_at IS NULL`, s.ID, step, sessionHash(g.keys, s.ID, secret), g.r.LongestHours)
	if err != nil {
		return err
	}
	if done.RowsAffected() != 1 {
		return httpapi.ErrNobody
	}
	if _, err := tx.Exec(ctx, `
		UPDATE access.session SET ended_at = clock_timestamp(), ended_why = 'too_many' WHERE id IN (
			SELECT id FROM access.session WHERE user_id = $1 AND field = $4 AND ended_at IS NULL AND step <> 'code'
				AND ends_at > clock_timestamp() AND last_at > clock_timestamp() - make_interval(mins => $2)
			ORDER BY id DESC OFFSET $3)`, a.ID, g.r.IdleMinutes, g.r.Sessions, g.v.Field); err != nil {
		return err
	}
	return g.device(ctx, tx, a, opened)
}

// device remembers this browser. The first one is where the account was set
// up; every other new one is told.
func (g guest) device(ctx context.Context, tx pgx.Tx, a account, opened *Opened) (err error) {
	if opened.Known == "" {
		if opened.Known, err = newSecret(); err != nil {
			return err
		}
	}
	var before, known bool
	hidden := g.keys.SearchValue("access.known_device", opened.Known)
	if err := tx.QueryRow(ctx, `SELECT count(*) > 0, count(*) FILTER (WHERE hash = $2) > 0 FROM access.known_device WHERE user_id = $1`,
		a.ID, hidden).Scan(&before, &known); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO access.known_device (user_id, hash) VALUES ($1, $2)
		ON CONFLICT (user_id, hash) DO UPDATE SET last_at = clock_timestamp()`, a.ID, hidden); err != nil {
		return err
	}
	if known || !before {
		return nil
	}
	return g.m.tell(ctx, tx, g.keys, a, newDevice, map[string]string{"time": g.r.moment(time.Now())})
}

// needs is what must be done before anything else is open.
func needs(a account, r rules) []coreapi.Need {
	list := []coreapi.Need{}
	if a.PasswordSet == nil || r.Password.EndsAfterDays > 0 && time.Since(*a.PasswordSet) > time.Duration(r.Password.EndsAfterDays)*24*time.Hour {
		list = append(list, coreapi.NeedPassword)
	}
	if a.App == nil && appNeeded(a, r) {
		list = append(list, coreapi.NeedApp)
	}
	if a.RecoveryMade == 0 {
		list = append(list, coreapi.NeedRecoveryCodes)
	}
	return list
}

func appNeeded(a account, r rules) bool {
	return a.NeedsApp || r.AppNeededFor == coreapi.SecurityRulesAppNeededForEverybody ||
		a.Administrator && r.AppNeededFor == coreapi.SecurityRulesAppNeededForAdministrators
}

// newPhoneWaits: a phone number that was just changed cannot open the account
// alone, because a false change is noticed within a day.
const newPhoneWaits = 24 * time.Hour

// Forgotten sends a code for a new password. The answer never says whether
// somebody got one. Who decides about access or approves needs an administrator.
func (m *Module) Forgotten(ctx context.Context, i *program.Institution, v Visitor, name string) (coreapi.CodeAsked, error) {
	answer := coreapi.CodeAsked{By: coreapi.CodeAskedBySms}
	g, err := m.guest(ctx, i, v)
	if err != nil {
		return answer, err
	}
	name = cleanName(name)
	a, known, err := one(ctx, i.Pool, g.r.today(), `u.username = $2 AND u.kind = 'person'`, name)
	if err != nil {
		return answer, err
	}
	if !known {
		_, err := i.Pool.Exec(ctx, `INSERT INTO access.sign_in_try (unknown, origin, device, result) VALUES ($1, $2, $3, $4)`,
			g.keys.SearchValue("access.username", name), v.Origin, v.Device, askedCode)
		return answer, err
	}
	if err := g.note(ctx, i.Pool, a.ID, askedCode); err != nil {
		return answer, err
	}
	if !a.Works || a.Strong || a.locked() || a.PhoneChanged != nil && time.Since(*a.PhoneChanged) < newPhoneWaits {
		return answer, nil
	}
	send := func(ctx context.Context) (coreapi.CodeAsked, error) { return m.sendCode(ctx, i, g.keys, a, ResetCode) }
	if m.messages.ShowsCodes() {
		sent, err := send(ctx)
		var p httpapi.Problem
		if errors.As(err, &p) {
			err = nil
		}
		answer.TestCode = sent.TestCode
		return answer, err
	}
	// The answer does not wait for the SMS company: its time would tell.
	m.sending.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		_, _ = send(ctx) // a code that was not sent is in the delivery report
	})
	return answer, nil
}

// Choose sets a password with a code: the first one of somebody new, or one
// after a reset. It does not sign in; the second proof is still asked there.
func (m *Module) Choose(ctx context.Context, i *program.Institution, v Visitor, in coreapi.NewPassword) error {
	g, err := m.guest(ctx, i, v)
	if err != nil {
		return err
	}
	name := cleanName(in.Username)
	institution, err := organisation.Institution(ctx, i.Pool)
	if err != nil {
		return err
	}
	if err := checkPassword(g.r.Password, in.Password, name, institution.Name); err != nil {
		return err
	}
	a, known, err := one(ctx, i.Pool, g.r.today(), `u.username = $2 AND u.kind = 'person'`, name)
	if err != nil {
		return err
	}
	if !known {
		return g.stranger(ctx, name, wrongCode, errCode)
	}
	t, err := countTry(ctx, i.Pool, a.ID, g.r)
	if errors.Is(err, errLocked) {
		err = errors.Join(g.note(ctx, i.Pool, a.ID, lockedOut), err)
	}
	if err != nil {
		return err
	}
	if !a.Works {
		return errors.Join(g.wrong(ctx, a, t, wrongCode), errCode)
	}
	actor := change.Actor{Kind: change.User, ID: a.ID, Origin: v.Origin}
	err = CheckCode(ctx, i, Person{change.User, a.ID}, typed(in.Code), func(tx pgx.Tx) error {
		if err := t.right(ctx, tx, a.ID, true); err != nil {
			return err
		}
		return m.setPassword(ctx, tx, g.keys, g.r, a, actor, "access.password.choose", in.Password, uuid.Nil)
	}, ResetCode, FirstCode)
	var p httpapi.Problem
	if errors.As(err, &p) { // the code was right, the password not good enough
		return errors.Join(p, t.right(ctx, i.Pool, a.ID, false))
	}
	if errors.Is(err, ErrCodeWrong) || errors.Is(err, ErrCodeStopped) {
		return errors.Join(g.wrong(ctx, a, t, wrongCode), errCode)
	}
	return err
}

// own records a change that somebody makes to the own account.
func own(ctx context.Context, tx pgx.Tx, a account, actor change.Actor, name string, what map[string]any) error {
	date, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return err
	}
	c, err := change.Direct(ctx, tx, actionName(name), actor, date, change.OwnAccount)
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.user_account", ID: a.ID, Office: a.Office, New: what})
}

// setPassword checks and saves a new password and ends every other session.
func (m *Module) setPassword(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r rules, a account, actor change.Actor, name, password string, stays uuid.UUID) error {
	if err := checkPassword(r.Password, password, a.Username, a.FirstName, a.LastName); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT password FROM access.old_password WHERE user_id = $1 ORDER BY set_at DESC LIMIT $2`, a.ID, r.Password.NotLast)
	if err != nil {
		return err
	}
	before, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if a.Password != "" {
		before = slices.Insert(before, 0, a.Password)
	}
	for _, old := range before[:min(len(before), r.Password.NotLast)] {
		if same, err := m.hashing.fits(ctx, keys, password, old); err != nil {
			return err
		} else if same {
			return httpapi.Wrong("password", "password_used", "you used this password before")
		}
	}
	hidden, err := m.hashing.make(ctx, keys, password)
	if err != nil {
		return err
	}
	if err := keepOld(ctx, tx, a.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE access.proof SET password = $2, password_set_at = clock_timestamp() WHERE user_id = $1`, a.ID, hidden); err != nil {
		return err
	}
	if err := endSessions(ctx, tx, a.ID, stays, "password"); err != nil {
		return err
	}
	if err := own(ctx, tx, a, actor, name, map[string]any{"changed": "password"}); err != nil {
		return err
	}
	if len(before) == 0 {
		return nil // the first password is no surprise
	}
	return m.tell(ctx, tx, keys, a, passwordChanged, map[string]string{"time": r.moment(time.Now())})
}

// keepOld remembers the password for the rule that it must be a new one. The
// longest such rule is 20.
func keepOld(ctx context.Context, tx pgx.Tx, user uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO access.old_password (user_id, set_at, password)
		SELECT user_id, password_set_at, password FROM access.proof WHERE user_id = $1 AND password IS NOT NULL`, user); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM access.old_password WHERE user_id = $1 AND set_at NOT IN (
			SELECT set_at FROM access.old_password WHERE user_id = $1 ORDER BY set_at DESC LIMIT 20)`, user)
	return err
}
