// Package change runs every change of data. One call is one transaction, and
// the same request sent again gives the first answer and does nothing twice.
package change

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

type ActorKind string

const (
	User    ActorKind = "user"
	Client  ActorKind = "client"
	Program ActorKind = "program"
	System  ActorKind = "system"
)

// Actor is who asks for the change.
type Actor struct {
	Kind ActorKind
	ID   uuid.UUID
	// Origin is the network address or phone it came from, for the audit trail.
	Origin string
}

// Reasons for a change without an approval. The database holds the same list.
const (
	Installation = "installation"
	ServerWork   = "server_work"
	OwnAccount   = "own_account"
	// ApprovalStep: to ask, to answer and to take back, and work that is
	// itself the look of a second person.
	ApprovalStep = "approval_step"
	// StopFirst: something dangerous was stopped at once and is checked now.
	StopFirst = "stop_first"
	// SmallAmount: cash at the counter up to the amount that the back office
	// set. It is asked for this before anybody else is.
	SmallAmount = "small_amount"
)

// Approval names the approval, or the reason why there is none. Exactly one of
// the two is set; the database refuses anything else.
type Approval struct {
	ID       uuid.UUID
	NoReason string
}

type Request struct {
	// Number is a UUID of version 7, made by the sender before the first try.
	// It stays the same for every further try of the same thing.
	Number   uuid.UUID
	Action   action.Name
	Kind     action.Kind
	Actor    Actor
	Approval Approval
	// Content is everything that was asked, byte for byte. The same number with
	// other content is an error of the sender and is refused.
	Content []byte
	// Note is what the maker tells the checker. Corrects names the request
	// that was sent back and is replaced by this one.
	Note     string
	Corrects uuid.UUID
}

// Record is the saved change. Rows that the change writes refer to its ID.
type Record struct {
	ID           uuid.UUID
	Action       action.Name
	Actor        Actor
	BusinessDate day.Date
	amount       *decimal.Decimal
	asked        *uuid.UUID
	served       *uuid.UUID
	trial        bool
	alone, small *bool
}

// Trial says that this change is only tried and then undone, so that a second
// person can look at it. What depends on the moment, such as the next free
// number, is not used up and not shown.
func (c Record) Trial() bool { return c.trial }

// AskedOf names the office that looks at this change, when it is another one
// than the office of the record: a client who moves is taken over by the
// manager of the new branch.
func (c Record) AskedOf(office uuid.UUID) {
	if c.asked != nil {
		*c.asked = office
	}
}

// ServedAt names the office where somebody works for a client. The rights of the
// maker count there, and a second person there looks at it, also when the
// client belongs to another branch.
func (c Record) ServedAt(office uuid.UUID) {
	c.AskedOf(office)
	if c.served != nil {
		*c.served = office
	}
}

// Served is what ServedAt was told, or nothing.
func (c Record) Served() uuid.UUID {
	if c.served == nil {
		return uuid.Nil
	}
	return *c.served
}

// ErrNotSmall says that a second person has to look at a change.
var ErrNotSmall = errors.New("change: this needs a second person")

// Small says whether the change is small enough to be done without a second
// person. Its error ends the try, and the same request is sent for approval.
// When a second person approved it, or is asked now, nothing depends on it.
func (c Record) Small(is bool) error {
	if c.alone == nil || !*c.alone {
		return nil
	}
	if !is {
		return ErrNotSmall
	}
	*c.small = true
	return nil
}

// Alone says that nobody else looks at this change.
func (c Record) Alone() bool { return c.alone != nil && *c.alone }

// Asked is what AskedOf was told, or nothing.
func (c Record) Asked() uuid.UUID {
	if c.asked == nil {
		return uuid.Nil
	}
	return *c.asked
}

// Unvalued is told to Moves when nobody can say the amount in the base
// currency yet. It is above every limit, so the strictest rule counts.
var Unvalued = decimal.New(1, 17)

// Moves says how much money the change moves, in the base currency. The rules
// for checkers count from amounts.
func (c Record) Moves(amount decimal.Decimal) {
	if c.amount != nil {
		*c.amount = amount
	}
}

// Amount is what Moves was told, or zero.
func (c Record) Amount() decimal.Decimal {
	if c.amount == nil {
		return decimal.Zero
	}
	return *c.amount
}

// Answer is kept to be given again. It must not hold personal data.
type Answer struct {
	Status int
	Body   []byte
}

var (
	ErrNumberMissing = errors.New("change: the request number is missing")
	ErrNumberForm    = errors.New("change: the request number must be a UUID of version 7")
	ErrNumberTime    = errors.New("change: the time in the request number is too old or in the future")
	ErrNumberReused  = errors.New("change: this request number was already used for something else")
	ErrBusy          = errors.New("change: another request is using the same data, try again")
)

// A number is accepted for this long. The database keeps the answers for
// longer, so a number that is still accepted always finds its answer.
const (
	oldestNumber = 35 * 24 * time.Hour
	newestNumber = 24 * time.Hour // the clock of a phone can be ahead
)

func checkNumber(n uuid.UUID, now time.Time) error {
	if n == uuid.Nil {
		return ErrNumberMissing
	}
	if n.Version() != 7 || n.Variant() != uuid.RFC4122 {
		return ErrNumberForm
	}
	made := time.UnixMilli(int64(binary.BigEndian.Uint64(n[:8]) >> 16))
	if made.Before(now.Add(-oldestNumber)) || made.After(now.Add(newestNumber)) {
		return ErrNumberTime
	}
	return nil
}

// BusinessDate reads the business date and keeps it from moving until the
// transaction ends.
type BusinessDate func(ctx context.Context, tx pgx.Tx) (day.Date, error)

