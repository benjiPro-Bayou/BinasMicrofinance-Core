package ledger

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReopenCustomer opens the account of a client again, because what closed it is
// taken back.
func ReopenCustomer(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	done, err := tx.Exec(ctx, `UPDATE ledger.customer_account SET status = 'open' WHERE id = $1 AND status = 'closed'`, id)
	if err == nil && done.RowsAffected() == 0 {
		err = errors.New("ledger: this client account is not closed")
	}
	return err
}
