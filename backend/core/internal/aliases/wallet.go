package aliases

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// ForWallet lets the phone number of a client pay into the new wallet. The
// number was proved when the phone was registered. When the number leads to
// another account already, or the rules do not allow it, nothing changes: the
// wallet still has its account number.
func ForWallet(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, account uuid.UUID) error {
	client := c.Actor.ID
	mobile, _, _, err := clients.Contact(ctx, tx, k, client)
	if err != nil {
		return err
	}
	number := mobile.Reveal()
	if number == "" {
		return nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error { // what fails here must not stop the wallet
		_, err := Save(ctx, tx, k, c, id, coreapi.AliasInput{ClientId: client, Kind: coreapi.AliasPhone, Value: &number, Accounts: []uuid.UUID{account}})
		return err
	})
	var no httpapi.Problem
	if errors.As(err, &no) {
		return nil
	}
	if err != nil && !errors.Is(err, record.Same) {
		return err
	}
	a, err := held(ctx, tx, id, 1, &client)
	if err != nil {
		return err
	}
	return changes(ctx, tx, c, id, a, func() error {
		if _, err := tx.Exec(ctx, `UPDATE aliases.alias SET state = 'active', proved = true, version = version + 1, change_id = $2 WHERE id = $1`, id, c.ID); err != nil {
			return err
		}
		return step(ctx, tx, c, id, coreapi.AliasProved, "with the phone of the client")
	})
}
