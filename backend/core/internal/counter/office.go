package counter

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// AtOffice says which cheques of an office wait for the bank.
func AtOffice(ctx context.Context, q database.Querier, office uuid.UUID) ([]string, error) {
	return listing.Count(ctx, q, office,
		listing.Left{One: "cheque that waits for the bank", Many: "cheques that wait for the bank", From: `counter.cheque WHERE office_id = $1 AND state = 'waiting'`})
}
