package access

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
)

// OnPhone says on which phone of the field app somebody works, and whether the
// password and a code were asked for this session.
func (me Me) OnPhone() (phone *uuid.UUID, proved bool) {
	return me.session.Phone, me.visitor.Field && !me.session.ByKey
}

// SessionOn lets the session of who asks go on with a phone.
func SessionOn(ctx context.Context, q database.Querier, phone uuid.UUID) error {
	me, err := Asks(ctx)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE access.session SET phone_id = $2 WHERE id = $1 AND field`, me.session.ID, phone)
	return err
}

// EnterPhone opens a session for the user of a phone that signed. The caller
// proved the phone before. Nothing that a password or a new rule still asks
// for is skipped: then the person signs in with both again.
func (m *Module) EnterPhone(ctx context.Context, i *program.Institution, v Visitor, user, phone uuid.UUID) (Opened, error) {
	g, err := m.guest(ctx, i, v)
	if err != nil {
		return Opened{}, err
	}
	a, known, err := one(ctx, i.Pool, g.r.today(), `u.id = $2`, user)
	if err != nil {
		return Opened{}, err
	}
	if !known || !a.Works || !v.Field {
		return Opened{}, errEnded
	}
	if len(needs(a, g.r)) > 0 {
		return Opened{}, httpapi.ErrNobody
	}
	var out Opened
	return out, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if err := EndPhone(ctx, tx, phone, "signed_in_again"); err != nil {
			return err
		}
		token, id, err := startSession(ctx, tx, g.keys, user, v)
		if err != nil {
			return err
		}
		out.Token = token
		if _, err := tx.Exec(ctx, `UPDATE access.session SET step = $2, phone_id = $3, by_key = true, ends_at = created_at + make_interval(hours => $4) WHERE id = $1`,
			id, coreapi.SessionStepOpen, phone, g.r.LongestHours); err != nil {
			return err
		}
		return g.note(ctx, tx, user, signedIn)
	})
}

// EndPhone ends the sessions of one phone.
func EndPhone(ctx context.Context, tx pgx.Tx, phone uuid.UUID, why string) error {
	_, err := tx.Exec(ctx, `UPDATE access.session SET ended_at = clock_timestamp(), ended_why = $2 WHERE phone_id = $1 AND ended_at IS NULL`, phone, why)
	return err
}

// Since is when the session began.
func (me Me) Since() time.Time { return me.session.CreatedAt }
