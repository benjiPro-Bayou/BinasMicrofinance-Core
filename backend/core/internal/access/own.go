package access

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

func actionName(n string) action.Name { return action.Name(n) }

func (m *Module) Me(ctx context.Context, i *program.Institution) (coreapi.Me, error) {
	var out coreapi.Me
	me, err := Asks(ctx)
	if err != nil {
		return out, err
	}
	to, err := me.To(ctx, i)
	if err != nil {
		return out, err
	}
	offices, err := organisation.OfficeNames(ctx, i.Pool, []uuid.UUID{me.Office})
	if err != nil {
		return out, err
	}
	unread, err := messages.Unread(ctx, i.Pool, me.ID)
	if err != nil {
		return out, err
	}
	rights, exports, err := m.allRights(ctx, i.Pool, me)
	if err != nil {
		return out, err
	}
	names, err := roleNames(ctx, i.Pool, me.rules.today(), []uuid.UUID{me.ID})
	if err != nil {
		return out, err
	}
	appIs := appNeeded(me.account, me.rules)
	out = coreapi.Me{Id: me.ID, Username: me.Username, Name: me.name(), Office: coreapi.Named{Id: me.Office, Name: offices[me.Office]},
		Email: me.Email, Phone: to.Phone.String(), Administrator: me.Administrator, Roles: append([]string{}, names[me.ID]...), Rights: rights, Exports: exports, Step: me.session.Step, Needs: []coreapi.Need{},
		AppLinkedAt: me.AppLinked, AppNeeded: &appIs, RecoveryLeft: me.Left, IdleMinutes: me.rules.IdleMinutes, Unread: unread,
		PasswordRules: me.rules.Password}
	if me.session.Step == coreapi.SessionStepSetup {
		out.Needs = needs(me.account, me.rules)
	}
	if me.PasswordSet != nil {
		out.PasswordSetAt = *me.PasswordSet
		if days := me.rules.Password.EndsAfterDays; days > 0 {
			ends, err := day.Parse(me.PasswordSet.In(me.rules.zone).AddDate(0, 0, days).Format(time.DateOnly))
			if err != nil {
				return out, err
			}
			out.PasswordEndsOn = &ends
		}
	}
	// The try before the one of this session.
	tries, err := tries(ctx, i.Pool, me.ID, 1, `AND result IN ('signed_in', 'wrong_password', 'wrong_code') AND at < $3`, me.session.CreatedAt)
	if err == nil && len(tries) == 1 {
		out.Before = &tries[0]
	}
	return out, err
}

func (m *Module) SignOut(ctx context.Context, i *program.Institution) error {
	me, err := Asks(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE access.session SET ended_at = clock_timestamp(), ended_why = 'signed_out' WHERE id = $1 AND ended_at IS NULL`, me.session.ID); err != nil {
			return err
		}
		return live.Tell(ctx, tx, me.ID, "session") // other open pages of this browser
	})
}

// OwnCode sends a code for a change of the own account.
func (m *Module) OwnCode(ctx context.Context, i *program.Institution) (coreapi.CodeAsked, error) {
	me, err := Asks(ctx)
	if err != nil {
		return coreapi.CodeAsked{}, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return coreapi.CodeAsked{}, err
	}
	return m.sendCode(ctx, i, keys, me.account, ConfirmCode)
}

// change runs one change of the own account. Whoever is signed in must prove
// again with a code who they are, because a computer is left open now and
// then. During the setup the code of the sign in was just given.
func (m *Module) change(ctx context.Context, i *program.Institution, code *string, password string, do func(pgx.Tx, *personal.Keys, Me) error) error {
	me, err := Asks(ctx)
	if err != nil {
		return err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	all := func(tx pgx.Tx) error {
		if err := do(tx, keys, me); err != nil {
			return err
		}
		return finishSetup(ctx, tx, me)
	}
	setup := me.session.Step == coreapi.SessionStepSetup
	if setup && password == "" {
		return pgx.BeginFunc(ctx, i.Pool, all)
	}
	t, err := countTry(ctx, i.Pool, me.ID, me.rules)
	if err != nil {
		return err
	}
	answer := errCode
	fits := true
	if password != "" {
		answer.Code, answer.Field, answer.Message = "old_password_wrong", "old", "this is not your password"
		if fits, err = m.hashing.fits(ctx, keys, password, me.Password); err != nil {
			return err
		}
	}
	and := func(tx pgx.Tx) error { return errors.Join(t.right(ctx, tx, me.ID, false), all(tx)) }
	switch {
	case !fits:
	case setup:
		err = pgx.BeginFunc(ctx, i.Pool, and)
	default:
		answer = errCode
		given := ""
		if code != nil {
			given = *code
		}
		fits, err = m.proved(ctx, i, keys, me.account, ConfirmCode, given, and)
	}
	if err != nil {
		// The proof was right; only the change was refused.
		return errors.Join(err, t.right(ctx, i.Pool, me.ID, false))
	}
	if fits {
		return nil
	}
	return errors.Join(pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if t.number >= t.most {
			if err := endSessions(ctx, tx, me.ID, uuid.Nil, "password"); err != nil {
				return err
			}
		}
		return m.wrong(ctx, tx, keys, me.rules, me.account, t)
	}), answer)
}

// finishSetup opens the session when nothing is missing any more.
func finishSetup(ctx context.Context, tx pgx.Tx, me Me) error {
	if me.session.Step != coreapi.SessionStepSetup {
		return nil
	}
	a, _, err := one(ctx, tx, me.rules.today(), `u.id = $2`, me.ID)
	if err != nil || len(needs(a, me.rules)) > 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE access.session SET step = 'open' WHERE id = $1 AND ended_at IS NULL`, me.session.ID)
	return err
}