// Runner holds what a change needs from the rest of the program.
type Runner struct {
	BusinessDate BusinessDate
	// Fingerprint recognises the content of a request. It is made with a
	// secret key: a plain hash of a short form with a phone number could be
	// guessed from a copy of the database.
	Fingerprint func(content []byte) []byte
	// MoneyAllowed is asked before each money movement (rule R33).
	MoneyAllowed func() error
}

// Do runs work once for each request number. An error in work undoes
// everything, and the same number can then be tried again. The second result
// is true when the answer comes from an earlier try.
func (r Runner) Do(ctx context.Context, pool *pgxpool.Pool, q Request,
	work func(ctx context.Context, tx pgx.Tx, c Record) (Answer, error)) (Answer, bool, error) {

	if err := checkNumber(q.Number, time.Now()); err != nil {
		return Answer{}, false, err
	}
	if q.Kind != action.Change && q.Kind != action.Money {
		return Answer{}, false, fmt.Errorf("change: %s has the kind %q", q.Action, q.Kind)
	}
	if q.Kind == action.Money {
		if err := r.MoneyAllowed(); err != nil {
			return Answer{}, false, err
		}
	}
	fingerprint := r.Fingerprint(append([]byte(q.Action+"\n"), q.Content...))

	var answer Answer
	repeated := false
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// When the same request is running at this moment, this line waits for
		// it. If that one is saved, no row is added here; if it failed, this
		// one goes on.
		added, err := tx.Exec(ctx, `
			INSERT INTO platform.request (number, actor_kind, actor_id, fingerprint)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
			q.Number, q.Actor.Kind, q.Actor.ID, fingerprint)
		if err != nil {
			return err
		}
		if added.RowsAffected() == 0 {
			repeated = true
			answer, err = earlier(ctx, tx, q, fingerprint)
			return err
		}
		date, err := r.BusinessDate(ctx, tx)
		if err != nil {
			return fmt.Errorf("business date: %w", err)
		}
		record := Record{Action: q.Action, Actor: q.Actor, BusinessDate: date, amount: new(decimal.Decimal), asked: new(uuid.UUID), served: new(uuid.UUID),
			alone: new(q.Approval.NoReason == SmallAmount), small: new(bool)}
		var approval *uuid.UUID
		if q.Approval.ID != uuid.Nil {
			approval = &q.Approval.ID
		}
		var reason *string
		if q.Approval.NoReason != "" {
			reason = &q.Approval.NoReason
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO platform.change
				(request_number, action, actor_kind, actor_id, business_date, approval_id, no_approval_reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id`,
			q.Number, q.Action, q.Actor.Kind, q.Actor.ID, date, approval, reason).Scan(&record.ID); err != nil {
			return err
		}
		if answer, err = work(ctx, tx, record); err != nil {
			return err
		}
		if *record.alone && !*record.small {
			return ErrNotSmall // whoever wrote the action forgot to say it
		}
		_, err = tx.Exec(ctx, `
			UPDATE platform.request SET change_id = $4, answer_status = $5, answer_body = $6
			WHERE number = $1 AND actor_kind = $2 AND actor_id = $3`,
			q.Number, q.Actor.Kind, q.Actor.ID, record.ID, answer.Status, string(answer.Body))
		return err
	})
	if database.Code(err) == database.CodeLockTimeout {
		return Answer{}, false, fmt.Errorf("%w (%w)", ErrBusy, err)
	}
	if err != nil {
		return Answer{}, false, err
	}
	return answer, repeated, nil
}

// OnServer records a change that somebody makes with a command on the server
// itself, as the owner of the database. There is no request to repeat.
func OnServer(ctx context.Context, tx pgx.Tx, name action.Name, date day.Date, reason string) (Record, error) {
	return Direct(ctx, tx, name, Actor{Kind: System}, date, reason)
}

// Direct records a change without a request number: somebody proves something
// with a code that works once, so the same request cannot do it twice.
func Direct(ctx context.Context, tx pgx.Tx, name action.Name, actor Actor, date day.Date, reason string) (Record, error) {
	number, err := uuid.NewV7()
	if err != nil {
		return Record{}, err
	}
	r := Record{Action: name, Actor: actor, BusinessDate: date}
	err = tx.QueryRow(ctx, `
		INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, no_approval_reason)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		number, name, r.Actor.Kind, r.Actor.ID, date, reason).Scan(&r.ID)
	return r, err
}

// Try records a change only to see what it would do. It runs in a part of a
// transaction that is always undone; the database would not save it either.
func Try(ctx context.Context, tx pgx.Tx, q Request, date day.Date, approval uuid.UUID) (Record, error) {
	r := Record{Action: q.Action, Actor: q.Actor, BusinessDate: date, amount: new(decimal.Decimal), asked: new(uuid.UUID), served: new(uuid.UUID), trial: true}
	return r, tx.QueryRow(ctx, `
		INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, approval_id)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		q.Number, q.Action, q.Actor.Kind, q.Actor.ID, date, approval).Scan(&r.ID)
}

func earlier(ctx context.Context, tx pgx.Tx, q Request, fingerprint []byte) (Answer, error) {
	var a Answer
	var same bool
	var body string
	err := tx.QueryRow(ctx, `
		SELECT fingerprint = $4, answer_status, answer_body
		FROM platform.request WHERE number = $1 AND actor_kind = $2 AND actor_id = $3`,
		q.Number, q.Actor.Kind, q.Actor.ID, fingerprint).Scan(&same, &a.Status, &body)
	if err != nil {
		return Answer{}, err
	}
	if !same {
		return Answer{}, ErrNumberReused
	}
	a.Body = []byte(body)
	return a, nil
}
