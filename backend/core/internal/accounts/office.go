package accounts

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// AtOffice says which savings and deposits an office still has.
func AtOffice(ctx context.Context, q database.Querier, office uuid.UUID) ([]string, error) {
	return listing.Count(ctx, q, office,
		listing.Left{One: "savings or deposit account", Many: "savings and deposit accounts", From: `accounts.account WHERE office_id = $1 AND status NOT IN ('closed', 'withdrawn')`})
}
