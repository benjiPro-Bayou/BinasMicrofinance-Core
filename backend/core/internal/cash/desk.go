package cash

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// Desk is an open drawer: where somebody serves clients.
type Desk struct {
	Turn, Office uuid.UUID
	Drawer       string
}

// AtDesk gives the open drawer of whoever makes a change, and keeps it open
// until the transaction ends. Without one it refuses with ErrNoDrawer.
func AtDesk(ctx context.Context, tx pgx.Tx, c change.Record) (Desk, error) {
	t, err := mine(ctx, tx, c)
	return Desk{t.ID, t.Office, t.Name}, err
}

// DeskOf gives the open drawer of a user, to look. Nothing when there is none.
func DeskOf(ctx context.Context, q database.Querier, user uuid.UUID) (*Desk, error) {
	list, err := turns(ctx, q, `t.user_id = $1 AND t.state = 'open'`, user)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &Desk{list[0].ID, list[0].Office, list[0].Name}, nil
}

// Free is the cash that a desk can still give away.
func (d Desk) Free(ctx context.Context, q database.Querier, currency string) (decimal.Decimal, error) {
	k, _, err := currencies(ctx, q)
	if err != nil {
		return decimal.Zero, err
	}
	money, err := k.of(currency)
	if err != nil {
		return decimal.Zero, err
	}
	amount, held, err := place{id: d.Turn, office: d.Office, turn: d.Turn}.has(ctx, q, money)
	if err != nil {
		return decimal.Zero, err
	}
	return amount.Decimal().Sub(held.Decimal()), nil
}

// DeskNames gives the names of drawers by their turns.
func DeskNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT t.id, d.name FROM cash.turn t JOIN cash.drawer d ON d.id = t.drawer_id WHERE t.id = ANY($1)`, ids)
}
