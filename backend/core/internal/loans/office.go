package loans

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// AtOffice says which loans an office still has.
func AtOffice(ctx context.Context, q database.Querier, office uuid.UUID) ([]string, error) {
	return listing.Count(ctx, q, office,
		listing.Left{One: "loan application", Many: "loan applications", From: `loans.application WHERE office_id = $1 AND stage IN ('contact', 'documents', 'checks', 'offer', 'ready')`},
		listing.Left{One: "loan", Many: "loans", From: `loans.account WHERE office_id = $1 AND (status = 'active' OR status = 'written_off' AND claim > 0 OR status = 'closed' AND held > 0)`})
}
