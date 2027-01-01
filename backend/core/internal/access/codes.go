package access

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

const (
	codesPerHour = 6 // for one person and kind, without those that were used; each one costs money
	wrongTries   = 5
)

// The kinds of codes, which are also the kinds of their messages.
const (
	SignInCode  = "access.sign_in_code"
	ConfirmCode = "access.confirm_code"
	ResetCode   = "access.reset_code" // the person asked for it
	FirstCode   = "access.first_code" // an administrator did, for somebody new or after a reset

	// Clients in the app.
	JoinCode     = "access.join_code"
	NewPhoneCode = "access.new_phone_code"
	ForgotCode   = "access.forgot_code"
	// AliasCode proves that a phone or an email belongs to a client.
	AliasCode = "access.alias_code"
	// Clients in online banking: to sign in, and for each payment to somebody
	// else or a change.
	WebCode    = "access.web_code"
	WebPayCode = "access.web_pay_code"
)

// form gives the length and the life of a code. One that opens the choice of
// a password needs no password beside it, so it is longer.
func form(ctx context.Context, q database.Querier, kind string) (digits int, lives time.Duration, err error) {
	switch kind {
	case SignInCode, ConfirmCode, JoinCode, NewPhoneCode, ForgotCode, AliasCode, WebCode, WebPayCode:
		return 6, 5 * time.Minute, nil
	case ResetCode, FirstCode:
		r, err := readRules(ctx, q)
		if kind == ResetCode {
			return 8, time.Duration(r.Password.OwnCodeMinutes) * time.Minute, err
		}
		return 8, time.Duration(r.Password.GivenCodeHours) * time.Hour, err
	}
	return 0, 0, fmt.Errorf("access: %q is not a code", kind)
}

// Person is who a code is for.
type Person struct {
	Kind change.ActorKind // user or client
	ID   uuid.UUID
}

// SentCode is a code on its way.
type SentCode struct {
	ID     uuid.UUID
	EndsAt time.Time
	// TestCode is the code itself. It is filled only in a test copy whose test
	// sender is switched on.
	TestCode string
}

var (
	// ErrTooManyCodes: this person asked too often within an hour.
	ErrTooManyCodes = errors.New("access: too many codes in one hour")
	// ErrCodeWrong: the code is wrong, old or used. Nothing says which.
	ErrCodeWrong = errors.New("access: this code is not right")
	// ErrCodeStopped: the last wrong try that one code allows. The sign in
	// locks the person then.
	ErrCodeStopped = errors.New("access: too many wrong codes")
)

func hash(keys *personal.Keys, id uuid.UUID, code string) []byte {
	return keys.SearchValue("access.code", id.String()+"\n"+code)
}

func newCode(digits int) (string, error) {
	most := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
	n, err := rand.Int(rand.Reader, most)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", digits, n.Int64()), nil
}

// hold keeps two requests of the same person from running together.
func hold(ctx context.Context, tx pgx.Tx, who Person) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 7310020))`, string(who.Kind)+who.ID.String())
	return err
}

// add ends every code of this kind before it and saves a new one. Kinds are
// apart, so nobody can end the code of a sign in by asking for a new password.
func add(ctx context.Context, tx pgx.Tx, keys *personal.Keys, who Person, kind string, message uuid.UUID) (code string, id uuid.UUID, ends time.Time, err error) {
	digits, lives, err := form(ctx, tx, kind)
	if err != nil {
		return
	}
	recent := 0
	// A code that no company took cost nothing. When SMS is down for a while,
	// people must not be locked out for an hour as well. A code that was used
	// went to the right phone, so whoever signs in often is not held up.
	if err = tx.QueryRow(ctx, `
		SELECT count(*) FROM access.code WHERE subject_kind = $1 AND subject_id = $2 AND kind = $3
			AND created_at > clock_timestamp() - interval '1 hour' AND state NOT IN ('not_sent', 'used')`,
		who.Kind, who.ID, kind).Scan(&recent); err != nil {
		return
	}
	if recent >= codesPerHour {
		err = ErrTooManyCodes
		return
	}
	if _, err = tx.Exec(ctx, `
		UPDATE access.code SET state = 'replaced' WHERE subject_kind = $1 AND subject_id = $2 AND kind = $3 AND state = 'open'`,
		who.Kind, who.ID, kind); err != nil {
		return
	}
	if code, err = newCode(digits); err != nil {
		return
	}
	if id, err = uuid.NewV7(); err != nil {
		return
	}
	if message == uuid.Nil {
		message = id
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO access.code (id, message_id, subject_kind, subject_id, kind, hash, ends_at)
		VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp() + $7::interval) RETURNING ends_at`,
		id, message, who.Kind, who.ID, kind, hash(keys, id, code), lives).Scan(&ends)
	return
}

