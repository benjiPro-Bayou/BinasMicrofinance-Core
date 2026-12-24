// Package access decides who somebody is and what they may do. It starts with
// the one-time codes; users and the sign in come with piece 1F.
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
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

const (
	codeLives    = 5 * time.Minute
	codesPerHour = 6 // for one person; each one costs money
	wrongTries   = 5
)

// SignInCode is the message with the code of a sign in.
const SignInCode = "access.sign_in_code"

// Messages are the messages of this module with their first texts.
func Messages() []messages.Kind {
	security := func(kind, name, title, body string) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Security", Class: inside.SecurityClass,
			Fields: []messages.Field{{Name: "time", Text: "Day and time", Sample: "24 Dec 2026, 09:41"}},
			First:  []string{inside.SMS}, Second: inside.Email, SecondAfter: 120, Title: title, Body: body}
	}
	return []messages.Kind{
		{Kind: SignInCode, Name: "Sign in code", Group: "Sign in", Class: inside.CodeClass,
			Fields: []messages.Field{{Name: "code", Text: "The code of 6 digits", Sample: "482913"}},
			First:  []string{inside.SMS}, Second: inside.SMSSecond, SecondAfter: 30, Title: "Sign in code",
			Body: "[code] is your code to sign in. It ends after 5 minutes. Never tell it to anybody, also not to our staff."},
		security("access.new_device", "New phone or browser used", "New sign in",
			"Your account was used on a new phone or browser on [time]. Not you? Tell your administrator at once."),
		security("access.password_changed", "Password, code or PIN changed", "Your password was changed",
			"Your password, code app or PIN was changed on [time]. Not you? Tell your administrator at once."),
		security("access.phone_changed", "Registered phone changed", "Your phone number was changed",
			"The phone number for your sign in codes was changed on [time]. Not you? Tell your administrator at once."),
	}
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

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// hold keeps two requests of the same person from running together.
func hold(ctx context.Context, tx pgx.Tx, who Person) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 7310020))`, string(who.Kind)+who.ID.String())
	return err
}

// add ends every code before it and saves a new one.
func add(ctx context.Context, tx pgx.Tx, keys *personal.Keys, who Person, kind string, message uuid.UUID) (code string, id uuid.UUID, ends time.Time, err error) {
	recent := 0
	// A code that no company took cost nothing. When SMS is down for a while,
	// people must not be locked out for an hour as well.
	if err = tx.QueryRow(ctx, `
		SELECT count(*) FROM access.code WHERE subject_kind = $1 AND subject_id = $2
			AND created_at > clock_timestamp() - interval '1 hour' AND state <> 'not_sent'`,
		who.Kind, who.ID).Scan(&recent); err != nil {
		return
	}
	if recent >= codesPerHour {
		err = ErrTooManyCodes
		return
	}
	if _, err = tx.Exec(ctx, `
		UPDATE access.code SET state = 'replaced' WHERE subject_kind = $1 AND subject_id = $2 AND state = 'open'`, who.Kind, who.ID); err != nil {
		return
	}
	if code, err = newCode(); err != nil {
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
		id, message, who.Kind, who.ID, kind, hash(keys, id, code), codeLives).Scan(&ends)
	return
}

// SendCode makes a new code and sends it to the registered phone. Every code
// before it stops working.
func SendCode(ctx context.Context, m *messages.Module, i *program.Institution, who Person, kind string, phone personal.Text, language string) (SentCode, error) {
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
	sent.TestCode, err = m.SendCode(ctx, i, inside.Code{ID: sent.ID, Kind: kind, Language: language,
		Phone: phone.Reveal(), Code: code, EndsAt: sent.EndsAt})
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
// wrong tries it is over.
func CheckCode(ctx context.Context, i *program.Institution, who Person, kind, code string) error {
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
			WHERE subject_kind = $1 AND subject_id = $2 AND kind = $3 AND state = 'open' AND ends_at > clock_timestamp()
			FOR UPDATE`, who.Kind, who.ID, kind).Scan(&id, &saved, &wrong)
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
		return err
	})
	return errors.Join(err, answer)
}
