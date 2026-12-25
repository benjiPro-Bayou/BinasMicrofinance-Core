package possible

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// AtOffice says which possible debts an office still has.
func AtOffice(ctx context.Context, q database.Querier, office uuid.UUID) ([]string, error) {
	return listing.Count(ctx, q, office,
		listing.Left{One: "possible debt", Many: "possible debts", From: `possible.debt WHERE office_id = $1 AND closed_on IS NULL`})
}