// SendCode makes a new code and sends it to the registered phone. Every code
// before it stops working.
func SendCode(ctx context.Context, m *messages.Module, i *program.Institution, who Person, kind string, phone personal.Text, language string) (SentCode, error) {
	return sendCode(ctx, m, i, who, kind, inside.Code{Phone: phone.Reveal(), Language: language})
}

// SendCodeByEmail does the same for an email address that is to be proved.
func SendCodeByEmail(ctx context.Context, m *messages.Module, i *program.Institution, who Person, kind string, email personal.Text, language string) (SentCode, error) {
	return sendCode(ctx, m, i, who, kind, inside.Code{Email: email.Reveal(), Language: language})
}

func sendCode(ctx context.Context, m *messages.Module, i *program.Institution, who Person, kind string, to inside.Code) (SentCode, error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return SentCode{}, err
	}
	var code string
	var sent SentCode
	if err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
		if err = hold(ctx, tx, who); err != nil {
			return err
		}
		code, sent.ID, sent.EndsAt, err = add(ctx, tx, keys, who, kind, uuid.Nil)
		return err
	}); err != nil {
		return SentCode{}, err
	}
	to.ID, to.Kind, to.Code, to.EndsAt = sent.ID, kind, code, sent.EndsAt
	sent.TestCode, err = m.SendCode(ctx, i, to)
	if errors.Is(err, messages.ErrNoCode) {
		_, stop := i.Pool.Exec(ctx, `UPDATE access.code SET state = 'not_sent' WHERE id = $1 AND state = 'open'`, sent.ID)
		return SentCode{}, errors.Join(err, stop)
	}
	return sent, err
}

// CodeAgain gives a new code for the second SMS company, when the message was
// not delivered in time. A person who signed in meanwhile needs none.
func CodeAgain(ctx context.Context, i *program.Institution, message uuid.UUID) (inside.NewCode, error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return inside.NewCode{}, err
	}
	var fresh inside.NewCode
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var who Person
		var kind string
		err := tx.QueryRow(ctx, `SELECT subject_kind, subject_id, kind FROM access.code WHERE message_id = $1 LIMIT 1`, message).
			Scan(&who.Kind, &who.ID, &kind)
		if err != nil {
			return err
		}
		if err := hold(ctx, tx, who); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM access.code WHERE message_id = $1 AND state = 'open' AND ends_at > clock_timestamp())`, message).
			Scan(&fresh.Needed); err != nil || !fresh.Needed {
			return err
		}
		fresh.Code, _, fresh.EndsAt, err = add(ctx, tx, keys, who, kind, message)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrTooManyCodes) {
		return inside.NewCode{}, nil
	}
	return fresh, err
}

// CheckCode uses a code up. Only the newest one counts, once, and after five
// wrong tries it is over. What the code allows runs in the same transaction:
// when that is refused, the code still works for the next try.
func CheckCode(ctx context.Context, i *program.Institution, who Person, code string, then func(pgx.Tx) error, kinds ...string) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	var answer error
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var id uuid.UUID
		var saved []byte
		var wrong int
		err := tx.QueryRow(ctx, `
			SELECT id, hash, wrong FROM access.code
			WHERE subject_kind = $1 AND subject_id = $2 AND kind = ANY($3) AND state = 'open' AND ends_at > clock_timestamp()
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, who.Kind, who.ID, kinds).Scan(&id, &saved, &wrong)
		if errors.Is(err, pgx.ErrNoRows) {
			answer = ErrCodeWrong
			return nil
		}
		if err != nil {
			return err
		}
		state := "used"
		if subtle.ConstantTimeCompare(saved, hash(keys, id, code)) != 1 {
			wrong++
			state, answer = "open", ErrCodeWrong
			if wrong == wrongTries {
				state, answer = "stopped", ErrCodeStopped
			}
		}
		// A wrong try is saved too, so the error is given back outside.
		_, err = tx.Exec(ctx, `UPDATE access.code SET state = $2, wrong = $3 WHERE id = $1`, id, state, wrong)
		if err != nil || state != "used" {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE access.code SET state = 'replaced'
			WHERE subject_kind = $1 AND subject_id = $2 AND kind = ANY($3) AND state = 'open'`, who.Kind, who.ID, kinds); err != nil {
			return err
		}
		if then == nil {
			return nil
		}
		return then(tx)
	})
	return errors.Join(err, answer)
}