func (m *Module) ChangePassword(ctx context.Context, i *program.Institution, in coreapi.OwnPassword) error {
	return m.change(ctx, i, in.Code, in.Old, func(tx pgx.Tx, keys *personal.Keys, me Me) error {
		return m.setPassword(ctx, tx, keys, me.rules, me.account, me.actor(), "access.own.change_password", in.Password, me.session.ID)
	})
}

// StartApp makes a key that waits until one code of it was typed.
func (m *Module) StartApp(ctx context.Context, i *program.Institution) (coreapi.AppKey, error) {
	var out coreapi.AppKey
	me, err := Asks(ctx)
	if err != nil {
		return out, err
	}
	if me.App != nil {
		return out, problem(http.StatusConflict, "app_linked", "an app is linked already; unlink it first")
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	institution, err := organisation.Institution(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	key, sealed, err := sealedAppKey(keys, me.ID)
	if err != nil {
		return out, err
	}
	out = coreapi.AppKey{Key: key, Address: appAddress(institution.Name, me.Username, key)}
	_, err = i.Pool.Exec(ctx, `UPDATE access.proof SET app_waiting = $2 WHERE user_id = $1`, me.ID, sealed)
	return out, err
}

func sealedAppKey(keys *personal.Keys, user uuid.UUID) (string, []byte, error) {
	key, err := newAppKey()
	if err != nil {
		return "", nil, err
	}
	sealed, err := keys.Seal(appPlace, user.String(), personal.New(key))
	return key, sealed, err
}

func (m *Module) LinkApp(ctx context.Context, i *program.Institution, in coreapi.AppProof) error {
	return m.change(ctx, i, in.Code, "", func(tx pgx.Tx, keys *personal.Keys, me Me) error {
		wrong := errCode
		wrong.Field, wrong.Code = "app_code", "app_code_wrong"
		if me.AppWaiting == nil {
			return wrong
		}
		key, err := keys.Open(ctx, appPlace, me.ID.String(), me.AppWaiting)
		if err != nil {
			return err
		}
		step, fits, err := checkAppCode(key.Reveal(), in.AppCode, 0, time.Now())
		if err != nil {
			return err
		}
		if !fits {
			return wrong
		}
		if _, err := tx.Exec(ctx, `
			UPDATE access.proof SET app = app_waiting, app_waiting = NULL, app_linked_at = clock_timestamp(), app_step = $2
			WHERE user_id = $1`, me.ID, step); err != nil {
			return err
		}
		return m.appChanged(ctx, tx, keys, me, "access.own.link_app", "app linked")
	})
}

func (m *Module) appChanged(ctx context.Context, tx pgx.Tx, keys *personal.Keys, me Me, name, what string) error {
	if err := endSessions(ctx, tx, me.ID, me.session.ID, "app"); err != nil {
		return err
	}
	if err := own(ctx, tx, me.account, me.actor(), name, map[string]any{"changed": what}); err != nil {
		return err
	}
	return m.tell(ctx, tx, keys, me.account, passwordChanged, map[string]string{"time": me.rules.moment(time.Now())})
}

func (m *Module) UnlinkApp(ctx context.Context, i *program.Institution, code string) error {
	return m.change(ctx, i, &code, "", func(tx pgx.Tx, keys *personal.Keys, me Me) error {
		if me.App == nil {
			return problem(http.StatusConflict, "app_not_linked", "no app is linked")
		}
		if appNeeded(me.account, me.rules) {
			return problem(http.StatusConflict, "app_needed", "a rule of your institution needs the app")
		}
		if _, err := tx.Exec(ctx, `UPDATE access.proof SET app = NULL, app_waiting = NULL, app_linked_at = NULL WHERE user_id = $1`, me.ID); err != nil {
			return err
		}
		return m.appChanged(ctx, tx, keys, me, "access.own.unlink_app", "app unlinked")
	})
}

const recoveryCodes = 10

func (m *Module) MakeRecoveryCodes(ctx context.Context, i *program.Institution, in coreapi.Proof) (coreapi.RecoveryCodes, error) {
	var out coreapi.RecoveryCodes
	err := m.change(ctx, i, in.Code, "", func(tx pgx.Tx, keys *personal.Keys, me Me) error {
		out.Codes = nil
		if _, err := tx.Exec(ctx, `DELETE FROM access.recovery_code WHERE user_id = $1`, me.ID); err != nil {
			return err
		}
		for range recoveryCodes {
			code, err := newRecoveryCode()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO access.recovery_code (user_id, hash) VALUES ($1, $2)`,
				me.ID, recoveryHash(keys, me.ID, typed(code))); err != nil {
				return err
			}
			out.Codes = append(out.Codes, code)
		}
		return own(ctx, tx, me.account, me.actor(), "access.own.make_recovery_codes", map[string]any{"changed": "recovery codes"})
	})
	return out, err
}

func Notices(ctx context.Context, i *program.Institution, after *string) (coreapi.NoticeList, error) {
	me, err := Asks(ctx)
	if err != nil {
		return coreapi.NoticeList{}, err
	}
	return messages.Notices(ctx, i.Pool, me.ID, after)
}

func ReadNotices(ctx context.Context, i *program.Institution) error {
	me, err := Asks(ctx)
	if err != nil {
		return err
	}
	return messages.ReadNotices(ctx, i.Pool, me.ID)
}
